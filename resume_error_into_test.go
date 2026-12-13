package lua

import (
	"context"
	"testing"
)

func TestResumeErrorInto(t *testing.T) {
	for _, tc := range []struct {
		name, script string
		wantError    bool
	}{
		{"uncaught", "host(); return 'continued'", true},
		{"uncaught tail", "return host()", true},
		{"protected native", "return pcall(host)", false},
		{"protected discarded result", "return pcall(function() host() end)", false},
		{"xpcall", "return xpcall(host, function(e) return {cause = e} end)", false},
		{"caught by inner coroutine", "return coroutine.wrap(function() return pcall(host) end)()", false},
		{"resume catches child failure", "return coroutine.resume(coroutine.create(function() return host() end))", false},
		{"wrapped child propagates", "return pcall(coroutine.wrap(function() return host() end))", false},
		{"nested forwards", "return coroutine.wrap(function() return coroutine.resume(coroutine.create(function() return host() end)) end)()", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := NewState()
			defer l.Close()
			l.SetGlobal("host", LGoFunc(func(l *LState) int { return l.Yield(LString("request")) }))
			fn, err := l.LoadString(tc.script)
			if err != nil {
				t.Fatal(err)
			}
			co := l.NewThreadWithContext(context.Background())
			defer co.Close()
			state, values, err := l.ResumeInto(co, fn, nil)
			if err != nil || state != ResumeYield || len(values) != 1 || values[0] != LString("request") {
				t.Fatalf("yield = (%v, %v, %v)", state, values, err)
			}
			cause := NewLuaError(l, "topic already registered").WithKind(AlreadyExists)
			state, values, err = l.ResumeErrorInto(co, values, cause)
			if tc.wantError {
				apiErr, ok := err.(*ApiError)
				if state != ResumeError || !ok || apiErr.Object != cause {
					t.Fatalf("uncaught = (%v, %v, %v)", state, values, err)
				}
				return
			}
			if err != nil || state != ResumeOK || len(values) != 2 || values[0] != LFalse {
				t.Fatalf("caught = (%v, %v, %v)", state, values, err)
			}
			got := values[1]
			if tc.name == "xpcall" {
				result, ok := got.(*LTable)
				if !ok {
					t.Fatalf("handler returned %v", got)
				}
				got = result.RawGetString("cause")
			}
			if got != cause {
				t.Fatalf("caught %v, want original error object", got)
			}
		})
	}
}

func TestResumeErrorIntoPreservesSubsequentYields(t *testing.T) {
	l := NewState()
	defer l.Close()
	l.SetGlobal("host", LGoFunc(func(l *LState) int { return l.Yield(LString("request")) }))
	fn, err := l.LoadString(`
		return coroutine.wrap(function()
			local ok, err = pcall(host)
			assert(not ok and err == "failed")
			return host()
		end)()
	`)
	if err != nil {
		t.Fatal(err)
	}
	co := l.NewThreadWithContext(context.Background())
	defer co.Close()
	state, values, err := l.ResumeInto(co, fn, nil)
	if err != nil || state != ResumeYield {
		t.Fatalf("first yield = (%v, %v, %v)", state, values, err)
	}
	state, values, err = l.ResumeErrorInto(co, values, LString("failed"))
	if err != nil || state != ResumeYield || len(values) != 1 || values[0] != LString("request") {
		t.Fatalf("second yield = (%v, %v, %v)", state, values, err)
	}
	state, values, err = l.ResumeInto(co, nil, values, LInteger(42))
	if err != nil || state != ResumeOK || len(values) != 1 || values[0] != LInteger(42) {
		t.Fatalf("completion = (%v, %v, %v)", state, values, err)
	}
}

func TestResumeErrorIntoRequiresSuspendedSystemYield(t *testing.T) {
	l := NewState()
	defer l.Close()
	co := l.NewThreadWithContext(context.Background())
	defer co.Close()
	reject := func() {
		t.Helper()
		if st, _, err := l.ResumeErrorInto(co, nil, LString("failure")); st != ResumeError || err == nil {
			t.Fatalf("unexpected resume = (%v, %v)", st, err)
		}
	}
	reject()
	fn, err := l.LoadString("return coroutine.yield(1)")
	if err != nil {
		t.Fatal(err)
	}
	if st, _, err := l.Resume(co, fn); st != ResumeYield || err != nil {
		t.Fatal(st, err)
	}
	reject()
	if st, v, err := l.Resume(co, nil, LInteger(2)); st != ResumeOK || err != nil || v[0] != LInteger(2) {
		t.Fatal(st, v, err)
	}
	reject()
}

func TestResumeErrorIntoRejectsForeignThreadAndMissingCause(t *testing.T) {
	l := NewState()
	defer l.Close()
	other := NewState()
	defer other.Close()
	co := l.NewThreadWithContext(context.Background())
	defer co.Close()
	fn := l.NewFunction(func(l *LState) int { return l.Yield(LString("request")) })
	if st, _, err := l.Resume(co, fn); st != ResumeYield || err != nil {
		t.Fatal(st, err)
	}
	if st, _, err := other.ResumeErrorInto(co, nil, LString("failed")); st != ResumeError || err == nil {
		t.Fatal(st, err)
	}
	if st, _, err := l.ResumeErrorInto(co, nil, nil); st != ResumeError || err == nil {
		t.Fatal(st, err)
	}
	if st, v, err := l.Resume(co, nil, LInteger(7)); st != ResumeOK || err != nil || v[0] != LInteger(7) {
		t.Fatal(st, v, err)
	}
}
