package lua

import "testing"

func TestTableWriteInvalidKeys(t *testing.T) {
	l := NewState()
	defer l.Close()
	if err := l.DoString(`
		local function check(key, kind)
			local function rejected(write)
				local ok, err = pcall(write)
				assert(not ok and tostring(err):find("table index is " .. kind, 1, true), tostring(err))
			end
			local plain = {keep = 1}
			local forwarded = setmetatable({}, {__newindex = plain})
			for _, target in ipairs({plain, setmetatable({}, {}), forwarded}) do
				rejected(function() target[key] = 42 end)
				rejected(function() target[key] = nil end)
			end
			rejected(function() local t = {[key] = 42} end)
			rejected(function() rawset(plain, key, 42) end)
			assert(plain.keep == 1 and next(plain, "keep") == nil)
			assert(plain[key] == nil)

			local calls = 0
			local proxy = setmetatable({}, {__newindex = function(_, observed, v)
				if kind == "nil" then assert(observed == nil) else assert(observed ~= observed) end
				assert(v == 42)
				calls = calls + 1
			end})
			proxy[key] = 42
			setmetatable({}, {__newindex = proxy})[key] = 42
			assert(calls == 2)
		end
		check(nil, "nil")
		check(0/0, "NaN")
	`); err != nil {
		t.Fatal(err)
	}
}
