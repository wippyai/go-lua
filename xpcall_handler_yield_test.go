package lua

import "testing"

func TestXPCallHandlerRejectsYield(t *testing.T) {
	L := NewState()
	defer L.Close()
	if err := L.DoString(`
		for _, delayed in ipairs({false, true}) do
			for _, tail in ipairs({false, true}) do
				local original, handled = {}, {}
				local calls = 0
				local function body()
					if delayed then coroutine.yield("body") end
					error(original)
				end
				local function handler(e)
					calls = calls + 1
					assert(e == original)
					local ok, err = pcall(coroutine.yield, "handler")
					assert(not ok and type(err) == "string")
					return handled
				end
				local co = coroutine.create(function()
					if tail then return xpcall(body, handler) end
					local ok, value = xpcall(body, handler)
					coroutine.yield("after")
					return ok, value
				end)
				local resumed, value, result = coroutine.resume(co)
				if delayed then
					assert(resumed and value == "body")
					resumed, value, result = coroutine.resume(co)
				end
				if not tail then
					assert(resumed and value == "after", tostring(value))
					resumed, value, result = coroutine.resume(co)
				end
				assert(resumed and value == false and result == handled)
				assert(calls == 1 and coroutine.status(co) == "dead")
			end
		end
	`); err != nil {
		t.Fatal(err)
	}
}

func TestPCallMessageHandlerRejectsYield(t *testing.T) {
	L := NewState()
	defer L.Close()
	L.SetGlobal("protected", L.NewFunction(func(L *LState) int {
		body, handler := L.CheckFunction(1), L.CheckFunction(2)
		L.Push(body)
		err := L.PCall(0, 0, handler)
		apiErr, ok := err.(*ApiError)
		if !ok {
			t.Fatalf("expected protected error, got %v", err)
		}
		L.Push(apiErr.Object)
		return 1
	}))
	if err := L.DoString(`
		local original, handled = {}, {}
		local co = coroutine.create(function()
			local result = protected(function() error(original) end, function(e)
				assert(e == original)
				local ok, err = pcall(coroutine.yield, "handler")
				assert(not ok and type(err) == "string")
				return handled
			end)
			assert(result == handled)
			coroutine.yield("after")
		end)
		local resumed, value = coroutine.resume(co)
		assert(resumed and value == "after", tostring(value))
		assert(coroutine.resume(co))
		assert(coroutine.status(co) == "dead")
	`); err != nil {
		t.Fatal(err)
	}
}
