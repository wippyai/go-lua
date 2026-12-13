package lua

import (
	"context"
	"strings"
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

func TestForwardedCompletionBelongsToOneSuspension(t *testing.T) {
	for _, calls := range []struct{ original, current string }{
		{"resume", "resume"}, {"wrap", "wrap"}, {"wrap", "resume"}, {"resume", "wrap"},
	} {
		for _, first := range []string{"success", "failure"} {
			for _, second := range []string{"success", "failure", "closed"} {
				t.Run(calls.original+"-"+calls.current+"/"+first+"/"+second, func(t *testing.T) {
					checkForwardedCompletion(t, calls.original, calls.current, first, second)
				})
			}
		}
	}
}

func checkForwardedCompletion(t *testing.T, originalCall, currentCall, first, second string) {
	t.Helper()
	l := NewState()
	t.Cleanup(l.Close)
	l.SetGlobal("host", LGoFunc(func(l *LState) int { return l.Yield(l.Get(1)) }))
	const worker = `function()
   child = coroutine.running()
   local ok, value = pcall(host, "first")
   assert(ok and value == "moved")
   return pcall(host, "second")
 end`
	if originalCall == "resume" && currentCall == "resume" {
		if err := l.DoString("child = coroutine.create(" + worker + ")"); err != nil {
			t.Fatal(err)
		}
	} else {
		// Capture the wrapped thread so that the same coroutine can be
		// entered directly or through its wrapper on either call.
		if err := l.DoString("invoke = coroutine.wrap(function() child = coroutine.running(); coroutine.yield(); return (" + worker + ")() end); invoke()"); err != nil {
			t.Fatal(err)
		}
	}
	start := func(mode string, request LString, args ...LValue) *LState {
		t.Helper()
		source := "return coroutine.resume(child, ...)"
		if mode == "wrap" {
			source = "return pcall(invoke, ...)"
		}
		fn, err := l.LoadString(source)
		if err != nil {
			t.Fatal(err)
		}
		thread := l.NewThreadWithContext(context.Background())
		t.Cleanup(thread.Close)
		state, values, err := l.ResumeInto(thread, fn, nil, args...)
		if err != nil || state != ResumeYield || len(values) != 1 || values[0] != request {
			t.Fatalf("expected request %s, got %v %v %v", request, state, values, err)
		}
		return thread
	}
	original := start(originalCall, "first")
	current := start(currentCall, "second", LString("moved"))
	if second == "closed" {
		l.GetGlobal("child").(*LState).Close()
	}
	complete := func(thread *LState, outcome string) []LValue {
		t.Helper()
		var state ResumeState
		var values []LValue
		var err error
		if outcome == "failure" {
			state, values, err = l.ResumeErrorInto(thread, nil, LString("failure"))
		} else {
			state, values, err = l.ResumeInto(thread, nil, nil, LString("result"))
		}
		if state != ResumeOK || err != nil {
			t.Fatalf("completion: %v %v %v", state, values, err)
		}
		return values
	}
	checkStale := func(values []LValue) {
		t.Helper()
		if len(values) != 2 || values[0] != LFalse || !strings.HasSuffix(values[1].String(), "forwarded coroutine operation is no longer pending") {
			t.Fatalf("expected a stale-operation error, got %v", values)
		}
	}
	checkStale(complete(original, first))
	values := complete(current, second)
	if second == "closed" {
		checkStale(values)
		return
	}
	ok, value := LTrue, LString("result")
	if second == "failure" {
		ok, value = LFalse, LString("failure")
	}
	if len(values) != 3 || values[0] != LTrue || values[1] != ok || values[2] != value {
		t.Fatalf("current operation: %v", values)
	}
}

func TestResumeErrorIntoForwardedCallbackBoundary(t *testing.T) {
	l := NewState()
	defer l.Close()
	l.SetGlobal("host", LGoFunc(func(l *LState) int { return l.Yield(l.Get(1)) }))
	fn, err := l.LoadString(`
		local function handler(cause)
			local child = coroutine.create(function()
				coroutine.yield("local")
				return host("must not escape")
			end)
			local ok, first = coroutine.resume(child)
			assert(ok and first == "local")
			local resumed, message = coroutine.resume(child)
			assert(not resumed and string.find(message, "yield", 1, true))
			return cause
		end
		local wrap = coroutine.wrap(function()
			local ok, err = xpcall(function() return host("request") end, handler)
			assert(not ok and err == "failed")
			return host("next")
		end)
		return wrap()
	`)
	if err != nil {
		t.Fatal(err)
	}
	co := l.NewThreadWithContext(context.Background())
	defer co.Close()
	state, values, err := l.ResumeInto(co, fn, nil)
	if err != nil || state != ResumeYield || len(values) != 1 || values[0] != LString("request") {
		t.Fatalf("first request = %v %v %v", state, values, err)
	}
	state, values, err = l.ResumeErrorInto(co, values, LString("failed"))
	if err != nil || state != ResumeYield || len(values) != 1 || values[0] != LString("next") {
		t.Fatalf("request after handler = %v %v %v", state, values, err)
	}
	state, values, err = l.ResumeInto(co, nil, values, LFalse)
	if err != nil || state != ResumeOK || len(values) != 1 || values[0] != LFalse {
		t.Fatalf("completion = %v %v %v", state, values, err)
	}
}
