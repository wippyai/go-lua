package typ

import (
	"maps"
	"reflect"
	"unsafe"

	"github.com/wippyai/go-lua/internal"
	"github.com/wippyai/go-lua/types/kind"
)

// TypeEquals compares two types for structural equality with cycle detection.
//
// Uses coinductive equality for recursive types: if the same type pair is
// encountered again during traversal, they are assumed equal. This handles
// infinite recursive structures correctly.
//
// Aliases are transparent: compares through to their targets.
func TypeEquals(a, b Type) bool {
	return structuralEquality.compare(a, b, NewGuard(), nil)
}

// SameAlternative reports whether it can establish that choosing either value
// yields the same type and callable behavior.
func SameAlternative(a, b Type) bool {
	return alternativeEquality.compare(a, b, NewGuard(), nil)
}

type equalityMode bool

const (
	structuralEquality  equalityMode = false
	alternativeEquality equalityMode = true
)

func (mode equalityMode) compare(a, b Type, guard internal.RecursionGuard, seen map[typePair]bool) bool {
	if sameValue(a, b) {
		return true
	}
	a, resolvedA := unwrapAliasForEquals(a, guard)
	b, resolvedB := unwrapAliasForEquals(b, guard)
	if mode == alternativeEquality && (!resolvedA || !resolvedB) {
		return false
	}

	if sameValue(a, b) {
		return true
	}

	if a == nil || b == nil {
		return false
	}

	// Unwrap Ref types
	if ra, ok := a.(*Ref); ok {
		if rb, ok := b.(*Ref); ok {
			return ra.Module == rb.Module && ra.Name == rb.Name
		}

		return false
	}

	if _, ok := b.(*Ref); ok {
		return false
	}

	if a.Kind() != b.Kind() {
		return false
	}

	// For compound types, use pointer-based cycle detection to avoid hash collisions.
	if needsCycleCheck(a.Kind()) {
		ap := typePointer(a)
		bp := typePointer(b)

		if ap != 0 && bp != 0 {
			pair := typePair{a: ap, b: bp}

			if seen == nil {
				seen = make(map[typePair]bool)
			}

			if seen[pair] {
				return true // cycle, coinductively equal
			}

			seen[pair] = true
		}
	}

	next, ok := guard.Enter(a)
	if !ok {
		return false
	}

	a = unwrapTransparentWrappers(a)
	b = unwrapTransparentWrappers(b)

	switch va := a.(type) {
	case *Optional:
		vb, ok := b.(*Optional)
		return ok && mode.compare(va.Inner, vb.Inner, next, seen)
	case *Union:
		vb, ok := b.(*Union)
		return ok && mode.equalMembers(va.Members, vb.Members, next, seen)
	case *Intersection:
		vb, ok := b.(*Intersection)
		return ok && mode.equalMembers(va.Members, vb.Members, next, seen)
	case *Tuple:
		vb, ok := b.(*Tuple)
		if !ok || len(va.Elements) != len(vb.Elements) {
			return false
		}
		for i, e := range va.Elements {
			if !mode.compare(e, vb.Elements[i], next, seen) {
				return false
			}
		}
		return true
	case *Array:
		vb, ok := b.(*Array)
		return ok && va.InferredPresence == vb.InferredPresence && va.ExplicitNilWrite == vb.ExplicitNilWrite && mode.compare(va.Element, vb.Element, next, seen)
	case *Map:
		vb, ok := b.(*Map)
		return ok &&
			va.InferredPresence == vb.InferredPresence &&
			va.ExplicitNilWrite == vb.ExplicitNilWrite &&
			mode.compare(va.Key, vb.Key, next, seen) &&
			mode.compare(va.Value, vb.Value, next, seen)
	case *Record:
		vb, ok := b.(*Record)
		if !ok || va.Open != vb.Open || va.Complete != vb.Complete || va.Declared != vb.Declared || va.MapInferredPresence != vb.MapInferredPresence || va.MapExplicitNilWrite != vb.MapExplicitNilWrite || len(va.Fields) != len(vb.Fields) {
			return false
		}
		if mode == alternativeEquality && !mode.compare(va.Metatable, vb.Metatable, next, seen) {
			return false
		}
		for i, f := range va.Fields {
			fb := vb.Fields[i]
			if f.Name != fb.Name || f.Optional != fb.Optional || f.InferredPresence != fb.InferredPresence || f.Readonly != fb.Readonly {
				return false
			}
			if !mode.compare(f.Type, fb.Type, next, seen) {
				return false
			}
		}
		if va.HasMapComponent() != vb.HasMapComponent() {
			return false
		}
		if va.HasMapComponent() {
			if !mode.compare(va.MapKey, vb.MapKey, next, seen) {
				return false
			}
			if !mode.compare(va.MapValue, vb.MapValue, next, seen) {
				return false
			}
		}
		return true
	case *Function:
		vb, ok := b.(*Function)
		if !ok || len(va.TypeParams) != len(vb.TypeParams) {
			return false
		}
		if mode == alternativeEquality && (!equalSpec(va.Spec, vb.Spec, next, seen) ||
			!equalBehavior(va.Effects, vb.Effects) || !equalBehavior(va.Refinement, vb.Refinement)) {
			return false
		}
		for i, tp := range va.TypeParams {
			if !mode.compare(tp, vb.TypeParams[i], next, seen) {
				return false
			}
		}
		if len(va.Params) != len(vb.Params) || len(va.Returns) != len(vb.Returns) {
			return false
		}
		for i, p := range va.Params {
			pb := vb.Params[i]
			if p.Optional != pb.Optional {
				return false
			}
			if !mode.compare(p.Type, pb.Type, next, seen) {
				return false
			}
		}
		if (va.Variadic == nil) != (vb.Variadic == nil) {
			return false
		}
		if va.Variadic != nil && !mode.compare(va.Variadic, vb.Variadic, next, seen) {
			return false
		}
		for i, r := range va.Returns {
			if !mode.compare(r, vb.Returns[i], next, seen) {
				return false
			}
		}
		return true
	case *Interface:
		vb, ok := b.(*Interface)
		if !ok || va.Name != vb.Name || len(va.Methods) != len(vb.Methods) {
			return false
		}
		for i, method := range va.Methods {
			other := vb.Methods[i]
			if method.Name != other.Name || !mode.compare(method.Type, other.Type, next, seen) {
				return false
			}
		}
		return true
	case *Generic:
		vb, ok := b.(*Generic)
		if !ok || va.Name != vb.Name || len(va.TypeParams) != len(vb.TypeParams) {
			return false
		}
		for i, tp := range va.TypeParams {
			if !mode.compare(tp, vb.TypeParams[i], next, seen) {
				return false
			}
		}
		// A named generic has nominal identity, but projecting a field
		// from an instance reads its body, including callable contracts.
		if mode == structuralEquality && va.Name != "" {
			return true
		}
		if (va.Body == nil) != (vb.Body == nil) {
			return false
		}
		return va.Body == nil || mode.compare(va.Body, vb.Body, next, seen)
	case *Instantiated:
		vb, ok := b.(*Instantiated)
		if !ok || !mode.compare(va.Generic, vb.Generic, next, seen) || len(va.TypeArgs) != len(vb.TypeArgs) {
			return false
		}
		for i, arg := range va.TypeArgs {
			if !mode.compare(arg, vb.TypeArgs[i], next, seen) {
				return false
			}
		}
		return true
	case *Recursive:
		vb, ok := b.(*Recursive)
		if !ok {
			return false
		}
		return mode.compare(va.Body, vb.Body, next, seen)
	default:
		if mode == alternativeEquality {
			return equalProjectedAlternative(a, b, next, seen)
		}
		return a.Equals(b)
	}
}

func sameValue(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	// Most compound types and specs are pointers. External implementations may have
	// slices, maps or interface fields, so their identity may not be comparable.
	value := reflect.ValueOf(a)
	if value.Kind() == reflect.Pointer {
		return a == b
	}
	return value.Comparable() && reflect.ValueOf(b).Comparable() && a == b
}

// Projections and type constraints can carry a callable before the checker
// substitutes a concrete type. Keep comparing its behavior across that boundary.
func equalProjectedAlternative(a, b Type, guard internal.RecursionGuard, seen map[typePair]bool) bool {
	equal := func(left, right Type) bool {
		return alternativeEquality.compare(left, right, guard, seen)
	}
	switch left := a.(type) {
	case *TypeParam:
		right, ok := b.(*TypeParam)
		return ok && left.Name == right.Name && equal(left.Constraint, right.Constraint)
	case *FieldAccess:
		right, ok := b.(*FieldAccess)
		return ok && left.Field == right.Field && equal(left.Base, right.Base)
	case *IndexAccess:
		right, ok := b.(*IndexAccess)
		return ok && equal(left.Base, right.Base) && equal(left.Index, right.Index)
	case *Meta:
		right, ok := b.(*Meta)
		return ok && equal(left.Of, right.Of)
	case *Sum:
		right, ok := b.(*Sum)
		return ok && left.equalVariants(right, equal)
	default:
		return a.Equals(b)
	}
}

func unwrapAliasForEquals(t Type, guard internal.RecursionGuard) (Type, bool) {
	for t != nil {
		t = unwrapTransparentWrappers(t)
		next, ok := guard.Enter(t)
		if !ok {
			return nil, false
		}
		guard = next

		alias, ok := t.(*Alias)
		if !ok {
			return t, true
		}
		t = alias.UnaliasedTarget()
	}
	return nil, true
}

func needsCycleCheck(k kind.Kind) bool {
	switch k {
	case kind.Union, kind.Intersection, kind.Record, kind.Function,
		kind.Generic, kind.Instantiated, kind.Interface, kind.Recursive:
		return true
	}

	return false
}

type typePair struct {
	a uintptr
	b uintptr
}

func typePointer(t Type) uintptr {
	switch tt := t.(type) {
	case *Union:
		return uintptr(unsafe.Pointer(tt))
	case *Intersection:
		return uintptr(unsafe.Pointer(tt))
	case *Record:
		return uintptr(unsafe.Pointer(tt))
	case *Function:
		return uintptr(unsafe.Pointer(tt))
	case *Generic:
		return uintptr(unsafe.Pointer(tt))
	case *Instantiated:
		return uintptr(unsafe.Pointer(tt))
	case *Interface:
		return uintptr(unsafe.Pointer(tt))
	case *Recursive:
		return uintptr(unsafe.Pointer(tt))
	}

	v := reflect.ValueOf(t)
	if v.Kind() != reflect.Pointer {
		return 0
	}

	return v.Pointer()
}

// TypeString returns string representation with depth limiting.
func TypeString(t Type) string {
	guard := NewGuard()
	return typeStringGuard(t, guard)
}

func typeStringGuard(t Type, guard internal.RecursionGuard) string {
	if t == nil {
		return "nil"
	}
	return WithGuard(t, guard, "...", func(internal.RecursionGuard) string {
		return t.String()
	})
}

func equalSpec(a, b SpecInfo, guard internal.RecursionGuard, seen map[typePair]bool) bool {
	if sameValue(a, b) {
		return true
	}
	spec, ok := a.(interface {
		CompareAlternative(SpecInfo) (bool, [][2]Type)
	})
	if !ok || reflect.TypeOf(a) != reflect.TypeOf(b) {
		return false
	}
	ok, nested := spec.CompareAlternative(b)
	if !ok {
		return false
	}
	for _, pair := range nested {
		if !alternativeEquality.compare(pair[0], pair[1], guard, seen) {
			return false
		}
	}
	return true
}

func equalBehavior(a, b internal.Equaler) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equals(b)
}

// Union and intersection members are sorted by structural hash. Functions with
// exactly the same signature can tie even when their behavior differs.
func (mode equalityMode) equalMembers(a, b []Type, guard internal.RecursionGuard, seen map[typePair]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); {
		end := i + 1
		if mode == alternativeEquality && end < len(a) && a[i].Hash() == b[i].Hash() {
			h := a[i].Hash()
			for end < len(a) && a[end].Hash() == h && b[end].Hash() == h {
				end++
			}
		}
		if end == i+1 {
			if !mode.compare(a[i], b[i], guard, seen) {
				return false
			}
		} else if !mode.matchHashGroup(a[i:end], b[i:end], guard, seen) {
			return false
		}
		i = end
	}
	return true
}

func (mode equalityMode) matchHashGroup(a, b []Type, guard internal.RecursionGuard, seen map[typePair]bool) bool {
	used := make([]bool, len(b))
	branch := make(map[typePair]bool, len(seen)+1)
	for _, member := range a {
		found := false
		for j, candidate := range b {
			if used[j] {
				continue
			}
			if !sameValue(member, candidate) {
				// Failed probes cannot contribute assumptions to another
				// comparison. Reuse storage for the entire collision group.
				clear(branch)
				maps.Copy(branch, seen)
				if !mode.compare(member, candidate, guard, branch) {
					continue
				}
			}
			used[j] = true
			found = true
			break
		}
		if !found {
			return false
		}
	}
	return true
}
