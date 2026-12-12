package lua

import (
	"encoding/binary"
	"fmt"
	"math"
	"strings"

	"github.com/wippyai/go-lua/pm"
)

const emptyLString = LString("")

var strFuncs = map[string]LGoFunc{
	"byte":     strByte,
	"char":     strChar,
	"dump":     strDump,
	"find":     strFind,
	"format":   strFormat,
	"gsub":     strGsub,
	"len":      strLen,
	"lower":    strLower,
	"match":    strMatch,
	"pack":     strPack,
	"packsize": strPacksize,
	"rep":      strRep,
	"reverse":  strReverse,
	"sub":      strSub,
	"unpack":   strUnpack,
	"upper":    strUpper,
}

func OpenString(L *LState) int {
	mod := L.RegisterGoModule(StringLibName, strFuncs).(*LTable)
	gmatch := L.NewClosure(strGmatch, L.NewFunction(strGmatchIter))
	mod.RawSetString("gmatch", gmatch)
	mod.RawSetString("gfind", gmatch)
	mod.RawSetString("__index", mod)
	L.G.builtinMts[int(LTString)] = mod
	L.Push(mod)
	return 1
}

func strByte(L *LState) int {
	str := L.CheckString(1)
	start := LInteger(1)
	if L.Get(2) != LNil {
		start = checkInteger(L, 2)
	}
	// The default end is the original start, before relative indexing and clipping.
	end := start
	if L.Get(3) != LNil {
		end = checkInteger(L, 3)
	}
	n := LInteger(len(str))
	if start < 0 {
		start += n + 1
	}
	if end < 0 {
		end += n + 1
	}
	if start < 1 {
		start = 1
	}
	if end > n {
		end = n
	}
	if start > end {
		return 0
	}
	for i := start - 1; i < end; i++ {
		L.Push(LInteger(str[i]))
	}
	return int(end - start + 1)
}

func strChar(L *LState) int {
	top := L.GetTop()
	bytes := make([]byte, L.GetTop())
	for i := 1; i <= top; i++ {
		v := checkInteger(L, i)
		if v < 0 || v > 255 {
			L.ArgError(i, "value out of range")
		}
		bytes[i-1] = byte(v)
	}
	L.Push(LString(bytes))
	return 1
}

func strDump(L *LState) int {
	L.RaiseError("GopherLua does not support the string.dump")
	return 0
}

func strFind(L *LState) int {
	str := L.CheckString(1)
	pattern := L.CheckString(2)
	if len(pattern) == 0 {
		L.Push(LInteger(1))
		L.Push(LInteger(0))
		return 2
	}
	init := luaIndex2StringIndex(str, L.OptInt(3, 1), true)
	plain := false
	if L.GetTop() == 4 {
		plain = LVAsBool(L.Get(4))
	}

	if plain {
		pos := strings.Index(str[init:], pattern)
		if pos < 0 {
			L.Push(LNil)
			return 1
		}
		L.Push(LInteger(init + pos + 1))
		L.Push(LInteger(init + pos + len(pattern)))
		return 2
	}

	mds, err := pm.Find(pattern, unsafeFastStringToReadOnlyBytes(str), init, 1)
	if err != nil {
		L.RaiseError(err.Error())
	}
	if len(mds) == 0 {
		L.Push(LNil)
		return 1
	}
	md := mds[0]
	L.Push(LInteger(md.Capture(0) + 1))
	L.Push(LInteger(md.Capture(1)))
	for i := 2; i < md.CaptureLength(); i += 2 {
		if md.IsPosCapture(i) {
			L.Push(LInteger(md.Capture(i)))
		} else {
			L.Push(LString(str[md.Capture(i):md.Capture(i+1)]))
		}
	}
	return md.CaptureLength()/2 + 1
}

func strGsub(L *LState) int {
	str := L.CheckString(1)
	// The no-replacement paths return slot one, which may have been a number.
	if _, ok := L.Get(1).(LString); !ok {
		L.Replace(1, LString(str))
	}
	pat := L.CheckString(2)
	L.CheckTypes(3, LTString, LTNumber, LTInteger, LTTable, LTFunction)
	repl := L.CheckAny(3)
	limit := -1 // pm.Find sentinel for an omitted limit
	if L.Get(4) != LNil {
		n := checkInteger(L, 4)
		if n <= 0 {
			L.SetTop(1)
			L.Push(LInteger(0))
			return 2
		}
		// There are at most len(str)+1 match boundaries. A larger
		// bound need not be converted to int or reserved by the matcher.
		if n <= LInteger(len(str)) {
			limit = int(n)
		}
	}

	mds, err := pm.Find(pat, unsafeFastStringToReadOnlyBytes(str), 0, limit)
	if err != nil {
		L.RaiseError(err.Error())
	}
	if len(mds) == 0 {
		L.SetTop(1)
		L.Push(LInteger(0))
		return 2
	}
	switch lv := repl.(type) {
	case LString, LNumber, LInteger:
		L.Push(LString(strGsubStr(L, str, LVAsString(lv), mds)))
	case *LTable:
		L.Push(LString(strGsubTable(L, str, lv, mds)))
	case *LFunction, LGoFunc:
		L.Push(LString(strGsubFunc(L, str, lv, mds)))
	}
	L.Push(LInteger(len(mds)))
	return 2
}

func checkCaptureIndex(L *LState, m *pm.MatchData, idx int) {
	if idx <= 2 {
		return
	}
	if idx >= m.CaptureLength() {
		L.RaiseError("invalid capture index")
	}
}

func capturedString(L *LState, m *pm.MatchData, str string, idx int) string {
	checkCaptureIndex(L, m, idx)
	if idx >= m.CaptureLength() && idx == 2 {
		idx = 0
	}
	if m.IsPosCapture(idx) {
		return fmt.Sprint(m.Capture(idx))
	}
	return str[m.Capture(idx):m.Capture(idx+1)]

}

// Dynamic replacements can keep a match by returning nil or false. Copy the
// source only after the first replacement, including empty replacements.
type gsubResult struct {
	source  string
	out     strings.Builder
	offset  int
	lastEnd int
	changed bool
}

func (r *gsubResult) replace(start, end int, text string) {
	if !r.changed {
		size := len(r.source)
		if len(text) < end-start {
			// Only the prefix, replacement and suffix after the final
			// match are guaranteed to survive a shrinking replacement.
			size = start + len(text) + (len(r.source) - r.lastEnd)
		}
		r.out.Grow(size)
		r.changed = true
	}
	r.out.WriteString(r.source[r.offset:start])
	r.out.WriteString(text)
	r.offset = end
}

func (r *gsubResult) finish() string {
	if !r.changed {
		return r.source
	}
	r.out.WriteString(r.source[r.offset:])
	result := r.out.String()
	// A later replacement can shrink an initially size-preserving edit.
	// Copy only when the source-sized reservation would retain more
	// unused memory than the entire result.
	if r.out.Cap() >= len(r.source) && len(r.source)-len(result) > len(result) {
		return strings.Clone(result)
	}
	return result
}

func strGsubStr(L *LState, str string, repl string, matches []*pm.MatchData) string {
	var out strings.Builder
	offset := 0
	literal := !strings.Contains(repl, "%")
	for _, match := range matches {
		start, end := match.Capture(0), match.Capture(1)
		out.WriteString(str[offset:start])
		offset = end
		if literal {
			out.WriteString(repl)
			continue
		}
		for i := 0; i < len(repl); i++ {
			if repl[i] != '%' {
				out.WriteByte(repl[i])
				continue
			}
			i++
			switch {
			case i < len(repl) && repl[i] == '%':
				out.WriteByte('%')
			case i < len(repl) && repl[i] >= '0' && repl[i] <= '9':
				out.WriteString(capturedString(L, match, str, 2*int(repl[i]-'0')))
			default:
				L.RaiseError("invalid use of '%%' in replacement string")
			}
		}
	}

	out.WriteString(str[offset:])
	return out.String()
}

func replacementText(L *LState, v LValue) string {
	switch v.(type) {
	case LString, LNumber, LInteger:
		return LVAsString(v)
	default:
		L.RaiseError("invalid replacement value (a %s)", v.Type())
		return ""
	}
}

func strGsubTable(L *LState, str string, repl *LTable, matches []*pm.MatchData) string {
	result := gsubResult{source: str, lastEnd: matches[len(matches)-1].Capture(1)}
	for _, match := range matches {
		idx := 0
		if match.CaptureLength() > 2 { // has captures
			idx = 2
		}
		var value LValue
		if match.IsPosCapture(idx) {
			value = L.GetTable(repl, LInteger(match.Capture(idx)))
		} else {
			value = L.GetField(repl, str[match.Capture(idx):match.Capture(idx+1)])
		}
		if !LVIsFalse(value) {
			result.replace(match.Capture(0), match.Capture(1), replacementText(L, value))
		}
	}
	return result.finish()
}

func strGsubFunc(L *LState, str string, repl LValue, matches []*pm.MatchData) string {
	result := gsubResult{source: str, lastEnd: matches[len(matches)-1].Capture(1)}
	for _, match := range matches {
		L.Push(repl)
		nargs := 0
		if match.CaptureLength() > 2 { // has captures
			for i := 2; i < match.CaptureLength(); i += 2 {
				if match.IsPosCapture(i) {
					L.Push(LInteger(match.Capture(i)))
				} else {
					L.Push(LString(capturedString(L, match, str, i)))
				}
				nargs++
			}
		} else {
			L.Push(LString(capturedString(L, match, str, 0)))
			nargs++
		}
		L.Call(nargs, 1)
		ret := L.reg.Pop()
		if !LVIsFalse(ret) {
			result.replace(match.Capture(0), match.Capture(1), replacementText(L, ret))
		}
	}
	return result.finish()
}

type strMatchData struct {
	str     string
	pos     int
	matches []*pm.MatchData
}

func strGmatchIter(L *LState) int {
	md := L.CheckUserData(1).Value.(*strMatchData)
	str := md.str
	matches := md.matches
	idx := md.pos
	md.pos++
	if idx == len(matches) {
		return 0
	}
	L.Push(L.Get(1))
	match := matches[idx]
	if match.CaptureLength() == 2 {
		L.Push(LString(str[match.Capture(0):match.Capture(1)]))
		return 1
	}

	for i := 2; i < match.CaptureLength(); i += 2 {
		if match.IsPosCapture(i) {
			L.Push(LInteger(match.Capture(i)))
		} else {
			L.Push(LString(str[match.Capture(i):match.Capture(i+1)]))
		}
	}
	return match.CaptureLength()/2 - 1
}

func strGmatch(L *LState) int {
	str := L.CheckString(1)
	pattern := L.CheckString(2)
	mds, err := pm.Find(pattern, []byte(str), 0, -1)
	if err != nil {
		L.RaiseError(err.Error())
	}
	L.Push(L.Get(UpvalueIndex(1)))
	ud := L.NewUserData()
	ud.Value = &strMatchData{str, 0, mds}
	L.Push(ud)
	return 2
}

func strLen(L *LState) int {
	str := L.CheckString(1)
	L.Push(LInteger(len(str)))
	return 1
}

func strLower(L *LState) int {
	str := L.CheckString(1)
	L.Push(LString(strings.ToLower(str)))
	return 1
}

func strMatch(L *LState) int {
	str := L.CheckString(1)
	pattern := L.CheckString(2)
	offset := L.OptInt(3, 1)
	l := len(str)
	if offset < 0 {
		offset = l + offset + 1
	}
	offset--
	if offset < 0 {
		offset = 0
	}

	mds, err := pm.Find(pattern, unsafeFastStringToReadOnlyBytes(str), offset, 1)
	if err != nil {
		L.RaiseError(err.Error())
	}
	if len(mds) == 0 {
		L.Push(LNil)
		return 1
	}
	md := mds[0]
	nsubs := md.CaptureLength() / 2
	switch nsubs {
	case 1:
		L.Push(LString(str[md.Capture(0):md.Capture(1)]))
		return 1
	default:
		for i := 2; i < md.CaptureLength(); i += 2 {
			if md.IsPosCapture(i) {
				L.Push(LInteger(md.Capture(i)))
			} else {
				L.Push(LString(str[md.Capture(i):md.Capture(i+1)]))
			}
		}
		return nsubs - 1
	}
}

func strRep(L *LState) int {
	str := L.CheckString(1)
	n := checkInteger(L, 2)
	sep := ""
	if L.Get(3) != LNil {
		sep = L.CheckString(3)
	}
	switch {
	case n <= 0 || (str == "" && sep == ""):
		L.Push(emptyLString)
	case n == 1:
		L.Push(LString(str))
	default:
		unit := uint64(len(str)) + uint64(len(sep))
		if uint64(n-1) > uint64(math.MaxInt-len(str))/unit {
			L.RaiseError("resulting string too large")
		}
		if sep == "" {
			L.Push(LString(strings.Repeat(str, int(n))))
		} else if str == "" {
			L.Push(LString(strings.Repeat(sep, int(n-1))))
		} else {
			var out strings.Builder
			out.Grow(len(str) + int(uint64(n-1)*unit))
			out.WriteString(str)
			for i := LInteger(1); i < n; i++ {
				out.WriteString(sep)
				out.WriteString(str)
			}
			L.Push(LString(out.String()))
		}
	}
	return 1
}

func strReverse(L *LState) int {
	str := L.CheckString(1)
	bts := []byte(str)
	out := make([]byte, len(bts))
	for i, j := 0, len(bts)-1; j >= 0; i, j = i+1, j-1 {
		out[i] = bts[j]
	}
	L.Push(LString(out))
	return 1
}

func strSub(L *LState) int {
	str := L.CheckString(1)
	start := luaIndex2StringIndex(str, L.CheckInt(2), true)
	end := luaIndex2StringIndex(str, L.OptInt(3, -1), false)
	l := len(str)
	if start >= l || end < start {
		L.Push(emptyLString)
	} else {
		// Clone so the result owns its bytes; a raw slice would keep the
		// entire source string's backing array alive for the substring's lifetime.
		L.Push(LString(strings.Clone(str[start:end])))
	}
	return 1
}

func strUpper(L *LState) int {
	str := L.CheckString(1)
	L.Push(LString(strings.ToUpper(str)))
	return 1
}

func luaIndex2StringIndex(str string, i int, start bool) int {
	if start && i != 0 {
		i -= 1
	}
	l := len(str)
	if i < 0 {
		i = l + i + 1
	}
	i = intMax(0, i)
	if !start && i > l {
		i = l
	}
	return i
}

type packState struct {
	fmt       string
	pos       int
	arg       int
	byteOrder binary.ByteOrder
	maxAlign  int
}

func (ps *packState) next() (byte, bool) {
	for ps.pos < len(ps.fmt) {
		c := ps.fmt[ps.pos]
		ps.pos++
		if c != ' ' {
			return c, true
		}
	}
	return 0, false
}

func (ps *packState) getNum(def int) int {
	if ps.pos >= len(ps.fmt) {
		return def
	}
	if ps.fmt[ps.pos] < '0' || ps.fmt[ps.pos] > '9' {
		return def
	}
	n := 0
	for ps.pos < len(ps.fmt) && ps.fmt[ps.pos] >= '0' && ps.fmt[ps.pos] <= '9' {
		n = n*10 + int(ps.fmt[ps.pos]-'0')
		ps.pos++
	}
	return n
}

func strPack(L *LState) int {
	fmtStr := L.CheckString(1)
	ps := &packState{
		fmt:       fmtStr,
		pos:       0,
		arg:       2,
		byteOrder: nativeByteOrder(),
		maxAlign:  1,
	}

	var buf []byte

	for {
		c, ok := ps.next()
		if !ok {
			break
		}

		switch c {
		case '<':
			ps.byteOrder = binary.LittleEndian
		case '>':
			ps.byteOrder = binary.BigEndian
		case '=':
			ps.byteOrder = nativeByteOrder()
		case '!':
			ps.maxAlign = ps.getNum(maxIntSize())

		case 'b':
			v := L.CheckInt(ps.arg)
			ps.arg++
			buf = append(buf, byte(int8(v)))

		case 'B':
			v := L.CheckInt(ps.arg)
			ps.arg++
			buf = append(buf, byte(v))

		case 'h':
			v := L.CheckInt(ps.arg)
			ps.arg++
			b := make([]byte, 2)
			ps.byteOrder.PutUint16(b, uint16(int16(v)))
			buf = append(buf, b...)

		case 'H':
			v := L.CheckInt(ps.arg)
			ps.arg++
			b := make([]byte, 2)
			ps.byteOrder.PutUint16(b, uint16(v))
			buf = append(buf, b...)

		case 'l', 'j':
			v := L.CheckInt64(ps.arg)
			ps.arg++
			b := make([]byte, 8)
			ps.byteOrder.PutUint64(b, uint64(v))
			buf = append(buf, b...)

		case 'L', 'J', 'T':
			v := uint64(L.CheckInt64(ps.arg))
			ps.arg++
			b := make([]byte, 8)
			ps.byteOrder.PutUint64(b, v)
			buf = append(buf, b...)

		case 'i':
			size := ps.getNum(4)
			v := L.CheckInt64(ps.arg)
			ps.arg++
			buf = appendIntN(buf, v, size, ps.byteOrder)

		case 'I':
			size := ps.getNum(4)
			v := uint64(L.CheckInt64(ps.arg))
			ps.arg++
			buf = appendUintN(buf, v, size, ps.byteOrder)

		case 'f':
			v := float32(L.CheckNumber(ps.arg))
			ps.arg++
			b := make([]byte, 4)
			ps.byteOrder.PutUint32(b, math.Float32bits(v))
			buf = append(buf, b...)

		case 'd', 'n':
			v := float64(L.CheckNumber(ps.arg))
			ps.arg++
			b := make([]byte, 8)
			ps.byteOrder.PutUint64(b, math.Float64bits(v))
			buf = append(buf, b...)

		case 'c':
			size := ps.getNum(0)
			s := L.CheckString(ps.arg)
			ps.arg++
			if len(s) < size {
				s = s + strings.Repeat("\x00", size-len(s))
			}
			buf = append(buf, s[:size]...)

		case 'z':
			s := L.CheckString(ps.arg)
			ps.arg++
			buf = append(buf, s...)
			buf = append(buf, 0)

		case 's':
			size := ps.getNum(8)
			s := L.CheckString(ps.arg)
			ps.arg++
			buf = appendUintN(buf, uint64(len(s)), size, ps.byteOrder)
			buf = append(buf, s...)

		case 'x':
			buf = append(buf, 0)

		case 'X':
			// alignment only, handled by Xop

		default:
			L.RaiseError("invalid format option '%c'", c)
		}
	}

	L.Push(LString(buf))
	return 1
}

func strUnpack(L *LState) int {
	fmtStr := L.CheckString(1)
	data := L.CheckString(2)
	pos := L.OptInt(3, 1) - 1

	ps := &packState{
		fmt:       fmtStr,
		pos:       0,
		byteOrder: nativeByteOrder(),
		maxAlign:  1,
	}

	results := 0

	for {
		c, ok := ps.next()
		if !ok {
			break
		}

		switch c {
		case '<':
			ps.byteOrder = binary.LittleEndian
		case '>':
			ps.byteOrder = binary.BigEndian
		case '=':
			ps.byteOrder = nativeByteOrder()
		case '!':
			ps.maxAlign = ps.getNum(maxIntSize())

		case 'b':
			if pos >= len(data) {
				L.RaiseError("data string too short")
			}
			L.Push(LInteger(int8(data[pos])))
			pos++
			results++

		case 'B':
			if pos >= len(data) {
				L.RaiseError("data string too short")
			}
			L.Push(LInteger(data[pos]))
			pos++
			results++

		case 'h':
			if pos+2 > len(data) {
				L.RaiseError("data string too short")
			}
			v := int16(ps.byteOrder.Uint16([]byte(data[pos:])))
			L.Push(LInteger(v))
			pos += 2
			results++

		case 'H':
			if pos+2 > len(data) {
				L.RaiseError("data string too short")
			}
			v := ps.byteOrder.Uint16([]byte(data[pos:]))
			L.Push(LInteger(v))
			pos += 2
			results++

		case 'l', 'j':
			if pos+8 > len(data) {
				L.RaiseError("data string too short")
			}
			v := int64(ps.byteOrder.Uint64([]byte(data[pos:])))
			L.Push(LInteger(v))
			pos += 8
			results++

		case 'L', 'J', 'T':
			if pos+8 > len(data) {
				L.RaiseError("data string too short")
			}
			v := ps.byteOrder.Uint64([]byte(data[pos:]))
			L.Push(LInteger(int64(v)))
			pos += 8
			results++

		case 'i':
			size := ps.getNum(4)
			if pos+size > len(data) {
				L.RaiseError("data string too short")
			}
			v := readIntN([]byte(data[pos:]), size, ps.byteOrder)
			L.Push(LInteger(v))
			pos += size
			results++

		case 'I':
			size := ps.getNum(4)
			if pos+size > len(data) {
				L.RaiseError("data string too short")
			}
			v := readUintN([]byte(data[pos:]), size, ps.byteOrder)
			L.Push(LInteger(int64(v)))
			pos += size
			results++

		case 'f':
			if pos+4 > len(data) {
				L.RaiseError("data string too short")
			}
			bits := ps.byteOrder.Uint32([]byte(data[pos:]))
			L.Push(LNumber(math.Float32frombits(bits)))
			pos += 4
			results++

		case 'd', 'n':
			if pos+8 > len(data) {
				L.RaiseError("data string too short")
			}
			bits := ps.byteOrder.Uint64([]byte(data[pos:]))
			L.Push(LNumber(math.Float64frombits(bits)))
			pos += 8
			results++

		case 'c':
			size := ps.getNum(0)
			if pos+size > len(data) {
				L.RaiseError("data string too short")
			}
			L.Push(LString(data[pos : pos+size]))
			pos += size
			results++

		case 'z':
			end := pos
			for end < len(data) && data[end] != 0 {
				end++
			}
			if end >= len(data) {
				L.RaiseError("unfinished string for format 'z'")
			}
			L.Push(LString(data[pos:end]))
			pos = end + 1
			results++

		case 's':
			size := ps.getNum(8)
			if pos+size > len(data) {
				L.RaiseError("data string too short")
			}
			strLen := int(readUintN([]byte(data[pos:]), size, ps.byteOrder))
			pos += size
			if pos+strLen > len(data) {
				L.RaiseError("data string too short")
			}
			L.Push(LString(data[pos : pos+strLen]))
			pos += strLen
			results++

		case 'x':
			pos++

		case 'X':
			// alignment only

		default:
			L.RaiseError("invalid format option '%c'", c)
		}
	}

	L.Push(LInteger(pos + 1))
	return results + 1
}

func strPacksize(L *LState) int {
	fmtStr := L.CheckString(1)
	ps := &packState{
		fmt:       fmtStr,
		pos:       0,
		byteOrder: nativeByteOrder(),
		maxAlign:  1,
	}

	size := 0

	for {
		c, ok := ps.next()
		if !ok {
			break
		}

		switch c {
		case '<', '>', '=':
			// endianness, no size
		case '!':
			ps.getNum(maxIntSize())
		case 'b', 'B':
			size++
		case 'h', 'H':
			size += 2
		case 'l', 'L', 'j', 'J', 'T':
			size += 8
		case 'i', 'I':
			size += ps.getNum(4)
		case 'f':
			size += 4
		case 'd', 'n':
			size += 8
		case 'c':
			size += ps.getNum(0)
		case 'x':
			size++
		case 'X':
			// alignment
		case 'z', 's':
			L.RaiseError("variable-length format")
		default:
			L.RaiseError("invalid format option '%c'", c)
		}
	}

	L.Push(LInteger(size))
	return 1
}

func nativeByteOrder() binary.ByteOrder {
	return binary.LittleEndian
}

func maxIntSize() int {
	return 8
}

func appendIntN(buf []byte, v int64, n int, order binary.ByteOrder) []byte {
	b := make([]byte, 8)
	order.PutUint64(b, uint64(v))
	if order == binary.BigEndian {
		return append(buf, b[8-n:]...)
	}
	return append(buf, b[:n]...)
}

func appendUintN(buf []byte, v uint64, n int, order binary.ByteOrder) []byte {
	b := make([]byte, 8)
	order.PutUint64(b, v)
	if order == binary.BigEndian {
		return append(buf, b[8-n:]...)
	}
	return append(buf, b[:n]...)
}

func readIntN(b []byte, n int, order binary.ByteOrder) int64 {
	var buf [8]byte
	if order == binary.BigEndian {
		if b[0]&0x80 != 0 {
			for i := range buf {
				buf[i] = 0xff
			}
		}
		copy(buf[8-n:], b[:n])
	} else {
		copy(buf[:n], b[:n])
		if b[n-1]&0x80 != 0 {
			for i := n; i < 8; i++ {
				buf[i] = 0xff
			}
		}
	}
	return int64(order.Uint64(buf[:]))
}

func readUintN(b []byte, n int, order binary.ByteOrder) uint64 {
	var buf [8]byte
	if order == binary.BigEndian {
		copy(buf[8-n:], b[:n])
	} else {
		copy(buf[:n], b[:n])
	}
	return order.Uint64(buf[:])
}

//
