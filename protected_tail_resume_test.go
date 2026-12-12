package lua

import "testing"

func TestTailProtectedErrorAfterYield(t *testing.T) {
	l := NewState()
	defer l.Close()
	if err := l.DoString(`
		local cause = {}
		local co = coroutine.create(function()
			return pcall(function()
			coroutine.yield("waiting")
			error(cause)
			end)
		end)
		local ok, tag = coroutine.resume(co)
		assert(ok and tag == "waiting")
		local outer, inner, value = coroutine.resume(co)
		assert(outer and inner == false and value == cause, "lost protected failure")
		assert(coroutine.status(co) == "dead")
	`); err != nil {
		t.Fatal(err)
	}
}

func TestTailProtectedResumeResults(t *testing.T) {
	for _, minimize := range []bool{false, true} {
		l := NewState(Options{MinimizeStackMemory: minimize})
		defer l.Close()
		if err := l.DoString(`
			local cause = {}
			local function task()
				local finish = coroutine.yield("waiting")
				if finish then return false, nil, "ok" end
				error(cause)
			end
			local function handler(err)
				assert(err == cause)
				return "caught"
			end
			local function protected() return pcall(task) end
			local function transformed() return xpcall(task, handler) end
			local function nested()
				local ok, result = protected()
				return "nested", ok, result
			end
			local function run(fn, finish)
				local co = coroutine.create(fn)
				local ok, tag = coroutine.resume(co)
				assert(ok and tag == "waiting")
				local function check(...)
					assert(coroutine.status(co) == "dead")
					return select("#", ...), ...
				end
				return check(coroutine.resume(co, finish))
			end
			local n, a, b, c, d, e = run(protected, true)
			assert(n == 5 and a and b and c == false and d == nil and e == "ok", "success")
			local n, a, b, c = run(transformed, false)
			assert(n == 3 and a and b == false and c == "caught", "transformed")
			local function broken() return xpcall(task, function() error("secondary", 0) end) end
			local n, a, b, c = run(broken, false)
			assert(n == 3 and a and b == false and c == "secondary", "handler failure")
			local function padded()
				local ok, result, empty = pcall(task)
				return ok, result, empty
			end
			local n, a, b, c, d = run(padded, false)
			assert(n == 4 and a and b == false and c == cause and d == nil, "padded")
			local n, a, b, c, d = run(nested, false)
			assert(n == 4 and a and b == "nested" and c == false and d == cause, "nested")
		`); err != nil {
			t.Fatal(err)
		}
	}
}

func TestNestedTailProtectedFailureAfterYield(t *testing.T) {
	l := NewState()
	defer l.Close()
	if err := l.DoString(`
		local cause = {}
		local function task()
			coroutine.yield("ready")
			error(cause)
		end
		local function inner() return pcall(task) end
		local co = coroutine.create(function() return pcall(inner) end)
		local ok, tag = coroutine.resume(co)
		assert(ok and tag == "ready")
		local function check(...)
			local resumed, outer, inner, err = ...
			assert(select("#", ...) == 4 and resumed and outer and inner == false and err == cause, "nested failure "..select("#", ...).." "..tostring(resumed).." "..tostring(outer).." "..tostring(inner).." "..tostring(err))
		end
		check(coroutine.resume(co))
	`); err != nil {
		t.Fatal(err)
	}
}
