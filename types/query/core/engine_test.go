package core

import (
	"testing"

	"github.com/wippyai/go-lua/types/constraint"
	"github.com/wippyai/go-lua/types/contract"
	"github.com/wippyai/go-lua/types/db"
	"github.com/wippyai/go-lua/types/effect"
	"github.com/wippyai/go-lua/types/kind"
	"github.com/wippyai/go-lua/types/typ"
)

func TestFunctionViewKeepsRecursiveOverloadContracts(t *testing.T) {
	guarantee := effect.ErrorReturn{ValueIndex: 0, ErrorIndex: 1}
	view := typ.Func().Param("mode", typ.LiteralString("first")).Param("cb", typ.Func().Build()).
		Returns(typ.NewOptional(typ.Number), typ.NewOptional(typ.String)).Build()
	withSpec := func(mode string, nested typ.Type, requires constraint.Constraint) *typ.Function {
		spec := contract.NewSpec().WithRequires(requires).WithEffects(guarantee)
		fn := typ.Func().Param("mode", typ.LiteralString(mode)).Param("cb", typ.Func().Build()).
			Returns(view.Returns...).Spec(spec).Build()
		callback := (&contract.CallbackSpec{}).WithEnvOverlay(map[string]typ.Type{"self": fn, "value": nested})
		spec.WithCallback(1, callback)
		return fn
	}
	first := withSpec("first", typ.Number, constraint.NotNil{Path: constraint.ParamPath(1)})
	second := withSpec("second", typ.String, constraint.NotNil{Path: constraint.ParamPath(0)})
	var previous typ.Type
	for _, overload := range []typ.Type{typ.NewIntersection(first, second), typ.NewIntersection(second, first)} {
		projected := PreserveFunctionContracts(view, overload)
		alternatives, ok := projected.(*typ.Union)
		if !ok || len(alternatives.Members) != 2 {
			t.Fatalf("expected two projected overloads, got %v", projected)
		}
		got := map[typ.SpecInfo]bool{}
		for _, member := range alternatives.Members {
			if !typ.TypeEquals(member, view) {
				t.Fatalf("expected the declared signature, got %v", member)
			}
			got[member.(*typ.Function).Spec] = true
		}
		if !got[first.Spec] || !got[second.Spec] {
			t.Fatal("each projected overload must retain its own recursive contract and preconditions")
		}
		if previous != nil && !typ.SameAlternative(previous, projected) {
			t.Fatal("overload order changed their projected contracts")
		}
		previous = projected
	}
}

func TestNewEngine(t *testing.T) {
	e := NewEngine()
	if e == nil {
		t.Fatal("NewEngine returned nil")
	}
	if e.fieldQ == nil {
		t.Error("fieldQ should be initialized")
	}
	if e.methodQ == nil {
		t.Error("methodQ should be initialized")
	}
	if e.indexQ == nil {
		t.Error("indexQ should be initialized")
	}
}

func TestNewEngineWithStdlib(t *testing.T) {
	cfg := StdlibConfig{
		MethodProviders: map[kind.Kind]*typ.Record{
			kind.String: typ.NewRecord().Field("len", typ.Func().Returns(typ.Integer).Build()).Build(),
		},
	}
	e := NewEngineWithStdlib(cfg)
	if e == nil {
		t.Fatal("NewEngineWithStdlib returned nil")
	}
	if len(e.methodProviders) != 1 {
		t.Error("method providers should be set")
	}
}

func TestEngine_Field_Record(t *testing.T) {
	e := NewEngine()
	rec := typ.NewRecord().Field("x", typ.Number).Build()
	fieldType, ok := e.Field(nil, rec, "x")
	if !ok {
		t.Fatal("Field should find 'x'")
	}
	if fieldType != typ.Number {
		t.Errorf("got %v, want number", fieldType)
	}
}

func TestEngine_Field_NotFound(t *testing.T) {
	e := NewEngine()
	rec := typ.NewRecord().Field("x", typ.Number).Build()
	_, ok := e.Field(nil, rec, "y")
	if ok {
		t.Error("Field should not find 'y'")
	}
}

func TestEngine_Index_Array(t *testing.T) {
	e := NewEngine()
	arr := typ.NewArray(typ.String)
	elemType, ok := e.Index(nil, arr, typ.Integer)
	if !ok {
		t.Fatal("Index should succeed for array")
	}
	if elemType != typ.String {
		t.Errorf("got %v, want string", elemType)
	}
}

func TestEngine_Index_Map(t *testing.T) {
	e := NewEngine()
	m := typ.NewMap(typ.String, typ.Number)
	valType, ok := e.Index(nil, m, typ.String)
	if !ok {
		t.Fatal("Index should succeed for map")
	}
	if valType == nil {
		t.Error("expected non-nil value type")
	}
}

func TestEngine_UnaryOp_Not(t *testing.T) {
	e := NewEngine()
	result := e.UnaryOp(nil, "not", typ.Boolean)
	if result != typ.Boolean {
		t.Errorf("not boolean should be boolean, got %v", result)
	}
}

func TestEngine_UnaryOp_Minus(t *testing.T) {
	e := NewEngine()
	result := e.UnaryOp(nil, "-", typ.Number)
	if result != typ.Number {
		t.Errorf("-number should be number, got %v", result)
	}
}

func TestEngine_BinaryOp_Add(t *testing.T) {
	e := NewEngine()
	result := e.BinaryOp(nil, typ.Number, "+", typ.Number)
	if result != typ.Number {
		t.Errorf("number + number should be number, got %v", result)
	}
}

func TestEngine_BinaryOp_Concat(t *testing.T) {
	e := NewEngine()
	result := e.BinaryOp(nil, typ.String, "..", typ.String)
	if result != typ.String {
		t.Errorf("string .. string should be string, got %v", result)
	}
}

func TestEngine_Callable_Function(t *testing.T) {
	e := NewEngine()
	fn := typ.Func().Returns(typ.String).Build()
	result, ok := e.Callable(nil, fn)
	if !ok {
		t.Fatal("function should be callable")
	}
	if result == nil {
		t.Error("should return function type")
	}
}

func TestEngine_IsSubtype_RecursiveAliasRecordUnion(t *testing.T) {
	e := NewEngine()
	ctx := db.NewQueryContext(db.New())

	rec := typ.NewRecursivePlaceholder("Message")
	msgAlias := typ.NewAlias("Message", rec)
	rec.SetBody(typ.NewRecord().
		Field("_topic", typ.String).
		Field("topic", typ.Func().Param("self", rec).Returns(typ.String).Build()).
		Build())

	msgCh := typ.NewAlias("MsgCh", typ.NewRecord().Field("__tag", typ.LiteralString("msg")).Build())
	timerCh := typ.NewAlias("TimerCh", typ.NewRecord().Field("__tag", typ.LiteralString("timer")).Build())
	timer := typ.NewRecord().Field("elapsed", typ.Number).Build()

	result := typ.NewUnion(
		typ.NewRecord().
			Field("channel", msgCh).
			Field("value", msgAlias).
			Field("ok", typ.Boolean).
			Build(),
		typ.NewRecord().
			Field("channel", timerCh).
			Field("value", timer).
			Field("ok", typ.Boolean).
			Build(),
	)

	synthesized := typ.NewRecord().
		Field("channel", msgCh).
		Field("value", typ.NewRecord().
			Field("_topic", typ.String).
			Field("topic", typ.Func().Param("s", msgAlias).Returns(typ.String).Build()).
			Build()).
		Field("ok", typ.True).
		Build()

	if !e.IsSubtype(ctx, synthesized, result) {
		t.Fatal("engine subtype should accept recursive alias record inside union member")
	}
}

func TestEngine_Callable_NonFunction(t *testing.T) {
	e := NewEngine()
	_, ok := e.Callable(nil, typ.String)
	if ok {
		t.Error("string should not be callable")
	}
}

func TestEngineFieldKeepsCallableContractForEachRecord(t *testing.T) {
	plain := typ.Func().Returns(typ.NewOptional(typ.Number), typ.NewOptional(typ.String)).Build()
	checked := plain.WithSpec(contract.NewSpec().WithEffects(effect.ErrorReturn{ValueIndex: 0, ErrorIndex: 1}))
	factory := func(result *typ.Function) *typ.Function {
		return typ.Func().Returns(plain).Spec(contract.NewSpec().WithDefaultReturn(result)).Build()
	}
	safe, loose := factory(checked), factory(plain)
	for _, order := range [][]*typ.Function{{plain, checked}, {checked, plain}, {safe, loose}, {loose, safe}} {
		engine := NewEngine()
		ctx := db.NewQueryContext(db.New())
		for _, fn := range order {
			record := typ.NewRecord().Field("run", fn).Build()
			field, ok := engine.Field(ctx, record, "run")
			if !ok || !typ.SameAlternative(fn, field) {
				t.Errorf("field lookup returned a different function for a record with contract %v", fn.Spec)
			}
		}
	}
}

func TestFieldUsesInstantiatedBodyContract(t *testing.T) {
	plain := typ.Func().Returns(typ.NewOptional(typ.Number), typ.NewOptional(typ.String)).Build()
	checked := plain.WithSpec(contract.NewSpec().WithEffects(effect.ErrorReturn{ValueIndex: 0, ErrorIndex: 1}))
	wrap := func(fn *typ.Function) typ.Type {
		param := typ.NewTypeParam("T", nil)
		record := typ.NewRecord().Field("run", fn).Field("value", param).Build()
		return typ.Instantiate(typ.NewGeneric("Box", []*typ.TypeParam{param}, record), typ.String)
	}
	for _, order := range [][]*typ.Function{{plain, checked}, {checked, plain}} {
		engine := NewEngine()
		ctx := db.NewQueryContext(db.New())
		for _, fn := range order {
			field, ok := engine.Field(ctx, wrap(fn), "run")
			if !ok || !typ.SameAlternative(fn, field) {
				t.Errorf("field contract changed for %v: got %v, ok=%v", fn.Spec, field, ok)
			}
		}
	}
}
