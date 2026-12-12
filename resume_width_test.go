package lua

import "testing"

func TestResumeFixedWidthResults(t *testing.T) {
	for _, into := range []bool{false, true} {
		L := NewState()
		defer L.Close()
		L.SetGlobal("wait", LGoFunc(func(s *LState) int { return s.Yield(LString("wait")) }))
		fn, err := L.LoadString(`
 local a,b=wait()
 assert(a==42 and b==nil)
 local c=wait()
 assert(c==nil)
 local d=wait()
 assert(d==7)
 local function inner()
   local x,y=wait()
   return x==9 and y==nil
 end
 local ok,result=coroutine.resume(coroutine.create(inner))
 assert(ok and result)
 return wait()
 `)
		if err != nil {
			t.Fatal(err)
		}
		th, _ := L.NewThread()
		resume := func(args ...LValue) (ResumeState, []LValue, error) {
			if into {
				return L.ResumeInto(th, fn, nil, args...)
			}
			return L.Resume(th, fn, args...)
		}
		for i, args := range [][]LValue{nil, {LNumber(42)}, nil, {LNumber(7), LNumber(8)}, {LNumber(9)}} {
			st, _, err := resume(args...)
			if err != nil || st != ResumeYield {
				t.Fatalf("ResumeInto=%v step=%d state=%v err=%v", into, i, st, err)
			}
		}
		st, vs, err := resume(LTrue, LFalse)
		if err != nil || st != ResumeOK || len(vs) != 2 || vs[0] != LTrue || vs[1] != LFalse {
			t.Fatalf("%v %v %v", st, vs, err)
		}
	}
}

func TestUserYieldPadsMissingResults(t *testing.T) {
	L := NewState()
	defer L.Close()
	if err := L.DoString(`
 local co=coroutine.create(function()
   local x,y=coroutine.yield("ready")
   return x==42 and y==nil
 end)
 assert(coroutine.resume(co))
 local ok,result=coroutine.resume(co,42)
 assert(ok and result)
 `); err != nil {
		t.Fatal(err)
	}
}
