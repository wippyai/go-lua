package lua

import "testing"

func TestXPCallArguments(t *testing.T) {
	for name, script := range map[string]string{
		"trailing nil": `
			local function echo(...) return select("#", ...), ... end
			local ok, n, a, b, c = xpcall(echo, tostring, false, 3, nil)
			assert(ok == true and n == 3 and a == false and b == 3 and c == nil)
			assert(select("#", xpcall(echo, tostring, false, 3, nil)) == 5)
		`,
		"callable table": `
			local t = setmetatable({}, {__call = function(self, v) return self, v end})
			local ok, receiver, value = xpcall(t, tostring, 42)
			assert(ok and receiver == t and value == 42)
			local success, msg = xpcall(false, function() return "handled" end)
			assert(success == false and msg == "handled")
		`,
		"builtin": `
			local ok, s = xpcall(string.upper, tostring, "abc")
			assert(ok == true and s == "ABC")
		`,
		"handler": `
			local ok, msg = xpcall(function(msg) error(msg, 0) end, tostring, "oops")
			assert(ok == false and msg == "oops")
		`,
	} {
		t.Run(name, func(t *testing.T) {
			L := NewState()
			defer L.Close()
			if err := L.DoString(script); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestProtectedYieldArguments(t *testing.T) {
	for name, body := range map[string]string{
		"regular":     "local ok, a, b = xpcall(callback, tostring, 41); return ok, a, b",
		"tail xpcall": "return xpcall(callback, tostring, 41)",
		"tail pcall":  "return pcall(callback, 41)",
	} {
		t.Run(name, func(t *testing.T) {
			L := NewState()
			defer L.Close()
			if err := L.DoString(`
				local function callback(v)
					local a = coroutine.yield(v)
					return a, false
				end
				local co = coroutine.create(function() ` + body + ` end)
				local started, n = coroutine.resume(co)
				assert(started and n == 41)
				local resumed, ok, a, b = coroutine.resume(co, 42)
				assert(resumed and ok == true and a == 42 and b == false)
			`); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestNestedProtectedTailReturnsAfterYield(t *testing.T) {
	L := NewState()
	defer L.Close()
	if err := L.DoString(`
		local function leaf() coroutine.yield("ready"); return nil, false, 42 end
		local function handler(e) return e end
		for _, protect in ipairs({
			function() return pcall(leaf) end,
			function() return xpcall(leaf, handler) end,
		}) do
			local co = coroutine.create(function() return pcall(protect) end)
			local ok, marker = coroutine.resume(co)
			assert(ok and marker == "ready")
			local function check(...)
				assert(select("#", ...) == 6)
				local resumed, outer, inner, a, b, c = ...
				assert(resumed == true and outer == true and inner == true)
				assert(a == nil and b == false and c == 42)
			end
			check(coroutine.resume(co))
		end
	`); err != nil {
		t.Fatal(err)
	}
}
