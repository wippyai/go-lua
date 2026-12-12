package lua

import "testing"

func TestPackIntegerFields(t *testing.T) {
	for _, tc := range []struct{ name, source string }{
		{"narrow bounds", `
			for _, fmt in ipairs({"B", "b", "H", "h", "I1", "i1", "I2", "i2", "I3", "i3", "i", "I", "i4", "I4", "i5", "I5", "i6", "I6", "i7", "I7"}) do
				local signed = fmt:lower() == fmt
				local width = string.packsize(fmt)
				local bits = width * 8 - (signed and 1 or 0)
				local low = signed and -(1 << bits) or 0
				local high = (1 << bits) - 1
				for _, n in ipairs({low, high}) do
					local x, pos = string.unpack(fmt, string.pack(fmt, n))
					assert(n == x and pos == width + 1, fmt)
				end
				for _, n in ipairs({low - 1, high + 1, 1.5}) do
					assert(not pcall(string.pack, fmt, n), fmt)
				end
			end
		`},
		{"wire bytes and exact integers", `
			assert(string.pack(">I2i3", 258, -2) == string.char(1, 2, 255, 255, 254))
			assert(string.pack("<I2i3", "258", -2.0) == string.char(2, 1, 254, 255, 255))
			for _, fmt in ipairs({"j", "J", "l", "L", "T", "I8", "i8"}) do
				assert(not pcall(string.pack, fmt, 1.5))
				assert(string.unpack(fmt, string.pack(fmt, -1)) == -1)
			end
		`},
		{"wide extension bytes", `
			local ff = string.char(255)
			local zero = string.char(0)
			for width = 9, 16 do
				local pad = string.rep(zero, width - 8)
				local ones = string.rep(ff, 8)
				assert(string.pack(">I" .. width, -1) == pad .. ones)
				assert(string.pack("<I" .. width, -1) == ones .. pad)
				for _, order in ipairs({"<", ">"}) do
					local signed = order .. "i" .. width
					local unsigned = order .. "I" .. width
					assert(string.pack(signed, -1) == string.rep(ff, width))
					for _, fmt in ipairs({signed, unsigned}) do
						assert(string.packsize(fmt) == width)
						assert(not pcall(string.unpack, fmt, string.rep(zero, width - 1)))
						for _, v in ipairs({math.mininteger, -1, 0, 1, math.maxinteger}) do
							local value, pos = string.unpack(fmt, string.pack(fmt, v))
							assert(value == v and pos == width + 1)
						end
					end
					assert(not pcall(string.unpack, unsigned, string.rep(ff, width)))
					assert(not pcall(string.unpack, signed, string.pack(unsigned, -1)))
				end
			end
		`},
		{"mixed integer and string fields", `
			local fmt = ">I0002s0009<i9s2"
			local packed = string.pack(fmt, 258, "A", -2, "BC")
			local expected = string.char(1, 2)..string.rep("\0", 8).."\1A"
				..string.char(254)..string.rep(string.char(255), 8).."\2\0BC"
			assert(packed == expected)
			local a, b, c, d, pos = string.unpack(fmt, "X"..packed, 2)
			assert(a == 258 and b == "A" and c == -2 and d == "BC" and pos == #packed + 2)
		`},
		{"invalid widths", `
			for _, fmt in ipairs({"i0", "I0", "i17", "I17", "I18446744073709551617"}) do
				assert(not pcall(string.packsize, fmt))
				assert(not pcall(string.pack, fmt, 1))
				assert(not pcall(string.unpack, fmt, string.rep("x", 17)))
			end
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
