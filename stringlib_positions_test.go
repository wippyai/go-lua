package lua

import "testing"

func TestStringRelativePositions(t *testing.T) {
	for _, tc := range []struct{ name, source string }{
		{"sub clips before converting to a host index", `
			assert(string.sub("abc", math.mininteger) == "abc")
			assert(string.sub("abc", math.maxinteger) == "")
			assert(string.sub("abc", 1, math.mininteger) == "")
			assert(string.sub("abc", -2, -1) == "bc")
			assert(string.sub("abc", 0, 0) == "")
			assert(string.sub("abc", "2", "3.0") == "bc")
			assert(not pcall(string.sub, "abc", 1.5))
			assert(not pcall(string.sub, "abc", 1, 2.5))
		`},
		{"empty search at the requested boundary", `
			for _, plain in ipairs({true, false}) do
				for _, pos in ipairs({-1, 3, 4}) do
					local first, last = string.find("abc", "", pos, plain)
					local start = pos == -1 and 3 or pos
					assert(first == start and last == start - 1)
				end
				assert(string.find("abc", "", 5, plain) == nil)
				assert(string.find("abc", "a", math.mininteger, plain) == 1)
				assert(string.find("abc", "a", math.maxinteger, plain) == nil)
			end
		`},
		{"search positions use exact integers", `
			for _, fn in ipairs({string.find, string.match}) do
				assert(not pcall(fn, "abc", "b", 1.5))
				assert(not pcall(fn, "abc", "", 1.5))
				assert(fn("abc", "^b", "2") ~= nil)
				assert(fn("abc", "a", -4) ~= nil)
				assert(fn("abc", "a", 0) ~= nil)
			end
		`},
		{"byte and substring ranges agree", `
			local s = string.char(65, 0, 195, 169)
			local bounds = {math.mininteger, -5, -4, -1, 0, 1, 3, 4, 5, math.maxinteger}
			for _, first in ipairs(bounds) do
				for _, last in ipairs(bounds) do
					local part = string.sub(s, first, last)
					assert(part == string.char(string.byte(s, first, last)))
				end
			end
			assert(select("#", string.byte(s, 0)) == 0)
			assert(select("#", string.byte(s, -5)) == 0)
			assert(string.sub(s, -2) == string.char(195, 169))
			assert(string.find("a.b", ".", 1, true, "extra") == 2)
		`},
		{"empty match at end and beyond", `
			assert(string.match("abc", "()", 4) == 4)
			assert(string.match("abc", "()", 5) == nil)
			assert(string.match("abc", "()", -1) == 3)
			assert(string.match("abc", "()", math.mininteger) == 1)
			assert(string.match("abc", "()", math.maxinteger) == nil)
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
