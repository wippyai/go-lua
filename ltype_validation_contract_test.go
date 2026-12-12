package lua

import (
	"testing"

	"github.com/wippyai/go-lua/types/typ"
)

func TestSameValidation(t *testing.T) {
	record := func(t typ.Type) typ.Type { return typ.NewRecord().Field("count", t).Build() }
	minimum := func(n float64) typ.Type {
		return typ.NewAnnotated(typ.Integer, []typ.Annotation{{Name: "min", Arg: n}})
	}
	resolved := func(path string, n float64) *LType {
		r := &typeResolver{path: path, types: map[string]typ.Type{"Count": minimum(n)}}
		return newRuntimeTypeValue(record(typ.NewRef("", "Count")), "Request", r)
	}
	for _, tc := range []struct {
		name string
		a, b *LType
		want bool
	}{
		{"independent records", NewLType(record(typ.Integer)), NewLType(record(typ.Integer)), true},
		{"scoped equivalent", resolved("a", 10), resolved("b", 10), true},
		{"scoped different", resolved("a", 10), resolved("b", 1), false},
		{"annotated vs plain", NewLType(record(minimum(10))), NewLType(record(typ.Integer)), false},
		{"different fields", NewLType(record(typ.Integer)), NewLType(typ.NewRecord().Field("id", typ.Integer).Build()), false},
		{"unrelated primitives", LTypeString, LTypeInteger, false},
		{"typed vs absent", LTypeString, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.a.SameValidation(tc.b) != tc.want || tc.b.SameValidation(tc.a) != tc.want {
				t.Fatalf("expected symmetric compatibility %v", tc.want)
			}
		})
	}
}

func TestSameValidationRecursiveRecords(t *testing.T) {
	list := func(name string, field typ.Type) *LType {
		return NewLType(typ.NewRecursive(name, func(self typ.Type) typ.Type {
			return typ.NewRecord().OptField("next", self).Field("value", field).Build()
		}))
	}
	a := list("A", typ.String)
	if !a.SameValidation(list("B", typ.String)) || a.SameValidation(list("B", typ.Integer)) {
		t.Fatal("recursive records lost their payload field constraint")
	}
}

func TestSameValidationMapKeyDispatch(t *testing.T) {
	refKey := typ.NewRef("", "Key")
	r := &typeResolver{types: map[string]typ.Type{"Key": typ.String}}
	a := newRuntimeTypeValue(typ.NewMap(refKey, typ.Integer), "A", r)
	b := NewLType(typ.NewMap(typ.String, typ.Integer))
	if a.SameValidation(b) || b.SameValidation(a) {
		t.Fatal("map key dispatch depends on the declared key kind")
	}
}

func BenchmarkSameValidation(b *testing.B) {
	record := func() *LType {
		return NewLType(typ.NewRecord().Field("count", typ.Integer).Field("name", typ.String).Build())
	}
	first := record()
	for _, tc := range []struct {
		name      string
		candidate *LType
	}{
		{"same_value", first},
		{"independent_records", record()},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				if !first.SameValidation(tc.candidate) {
					b.Fatal("expected compatible validators")
				}
			}
		})
	}
}
