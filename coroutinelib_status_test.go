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
