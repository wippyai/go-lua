package lua

import (
	"slices"

	"github.com/wippyai/go-lua/types/typ"
)

// SameValidation reports whether the VM can establish that two type values
// impose the same payload checks. Each type resolves names in its own module.
// Unsupported or excessively complex comparisons conservatively return false.
func (lt *LType) SameValidation(other *LType) bool {
	if lt == other {
		return true
	}
	if lt == nil || other == nil {
		return false
	}
	c := validationComparison{left: lt.resolver, right: other.resolver, remaining: maxValidationComparisonNodes}
	return c.same(lt.inner, other.inner, 0)
}

// Bound the registration work for a pair of independently supplied type graphs.
const maxValidationComparisonNodes = 4096

type recursiveValidationPair struct {
	left, right *typ.Recursive
}

type validationComparison struct {
	active      []recursiveValidationPair
	left, right *typeResolver
	remaining   int
}

func (c *validationComparison) same(left, right typ.Type, depth int) bool {
	if depth >= maxValidationDepth || c.remaining == 0 {
		return false
	}
	c.remaining--
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	left = resolveRuntimeType(left, c.left, 0)
	right = resolveRuntimeType(right, c.right, 0)
	if left == nil || right == nil {
		return false
	}

	// An annotation has the kind of its inner type. Compare its arguments
	// before considering primitives or compound structure.
	switch a := left.(type) {
	case *typ.Annotated:
		b, ok := right.(*typ.Annotated)
		if !ok || len(a.Annotations) > c.remaining {
			return false
		}
		c.remaining -= len(a.Annotations)
		return slices.EqualFunc(a.Annotations, b.Annotations, sameValidationAnnotation) && c.same(a.Inner, b.Inner, depth+1)
	case *typ.Literal:
		b, ok := right.(*typ.Literal)
		return ok && a.Base == b.Base && sameValidationScalar(a.Value, b.Value)
	case *typ.Optional:
		b, ok := right.(*typ.Optional)
		return ok && c.same(a.Inner, b.Inner, depth+1)
	case *typ.Array:
		b, ok := right.(*typ.Array)
		return ok && c.same(a.Element, b.Element, depth+1)
	case *typ.Map:
		b, ok := right.(*typ.Map)
		return ok && c.sameMapKey(a.Key, b.Key, depth+1) && c.same(a.Value, b.Value, depth+1)
	case *typ.Record:
		b, ok := right.(*typ.Record)
		if !ok || len(a.Fields) != len(b.Fields) || !c.sameMapKey(a.MapKey, b.MapKey, depth+1) || !c.same(a.MapValue, b.MapValue, depth+1) {
			return false
		}
		// The record builder sorts fields by name.
		for i, field := range a.Fields {
			other := b.Fields[i]
			if field.Name != other.Name || field.Optional != other.Optional || !c.same(field.Type, other.Type, depth+1) {
				return false
			}
		}
		return true
	case *typ.Recursive:
		b, ok := right.(*typ.Recursive)
		if !ok {
			return false
		}
		pair := recursiveValidationPair{a, b}
		if slices.Contains(c.active, pair) {
			return true
		}
		c.active = append(c.active, pair)
		equal := c.same(a.Body, b.Body, depth+1)
		c.active = c.active[:len(c.active)-1]
		return equal
	case *typ.Tuple:
		b, ok := right.(*typ.Tuple)
		return ok && c.sameMembers(a.Elements, b.Elements, depth+1)
	case *typ.Union:
		b, ok := right.(*typ.Union)
		return ok && c.sameMembers(a.Members, b.Members, depth+1)
	case *typ.Intersection:
		b, ok := right.(*typ.Intersection)
		return ok && c.sameMembers(a.Members, b.Members, depth+1)
	}

	switch left {
	case typ.Nil, typ.Boolean, typ.Number, typ.Integer, typ.String, typ.Any, typ.Unknown, typ.Never, typ.Self:
		return right == left
	}
	return false
}

func (c *validationComparison) sameMembers(a, b []typ.Type, depth int) bool {
	return slices.EqualFunc(a, b, func(x, y typ.Type) bool { return c.same(x, y, depth) })
}

func (c *validationComparison) sameMapKey(a, b typ.Type, depth int) bool {
	// Map validation selects the table's string and array parts using the
	// declared key kind before it resolves a key's local type references.
	if a != nil && b != nil && a.Kind() != b.Kind() {
		return false
	}
	return c.same(a, b, depth)
}

func sameValidationAnnotation(a, b typ.Annotation) bool {
	return a.Name == b.Name && sameValidationScalar(a.Arg, b.Arg)
}

func sameValidationScalar(a, b any) bool {
	switch a.(type) {
	case nil, string, bool, int, int64, float32, float64:
		return a == b
	default:
		return false
	}
}
