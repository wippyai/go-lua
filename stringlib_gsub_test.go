package lua

import (
	"fmt"
	"math/rand"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/wippyai/go-lua/pm"
)

type replaceInfo struct {
	Indicies []int
	String   string
}

// Exercise the production output builder independently of the pattern matcher.
func renderGsubRanges(str string, ranges []replaceInfo) string {
	result := gsubResult{source: str}
	if len(ranges) != 0 {
		result.lastEnd = ranges[len(ranges)-1].Indicies[1]
	}
	for _, r := range ranges {
		result.replace(r.Indicies[0], r.Indicies[1], r.String)
	}
	return result.finish()
}

func denseGsubInput(matches int) (string, []replaceInfo) {
	const segment = "abcdefghi\n"
	str := strings.Repeat(segment, matches)
	info := make([]replaceInfo, matches)
	for i := range info {
		start := i*len(segment) + len(segment) - 1
		info[i] = replaceInfo{Indicies: []int{start, start + 1}, String: "\\n"}
	}
	return str, info
}

func TestGsubReplacementLinear(t *testing.T) {
	str, info := denseGsubInput(100_000) // 1 MB source, 100,000 matches.
	start := time.Now()
	got := renderGsubRanges(str, info)
	elapsed := time.Since(start)
	if want := strings.Repeat("abcdefghi\\n", 100_000); got != want {
		t.Fatal("incorrect dense replacement result")
	}
	if elapsed > 3*time.Second {
		t.Fatalf("1 MB with 100,000 matches took %v; expected linear replacement under 3s", elapsed)
	}
}

func BenchmarkGsubDenseReplacement(b *testing.B) {
	for _, matches := range []int{10_000, 20_000, 100_000} {
		b.Run(strconv.Itoa(matches), func(b *testing.B) {
			str, info := denseGsubInput(matches)
			b.SetBytes(int64(len(str)))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = renderGsubRanges(str, info)
			}
		})
	}
}

// This is the former replacement loop, kept as an oracle for randomized cases.
func legacyGsubDoReplace(str string, info []replaceInfo) string {
	offset := 0
	buf := []byte(str)
	for _, replace := range info {
		oldlen := len(buf)
		b1 := append([]byte(""), buf[0:offset+replace.Indicies[0]]...)
		b2 := []byte("")
		index2 := offset + replace.Indicies[1]
		if index2 <= len(buf) {
			b2 = append(b2, buf[index2:]...)
		}
		buf = append(b1, replace.String...)
		buf = append(buf, b2...)
		offset += len(buf) - oldlen
	}
	return string(buf)
}

func testGsubReplacementValue(arg LValue) LValue {
	switch LVAsString(arg) {
	case "a", "1":
		return LString("<A>")
	case "b", "2":
		return LFalse
	case "\\":
		return LNumber(42)
	default:
		return LNil
	}
}

// Retained for the legacy replacement oracle only.
type flagScanner struct {
	flag       byte
	start      string
	end        string
	buf        []byte
	str        string
	Length     int
	Pos        int
	HasFlag    bool
	ChangeFlag bool
}

func newFlagScanner(flag byte, start, end, str string) *flagScanner {
	return &flagScanner{flag, start, end, make([]byte, 0, len(str)), str, len(str), 0, false, false}
}

func (fs *flagScanner) AppendString(str string) { fs.buf = append(fs.buf, str...) }

func (fs *flagScanner) AppendChar(ch byte) { fs.buf = append(fs.buf, ch) }

func (fs *flagScanner) String() string { return string(fs.buf) }

func (fs *flagScanner) Next() (byte, bool) {
	c := byte('\000')
	fs.ChangeFlag = false
	if fs.Pos == fs.Length {
		if fs.HasFlag {
			fs.AppendString(fs.end)
		}
		return c, true
	}
	c = fs.str[fs.Pos]
	if c == fs.flag {
		if fs.Pos < (fs.Length-1) && fs.str[fs.Pos+1] == fs.flag {
			fs.HasFlag = false
			fs.AppendChar(fs.flag)
			fs.Pos += 2
			return fs.Next()
		}
		if fs.Pos != fs.Length-1 {
			if fs.HasFlag {
				fs.AppendString(fs.end)
			}
			fs.AppendString(fs.start)
			fs.ChangeFlag = true
			fs.HasFlag = true
		}
	}
	fs.Pos++
	return c, false
}

func legacyGsubInfo(L *LState, str, replacement string, table *LTable, kind int, matches []*pm.MatchData) []replaceInfo {
	info := make([]replaceInfo, 0, len(matches))
	for _, match := range matches {
		start, end := match.Capture(0), match.Capture(1)
		var value LValue
		switch kind {
		case 0: // string
			sc := newFlagScanner('%', "", "", replacement)
			for c, eos := sc.Next(); !eos; c, eos = sc.Next() {
				if sc.ChangeFlag {
					continue
				}
				if sc.HasFlag {
					if c >= '0' && c <= '9' {
						sc.AppendString(capturedString(L, match, str, 2*int(c-'0')))
					} else {
						sc.AppendChar('%')
						sc.AppendChar(c)
					}
					sc.HasFlag = false
				} else {
					sc.AppendChar(c)
				}
			}
			value = LString(sc.String())
		case 1: // table
			idx := 0
			if match.CaptureLength() > 2 {
				idx = 2
			}
			if match.IsPosCapture(idx) {
				value = L.GetTable(table, LNumber(match.Capture(idx)))
			} else {
				value = L.GetField(table, str[match.Capture(idx):match.Capture(idx+1)])
			}
		case 2: // function, whose return value depends on its first argument
			idx := 0
			if match.CaptureLength() > 2 {
				idx = 2
			}
			if match.IsPosCapture(idx) {
				value = testGsubReplacementValue(LNumber(match.Capture(idx)))
			} else {
				value = testGsubReplacementValue(LString(capturedString(L, match, str, idx)))
			}
		}
		if !LVIsFalse(value) {
			info = append(info, replaceInfo{[]int{start, end}, LVAsString(value)})
		}
	}
	return info
}

func TestGsubMatchesPreviousImplementation(t *testing.T) {
	rng := rand.New(rand.NewSource(20260923))
	patterns := []string{"a", "b", "[ab]", "(a)", "([ab])", "()a", "a*", "", "^a", "b$", "(.)"}
	replacements := []string{"%0", "<%1>", "%%", "%x", "%0-%1", "[%1]%0", "", "\\\""}
	limits := []int{-1, 0, 1, 2, 5}
	chars := "ab\n\"\\"
	for trial := 0; trial < 300; trial++ {
		var src strings.Builder
		for j, n := 0, rng.Intn(30); j < n; j++ {
			src.WriteByte(chars[rng.Intn(len(chars))])
		}
		str := src.String()
		pattern := patterns[rng.Intn(len(patterns))]
		limit := limits[rng.Intn(len(limits))]
		matches, err := pm.Find(pattern, []byte(str), 0, limit)
		if err != nil {
			t.Fatalf("trial %d: %v", trial, err)
		}
		// The legacy matcher uses -1 for unlimited, whereas Lua uses
		// an omitted argument. An explicit zero requests no matches.
		var bound LValue = LNumber(limit)
		if limit < 0 {
			bound = LNil
		} else if limit == 0 {
			matches = nil
		}
		for kind := 0; kind < 3; kind++ {
			L := NewState()
			replacement := replacements[rng.Intn(len(replacements))]
			table := L.NewTable()
			for _, key := range []string{"a", "b", "\\", "\"", "\n", ""} {
				table.RawSetString(key, testGsubReplacementValue(LString(key)))
			}
			for pos := 1; pos <= len(str)+1; pos++ {
				table.RawSetInt(pos, testGsubReplacementValue(LNumber(pos)))
			}
			fn := L.NewFunction(func(L *LState) int {
				L.Push(testGsubReplacementValue(L.Get(1)))
				return 1
			})
			var repl LValue
			switch kind {
			case 0:
				repl = LString(replacement)
			case 1:
				repl = table
			case 2:
				repl = fn
			}
			want := legacyGsubDoReplace(str, legacyGsubInfo(L, str, replacement, table, kind, matches))
			err := L.CallByParam(P{Fn: L.NewFunction(strGsub), NRet: 2, Protect: true}, LString(str), LString(pattern), repl, bound)
			if kind == 0 && replacement == "%x" && len(matches) > 0 {
				if err == nil || !strings.Contains(err.Error(), "invalid use") {
					t.Fatalf("expected invalid replacement escape, got %v", err)
				}
				L.Close()
				continue
			}
			if err != nil {
				t.Fatalf("trial %d kind %d: %v", trial, kind, err)
			}
			got := string(L.Get(-2).(LString))
			count := int(L.Get(-1).(LInteger))
			if got != want || count != len(matches) {
				t.Fatalf("trial %d kind %d pattern %q limit %d source %q: got (%q, %d), want (%q, %d)", trial, kind, pattern, limit, str, got, count, want, len(matches))
			}
			L.Close()
		}
	}
}

func TestGsubSpecialCases(t *testing.T) {
	cases := []struct {
		source, pattern, replacement, want string
		limit, count                       int
	}{
		{"ab", "", "-", "-a-b-", -1, 3},
		{"abc", "^a", "X", "Xbc", -1, 1},
		{"abc", "c$", "X", "abX", -1, 1},
		{"aba", "a", "X", "Xba", 1, 1},
		{"ab", "(a)(b)", "%2%1%0%%", "baab%", -1, 1},
		{"abcdefghi", "(a)(b)(c)(d)(e)(f)(g)(h)(i)", "%0%1%2%3%4%5%6%7%8%9", "abcdefghiabcdefghi", -1, 1},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("%q/%q", tc.source, tc.pattern), func(t *testing.T) {
			L := NewState()
			defer L.Close()
			bound := LNil
			if tc.limit >= 0 {
				bound = LInteger(tc.limit)
			}
			if err := L.CallByParam(P{Fn: L.NewFunction(strGsub), NRet: 2, Protect: true}, LString(tc.source), LString(tc.pattern), LString(tc.replacement), bound); err != nil {
				t.Fatal(err)
			}
			if got, count := string(L.Get(-2).(LString)), int(L.Get(-1).(LInteger)); got != tc.want || count != tc.count {
				t.Fatalf("got (%q, %d), want (%q, %d)", got, count, tc.want, tc.count)
			}
		})
	}
}

func TestGsubCallbackReturnValue(t *testing.T) {
	cases := map[string]string{
		"native":                   `local value, count = string.gsub("home_city", "^%l", string.upper); assert(type(value) == "string", type(value)); assert(value == "Home_city", tostring(value)); assert(count == 1)`,
		"chained_native":           `local value = ("home_city"):gsub("_", " "):gsub("^%l", string.upper); assert(type(value) == "string", type(value)); assert(value == "Home city", tostring(value))`,
		"native_captures":          `local value, count = ("a1 b2"):gsub("(%a)%d", string.upper); assert(value == "A B", tostring(value)); assert(count == 2)`,
		"native_multiple_captures": `local value, count = ("%s:%s a b"):gsub("(%%s:%%s) (%a) (%a)", string.format); assert(value == "a:b", tostring(value)); assert(count == 1)`,
		"native_position_capture":  `local value, count = ("ab"):gsub("(%a)()", string.rep); assert(value == "aabbb", tostring(value)); assert(count == 2)`,
		"native_no_match":          `local value, count = ("123"):gsub("%a", string.upper); assert(value == "123", tostring(value)); assert(count == 0)`,
		"lua":                      `local value, count = ("ab"):gsub("%a", function(c) return c .. c end); assert(value == "aabb", tostring(value)); assert(count == 2)`,
	}
	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			L := NewState()
			defer L.Close()
			if err := L.DoString(source); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestGsubCallbackResults(t *testing.T) {
	cases := []struct {
		name, result, want string
		invalid            bool
	}{
		{name: "string", result: `"X"`, want: "aXc"},
		{name: "empty_string", result: `""`, want: "ac"},
		{name: "integer", result: `42`, want: "a42c"},
		{name: "number", result: `1.5`, want: "a1.5c"},
		{name: "nil", result: `nil`, want: "abc"},
		{name: "false", result: `false`, want: "abc"},
		{name: "true", result: `true`, invalid: true},
		{name: "table", result: `{}`, invalid: true},
		{name: "function", result: `function() end`, invalid: true},
		{name: "thread", result: `coroutine.create(function() end)`, invalid: true},
	}
	for _, kind := range []string{"native", "go_closure", "lua_closure"} {
		for _, tc := range cases {
			t.Run(kind+"/"+tc.name, func(t *testing.T) {
				L := NewState()
				defer L.Close()
				if err := L.DoString(`replacementResult = ` + tc.result); err != nil {
					t.Fatal(err)
				}
				callback := LGFunction(func(L *LState) int {
					L.Push(L.GetGlobal("replacementResult"))
					return 1
				})
				switch kind {
				case "native":
					L.SetGlobal("callback", LGoFunc(callback))
				case "go_closure":
					L.SetGlobal("callback", L.NewFunction(callback))
				case "lua_closure":
					if err := L.DoString(`callback = function() return replacementResult end`); err != nil {
						t.Fatal(err)
					}
				}
				source := fmt.Sprintf(`local value, count = ("abc"):gsub("b", callback)
                    assert(value == %q, tostring(value)); assert(count == 1)`, tc.want)
				if tc.invalid {
					source = `local ok, err = pcall(string.gsub, "abc", "b", callback)
                        assert(not ok, "expected invalid replacement error")
                        assert(string.find(err, "invalid replacement value", 1, true), err)`
				}
				if err := L.DoString(source); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

func BenchmarkGsubDynamicReplacement(b *testing.B) {
	for _, tc := range []struct{ name, replacement string }{
		{"table", "{a = 'x'}"},
		{"keep_matches", "{}"},
		{"callback", "function() return 'x' end"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			L := NewState()
			defer L.Close()
			L.SetGlobal("subject", LString(strings.Repeat("aba ", 256)))
			if err := L.DoString("local r = " + tc.replacement + "; return function() return string.gsub(subject, 'a', r) end"); err != nil {
				b.Fatal(err)
			}
			call := P{Fn: L.Get(-1), NRet: 0, Protect: true}
			L.Pop(1)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := L.CallByParam(call); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestGsubShortResultCapacity(t *testing.T) {
	const run = 32768
	source := strings.Repeat("a", run) + "-" + strings.Repeat("b", run)

	result := gsubResult{source: source, lastEnd: len(source)}
	result.replace(0, run, "x")
	result.replace(run+1, len(source), "x")
	if got := result.finish(); got != "x-x" {
		t.Fatalf("unexpected result %q", got)
	}
	if result.out.Cap() > 32 {
		t.Fatalf("three-byte result kept a %d-byte buffer", result.out.Cap())
	}

	// The first edit preserves its width and the second removes the tail.
	// The returned string must release the original source-sized reservation.
	late := gsubResult{source: source, lastEnd: len(source)}
	late.replace(0, 1, "x")
	late.replace(1, len(source), "y")
	got := late.finish()
	if got != "xy" || (late.out.Cap() > 32 && unsafe.StringData(got) == unsafe.StringData(late.out.String())) {
		t.Fatal("short result retained the initial output buffer")
	}
}
