package lua

import "testing"

func TestRawsetReturnsTarget(t *testing.T) {
	L := NewState()
	defer L.Close()
	if err := L.DoString(`
 local t=setmetatable({}, {__newindex=function() error("unexpected hook") end})
 assert(rawequal(t,rawset(t,"key",false)))
 assert(rawget(t,"key")==false)
 assert(select("#",rawset(t,"key",nil))==1)
 assert(rawget(t,"key")==nil)
 table.freeze(t)
 assert(not pcall(rawset,t,"key",1))
 `); err != nil {
		t.Fatal(err)
	}
}
