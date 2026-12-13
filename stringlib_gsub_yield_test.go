package lua

import (
	"context"
	"testing"
)

func TestGsubCallbackYieldBoundary(t *testing.T) {
	l := NewState()
	defer l.Close()
	l.SetGlobal("host", l.NewFunction(func(l *LState) int { return l.Yield(LString("host request")) }))
	fn, err := l.LoadString(`
        local function blocked(f)
            local ok, err = pcall(f)
            assert(ok == false and tostring(err):find("yield", 1, true), tostring(err))
        end
        local calls = 0
        local function replace()
            calls = calls + 1
            blocked(coroutine.yield)
            blocked(host)
            local co = coroutine.create(function()
                coroutine.yield("local")
                blocked(host)
                return "done"
            end)
            local ok, v = coroutine.resume(co)
            assert(ok and v == "local")
            ok, v = coroutine.resume(co)
            assert(ok and v == "done" and coroutine.status(co) == "dead")
            return "b"
        end
        local s, n = string.gsub("aa", "a", replace)
        assert(s == "bb" and n == 2 and calls == 2)
        local lookup = setmetatable({}, {__index = replace})
        s, n = string.gsub("a", "a", lookup)
        assert(s == "b" and n == 1 and calls == 3)
        blocked(function() string.gsub("a", "a", host) end)
        return host()
    `)
	if err != nil {
		t.Fatal(err)
	}
	co := l.NewThreadWithContext(context.Background())
	defer co.Close()
	values := expectYield(t, l, co, fn)
	if len(values) != 1 || values[0] != LString("host request") {
		t.Fatalf("yield after gsub = %v", values)
	}
	values = expectDone(t, l, co, nil, LInteger(42))
	if len(values) != 1 || values[0] != LInteger(42) {
		t.Fatalf("completion = %v", values)
	}
}
