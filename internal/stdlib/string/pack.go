package string

// string.pack / string.packsize / string.unpack — a verbatim port of the
// lstrlib.c binary packing core (lstrlib.c:1382-1826, STD-002 commit D).
//
// The golden battery is t03.lua (231 lines: the original 60-line probe set
// plus the appended supp A-M sections), captured from the official Lua 5.4.9
// reference build on 2026-12-16 (golden t03h.out, md5
// 132de330689e5ccae2b5e4ad00655710, 212 lines, pure ASCII after the
// 300->40000 probe fix). Every expectation encoded in pack_test.go and the
// s03 e2e entry was captured FIRST; the implementation was matched to them,
// never the reverse.
//
// Platform facts (sizeof(long) for 'l'/'L', sizeof(size_t) for 'T' and the
// 's' default, the bare '!' default alignment, the native endianness of the
// initheader/'=' option) come from internal/platform under the ADR-0009
// build-tag isolation; the C data-model constants that are uniform across the
// whole matrix (sizeof(int)=4, sizeof(short)=2, sizeof(float)=4,
// lua_Integer=long long=8, lua_Number=double=8) live here.
//
// The nil mark (lstrlib.c:1607) is load-bearing beyond the official's
// luaL_Buffer plumbing: it is the slot a MISSING pack argument resolves to,
// and a real nil slot below top renders "got nil" through the isvalid
// probe (lapi.c:46) where packsize/unpack — which push no mark — render
// "got no value" for the same missing index (probes pn1/pn2 against the
// official: pack("i1") -> "number expected, got nil"; unpack("i1") ->
// "string expected, got no value"). The mark is therefore pushed and popped
// exactly as the official does.

import (
	"encoding/binary"
	"math"
	"strings"

	"github.com/huism/golua54/internal/platform"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

const (
	// packPadByte is LUAL_PACKPADBYTE (lstrlib.c:1389-1392).
	packPadByte = 0x00
	// maxIntSize is MAXINTSIZE, the integral-size limit (lstrlib.c:1395).
	maxIntSize = 16
	// nb is NB = CHAR_BIT (lstrlib.c:1398); mc is MC, the one-byte mask
	// (lstrlib.c:1401).
	nb = 8
	mc = 0xFF
	// szInt is SZINT = sizeof(lua_Integer) (lstrlib.c:1404). The default
	// configuration types lua_Integer as long long (luaconf.h:118/551,
	// LUA_INT_DEFAULT = LUA_INT_LONGLONG), so this is 8 on every platform —
	// including the Windows LLP64 and 32-bit targets where 'long' is 4.
	szInt = 8
	// intSize is sizeof(int): the 'i'/'I' default width (lstrlib.c:1505-1506).
	// C int is 32-bit on every golua54 target.
	intSize = 4
	// numGuard is the getnum accumulation guard ((int)MAXSIZE - 9)/10
	// (lstrlib.c:1455) = 214748363. Numerals whose accumulation passes the
	// guard stop one digit early, and the official messages show the
	// truncated accumulation (golden t03: "i9999999999" -> "integral size
	// (999999999)"; "i2147483638" -> "(2147483638)").
	numGuard = (maxSize - 9) / 10
)

// kOption mirrors the C enum KOption (lstrlib.c:1427-1439) in declaration
// order.
type kOption int

const (
	kInt       kOption = iota /* signed integers */
	kUint                     /* unsigned integers */
	kFloat                    /* single-precision floats */
	kNumber                   /* Lua "native" floats */
	kDouble                   /* double-precision floats */
	kChar                     /* fixed-length strings */
	kString                   /* length-prefixed strings */
	kZstr                     /* zero-terminated strings */
	kPadding                  /* 'x' pad byte */
	kPaddAlign                /* 'X' alignment padding */
	kNop                      /* configuration options and spaces */
)

// packHeader mirrors the C Header (lstrlib.c:1417-1421). The official Header
// carries only L (for luaL_error/argerror through the stack); golua54's
// argError takes the registered name explicitly (the funcName NULL-arm
// fallback, library.go), so the header carries fname too.
type packHeader struct {
	L        *runtime.State
	fname    string // registered name: "pack" / "packsize" / "unpack"
	isLittle bool   // C: islittle
	maxAlign int    // C: maxalign — 1 until '!' raises it (initheader)
}

// initHeader mirrors initheader (lstrlib.c:1477-1481): the default endianness
// is the native probe and the default maximum alignment is 1 — no alignment
// padding ever happens without an explicit '!' (golden t03: #pack("i1i4") ==
// 5; pack("i1Xi2", 1, 2) == "\1").
func initHeader(L *runtime.State, fname string) packHeader {
	return packHeader{
		L:        L,
		fname:    fname,
		isLittle: platform.NativeLittleEndian,
		maxAlign: 1,
	}
}

// packCursor scans the format string — the C 'const char **fmt' cursor. Lua
// strings carry embedded NULs and the C parser treats the first NUL as the
// end of the format (golden t03: unpack("i1\0i1", ...) yields one i1), so
// done() covers both the end-of-string and a NUL byte.
type packCursor struct {
	s string
	i int
}

// done reports whether the cursor sits at the format terminator (C: *fmt ==
// '\0', which for a NUL-terminated buffer also covers the end).
func (c *packCursor) done() bool { return c.i >= len(c.s) || c.s[c.i] == 0 }

// hasDigit reports whether the next byte is a decimal digit (C: digit(**fmt),
// lstrlib.c:1446).
func (c *packCursor) hasDigit() bool {
	return c.i < len(c.s) && c.s[c.i] >= '0' && c.s[c.i] <= '9'
}

// next consumes and returns the next byte (C: *((*fmt)++)). Callers guarantee
// the cursor is not done.
func (c *packCursor) next() byte {
	b := c.s[c.i]
	c.i++
	return b
}

// getNum mirrors getnum (lstrlib.c:1448-1458): read a decimal numeral or
// return df when the next byte is not a digit. The do-while consumes at least
// one digit; the accumulation guard ((MAXSIZE-9)/10) stops very long numerals
// early — the official error messages show the truncated accumulation, and
// the guard is what keeps the C int accumulation overflow-free (mirrored
// here; Go ints are wider, the guard value is what matters).
func getNum(c *packCursor, df int) int {
	if !c.hasDigit() {
		return df
	}
	a := 0
	for {
		a = a*10 + int(c.next()-'0')
		if !c.hasDigit() || a > numGuard {
			break
		}
	}
	return a
}

// getNumLimit mirrors getnumlimit (lstrlib.c:1465-1471): getnum plus the
// [1, MAXINTSIZE] range check, raised through luaL_error (libError — the
// "integral size (%d) out of limits [1,16]" decoration follows the official
// two-channel rule).
func getNumLimit(L *runtime.State, c *packCursor, df int) (int, error) {
	sz := getNum(c, df)
	if sz > maxIntSize || sz <= 0 {
		return 0, libError(L, "integral size (%d) out of limits [1,%d]", sz, maxIntSize)
	}
	return sz, nil
}

// getOption mirrors getoption (lstrlib.c:1487-1528): read and classify the
// next option, filling its size. Only 'i', 'I', 's', '!' and 'c' read
// numerals; the state options '<', '>', '=', '!', ' ' consume no argument
// (they return Knop).
func getOption(h *packHeader, c *packCursor) (kOption, int, error) {
	if c.done() {
		// Unreachable through the C call sites (the loops and the 'X' branch
		// check the terminator first); the C read of the terminator would
		// fall into the default arm, mirrored here defensively.
		return 0, 0, libError(h.L, "invalid format option '%c'", 0)
	}
	opt := c.next()
	size := 0 // C: *size = 0 default
	switch opt {
	case 'b':
		size = 1 // sizeof(char)
		return kInt, size, nil
	case 'B':
		size = 1 // sizeof(char)
		return kUint, size, nil
	case 'h':
		size = 2 // sizeof(short)
		return kInt, size, nil
	case 'H':
		size = 2 // sizeof(short)
		return kUint, size, nil
	case 'l':
		size = platform.SizeLong // sizeof(long) — 4 on Windows LLP64
		return kInt, size, nil
	case 'L':
		size = platform.SizeLong // sizeof(long)
		return kUint, size, nil
	case 'j':
		size = szInt // sizeof(lua_Integer) — long long everywhere
		return kInt, size, nil
	case 'J':
		size = szInt // sizeof(lua_Integer)
		return kUint, size, nil
	case 'T':
		size = platform.SizeSizeT // sizeof(size_t)
		return kUint, size, nil
	case 'f':
		size = 4 // sizeof(float)
		return kFloat, size, nil
	case 'n':
		size = 8 // sizeof(lua_Number) — double
		return kNumber, size, nil
	case 'd':
		size = 8 // sizeof(double)
		return kDouble, size, nil
	case 'i':
		sz, err := getNumLimit(h.L, c, intSize) // default sizeof(int)
		if err != nil {
			return 0, 0, err
		}
		return kInt, sz, nil
	case 'I':
		sz, err := getNumLimit(h.L, c, intSize) // default sizeof(int)
		if err != nil {
			return 0, 0, err
		}
		return kUint, sz, nil
	case 's':
		sz, err := getNumLimit(h.L, c, platform.SizeSizeT) // default sizeof(size_t)
		if err != nil {
			return 0, 0, err
		}
		return kString, sz, nil
	case 'c':
		// Bare getnum: 'c' sizes are NOT range-checked (golden t03:
		// packsize("c999999999") == 999999999; "c0" is legal).
		sz := getNum(c, -1)
		if sz == -1 {
			return 0, 0, libError(h.L, "missing size for format option 'c'")
		}
		return kChar, sz, nil
	case 'z':
		return kZstr, 0, nil // size stays 0; zstr is variable-length
	case 'x':
		return kPadding, 1, nil // numerals are NOT read ("x3" packs one byte)
	case 'X':
		return kPaddAlign, 0, nil
	case ' ':
		// Knop: space, no size, no argument consumed.
	case '<':
		h.isLittle = true
	case '>':
		h.isLittle = false
	case '=':
		h.isLittle = platform.NativeLittleEndian
	case '!':
		{
			// The bare '!' default is offsetof(struct cD, u) — the LUAI_MAXALIGN
			// union alignment (luaconf.h:782), 8 on every matrix target
			// (platform.MaxAlignDefault).
			sz, err := getNumLimit(h.L, c, platform.MaxAlignDefault)
			if err != nil {
				return 0, 0, err
			}
			h.maxAlign = sz
		}
	default:
		return 0, 0, libError(h.L, "invalid format option '%c'", opt)
	}
	return kNop, 0, nil
}

// getDetails mirrors getdetails (lstrlib.c:1540-1558): read, classify, and
// fill the other details about the next option — 'psize' gets the option's
// size, 'ntoalign' its alignment padding. The 'X' option takes its alignment
// from the FOLLOWING option, which the nested getoption CONSUMES (it is not
// packed); the nested call may itself raise ("missing size for format option
// 'c'" fires before the Kchar rejection — golden t03.lua:51 "i1Xc").
func getDetails(h *packHeader, totalsize int, c *packCursor) (kOption, int, int, error) {
	opt, size, err := getOption(h, c)
	if err != nil {
		return 0, 0, 0, err
	}
	align := size // usually, alignment follows size
	if opt == kPaddAlign {
		if c.done() {
			return 0, 0, 0, argError(h.L, 1, h.fname, "invalid next option for option 'X'")
		}
		next, nextSize, err := getOption(h, c)
		if err != nil {
			return 0, 0, 0, err
		}
		align = nextSize
		if next == kChar || align == 0 {
			return 0, 0, 0, argError(h.L, 1, h.fname, "invalid next option for option 'X'")
		}
	}
	if align <= 1 || opt == kChar {
		return opt, size, 0, nil // need no alignment?
	}
	if align > h.maxAlign {
		align = h.maxAlign // enforce maximum alignment
	}
	if align&(align-1) != 0 {
		return 0, 0, 0, argError(h.L, 1, h.fname, "format asks for alignment not power of 2")
	}
	ntoalign := (align - (totalsize & (align - 1))) & (align - 1)
	return opt, size, ntoalign, nil
}

// packInt mirrors packint (lstrlib.c:1567-1581): write n in 'size' bytes at
// out[start:] in 'islittle' order, correcting the extra sign-extension bytes
// when size exceeds sizeof(lua_Integer) (the shift loop zeroes them; a
// negative value needs them 0xFF — golden t03: pack("<i9", -1) == 9x 0xff).
func packInt(out []byte, n uint64, isLittle bool, size int, neg bool) []byte {
	start := len(out)
	out = append(out, make([]byte, size)...)
	for i := range size {
		idx := i
		if !isLittle {
			idx = size - 1 - i
		}
		out[start+idx] = byte(n)
		n >>= nb
	}
	if neg && size > szInt {
		for i := szInt; i < size; i++ {
			idx := i
			if !isLittle {
				idx = size - 1 - i
			}
			out[start+idx] = mc
		}
	}
	return out
}

// unpackInt mirrors unpackint (lstrlib.c:1727-1750): read 'size' bytes at
// data[pos:] in 'islittle' order. Sizes below sizeof(lua_Integer) sign-
// extend when signed; sizes above it check the unread bytes — unsigned (or
// non-negative signed) values need them zero, negative signed values need
// them 0xFF, else the bare luaL_error "<n>-byte integer does not fit into
// Lua Integer" (golden t03: i9/I9/i16 corruptions).
func unpackInt(L *runtime.State, data string, pos int, isLittle bool, size int, isSigned bool) (int64, error) {
	var res uint64
	limit := min(size, szInt) // C: limit = min(size, SZINT)
	for i := limit - 1; i >= 0; i-- {
		res <<= nb
		idx := i
		if !isLittle {
			idx = size - 1 - i
		}
		res |= uint64(data[pos+idx])
	}
	if size < szInt {
		if isSigned {
			mask := uint64(1) << (uint(size*nb) - 1)
			res = (res ^ mask) - mask // sign extension
		}
	} else if size > szInt {
		// mask = (!issigned || (lua_Integer)res >= 0) ? 0 : MC
		var mask byte
		if isSigned && int64(res) < 0 {
			mask = mc
		}
		for i := limit; i < size; i++ {
			idx := i
			if !isLittle {
				idx = size - 1 - i
			}
			if data[pos+idx] != mask {
				return 0, libError(L, "%d-byte integer does not fit into Lua Integer", size)
			}
		}
	}
	return int64(res), nil
}

// putFloat32 / putFloat64 / float32From / float64From stand in for
// copywithendian (lstrlib.c:1588-1597): the C helper memcpy's the native
// layout and reverses on mismatch, which nets out to "bytes ordered by
// islittle" on ANY host (the native branch is an optimization only). Go
// cannot take (char*)&f without unsafe (ADR-0002), so the bits travel
// through math.Float32bits/Float64bits + encoding/binary — bit-identical,
// including NaN payloads (golden t03: pack("f", 0/0) == "0000c0ff",
// pack("n", 0/0) == "000000000000f8ff" — the x86 real-indefinite NaN with
// the sign bit set; the official's runtime division produces the same bits
// golua54's hardware division does).

func putFloat32(out []byte, f float32, isLittle bool) []byte {
	var b [4]byte
	bits := math.Float32bits(f)
	if isLittle {
		binary.LittleEndian.PutUint32(b[:], bits)
	} else {
		binary.BigEndian.PutUint32(b[:], bits)
	}
	return append(out, b[:]...)
}

func putFloat64(out []byte, f float64, isLittle bool) []byte {
	var b [8]byte
	bits := math.Float64bits(f)
	if isLittle {
		binary.LittleEndian.PutUint64(b[:], bits)
	} else {
		binary.BigEndian.PutUint64(b[:], bits)
	}
	return append(out, b[:]...)
}

func float32From(data string, pos int, isLittle bool) float32 {
	var b [4]byte
	copy(b[:], data[pos:pos+4])
	if isLittle {
		return math.Float32frombits(binary.LittleEndian.Uint32(b[:]))
	}
	return math.Float32frombits(binary.BigEndian.Uint32(b[:]))
}

func float64From(data string, pos int, isLittle bool) float64 {
	var b [8]byte
	copy(b[:], data[pos:pos+8])
	if isLittle {
		return math.Float64frombits(binary.LittleEndian.Uint64(b[:]))
	}
	return math.Float64frombits(binary.BigEndian.Uint64(b[:]))
}

// PackNative mirrors str_pack (lstrlib.c:1600-1696).
func PackNative(L *runtime.State) (int, error) {
	const fname = "pack"
	fmtStr, err := checkString(L, 1, fname) // format string
	if err != nil {
		return 0, err
	}
	// The nil mark (lstrlib.c:1607): the official's luaL_Buffer separator
	// between the arguments and the result buffer. golua54 builds the bytes
	// off-stack, so the mark has no buffering role — but it is observable:
	// a missing pack argument resolves to the mark slot, a real nil below
	// top, and renders "got nil" (probes pn1/pn2: pack("i1") -> "number
	// expected, got nil"; pack("c1") -> "string expected, got nil"), where
	// packsize/unpack — which push no mark — render "got no value" for the
	// same missing index.
	if err := L.Push(value.Nil()); err != nil {
		return 0, err
	}
	h := initHeader(L, fname)
	c := packCursor{s: fmtStr}
	var out []byte    // the result buffer (C: luaL_Buffer b)
	arg := 1          // current argument to pack
	var totalsize int // accumulated as in C; str_pack itself never reads it
	for !c.done() {
		opt, size, ntoalign, err := getDetails(&h, totalsize, &c)
		if err != nil {
			return 0, err
		}
		totalsize += ntoalign + size
		for range ntoalign {
			out = append(out, packPadByte) // fill alignment
		}
		arg++
		switch opt {
		case kInt: // signed integers
			n, err := checkInteger(L, arg, fname)
			if err != nil {
				return 0, err
			}
			if size < szInt { // need overflow check?
				lim := int64(1) << (uint(size*nb) - 1)
				if n < -lim || n >= lim {
					return 0, argError(L, arg, fname, "integer overflow")
				}
			}
			out = packInt(out, uint64(n), h.isLittle, size, n < 0)
		case kUint: // unsigned integers
			n, err := checkInteger(L, arg, fname)
			if err != nil {
				return 0, err
			}
			if size < szInt { // need overflow check?
				if uint64(n) >= uint64(1)<<(uint(size*nb)) {
					return 0, argError(L, arg, fname, "unsigned overflow")
				}
			}
			out = packInt(out, uint64(n), h.isLittle, size, false)
		case kFloat: // C float
			f64, err := checkNumber(L, arg, fname)
			if err != nil {
				return 0, err
			}
			out = putFloat32(out, float32(f64), h.isLittle)
		case kNumber, kDouble: // Lua float / C double — both 8-byte in golua54
			f, err := checkNumber(L, arg, fname)
			if err != nil {
				return 0, err
			}
			out = putFloat64(out, f, h.isLittle)
		case kChar: // fixed-size string
			s, err := checkString(L, arg, fname)
			if err != nil {
				return 0, err
			}
			if len(s) > size {
				return 0, argError(L, arg, fname, "string longer than given size")
			}
			out = append(out, s...)
			// STD-013: pad via ONE exact-size grow + in-place fill (C
			// mirror: the official buffer grows to the total via
			// luaL_Buffer — lstrlib.c str_pack Kchar). The per-byte append
			// chain reallocated geometrically and kept generations
			// GC-alive: measured 6.03×-field TotalAlloc / 2.06s / 4.19GB
			// peak for a ~1GB field vs official 0.77s / 978MB (CI-002 fuzz
			// replay finding).
			if pad := size - len(s); pad > 0 {
				need := len(out) + pad
				if cap(out) < need {
					grown := make([]byte, need)
					copy(grown, out)
					out = grown
				}
				out = out[:need]
				for i := len(out) - pad; i < len(out); i++ {
					out[i] = packPadByte
				}
			}
		case kString: // strings with length count
			s, err := checkString(L, arg, fname)
			if err != nil {
				return 0, err
			}
			// C: size >= (int)sizeof(size_t) || len < 1 << (size*NB) — the
			// short-circuit keeps the shift inside the safe range (golden
			// t03: s1 255 fits, 256 fails; s2 65535 fits, 65536 fails).
			if size < platform.SizeSizeT && uint64(len(s)) >= uint64(1)<<(uint(size*nb)) {
				return 0, argError(L, arg, fname, "string length does not fit in given size")
			}
			out = packInt(out, uint64(len(s)), h.isLittle, size, false) // pack length
			out = append(out, s...)
			totalsize += len(s)
		case kZstr: // zero-terminated string
			s, err := checkString(L, arg, fname)
			if err != nil {
				return 0, err
			}
			// C: strlen(s) == len — a string containing a NUL has a shorter
			// strlen than its Lua length ("string contains zeros").
			if strings.IndexByte(s, 0) >= 0 {
				return 0, argError(L, arg, fname, "string contains zeros")
			}
			out = append(out, s...)
			out = append(out, 0) // add zero at the end
			totalsize += len(s) + 1
		case kPadding:
			out = append(out, packPadByte)
			fallthrough
		case kPaddAlign, kNop:
			arg-- // undo increment
		}
	}
	// luaL_pushresult (lstrlib.c:1694): the buffer and its mark are consumed;
	// golua54 built the bytes off-stack, so drop the mark and push the result.
	// (SetTopUnfilled can only fail when growing — unreachable here since the
	// new top is below the current one — but the error is checked anyway.)
	if err := L.SetTopUnfilled(L.Top() - 1); err != nil {
		return 0, err
	}
	if err := L.Push(L.NewString(string(out))); err != nil { // GC-008
		return 0, err
	}
	return 1, nil
}

// PacksizeNative mirrors str_packsize (lstrlib.c:1699-1716).
func PacksizeNative(L *runtime.State) (int, error) {
	const fname = "packsize"
	fmtStr, err := checkString(L, 1, fname) // format string
	if err != nil {
		return 0, err
	}
	h := initHeader(L, fname)
	c := packCursor{s: fmtStr}
	var totalsize int // accumulate total size of result
	for !c.done() {
		opt, size, ntoalign, err := getDetails(&h, totalsize, &c)
		if err != nil {
			return 0, err
		}
		if opt == kString || opt == kZstr {
			return 0, argError(L, 1, fname, "variable-length format")
		}
		size += ntoalign // total space used by option
		// C: totalsize <= MAXSIZE - size (maxSize = INT_MAX on every target
		// with sizeof(size_t) >= sizeof(int), lstrlib.c:49-50; golden t03:
		// three c999999999 -> "format result too large").
		if totalsize > maxSize-size {
			return 0, argError(L, 1, fname, "format result too large")
		}
		totalsize += size
	}
	if err := L.Push(value.Int(int64(totalsize))); err != nil {
		return 0, err
	}
	return 1, nil
}

// UnpackNative mirrors str_unpack (lstrlib.c:1753-1824).
func UnpackNative(L *runtime.State) (int, error) {
	const fname = "unpack"
	fmtStr, err := checkString(L, 1, fname)
	if err != nil {
		return 0, err
	}
	data, err := checkString(L, 2, fname)
	if err != nil {
		return 0, err
	}
	posArg, err := optInteger(L, 3, 1, fname)
	if err != nil {
		return 0, err
	}
	// C: size_t pos = posrelatI(optinteger(3,1), ld) - 1 — posrelatI already
	// clips to [1, inf), so pos >= 0 here (golden t03: pos 0 -> first byte,
	// pos -4 -> clipped to 1).
	pos := posrelatI(posArg, len(data)) - 1
	if pos > len(data) {
		return 0, argError(L, 3, fname, "initial position out of string")
	}
	h := initHeader(L, fname)
	c := packCursor{s: fmtStr}
	n := 0 // number of results
	for !c.done() {
		opt, size, ntoalign, err := getDetails(&h, pos, &c)
		if err != nil {
			return 0, err
		}
		// C: (size_t)ntoalign + size <= ld - pos — on unpack the alignment
		// is relative to the CURRENT position, not the string start (golden
		// t03: unpack at pos 2 of "!b!4i8" succeeds: 2+8 <= 12-2).
		if ntoalign+size > len(data)-pos {
			return 0, argError(L, 2, fname, "data string too short")
		}
		pos += ntoalign // skip alignment
		// luaL_checkstack(L, 2, "too many results") (lauxlib.c:383-390): the
		// item + the next position must fit; beyond the thread's stack cap
		// (LUAI_MAXSTACK by default, SEC-001's MaxStackSlots when
		// configured) the official raises through luaL_error with the
		// "(too many results)" suffix (golden t03: 1000005 x "i1" ->
		// "stack overflow (too many results)"). growStack fails exactly
		// when top+space > cap, so the budget pre-check mirrors
		// lua_checkstack's failure condition.
		if L.Top()+2 > L.StackLimit() {
			return 0, libError(L, "stack overflow (%s)", "too many results")
		}
		if err := L.CheckStack(2); err != nil {
			return 0, err
		}
		n++
		switch opt {
		case kInt, kUint:
			res, err := unpackInt(L, data, pos, h.isLittle, size, opt == kInt)
			if err != nil {
				return 0, err
			}
			if err := L.Push(value.Int(res)); err != nil {
				return 0, err
			}
		case kFloat:
			// C: copywithendian into a float, then lua_pushnumber((lua_Number)f)
			// — the float widens to the double lua_Number exactly.
			if err := L.Push(value.Float(float64(float32From(data, pos, h.isLittle)))); err != nil {
				return 0, err
			}
		case kNumber, kDouble:
			if err := L.Push(value.Float(float64From(data, pos, h.isLittle))); err != nil {
				return 0, err
			}
		case kChar:
			if err := L.Push(L.NewString(data[pos : pos+size])); err != nil { // GC-008
				return 0, err
			}
		case kString:
			l, err := unpackInt(L, data, pos, h.isLittle, size, false)
			if err != nil {
				return 0, err
			}
			// C: size_t len = (size_t)unpackint(...); len <= ld - pos - size.
			// A negative lua_Integer becomes a huge size_t and fails the same
			// check; mirrored with the explicit negative arm.
			if l < 0 || l > int64(len(data)-pos-size) {
				return 0, argError(L, 2, fname, "data string too short")
			}
			if err := L.Push(L.NewString(data[pos+size : pos+size+int(l)])); err != nil { // GC-008
				return 0, err
			}
			pos += int(l) // skip string
		case kZstr:
			// C: strlen(data + pos) — the official string carries its
			// terminating NUL, so a missing NUL yields ld - pos and the
			// argcheck below fails ("unfinished string"); IndexByte over the
			// remainder is the same sentinel scan.
			l := len(data) - pos
			if i := strings.IndexByte(data[pos:], 0); i >= 0 {
				l = i
			}
			if pos+l >= len(data) {
				return 0, argError(L, 2, fname, "unfinished string for format 'z'")
			}
			if err := L.Push(L.NewString(data[pos : pos+l])); err != nil { // GC-008
				return 0, err
			}
			pos += l + 1 // skip string plus final '\0'
		case kPaddAlign, kPadding, kNop:
			n-- // undo increment
		}
		pos += size
	}
	if err := L.Push(value.Int(int64(pos) + 1)); err != nil { // next position
		return 0, err
	}
	return n + 1, nil
}
