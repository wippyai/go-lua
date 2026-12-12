package lua

import "testing"

func TestPackStringFields(t *testing.T) {
	for name, script := range map[string]string{
		"fixed": `
			assert(string.pack("c3", "ab") == "ab\0")
			assert(string.pack("c3", "abc") == "abc")
			assert(not pcall(string.pack, "c3", "abcd"))
		`,
		"terminated": `
			assert(string.pack("z", "") == "\0")
			assert(string.pack("z", "ab") == "ab\0")
			assert(not pcall(string.pack, "z", "a\0b"))
		`,
		"wide prefixes": `
			for width = 1, 16 do
				local pad = string.rep("\0", width-1)
				for _, order in ipairs({"<", ">"}) do
					local format = order.."s"..width
					local prefix = order == "<" and "\1"..pad or pad.."\1"
					local packed = string.pack(format, "A")
					assert(packed == prefix.."A")
					local value, pos = string.unpack(format, "X"..packed.."Y", 2)
					assert(value == "A" and pos == #packed+2)
					assert(string.unpack(format, string.rep("\0", width)) == "")
					assert(not pcall(string.unpack, format, string.rep("\255", width)))
				end
			end
			for _, format in ipairs({"s0", "s17", "s18446744073709551617"}) do
				assert(not pcall(string.pack, format, "A"))
				assert(not pcall(string.unpack, format, string.rep("\0", 32)))
			end
		`,
		"prefixed": `
			local s = string.rep("x", 255)
			local value, pos = string.unpack("s1", string.pack("s1", s))
			assert(value == s and pos == 257)
			assert(not pcall(string.pack, "s1", s .. "x"))
			assert(string.unpack(">s2", string.pack(">s2", s .. "\0")) == s .. "\0")
		`,
	} {
		t.Run(name, func(t *testing.T) {
			L := NewState()
			defer L.Close()
			if err := L.DoString(script); err != nil {
				t.Fatal(err)
			}
		})
	}
}
