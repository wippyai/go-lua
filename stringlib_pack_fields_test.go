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
