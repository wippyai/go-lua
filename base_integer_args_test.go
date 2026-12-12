package lua

import "testing"

func TestBaseIntegerArguments(t *testing.T) {
	for _, tc := range []struct{ name, source string }{
		{"select rejects fractional indices", `
			for _, i in ipairs({1.5, -1.5, "1.5", math.huge, -math.huge, 0/0}) do
				assert(not pcall(select, i, "a", "b"), tostring(i))
			end
		`},
		{"tonumber rejects fractional bases", `
			for _, base in ipairs({2.5, 36.1, "2.5", math.huge, -math.huge, 0/0}) do
				assert(not pcall(tonumber, "10", base), tostring(base))
			end
		`},
		{"select exact indices and nil positions", `
			for _, i in ipairs({2, 2.0, "2", "2.0", -2, "-2"}) do
				local function check(...)
					assert(select("#", ...) == 2)
					local first, last = ...
					assert(first == false and last == nil)
				end
				check(select(i, "a", false, nil))
			end
			assert(select("#", select(math.maxinteger, 1)) == 0)
			assert(not pcall(select, math.mininteger, 1))
			assert(not pcall(select, 0, 1))
			assert(select("#count", 1, nil) == 2)
		`},
		{"tonumber exact bases and invalid digits", `
			assert(tonumber("10", "2") == 2)
			assert(tonumber("z", "36.0") == 35)
			assert(tonumber("2", 2.0) == nil)
			assert(not pcall(tonumber, "10", 1))
			assert(not pcall(tonumber, "10", 37))
			assert(not pcall(tonumber, 10, 2))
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
