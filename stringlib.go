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
	gmatch := LGoFunc(strGmatch)
	mod.RawSetString("gmatch", gmatch)
	mod.RawSetString("gfind", gmatch)
	mod.RawSetString("__index", mod)
	L.G.builtinMts[int(LTString)] = mod
	L.Push(mod)
	return 1
}

// stringPosition resolves negative byte positions before clipping. Keep the
// Lua integer width until a position is known to fit the source string.
func stringPosition(pos, size LInteger) LInteger {
	if pos < 0 {
		return pos + size + 1
	}
	return pos
}

func stringSearchOffset(L *LState, size int) (int, bool) {
	if L.Get(3) == LNil {
		return 0, true
	}
	start := max(stringPosition(checkInteger(L, 3), LInteger(size)), 1)
	// An empty match is possible one byte past the last character.
	if start-1 > LInteger(size) {
		return 0, false
	}
	return int(start - 1), true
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
	start = max(stringPosition(start, n), 1)
	end = min(stringPosition(end, n), n)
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
	init, ok := stringSearchOffset(L, len(str))
	if !ok {
		L.Push(LNil)
		return 1
	}
	plain := LVAsBool(L.Get(4))
	if plain || pattern == "" {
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
		restore := L.blockCallbackYields()
		defer restore()
		L.Push(LString(strGsubTable(L, str, lv, mds)))
	case *LFunction, LGoFunc:
		restore := L.blockCallbackYields()
		defer restore()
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
	str       string
	nextMatch func() (*pm.MatchData, error)
}

func (md *strMatchData) next(L *LState) int {
	if md.nextMatch == nil {
		return 0
	}
	str := md.str
	match, err := md.nextMatch()
	if match == nil || match.Capture(1) == len(str) {
		md.nextMatch = nil
		md.str = ""
	}
	if err != nil {
		L.RaiseError(err.Error())
	}
	if match == nil {
		return 0
	}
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
	offset, ok := stringSearchOffset(L, len(str))
	if !ok {
		L.Push(L.NewFunction(func(*LState) int { return 0 }))
		return 1
	}
	// Unlike find and match, gmatch treats an initial caret literally.
	if strings.HasPrefix(pattern, "^") {
		pattern = "%" + pattern
	}
	nextMatch, err := pm.NewIterator(pattern, unsafeFastStringToReadOnlyBytes(str), offset)
	if err != nil {
		L.RaiseError(err.Error())
	}
	md := &strMatchData{str: str, nextMatch: nextMatch}
	L.Push(L.NewFunction(md.next))
	return 1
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
	offset, ok := stringSearchOffset(L, len(str))
	if !ok {
		L.Push(LNil)
		return 1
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
	size := LInteger(len(str))
	start := max(stringPosition(checkInteger(L, 2), size), 1)
	end := size
	if L.Get(3) != LNil {
		end = min(stringPosition(checkInteger(L, 3), size), size)
	}
	if start > end {
		L.Push(emptyLString)
	} else {
		// Clone so the result owns its bytes; a raw slice would keep the
		// entire source string's backing array alive for the substring's lifetime.
		L.Push(LString(strings.Clone(str[start-1 : end])))
	}
	return 1
}

func strUpper(L *LState) int {
	str := L.CheckString(1)
	L.Push(LString(strings.ToUpper(str)))
	return 1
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

func (ps *packState) getNum(L *LState, def int) int {
	if ps.pos >= len(ps.fmt) {
		return def
	}
	if ps.fmt[ps.pos] < '0' || ps.fmt[ps.pos] > '9' {
		return def
	}
	n := 0
	for ps.pos < len(ps.fmt) && ps.fmt[ps.pos] >= '0' && ps.fmt[ps.pos] <= '9' {
		digit := int(ps.fmt[ps.pos] - '0')
		if n > (math.MaxInt-digit)/10 {
			L.RaiseError("format size too large")
		}
		n = n*10 + digit
		ps.pos++
	}
	return n
}

// integerField is shared by pack, unpack and packsize. Lua permits
// integer fields up to 16 bytes even with a 64-bit lua_Integer.
func (ps *packState) integerField(L *LState, code byte) (size int, signed bool) {
	switch code {
	case 'b', 'B':
		return 1, code == 'b'
	case 'h', 'H':
		return 2, code == 'h'
	case 'l', 'L', 'j', 'J', 'T':
		return 8, code == 'l' || code == 'j'
	}
	size = ps.getNum(L, 4)
	if size < 1 || size > 16 {
		L.RaiseError("integral size (%d) out of limits [1,16]", size)
	}
	return size, code == 'i'
}

func (ps *packState) packInteger(L *LState, buf []byte, code byte) []byte {
	size, signed := ps.integerField(L, code)
	v := checkInteger(L, ps.arg)
	if size < 8 {
		bits := size * 8
		if signed {
			bound := LInteger(1) << (bits - 1)
			if v < -bound || v >= bound {
				L.ArgError(ps.arg, "integer overflow")
			}
		} else if uint64(v) >= uint64(1)<<bits {
			L.ArgError(ps.arg, "unsigned overflow")
		}
	}
	ps.arg++
	if size == 1 {
		return append(buf, byte(v))
	}
	var field [16]byte
	if signed && v < 0 && size > 8 {
		for i := range field {
			field[i] = 0xff
		}
	}
	if ps.byteOrder == binary.BigEndian {
		binary.BigEndian.PutUint64(field[8:], uint64(v))
		return append(buf, field[16-size:]...)
	}
	binary.LittleEndian.PutUint64(field[:8], uint64(v))
	return append(buf, field[:size]...)
}

func (ps *packState) unpackInteger(L *LState, data string, pos int, code byte) int {
	size, signed := ps.integerField(L, code)
	if pos < 0 || pos > len(data)-size {
		L.RaiseError("data string too short")
	}
	field := data[pos : pos+size]
	var extra string
	if size > 8 {
		if ps.byteOrder == binary.BigEndian {
			extra, field = field[:size-8], field[size-8:]
		} else {
			field, extra = field[:8], field[8:]
		}
	}
	v := int64(readUintN(field, ps.byteOrder))
	if signed && len(field) < 8 {
		shift := uint(8 * (8 - len(field)))
		v = v << shift >> shift
	}
	var extension byte
	if signed && v < 0 {
		extension = 0xff
	}
	for i := 0; i < len(extra); i++ {
		if extra[i] != extension {
			L.RaiseError("%d-byte integer does not fit into Lua Integer", size)
		}
	}
	L.Push(LInteger(v))
	return pos + size
}

// Lua allows length fields from one to sixteen bytes, including zero extension.
func (ps *packState) stringLengthSize(L *LState) int {
	size := ps.getNum(L, 8)
	if size < 1 || size > 16 {
		L.RaiseError("invalid string length prefix size")
	}
	return size
}

// padding uses the byte offset in the entire string. X consumes the following
// field descriptor for alignment, but never reads or writes its value.
func (ps *packState) padding(L *LState, code byte, offset int) int {
	if code == '!' {
		ps.maxAlign = ps.getNum(L, maxIntSize())
		if ps.maxAlign < 1 || ps.maxAlign > 16 {
			L.RaiseError("integral size (%d) out of limits [1,16]", ps.maxAlign)
		}
		return 0
	}
	if code != 'X' && ps.maxAlign == 1 {
		return 0
	}

	// Peek at an ordinary field's width without advancing its argument parser.
	field := *ps
	alignOnly := code == 'X'
	if alignOnly {
		if field.pos == len(field.fmt) {
			L.RaiseError("invalid next option for option 'X'")
		}
		code = field.fmt[field.pos]
		field.pos++
	}
	var width int
	switch code {
	case 'b', 'B', 'h', 'H', 'l', 'L', 'j', 'J', 'T', 'i', 'I':
		width, _ = field.integerField(L, code)
	case 'f':
		width = 4
	case 'd', 'n':
		width = 8
	case 's':
		width = field.stringLengthSize(L)
	case 'x':
		width = 1
	default:
		if alignOnly {
			L.RaiseError("invalid next option for option 'X'")
		}
		return 0
	}
	if alignOnly {
		ps.pos = field.pos
	}
	align := min(width, ps.maxAlign)
	if align&(align-1) != 0 {
		L.RaiseError("format asks for alignment not power of 2")
	}
	return (-offset) & (align - 1)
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
		if n := ps.padding(L, c, len(buf)); n > 0 {
			buf = append(buf, make([]byte, n)...)
		}

		switch c {
		case '<':
			ps.byteOrder = binary.LittleEndian
		case '>':
			ps.byteOrder = binary.BigEndian
		case '=':
			ps.byteOrder = nativeByteOrder()
		case '!', 'X':
			// Handled by padding.

		case 'b', 'B', 'h', 'H', 'l', 'L', 'j', 'J', 'T', 'i', 'I':
			buf = ps.packInteger(L, buf, c)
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
			size := ps.getNum(L, 0)
			s := L.CheckString(ps.arg)
			if len(s) > size {
				L.ArgError(ps.arg, "string longer than given size")
			}
			ps.arg++
			if len(s) < size {
				s = s + strings.Repeat("\x00", size-len(s))
			}
			buf = append(buf, s[:size]...)

		case 'z':
			s := L.CheckString(ps.arg)
			if strings.IndexByte(s, 0) >= 0 {
				L.ArgError(ps.arg, "string contains zeros")
			}
			ps.arg++
			buf = append(buf, s...)
			buf = append(buf, 0)

		case 's':
			size := ps.stringLengthSize(L)
			s := L.CheckString(ps.arg)
			if size < 8 && uint64(len(s)) >= uint64(1)<<(8*size) {
				L.ArgError(ps.arg, "string length does not fit in given size")
			}
			ps.arg++
			var prefix [16]byte
			if ps.byteOrder == binary.BigEndian {
				binary.BigEndian.PutUint64(prefix[8:], uint64(len(s)))
				buf = append(buf, prefix[len(prefix)-size:]...)
			} else {
				binary.LittleEndian.PutUint64(prefix[:8], uint64(len(s)))
				buf = append(buf, prefix[:size]...)
			}
			buf = append(buf, s...)

		case 'x':
			buf = append(buf, 0)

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
	start := L.OptInt(3, 1)
	if start < 0 {
		start += len(data) + 1
	}
	pos := max(1, start) - 1
	if pos > len(data) {
		L.ArgError(3, "initial position out of string")
	}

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
		pad := ps.padding(L, c, pos)
		if pad > len(data)-pos {
			L.RaiseError("data string too short")
		}
		pos += pad

		switch c {
		case '<':
			ps.byteOrder = binary.LittleEndian
		case '>':
			ps.byteOrder = binary.BigEndian
		case '=':
			ps.byteOrder = nativeByteOrder()
		case '!', 'X':
			// Handled by padding.

		case 'b', 'B', 'h', 'H', 'l', 'L', 'j', 'J', 'T', 'i', 'I':
			pos = ps.unpackInteger(L, data, pos, c)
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
			size := ps.getNum(L, 0)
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
			size := ps.stringLengthSize(L)
			if pos < 0 || pos > len(data)-size {
				L.RaiseError("data string too short")
			}
			prefix := data[pos : pos+size]
			pos += size
			// Discard zero extension before converting to the host integer width.
			if ps.byteOrder == binary.BigEndian {
				prefix = strings.TrimLeft(prefix, "\x00")
			} else {
				prefix = strings.TrimRight(prefix, "\x00")
			}
			if len(prefix) > 8 {
				L.RaiseError("string length does not fit in an integer")
			}
			length := readUintN(prefix, ps.byteOrder)
			if length > uint64(len(data)-pos) {
				L.RaiseError("data string too short")
			}
			L.Push(LString(data[pos : pos+int(length)]))
			pos += int(length)
			results++

		case 'x':
			if pos == len(data) {
				L.RaiseError("data string too short")
			}
			pos++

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
		size += ps.padding(L, c, size)

		switch c {
		case '<', '>', '=':
			// endianness, no size
		case '!', 'X':
			// Handled by padding.
		case 'b', 'B', 'h', 'H', 'l', 'L', 'j', 'J', 'T', 'i', 'I':
			width, _ := ps.integerField(L, c)
			size += width
		case 'f':
			size += 4
		case 'd', 'n':
			size += 8
		case 'c':
			size += ps.getNum(L, 0)
		case 'x':
			size++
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

func readUintN(field string, order binary.ByteOrder) uint64 {
	if len(field) == 1 {
		return uint64(field[0])
	}
	var buf [8]byte
	if order == binary.BigEndian {
		copy(buf[8-len(field):], field)
		return binary.BigEndian.Uint64(buf[:])
	}
	copy(buf[:], field)
	return binary.LittleEndian.Uint64(buf[:])
}

//
