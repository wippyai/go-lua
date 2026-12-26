package lua

import (
	"strings"
	"testing"
)

func TestFunctionProtoStorage(t *testing.T) {
	L := NewState()
	defer L.Close()
	f, err := L.LoadString("return function() end, function(x) return print(x) end")
	if err != nil {
		t.Fatal(err)
	}
	empty, caller := f.Proto.FunctionPrototypes[0], f.Proto.FunctionPrototypes[1]
	if cap(empty.DbgCalls)+cap(empty.Constants)+cap(empty.FunctionPrototypes)+cap(empty.DbgUpvalues)+cap(empty.DbgLocals)+cap(empty.stringConstants) != 0 {
		t.Error("empty function reserves storage for unused metadata")
	}
	if len(caller.DbgCalls) != 1 || caller.DbgCalls[0].Name != "print" || len(caller.DbgSourcePositions) != len(caller.Code) {
		t.Fatal("lost call or source metadata")
	}
	if len(caller.stringConstants) != len(caller.Constants) || caller.stringConstants[0] != "print" {
		t.Fatal("invalid string constant cache")
	}
}

func BenchmarkPrototypeStorage(b *testing.B) {
	L := NewState()
	defer L.Close()
	for _, tc := range []struct{ name, body string }{
		{"small", strings.Repeat("function(x) return x+1 end,", 100)},
		{"calls", "function(x) " + strings.Repeat("print(x);", 100) + " end"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			src := "return {" + tc.body + "}"
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if _, err := L.LoadString(src); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
