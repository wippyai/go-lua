package lua

import "testing"

func TestStringGmatchIterator(t *testing.T) {
	for _, tc := range []struct{ name, source string }{
		{"empty iterators stay exhausted", `
			local a, b = string.gmatch("abc", "z"), string.gmatch("abc", "z")
			assert(a ~= b)
			assert(select("#", a()) == 0 and select("#", a()) == 0)
			assert(select("#", b()) == 0)
		`},
		{"standalone iterators own independent positions", `
			assert(select("#", string.gmatch("abc", ".")) == 1)
			local a = string.gmatch("ab", ".")
			local b = string.gmatch("xy", ".")
			assert(a() == "a" and b() == "x" and a() == "b")
			assert(select("#", a()) == 0 and select("#", a()) == 0)
			assert(b() == "y" and select("#", b()) == 0)
		`},
		{"optional byte position", `
			local function positions(s, init)
				local found = {}
				for p in string.gmatch(s, "()", init) do found[#found+1] = p end
				return table.concat(found, ",")
			end
			assert(positions("abc", nil) == "1,2,3,4")
			assert(positions("abc", 0) == "1,2,3,4")
			assert(positions("abc", -1) == "3,4")
			assert(positions("abc", "2") == "2,3,4")
			assert(positions("abc", 4) == "4")
			assert(positions("abc", 5) == "")
			assert(positions("abc", math.mininteger) == "1,2,3,4")
			assert(positions("abc", math.maxinteger) == "")
			assert(positions("", 1) == "1")
			assert(positions("", 2) == "")
			assert(string.gmatch("éa", "()a", 2)() == 3)
			assert(not pcall(string.gmatch, "abc", ".", 1.25))
		`},
		{"capture positions and generic for", `
			local it = string.gmatch("a1 b2", "()(%a)(%d)")
			local pos, key, value = it()
			assert(pos == 1 and key == "a" and value == "1")
			local count = 0
			for p, k, v in it do
				assert(p == 4 and k == "b" and v == "2")
				count = count + 1
			end
			assert(count == 1 and select("#", it()) == 0)
		`},
		{"independent cursors can interleave", `
			local a = string.gmatch("x1 y2", "()(%a)(%d)")
			local b = string.gmatch("z3", "()(%a)(%d)")
			local pos, name, digit = a()
			assert(pos == 1 and name == "x" and digit == "1")
			pos, name, digit = b()
			assert(pos == 1 and name == "z" and digit == "3")
			pos, name, digit = a()
			assert(pos == 4 and name == "y" and digit == "2")
			assert(select("#", a()) == 0 and select("#", b()) == 0)
		`},
		{"empty matches advance past the previous end", `
			local m = {}
			for s in string.gmatch("abc", "a*") do m[#m + 1] = s end
			assert(#m == 3 and m[1] == "a" and m[2] == "" and m[3] == "")
			local out, n = string.gsub("abc", "a*", "X")
			assert(out == "XbXcX" and n == 3)
			local count = 0
			for pos in string.gmatch("ab", "()") do
				count = count + 1
				assert(pos == count)
			end
			assert(count == 3)
		`},
		{"leading caret is literal for gmatch only", `
			local result = {}
			for s in string.gmatch("a^a", "^a") do result[#result + 1] = s end
			assert(#result == 1 and result[1] == "^a")
			assert(string.match("a^a", "^a") == "a")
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
