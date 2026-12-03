package lua

import (
	"math"
	"testing"
)

// Wide integers keep their exact order: adjacent values above 2^53 share one
// float64 and must still compare as distinct integers.
func TestWideIntegerOrder(t *testing.T) {
	for name, script := range map[string]string{
		"locals": `
			local a, b = 9223372036854775805, 9223372036854775806
			assert(math.type(a) == "integer" and math.type(b) == "integer")
			assert(a < b and a <= b and b > a and b >= a)
			assert(not (b < a or b <= a or a > b or a >= b))
			assert(a ~= b and not (a == b))
			if a < b then else error("branch a < b") end
			if not (a >= b) then else error("branch a >= b") end
			local n = 0
			while a < b do a = a + 1; n = n + 1 end
			assert(n == 1 and a == b)
		`,
		"register and constant": `
			local a, b = 9223372036854775805, 9223372036854775806
			assert(a < 9223372036854775806 and a <= 9223372036854775806)
			assert(9223372036854775805 < b and 9223372036854775805 <= b)
			assert(not (b < 9223372036854775805) and not (b <= 9223372036854775805))
			assert(not (9223372036854775806 < a) and not (9223372036854775806 <= a))
			assert(a ~= 9223372036854775806 and 9223372036854775805 ~= b)
			assert(-9223372036854775806 < -a)
		`,
		"two constants": `
			local lt = 9223372036854775805 < 9223372036854775806
			local le = 9223372036854775806 <= 9223372036854775805
			local gt = 9223372036854775806 > 9223372036854775805
			local eq = 9223372036854775805 == 9223372036854775806
			assert(lt == true and le == false and gt == true and eq == false)
			assert(math.mininteger < math.mininteger + 1)
			assert(math.maxinteger - 1 < math.maxinteger)
		`,
		"integer against float": `
			local big = 9007199254740993
			assert(2^53 < big and big > 2^53 and not (big <= 2^53))
			assert(big ~= 2^53 and 2^53 == 9007199254740992)
			assert(math.maxinteger < 2^63 and not (math.maxinteger >= 2^63))
			assert(math.maxinteger ~= 2^63)
			assert(math.mininteger == -2^63 and math.mininteger <= -2^63)
			assert(math.mininteger - 0.0 == -2^63)
			assert(9223372036854775806 < 2^63)
			assert(-2^63 < -9223372036854775807)
		`,
		"math.max and math.min": `
			local a, b = 9223372036854775805, 9223372036854775806
			assert(math.max(a, b) == b and math.max(b, a) == b)
			assert(math.min(a, b) == a and math.min(b, a) == a)
			assert(math.type(math.max(a, b)) == "integer")
			assert(math.max(9007199254740993, 2^53) == 9007199254740993)
			assert(math.min(9007199254740993, 2^53) == 2^53)
		`,
		"table.sort default order": `
			local t = {9223372036854775806, 9223372036854775804, 9223372036854775805, 9223372036854775807}
			table.sort(t)
			assert(t[1] == 9223372036854775804 and t[2] == 9223372036854775805)
			assert(t[3] == 9223372036854775806 and t[4] == 9223372036854775807)
		`,
	} {
		t.Run(name, func(t *testing.T) {
			l := NewState()
			defer l.Close()
			if err := l.DoString(script); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestWideIntegerOrderAPI(t *testing.T) {
	l := NewState()
	defer l.Close()
	a, b := LInteger(math.MaxInt64-2), LInteger(math.MaxInt64-1)
	if !l.LessThan(a, b) || l.LessThan(b, a) {
		t.Fatalf("LessThan(%d, %d) must order the integers exactly", a, b)
	}
	if l.Equal(a, b) || l.RawEqual(a, b) {
		t.Fatalf("Equal(%d, %d) must distinguish the integers", a, b)
	}
}
