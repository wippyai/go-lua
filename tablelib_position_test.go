package lua

import "testing"

func TestTableSequencePositions(t *testing.T) {
	for _, tc := range []struct{ name, source string }{
		{"insert rejects without mutation", `
			for _, pos in ipairs({-1, 0, 4, 1.5, "1.5", math.huge, math.mininteger, math.maxinteger}) do
				local t = {"a", "b"}
				assert(not pcall(table.insert, t, pos, "x"), tostring(pos))
				assert(#t == 2 and t[1] == "a" and t[2] == "b" and t[pos] == nil)
			end
			local t = {"a"}
			assert(not pcall(table.insert, t, 1, "x", "y"))
			assert(#t == 1 and t[1] == "a")
		`},
		{"remove rejects without mutation", `
			for _, pos in ipairs({-1, 0, 4, 1.5, "1.5", math.huge, math.mininteger, math.maxinteger}) do
				local t = {"a", "b"}
				assert(not pcall(table.remove, t, pos), tostring(pos))
				assert(#t == 2 and t[1] == "a" and t[2] == "b")
			end
		`},
		{"shift, append, default and one past end", `
			local t = {"a", "b"}
			assert(select("#", table.insert(t, "2", false)) == 0)
			assert(t[1] == "a" and t[2] == false and t[3] == "b")
			assert(table.remove(t, 2.0) == false)
			table.insert(t, 3, "c")
			assert(table.remove(t, 4) == nil and #t == 3)
			assert(table.remove(t, nil) == "c")
			assert(table.remove(t, "1") == "a")
			assert(table.remove(t) == "b" and #t == 0)
		`},
		{"empty sequence", `
			assert(select("#", table.remove({})) == 1)
			assert(table.remove({}, 0) == nil and table.remove({}, 1) == nil)
			assert(not pcall(table.remove, {}, 2))
			local t = {[0] = "zero"}
			assert(table.remove(t) == "zero" and t[0] == nil)
			assert(not pcall(table.insert, t, 0, "x"))
			table.insert(t, 1, "first")
			assert(t[1] == "first")
		`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			L := NewState()
			defer L.Close()
			if err := L.DoString(tc.source); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestTableSequencePositionsRespectFreeze(t *testing.T) {
	L := NewState()
	defer L.Close()
	if err := L.DoString(`
		local t = table.freeze({"a", "b"})
		assert(not pcall(table.insert, t, 2, "x"))
		assert(not pcall(table.remove, t, 1))
		assert(#t == 2 and t[1] == "a" and t[2] == "b")
		local empty = table.freeze({[0] = "zero"})
		assert(not pcall(table.remove, empty))
		assert(empty[0] == "zero")
	`); err != nil {
		t.Fatal(err)
	}
}

func BenchmarkRemoveAfterClearingTail(b *testing.B) {
	l := NewState()
	defer l.Close()
	if err := l.DoString(`
		items = {}
		for i = 1, 4096 do items[i] = i end
		for i = 2, 4096 do items[i] = nil end
	`); err != nil {
		b.Fatal(err)
	}
	remove, err := l.LoadString("return table.remove(items, 2)")
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		l.Push(remove)
		if err := l.PCall(0, 0, nil); err != nil {
			b.Fatal(err)
		}
	}
}
