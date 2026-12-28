package lua

import "testing"

// These cases also run unchanged on the Lua 5.4 reference interpreter.
func TestStdlibIntegerArguments(t *testing.T) {
	for _, tc := range []struct{ name, script string }{
		{"ult", `
			assert(math.ult("3", "4.0") and math.ult(0, -1))
			assert(not math.ult(-1, 0))
			assert(math.ult("9007199254740992", "9007199254740993"))
		`},
		{"char", `assert(utf8.char("65", 66.0, "0x43") == "ABC")`},
		{"len", `assert(utf8.len("abc", "2", "-1") == 2 and utf8.len("abc", nil, nil) == 3)`},
		{"codepoint", `
			local a, b = utf8.codepoint("abc", "2", "3")
			assert(a == 98 and b == 99 and utf8.codepoint("abc", "-1") == 99)
		`},
		{"offset", `assert(utf8.offset("abc", "-1") == 3 and utf8.offset("abc", "1", "2") == 2)`},
		{"iterator", `
			for _, lax in ipairs({false, true}) do
				local nextcode, s = utf8.codes("abc", lax)
				assert(nextcode(s, "1") == 2)
				assert(nextcode(s, 1.5) == 1 and nextcode(s, false) == 1)
				assert(nextcode(s) == 1 and select("#", nextcode(s, -1)) == 0)
			end
		`},
		{"invalid", `
			for _, x in ipairs({1.5, "1.5", 2.0^63, math.huge, -math.huge, 0/0}) do
				local function reject(fn, ...)
					local ok, err = pcall(fn, ...)
					assert(not ok and string.find(tostring(err), "no integer representation", 1, true))
				end
				reject(math.ult, x, 1)
				reject(math.ult, 1, x)
				reject(utf8.char, 65, x)
				reject(utf8.offset, "abc", x)
				reject(utf8.offset, "abc", 1, x)
				for _, fn in ipairs({utf8.len, utf8.codepoint}) do
					reject(fn, "abc", x)
					reject(fn, "abc", 1, x)
				end
			end
		`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			L := NewState()
			defer L.Close()
			if err := L.DoString(tc.script); err != nil {
				t.Fatal(err)
			}
		})
	}
}
