package lua

import (
	"strconv"
	"testing"
)

func TestSmallTableStorage(t *testing.T) {
	L := NewState()
	defer L.Close()
	tbl := L.NewTable()
	if cap(tbl.Array) > 8 || defaultHashCap > 8 {
		t.Error("unsized table reserves more than eight entries per part")
	}
	if tbl.Strdict == nil || tbl.Array == nil {
		t.Fatal("NewTable must initialize both parts")
	}
	tbl.Strdict["direct"] = LTrue
	for i := 1; i <= 64; i++ {
		tbl.RawSetInt(i, LNumber(i))
		tbl.RawSetString(strconv.Itoa(i), LNumber(i))
	}
	for i := 1; i <= 64; i++ {
		if tbl.RawGetInt(i) != LNumber(i) || tbl.RawGetString(strconv.Itoa(i)) != LNumber(i) {
			t.Fatalf("lost field %d after growth", i)
		}
	}
	if tbl.RawGetString("direct") != LTrue {
		t.Fatal("lost direct write")
	}
	if cap(L.CreateTable(64, 64).Array) < 64 {
		t.Fatal("ignored explicit size")
	}
}

func BenchmarkTableStorage(b *testing.B) {
	L := NewState()
	defer L.Close()
	keys := make([]string, 32)
	for i := range keys {
		keys[i] = strconv.Itoa(i)
	}
	for _, n := range []int{0, 1, 4, 8, 16, 32} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			b.ReportAllocs()
			var sink *LTable
			for i := 0; i < b.N; i++ {
				tbl := L.NewTable()
				for _, k := range keys[:n] {
					tbl.RawSetString(k, LTrue)
				}
				sink = tbl
			}
			if sink == nil {
				b.Fatal("no table")
			}
		})
	}
}
