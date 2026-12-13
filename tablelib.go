package lua

import (
	"sort"
	"strings"
)

var tableFuncs = map[string]LGoFunc{
	"getn":     tableGetN,
	"concat":   tableConcat,
	"insert":   tableInsert,
	"maxn":     tableMaxN,
	"remove":   tableRemove,
	"sort":     tableSort,
	"create":   tableCreate,
	"freeze":   tableMakeImmutable,
	"isfrozen": tableIsImmutable,
	"unpack":   baseUnpack,
}

func OpenTable(L *LState) int {
	mod := L.RegisterGoModule(TabLibName, tableFuncs).(*LTable)
	L.Push(mod)
	return 1
}

func tableSort(L *LState) int {
	tbl := L.CheckTable(1)
	if tbl.Immutable {
		L.RaiseError("attempt to sort Immutable table")
		return 0
	}
	sorter := lValueArraySorter{L, nil, tbl.Array[:tbl.Len()]}
	if L.GetTop() != 1 {
		sorter.Fn = L.CheckFunction(2)
	}
	restore := L.blockCallbackYields()
	defer restore()
	sort.Sort(sorter)
	return 0
}

func tableCreate(L *LState) int {
	acap := L.CheckInt(1)
	hcap := L.CheckInt(2)
	tbl := CreateTable(acap, hcap)
	L.Push(tbl)
	return 1
}

func tableMakeImmutable(L *LState) int {
	tbl := L.CheckTable(1)
	tbl.Immutable = true
	L.Push(tbl)
	return 1
}

func tableIsImmutable(L *LState) int {
	tbl := L.CheckTable(1)
	L.Push(LBool(tbl.Immutable))
	return 1
}

func tableGetN(L *LState) int {
	L.Push(LNumber(L.CheckTable(1).Len()))
	return 1
}

func tableMaxN(L *LState) int {
	tbl := L.CheckTable(1)
	var max LValue = LNumber(tbl.MaxN())
	// Lua's maxn includes numeric hash keys, including fractional keys and
	// integers outside the array-index range of the Go MaxN API.
	for key, value := range tbl.Dict {
		if value == LNil {
			continue
		}
		switch key.(type) {
		case LNumber, LInteger:
			if lessThan(L, max, key) {
				max = key
			}
		}
	}
	L.Push(max)
	return 1
}

func tableRemove(L *LState) int {
	tbl := L.CheckTable(1)
	size := LInteger(tbl.Len())
	pos := size
	if L.Get(2) != LNil {
		pos = checkInteger(L, 2)
		// Lua accepts the default position (zero for an empty sequence)
		// and the position immediately after the last element.
		if pos != size && (pos < 1 || pos > size+1) {
			L.ArgError(2, "position out of bounds")
		}
	}

	if tbl.Immutable {
		L.RaiseError("attempt to remove from Immutable table")
		return 0
	}
	var removed LValue
	if pos == 0 {
		removed = tbl.RawGetInt(0)
		tbl.RawSetInt(0, LNil)
	} else {
		removed = tbl.removeMutable(int(pos), int(size))
	}
	L.Push(removed)
	return 1
}

func tableConcat(L *LState) int {
	tbl := L.CheckTable(1)
	sep := L.OptString(2, "")
	i := L.OptInt(3, 1)
	last := L.OptInt(4, tbl.Len())
	var b strings.Builder
	for ; i < last; i++ {
		concatField(L, &b, tbl, i)
		b.WriteString(sep)
	}
	if i == last {
		concatField(L, &b, tbl, i)
	}
	L.Push(LString(b.String()))
	return 1
}

func concatField(L *LState, b *strings.Builder, tbl *LTable, i int) {
	v := tbl.RawGetInt(i)
	if !LVCanConvToString(v) {
		L.RaiseError("invalid value (%s) at index %d in table for concat", v.Type().String(), i)
	}
	b.WriteString(LVAsString(v))
}

func tableInsert(L *LState) int {
	tbl := L.CheckTable(1)
	var success bool
	switch L.GetTop() {
	case 2:
		success = tbl.Append(L.Get(2))
	case 3:
		pos := checkInteger(L, 2)
		size := tbl.Len()
		if pos < 1 || pos > LInteger(size)+1 {
			L.ArgError(2, "position out of bounds")
		}
		success = !tbl.Immutable && tbl.insertMutable(int(pos), L.Get(3), size)
	default:
		L.RaiseError("wrong number of arguments to 'insert'")
	}
	if !success {
		L.RaiseError("attempt to insert into Immutable table")
	}
	return 0
}
