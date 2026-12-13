package lua

import "testing"

func TestSynchronousLibraryCallbackYield(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"sort comparator", `
   local values = {3, 2, 1}
   table.sort(values, function(a,b) check() return a < b end)
   assert(table.concat(values,",") == "1,2,3")
  `},
		{"sort comparison metamethod", `
   local mt = {__lt = function(a,b) check() return a.n < b.n end}
   local values = {setmetatable({n=2},mt),setmetatable({n=1},mt)}
   table.sort(values)
   assert(values[1].n == 1 and values[2].n == 2)
  `},
		{"tostring metamethod", `
   local value = setmetatable({}, {__tostring = function() check() return "done" end})
   assert(tostring(value) == "done")
  `},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := NewState()
			defer l.Close()
			if err := l.DoString(`
      local co = coroutine.create(function()
       local calls = 0
       local function check()
        calls = calls + 1
        local ok, err = pcall(coroutine.yield, "unexpected")
        assert(not ok and string.find(tostring(err), "yield", 1, true))
       end
       ` + tc.body + `
       assert(calls > 0)
       local value = setmetatable({}, {__add = function() return coroutine.yield("outside") end})
       return value + value
      end)
      local ok, value = coroutine.resume(co)
      assert(ok and value == "outside", tostring(value))
      ok, value = coroutine.resume(co, "resumed")
      assert(ok and value == "resumed" and coroutine.status(co) == "dead")
    `); err != nil {
				t.Fatal(err)
			}
		})
	}
}
