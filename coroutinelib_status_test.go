package lua

import "testing"

func TestCoroutineRunningIdentity(t *testing.T) {
	L := NewState()
	defer L.Close()
	if err := L.DoString(`
local main, ismain = coroutine.running()
assert(type(main) == "thread" and ismain == true)
assert(select("#",coroutine.running()) == 2)
assert(coroutine.status(main) == "running")
local child
child = coroutine.create(function()
  local me, root = coroutine.running()
  assert(me == child and root == false)
  assert(coroutine.status(main) == "normal")
  local ok, msg = coroutine.resume(main)
  assert(ok == false and type(msg) == "string")
  coroutine.yield("pause")
  assert(coroutine.running() == me)
  return "done"
end)
local ok, v = coroutine.resume(child)
assert(ok and v == "pause", v)
assert(coroutine.status(child) == "suspended")
assert(coroutine.running() == main)
ok, v = coroutine.resume(child)
assert(ok and v == "done", v)
assert(coroutine.status(child) == "dead")
`); err != nil {
		t.Fatal(err)
	}
}

func TestCoroutineActiveAncestors(t *testing.T) {
	L := NewState()
	defer L.Close()
	if err := L.DoString(`
local outer, middle, inner
inner = coroutine.create(function()
  assert(coroutine.status(inner) == "running")
  assert(coroutine.status(middle) == "normal")
  assert(coroutine.status(outer) == "normal")
  local ok, msg = coroutine.resume(outer)
  assert(ok == false and type(msg) == "string")
  return "done"
end)
middle = coroutine.create(function()
  local ok, v = coroutine.resume(inner)
  assert(ok and v == "done", v)
  assert(coroutine.status(inner) == "dead")
  assert(coroutine.status(middle) == "running")
  return v
end)
outer = coroutine.create(function()
  local ok, v = coroutine.resume(middle)
  assert(ok and v == "done", v)
  return v
end)
local ok, v = coroutine.resume(outer)
assert(ok and v == "done", v)
`); err != nil {
		t.Fatal(err)
	}
}

func TestGoResumeRejectsActiveThreads(t *testing.T) {
	for _, api := range []string{"Resume", "ResumeInto"} {
		t.Run(api, func(t *testing.T) {
			root := NewState()
			defer root.Close()

			root.SetGlobal("check_active", root.NewFunction(func(current *LState) int {
				// Embedders may inspect status using the root state.
				if got := root.Status(root); got != "normal" {
					t.Fatalf("root status inside nested coroutine = %q", got)
				}
				for _, target := range []*LState{root, current.Parent, current} {
					frame, top, parent := target.currentFrame, target.GetTop(), target.Parent
					var state ResumeState
					var err error
					if api == "ResumeInto" {
						state, _, err = current.ResumeInto(target, nil, nil)
					} else {
						state, _, err = current.Resume(target, nil)
					}
					if state != ResumeError || err == nil {
						t.Fatalf("resuming an active thread returned %v, %v", state, err)
					}
					if target.currentFrame != frame || target.GetTop() != top || target.Parent != parent || current.G.CurrentThread != current {
						t.Fatal("rejected resume changed an active thread")
					}
				}
				return 0
			}))
			if err := root.DoString(`
local outer = coroutine.create(function()
	local inner = coroutine.create(function()
		check_active()
		coroutine.yield("paused")
		return "finished"
	end)
	local ok, result = coroutine.resume(inner)
	assert(ok and result == "paused", result)
	ok, result = coroutine.resume(inner)
	assert(ok and result == "finished", result)
end)
local ok, err = coroutine.resume(outer)
assert(ok, err)
`); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestWrappedErrorRestoresRunningThread(t *testing.T) {
	L := NewState()
	defer L.Close()
	var wrapped *LState
	L.SetGlobal("remember", L.NewFunction(func(child *LState) int {
		wrapped = child
		return 0
	}))
	if err := L.DoString(`
local me = coroutine.running()
local fail = coroutine.wrap(function()
	remember()
	error("wrapped error")
end)
local ok, message = pcall(fail)
assert(not ok and string.find(tostring(message), "wrapped error", 1, true))
assert(coroutine.running() == me)
assert(coroutine.status(me) == "running")
`); err != nil {
		t.Fatal(err)
	}
	if wrapped == nil || !wrapped.Dead || wrapped.Parent != nil || L.G.CurrentThread != L {
		t.Fatal("wrapped error did not release the parent and restore the running thread")
	}
}

func TestCoroutineCallerSelectsResultConvention(t *testing.T) {
	l := NewState()
	defer l.Close()
	if err := l.DoString(`
		local thread
		local token = {}
		local wrap = coroutine.wrap(function()
			thread = coroutine.running()
			local active = coroutine.resume(thread)
			assert(active == false)
			coroutine.yield("first")
			coroutine.yield(nil, "second")
			coroutine.yield(false, "third")
			error(token)
		end)
		assert(wrap() == "first")
		local ok, a, b = coroutine.resume(thread)
		assert(ok == true and a == nil and b == "second")
		a, b = wrap()
		assert(a == false and b == "third")
		ok, a = coroutine.resume(thread)
		assert(ok == false and a == token)
		assert(coroutine.resume(thread) == false)
		assert(pcall(wrap) == false)
	`); err != nil {
		t.Fatal(err)
	}
}

func TestGoResumeOfWrappedCoroutine(t *testing.T) {
	for _, method := range []string{"Resume", "ResumeInto"} {
		t.Run(method, func(t *testing.T) {
			l := NewState()
			defer l.Close()
			if err := l.DoString(`
				coroutine.wrap(function()
					child = coroutine.running()
					coroutine.yield()
					return false, "value"
				end)()
			`); err != nil {
				t.Fatal(err)
			}
			child := l.GetGlobal("child").(*LState)
			var state ResumeState
			var values []LValue
			var err error
			if method == "Resume" {
				state, values, err = l.Resume(child, nil)
			} else {
				state, values, err = l.ResumeInto(child, nil, nil)
			}
			if state != ResumeOK || err != nil || len(values) != 2 || values[0] != LFalse || values[1] != LString("value") {
				t.Fatalf("resume = %v, %v, %v", state, values, err)
			}
		})
	}
}
