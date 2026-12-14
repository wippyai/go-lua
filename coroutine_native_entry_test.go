package lua

import (
	"context"
	"testing"
)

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

// A native entry may suspend its caller. Forward the completion into the
// original frame once, preserving both result arity and error identity.
func TestCoroutineNativeHostCompletion(t *testing.T) {
	for _, tc := range []struct{ name, script string }{
		{"create", "return coroutine.resume(coroutine.create(host))"},
		{"wrap", "return pcall(coroutine.wrap(host))"},
		{"pcall", "return coroutine.wrap(pcall)(host)"},
		{"xpcall", "return coroutine.wrap(xpcall)(host, function(e) return e end)"},
		{"nested", "return coroutine.wrap(coroutine.resume)(coroutine.create(host))"},
	} {
		for _, outcome := range []string{"success", "failure"} {
			t.Run(tc.name+"/"+outcome, func(t *testing.T) {
				l := NewState()
				defer l.Close()
				calls := 0
				l.SetGlobal("host", LGoFunc(func(l *LState) int {
					calls++
					return l.Yield(LString("request"))
				}))
				fn, err := l.LoadString(tc.script)
				if err != nil {
					t.Fatal(err)
				}
				co := l.NewThreadWithContext(context.Background())
				defer co.Close()
				state, values, err := l.ResumeInto(co, fn, nil)
				if state != ResumeYield || err != nil || len(values) != 1 || values[0] != LString("request") {
					t.Fatalf("yield = (%v, %v, %v)", state, values, err)
				}
				token := l.NewTable()
				if outcome == "failure" {
					state, values, err = l.ResumeErrorInto(co, values, token)
				} else {
					state, values, err = l.ResumeInto(co, nil, values, token, LNil)
				}
				if state != ResumeOK || err != nil || calls != 1 {
					t.Fatalf("completion = (%v, %v, %v), calls = %d", state, values, err, calls)
				}
				if outcome == "failure" {
					if len(values) != 2 || values[0] != LFalse || values[1] != token {
						t.Fatalf("expected original failure, got %v", values)
					}
				} else if len(values) != 3 || values[0] != LTrue || values[1] != token || values[2] != LNil {
					t.Fatalf("expected success with trailing nil, got %v", values)
				}
			})
		}
	}
}
