package lua

import "testing"

// Clearing the last array slot ends the array part at the new border, so the
// length operator does not revisit cleared slots.
func TestTableTailClearEndsArrayAtBorder(t *testing.T) {
	const size = 10000
	cases := []struct {
		name string
		set  func(tb *LTable, key int)
	}{
		{"RawSetInt", func(tb *LTable, key int) { tb.RawSetInt(key, LNil) }},
		{"RawSet number", func(tb *LTable, key int) { tb.RawSet(LNumber(key), LNil) }},
		{"RawSet integer", func(tb *LTable, key int) { tb.RawSet(LInteger(key), LNil) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tb := newLTable(0, 0)
			for i := 1; i <= size; i++ {
				tb.RawSetInt(i, LNumber(i))
			}
			for border := size; border > 0; border-- {
				tc.set(tb, border)
				if len(tb.Array) != border-1 {
					t.Fatalf("after clearing %d the array part holds %d slots, want %d", border, len(tb.Array), border-1)
				}
				if tb.Len() != border-1 {
					t.Fatalf("after clearing %d the length is %d, want %d", border, tb.Len(), border-1)
				}
			}
		})
	}
}

func TestTableTailClearSkipsInteriorHoles(t *testing.T) {
	tb := newLTable(0, 0)
	for i := 1; i <= 6; i++ {
		tb.RawSetInt(i, LNumber(i))
	}
	tb.RawSetInt(3, LNil)
	tb.RawSetInt(4, LNil)
	errorIfNotEqual(t, 6, tb.Len())
	tb.RawSetInt(6, LNil)
	errorIfNotEqual(t, 5, tb.Len())
	tb.RawSetInt(5, LNil)
	errorIfNotEqual(t, 2, len(tb.Array))
	errorIfNotEqual(t, 2, tb.Len())
	tb.RawSetInt(3, LNumber(30))
	errorIfNotEqual(t, 3, tb.Len())
	errorIfNotEqual(t, LNumber(30), tb.RawGetInt(3))
	errorIfNotEqual(t, LNil, tb.RawGetInt(4))
}

// A binary heap pops by clearing its last slot; the length stays a border
// through pushes and pops, and traversal sees exactly the live entries.
func TestTableHeapPopKeepsBorder(t *testing.T) {
	L := NewState()
	defer L.Close()
	err := L.DoString(`
local heap = {}
for i = 1, 20000 do heap[#heap + 1] = i end
for i = 20000, 5001, -1 do
    assert(#heap == i)
    heap[#heap] = nil
end
assert(#heap == 5000)
for i = 1, 100 do heap[#heap + 1] = -i end
assert(#heap == 5100 and heap[5100] == -100 and heap[5001] == -1)
local count = 0
for k, v in pairs(heap) do
    count = count + 1
    if k > 5000 then assert(v == 5000 - k) else assert(v == k) end
end
assert(count == 5100)
for k in pairs(heap) do heap[k] = nil end
assert(#heap == 0 and next(heap) == nil)
`)
	if err != nil {
		t.Fatal(err)
	}
}

func BenchmarkTableLenAfterTailClear(b *testing.B) {
	tb := newLTable(0, 0)
	for i := 1; i <= 10000; i++ {
		tb.RawSetInt(i, LNumber(i))
	}
	for i := 10000; i > 2500; i-- {
		tb.RawSetInt(i, LNil)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if tb.Len() != 2500 {
			b.Fatal("length")
		}
	}
}
