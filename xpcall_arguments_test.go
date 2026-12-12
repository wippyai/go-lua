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
