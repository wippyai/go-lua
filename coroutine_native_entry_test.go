package lua

import "testing"

func TestCoroutineNativeEntry(t *testing.T) {
	l := NewState()
	defer l.Close()
	if err := l.DoString(`
        local co = coroutine.create(math.abs)
        assert(coroutine.status(co) == "suspended")
        local ok, value = coroutine.resume(co, -17)
        assert(ok and value == 17 and coroutine.status(co) == "dead")

        local yield = coroutine.wrap(coroutine.yield)
        local a, b = yield("first", "second")
        assert(a == "first" and b == "second")
        a, b = yield("third", "fourth")
        assert(a == "third" and b == "fourth")
        assert(not pcall(yield))

        local failed = coroutine.create(error)
        local cause = {}
        ok, value = coroutine.resume(failed, cause)
        assert(not ok and value == cause and coroutine.status(failed) == "dead")
        assert(not pcall(coroutine.create, setmetatable({}, {__call = function() end})))
    `); err != nil {
		t.Fatal(err)
	}
}
