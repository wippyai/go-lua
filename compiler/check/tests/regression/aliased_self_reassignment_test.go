package regression

import (
	"testing"

	"github.com/wippyai/go-lua/types/typ"
	"github.com/wippyai/go-lua/types/typ/unwrap"
)

// A local reassigned from a copy of itself through functions that return
// aliases of its record type joins those aliases into its own type. The join
// must keep them as plain members instead of folding them into a recursive
// type whose aliases name the type itself.
func TestAliasedSelfReassignmentConverges(t *testing.T) {
	result := checkWithin(t, `
type Item = { id: string, state: string, visit: integer? }
type StateItem = Item

local function load(): (Item?, string?)
    return { id = "a", state = "s" }, nil
end

local function for_visit(i: Item, v: integer?): StateItem?
    if v then return i end
    return nil
end

local function apply(v: integer?)
    local item, err = load()
    if err or not item then return nil end
    local root = item
    item = for_visit(root, v) or root
    return item.id
end

return { apply = apply }
`)
	if len(result.Session.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %v", result.Session.Diagnostics)
	}
	assertFirstReturn(t, exportedField(t, result, "apply"), typ.NewOptional(typ.String))
}

// The record's field holds a union of scalars and arrays, so every scalar of
// it starts a subtype query against the local's joined type. Checking must
// finish without growing those queries with the paths through the aliases.
func TestAliasedSelfReassignmentWithScalarFieldFinishes(t *testing.T) {
	result := checkWithin(t, `
type Scalar = boolean | integer | string
type Value = Scalar | {Scalar}
type Item = { id: string, state: string, visit: integer?, fields: {[string]: Value} }
type StateItem = Item

local function load(): (Item?, string?)
    return { id = "a", state = "s", fields = {} }, nil
end

local function for_visit(i: Item, v: integer?): StateItem?
    if v then return i end
    return nil
end

local function apply(v: integer?)
    local item, err = load()
    if err or not item then return nil end
    local root = item
    item = for_visit(root, v) or root
    return item.id
end

return { apply = apply }
`)
	if len(result.Session.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %v", result.Session.Diagnostics)
	}
	assertFirstReturn(t, exportedField(t, result, "apply"), typ.NewOptional(typ.String))
}

func assertFirstReturn(t *testing.T, fnType typ.Type, want typ.Type) {
	t.Helper()
	fn, ok := unwrap.Alias(fnType).(*typ.Function)
	if !ok || len(fn.Returns) == 0 {
		t.Fatalf("function = %v, want a function with a result", fnType)
	}
	if got := fn.Returns[0]; !typ.TypeEquals(want, got) {
		t.Fatalf("first result = %v, want %v", got, want)
	}
}
