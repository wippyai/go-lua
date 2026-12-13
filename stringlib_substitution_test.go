package lua

import "testing"

func TestGsubLuaContract(t *testing.T) {
	for _, tc := range []struct{ name, source string }{
		{"numeric subjects return strings without replacements", `
			for _, limit in ipairs({0, -1, 1}) do
				local s, n = string.gsub(123, "x", "y", limit)
				assert(s == "123" and n == 0)
			end
		`},
		{"explicit limits", `
			local calls = 0
			local function change() calls = calls + 1 return "X" end
			for _, limit in ipairs({0, -1, -2}) do
				local s, n = string.gsub("aa", "a", change, limit)
				assert(s == "aa" and n == 0 and calls == 0)
			end
			assert(not pcall(string.gsub, "aa", "a", change, 1.5))
			assert(calls == 0)
			local s, n = string.gsub("aa", "a", change, "1")
			assert(s == "Xa" and n == 1 and calls == 1)
			local s, n = string.gsub("aa", "a", change)
			assert(s == "XX" and n == 2 and calls == 3)
			local s, n = string.gsub("ab", "", "-", math.maxinteger)
			assert(s == "-a-b-" and n == 3)
			local s, n = string.gsub("ab", "", "-", 2)
			assert(s == "-a-b" and n == 2)
		`},
		{"templates are expanded only for matches", `
			for _, template in ipairs({"%", "%x", "%2", "%%%x"}) do
				assert(not pcall(string.gsub, "a", "(a)", template))
				local s, n = string.gsub("b", "(a)", template)
				assert(s == "b" and n == 0)
			end
			assert(string.gsub("a", "(a)", "%%%1%%") == "%a%")
			assert(string.gsub("a", "(a)", function() return "%x" end) == "%x")
		`},
		{"table results", `
			for _, invalid in ipairs({true, {}, function() end}) do
				assert(not pcall(string.gsub, "a", ".", {a = invalid}))
			end
			local s, n = string.gsub("abcd", ".", {a = 42, b = false, c = ""})
			assert(s == "42bd" and n == 4)
		`},
		{"numeric replacement", `
			local s, n = string.gsub("a-a", "a", 42)
			assert(s == "42-42" and n == 2)
		`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			L := NewState()
			defer L.Close()
			if err := L.DoString(tc.source); err != nil {
				t.Fatal(err)
			}
		})
	}
}
