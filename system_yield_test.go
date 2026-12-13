package lua

import "testing"

func TestCheckSystemYieldBeforeRegistration(t *testing.T) {
	l := NewState()
	defer l.Close()
	registered := 0
	l.SetGlobal("wait", l.NewFunction(func(s *LState) int {
		s.CheckSystemYield()
		registered++
		return s.Yield(s.Get(1))
	}))
	if err := l.DoString(`assert(not pcall(wait, "outside"))`); err != nil {
		t.Fatal(err)
	}
	fn, err := l.LoadString(`
		local function callback(f)
			local ok, err = pcall(string.gsub, "x", "x", f)
			assert(not ok and string.find(tostring(err), "boundary"), tostring(err))
		end
		callback(function() return wait("direct") end)
		callback(function()
			local f = coroutine.wrap(function()
				coroutine.yield("local")
				return wait("forwarded")
			end)
			assert(f() == "local")
			return f()
		end)
		return wait("allowed")
	`)
	if err != nil {
		t.Fatal(err)
	}
	th, _ := l.NewThread()
	defer th.Close()
	state, values, err := l.Resume(th, fn)
	if err != nil || registered != 1 || state != ResumeYield || len(values) != 1 || values[0] != LString("allowed") {
		t.Fatalf("registered=%d, resume=%v %v %v", registered, state, values, err)
	}
}
