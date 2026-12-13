package regression

import (
	"fmt"
	"strings"
	"testing"

	lua "github.com/wippyai/go-lua"
	"github.com/wippyai/go-lua/compiler/check"
	"github.com/wippyai/go-lua/compiler/check/tests/testutil"
	"github.com/wippyai/go-lua/types/constraint"
	"github.com/wippyai/go-lua/types/contract"
	"github.com/wippyai/go-lua/types/effect"
	"github.com/wippyai/go-lua/types/io"
	"github.com/wippyai/go-lua/types/typ"
)

func TestSelectedFunctionOnlyKeepsSharedErrorContract(t *testing.T) {
	fn := typ.Func().Returns(typ.NewOptional(typ.Number), typ.NewOptional(typ.String)).Build()
	errorReturn := contract.NewSpec().WithEffects(effect.ErrorReturn{ValueIndex: 0, ErrorIndex: 1})
	checked := fn.WithSpec(errorReturn)
	other := fn.WithSpec(contract.NewSpec().WithEffects(effect.ErrorReturn{ValueIndex: 0, ErrorIndex: 1}))
	factory := func(result typ.Type) *typ.Function {
		return typ.Func().Returns(fn).Spec(contract.NewSpec().WithDefaultReturn(result)).Build()
	}
	m := io.NewManifest("batch")
	m.SetExport(typ.NewRecord().Field("run", checked).Field("loose", fn).Field("other", other).
		Field("safeFactory", factory(checked)).Field("looseFactory", factory(fn)).Field("otherFactory", factory(other)).
		Field("selected", typ.NewUnion(checked, fn)).Field("reversed", typ.NewUnion(fn, checked)).Build())
	const program = `local batch = require("batch")
type Reader = () -> (number?, string?)
type Factory = () -> Reader
local function use(flag: boolean)
    %s
    local value, problem = f()
    if problem then return 0 end
    local n: number = value
    return n + 1
end
return use(false)`
	for _, tc := range []struct {
		name, selection string
		wantError       bool
	}{
		{"checked first", "local f = flag and batch.run or batch.loose", true},
		{"checked last", "local f = flag and batch.loose or batch.run", true},
		{"both checked", "local f = flag and batch.run or batch.other", false},
		{"imported union", "local f = batch.selected", true},
		{"imported union reversed", "local f = batch.reversed", true},
		{"selected factory", "local factory = flag and batch.safeFactory or batch.looseFactory; local f = factory()", true},
		{"reversed factories", "local factory = flag and batch.looseFactory or batch.safeFactory; local f = factory()", true},
		{"both checked factories", "local factory = flag and batch.safeFactory or batch.otherFactory; local f = factory()", false},
		{"annotated factory", "local factory: Factory = flag and batch.safeFactory or batch.looseFactory; local f = function() return factory()() end", true},
		{"annotated factory reversed", "local factory: Factory = flag and batch.looseFactory or batch.safeFactory; local f = function() return factory()() end", true},
		{"annotated factories both checked", "local factory: Factory = flag and batch.safeFactory or batch.otherFactory; local f = function() return factory()() end", false},
		{"cast factory", "local factory = (flag and batch.safeFactory or batch.looseFactory) :: Factory; local f = factory()", true},
		{"cast factory reversed", "local factory = (flag and batch.looseFactory or batch.safeFactory) :: Factory; local f = factory()", true},
		{"cast factories both checked", "local factory = (flag and batch.safeFactory or batch.otherFactory) :: Factory; local f = factory()", false},
		{"record", "local f = (flag and {call=batch.run} or {call=batch.loose}).call", true},
		{"record reversed", "local f = (flag and {call=batch.loose} or {call=batch.run}).call", true},
		{"conditional assignment", "local f = batch.run; if flag then f = batch.loose end", true},
		{"conditional assignment reversed", "local f = batch.loose; if flag then f = batch.run end", true},
		{"array", "local f = (flag and {batch.run} or {batch.loose})[1]", true},
		{"both checked array", "local f = (flag and {batch.run} or {batch.other})[1]", false},
		{"returned function", "local function pick() if flag then return batch.run else return batch.loose end end; local f = pick()", true},
		{"both checked return", "local function pick() if flag then return batch.run else return batch.other end end; local f = pick()", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := fmt.Sprintf(program, tc.selection)
			if tc.name == "checked first" || tc.name == "selected factory" || tc.name == "annotated factory" || tc.name == "cast factory" {
				vm := lua.NewState()
				defer vm.Close()
				err := vm.DoString(`require = function()
    local function run() return 1, nil end
    local function loose() return nil, nil end
    return {run = run, loose = loose, safeFactory = function() return run end, looseFactory = function() return loose end}
end`)
				if err != nil {
					t.Fatal(err)
				}
				if err := vm.DoString(source); err == nil || !strings.Contains(err.Error(), "between nil and number") {
					t.Fatalf("expected arithmetic on nil, got %v", err)
				}
			}
			result := testutil.Check(source, testutil.WithStdlib(), testutil.WithManifest("batch", m),
				testutil.WithCheckOptions(check.Options{Strict: true}))
			errors := testutil.ErrorMessages(result.Diagnostics)
			if tc.wantError {
				if len(errors) != 1 || errors[0] != "cannot assign number? to number" {
					t.Fatalf("expected an optional result diagnostic, got %v", errors)
				}
			} else if len(errors) != 0 {
				t.Fatalf("both alternatives guarantee the result: %v", errors)
			}
		})
	}
}

func TestSelectedFunctionViewKeepsOuterErrorContract(t *testing.T) {
	reader := typ.Func().Returns(typ.NewOptional(typ.Number), typ.NewOptional(typ.String)).Build()
	guarantee := effect.ErrorReturn{ValueIndex: 0, ErrorIndex: 1}
	checkedReader := reader.WithSpec(contract.NewSpec().WithEffects(guarantee))
	outer := typ.Func().Param("cb", typ.Func().Build()).Returns(reader.Returns...).Build()
	withCallback := func(reader *typ.Function) *typ.Function {
		callback := (&contract.CallbackSpec{}).WithEnvOverlay(map[string]typ.Type{"read": reader})
		return outer.WithSpec(contract.NewSpec().WithEffects(guarantee).WithCallback(0, callback))
	}
	m := io.NewManifest("batch")
	m.SetExport(typ.NewRecord().Field("a", withCallback(checkedReader)).Field("b", withCallback(reader)).Build())
	const program = `local batch = require('batch')
type Runner = (cb: () -> ()) -> (number?, string?)
local function run(flag: boolean)
    %s
    local value, problem = f(function() end)
    if problem then return 0 end
    local n: number = value
    return n + 1
end
assert(run(true) + run(false) == 55)`
	for _, view := range []string{
		"local f: Runner = flag and batch.a or batch.b",
		"local f: Runner = flag and batch.b or batch.a",
		"local f = (flag and batch.a or batch.b) :: Runner",
		"local f = (flag and batch.b or batch.a) :: Runner",
	} {
		t.Run(view, func(t *testing.T) {
			source := fmt.Sprintf(program, view)
			vm := lua.NewState()
			defer vm.Close()
			if err := vm.DoString(`require = function()
    return {
        a = function(cb) cb(); return 11, nil end,
        b = function(cb) cb(); return 42, nil end,
    }
end`); err != nil {
				t.Fatal(err)
			}
			if err := vm.DoString(source); err != nil {
				t.Fatal(err)
			}
			result := testutil.Check(source, testutil.WithStdlib(), testutil.WithManifest("batch", m),
				testutil.WithCheckOptions(check.Options{Strict: true}))
			if errors := testutil.ErrorMessages(result.Diagnostics); len(errors) != 0 {
				t.Fatalf("outer result is guaranteed after the error guard: %v", errors)
			}
		})
	}
}

func TestFactoryViewKeepsOuterErrorContractOnly(t *testing.T) {
	reader := typ.Func().Returns(typ.NewOptional(typ.Number), typ.NewOptional(typ.String)).Build()
	guarantee := effect.ErrorReturn{ValueIndex: 0, ErrorIndex: 1}
	checkedReader := reader.WithSpec(contract.NewSpec().WithEffects(guarantee))
	factory := func(result *typ.Function) *typ.Function {
		return typ.Func().Returns(typ.NewOptional(reader), typ.NewOptional(typ.String)).
			Spec(contract.NewSpec().WithEffects(guarantee).WithDefaultReturn(typ.NewOptional(result))).Build()
	}
	m := io.NewManifest("batch")
	m.SetExport(typ.NewRecord().Field("a", factory(checkedReader)).Field("b", factory(reader)).Build())
	const program = `local batch = require('batch')
type Reader = () -> (number?, string?)
type Factory = () -> (Reader?, string?)
local function call(flag: boolean)
    %s
    local read, err = factory()
    if err then return 0 end
    local value, read_err = read()
    if read_err then return 0 end
    %s
end
return call(false)`
	for _, view := range []string{
		"local factory: Factory = flag and batch.a or batch.b",
		"local factory: Factory = flag and batch.b or batch.a",
		"local factory = (flag and batch.a or batch.b) :: Factory",
		"local factory = (flag and batch.b or batch.a) :: Factory",
	} {
		t.Run(view, func(t *testing.T) {
			checkView := func(body string) []string {
				source := fmt.Sprintf(program, view, body)
				result := testutil.Check(source, testutil.WithStdlib(), testutil.WithManifest("batch", m),
					testutil.WithCheckOptions(check.Options{Strict: true}))
				return testutil.ErrorMessages(result.Diagnostics)
			}
			if errors := checkView("return value"); len(errors) != 0 {
				t.Fatalf("factory guarantees a reader after the outer guard: %v", errors)
			}
			if errors := checkView("local n: number = value; return n + 1"); len(errors) != 1 || errors[0] != "cannot assign number? to number" {
				t.Fatalf("calling either reader may still produce a missing value: %v", errors)
			}
		})
	}
}

func TestCallableViewKeepsAlternativePreconditions(t *testing.T) {
	runner := typ.Func().Param("n", typ.NewOptional(typ.Number)).Returns(typ.Number).Build()
	present := contract.NewSpec().WithRequires(constraint.NotNil{Path: constraint.ParamPath(0)}).
		WithExprRequires(constraint.GtExpr(constraint.Param{Index: 0}, constraint.Const{Value: 0}))
	absent := contract.NewSpec().WithRequires(constraint.IsNil{Path: constraint.ParamPath(0)})
	m := io.NewManifest("batch")
	m.SetExport(typ.NewRecord().Field("flag", typ.Boolean).
		Field("present", runner.WithSpec(present)).Field("absent", runner.WithSpec(absent)).Build())
	const program = `local batch = require('batch')
type Runner = (n: number?) -> number
%s
return chosen`
	for _, view := range []string{
		"local chosen: Runner = batch.flag and batch.present or batch.absent",
		"local chosen = (batch.flag and batch.present or batch.absent) :: Runner",
	} {
		t.Run(view, func(t *testing.T) {
			source := fmt.Sprintf(program, view)
			result := testutil.CheckAndExport(source, "selected", testutil.WithStdlib(), testutil.WithManifest("batch", m),
				testutil.WithCheckOptions(check.Options{Strict: true}))
			if result.HasError() {
				t.Fatalf("unexpected diagnostic: %v", testutil.ErrorMessages(result.Errors))
			}
			alternatives, ok := result.Manifest.Export.(*typ.Union)
			if !ok || len(alternatives.Members) != 2 {
				t.Fatalf("expected two call contracts, got %v", result.Manifest.Export)
			}
			var keptPresent, keptAbsent bool
			for _, alternative := range alternatives.Members {
				spec := contract.ExtractSpec(alternative)
				keptPresent = keptPresent || present.Equals(spec)
				keptAbsent = keptAbsent || absent.Equals(spec)
			}
			if !keptPresent || !keptAbsent {
				t.Fatal("the annotated view lost a caller precondition")
			}
		})
	}
}

func TestNestedCallableContracts(t *testing.T) {
	plain := typ.Func().Returns(typ.NewOptional(typ.Number), typ.NewOptional(typ.String)).Build()
	checked := plain.WithSpec(contract.NewSpec().WithEffects(effect.ErrorReturn{ValueIndex: 0, ErrorIndex: 1}))
	for _, tc := range []struct {
		name    string
		factory func(*typ.Function) *typ.Function
	}{
		{"conditional return", func(result *typ.Function) *typ.Function {
			return typ.Func().Returns(plain).Spec(contract.NewSpec().WithReturnCase(constraint.TrueCondition(), result)).Build()
		}},
		{"callback environment", func(result *typ.Function) *typ.Function {
			callback := (&contract.CallbackSpec{}).WithEnvOverlay(map[string]typ.Type{"run": result})
			return typ.Func().Param("callback", plain).Spec(contract.NewSpec().WithCallback(0, callback)).Build()
		}},
		{"recursive factory", func(result *typ.Function) *typ.Function {
			spec := contract.NewSpec()
			factory := typ.Func().Returns(plain).Spec(spec).Build()
			spec.WithReturnCase(constraint.TrueCondition(), factory).WithDefaultReturn(result)
			return factory
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := tc.factory(checked), tc.factory(plain)
			if !typ.TypeEquals(a, b) {
				t.Fatal("nested guarantees altered structural equality")
			}
			if typ.SameAlternative(a, b) || typ.SameAlternative(b, a) {
				t.Fatal("distinct nested guarantees compared equal")
			}
			if !typ.SameAlternative(a, tc.factory(checked)) {
				t.Fatal("equivalent nested guarantees compared unequal")
			}
		})
	}
}

// Each function has the same numeric signature but promises its own literal.
func literalReturnContract(n int) typ.Type {
	spec := contract.NewSpec().WithReturnCase(constraint.TrueCondition(), typ.LiteralInt(int64(n)))
	return typ.Func().Returns(typ.Integer).Spec(spec).Build()
}

func TestSameSignatureUnionsRetainEachReturnContract(t *testing.T) {
	left := typ.NewUnion(literalReturnContract(0), literalReturnContract(1), literalReturnContract(2))
	reversed := typ.NewUnion(literalReturnContract(2), literalReturnContract(1), literalReturnContract(0))
	changed := typ.NewUnion(literalReturnContract(2), literalReturnContract(1), literalReturnContract(3))
	if !typ.SameAlternative(left, reversed) || typ.SameAlternative(left, changed) {
		t.Fatal("equal-signature unions must distinguish the set of return guarantees")
	}
}

func BenchmarkReorderedCallableContracts(b *testing.B) {
	for _, size := range []int{2, 8, 32, 64} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			left, right := make([]typ.Type, size), make([]typ.Type, size)
			for i := range left {
				left[i] = literalReturnContract(i)
				right[size-i-1] = literalReturnContract(i)
			}
			a, z := typ.NewUnion(left...), typ.NewUnion(right...)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if !typ.SameAlternative(a, z) {
					b.Fatal("reordered contracts compared unequal")
				}
			}
		})
	}
}
