package effects

import (
	"testing"

	"github.com/wippyai/go-lua/compiler/cfg"
	"github.com/wippyai/go-lua/compiler/check/api"
	"github.com/wippyai/go-lua/types/constraint"
	"github.com/wippyai/go-lua/types/effect"
	"github.com/wippyai/go-lua/types/io"
	"github.com/wippyai/go-lua/types/typ"
)

func TestImportedFunctionPreservesCallerEffects(t *testing.T) {
	graph := buildGraphForEffects(t, "return f()", "f")
	sym, ok := graph.SymbolAt(graph.Entry(), "f")
	if !ok {
		t.Fatal("missing function")
	}
	for _, spec := range []struct {
		name string
		e    typ.EffectInfo
	}{
		{"unspecified", nil}, {"pure", effect.Empty}, {"unknown", effect.Unknown},
	} {
		fn := typ.Func().Effects(spec.e).Build()
		m := io.NewManifest("probe")
		m.SetExport(fn)
		b, err := m.Encode()
		if err != nil {
			t.Fatal(err)
		}
		back, err := io.DecodeManifest(b)
		if err != nil {
			t.Fatal(err)
		}
		for _, stage := range []struct {
			name string
			fn   typ.Type
		}{{"direct", fn}, {"imported", back.Export}} {
			result := Propagate(&api.FuncResult{Graph: graph, FnRefinement: &constraint.FunctionRefinement{Row: effect.WithIO()}}, func(s cfg.SymbolID) *constraint.FunctionRefinement {
				if s == sym {
					return EffectFromType(stage.fn)
				}
				return nil
			})
			row, ok := result.Row.(effect.Row)
			if !ok {
				t.Fatalf("%s: missing row", spec.name)
			}
			wantUnknown := spec.name == "unknown"
			if row.IsUnknown() != wantUnknown || row.HasIO() == wantUnknown {
				t.Fatalf("%s %s caller effects: %v", spec.name, stage.name, row)
			}
		}
	}
}
