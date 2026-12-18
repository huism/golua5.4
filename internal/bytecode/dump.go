// Binary chunk dump side (BC-001): the verbatim Go mirror of the official
// ldump.c writer primitives and chunk header (Lua 5.4.9). The full-proto
// serializer (dumpFunction and the luaU_dump entry) lands with BC-002.
//
// Empirical verification (2026-12-18): the official luac -o captures in
// testdata/bytecode/official/ decode byte-for-byte under the mirrored
// format — header constants, dumpSize base-128 encoding, dumpString
// framing, and the raw integer/float payloads all match the captures.

package bytecode

import (
	"encoding/binary"
	"math"
)

// Format constants — official ldump.h / lundump.h / llimits.h (Lua 5.4.9).
const (
	// Signature is LUA_SIGNATURE (lua.h:33) with the NUL terminator
	// stripped: dumpLiteral writes sizeof(s)-sizeof(char) bytes, so a
	// chunk on disk starts with these 4 bytes (1b 4c 75 61, verified
	// against the official captures).
	Signature = "\x1bLua"

	// LuacVersion is LUAC_VERSION (lundump.h:24):
	// ((LUA_VERSION_NUM/100)*16) + LUA_VERSION_NUM%100 = 5*16+4 = 0x54.
	LuacVersion = 0x54

	// LuacFormat is LUAC_FORMAT (lundump.h:26), the official format byte.
	LuacFormat = 0

	// luacData is LUAC_DATA (lundump.h:16), the corruption-check literal.
	luacData = "\x19\x93\r\n\x1a\n"

	// luacInt and luacNum are the format-sanity values (lundump.h:18-19):
	// the writer emits them raw; the reader rejects mismatches
	// ("integer format mismatch" / "float format mismatch", lundump.c).
	luacInt int64   = 0x5678
	luacNum float64 = 370.5

	// maxShortLen is LUAI_MAXSHORTLEN (llimits.h:216): a string constant
	// of this length or less is short (LUA_VSHRSTR tag); longer is long
	// (LUA_VLNGSTR). The boundary is inclusive on the short side
	// (lstring.c:223 `if (l <= LUAI_MAXSHORTLEN)`).
	maxShortLen = 40

	// dibs is DIBS = (sizeof(size_t)*CHAR_BIT + 6)/7 = 10 (ldump.c:63):
	// the reverse-fill buffer width of the dumpSize base-128 encoding.
	dibs = 10
)

// Writer consumes chunk bytes — the Go face of the official lua_Writer
// (lua.h:119 `typedef int (*lua_Writer)(lua_State *L, const void *p,
// size_t sz, void *ud)`; 0 = success). A non-nil error latches the dump
// status exactly like a non-zero official writer result: further writes
// are skipped and the first error is what surfaces from the entry point
// (dumpState.dumpBlock mirrors the `D->status == 0` guard of dumpBlock,
// ldump.c:41-47). The official string.dump collector (lstrlib.c writer)
// always returns 0; its only failure mode is the non-function path of
// lua_dump (BC-005).
type Writer func(data []byte) error

// dumpState carries the official DumpState fields (ldump.c:23-29:
// L/writer/data/strip/status). golua54 holds no lua_State: the proto tree
// is self-contained, and the official lua_lock/unlock around writer calls
// guards a reentrant Lua writer — golua54's Writer is a plain Go callback
// with no reentrancy into the VM.
type dumpState struct {
	w      Writer
	strip  bool
	status error // latched first writer failure (official D->status, ldump.c:26)
}

// dumpBlock mirrors dumpBlock (ldump.c:41-47): a zero-size block is never
// written (the official `size > 0` guard — also the dumpVector macro at
// ldump.c:36), and once the writer has failed every later write is
// skipped so the first failure is what propagates.
func (d *dumpState) dumpBlock(data []byte) {
	if d.status != nil || len(data) == 0 {
		return
	}
	d.status = d.w(data)
}

// dumpLiteral mirrors the dumpLiteral macro (ldump.c:38): the NUL
// terminator of a C
// string literal is counted by sizeof but never emitted (the signature
// lands on disk as 4 bytes, not 5).
func (d *dumpState) dumpLiteral(s string) { d.dumpBlock([]byte(s)) }

// dumpByte mirrors dumpByte (ldump.c:53-56) through the dumpVar/dumpVector
// macro chain (ldump.c:36,50): one raw byte.
func (d *dumpState) dumpByte(b byte) { d.dumpBlock([]byte{b}) }

// dumpSize mirrors dumpSize (ldump.c:65-74): base-128 with the
// most-significant group FIRST and the 0x80 mark on the LAST byte;
// x == 0 encodes as the single byte 0x80. The official dumpInt (ldump.c:77)
// is a plain dumpSize alias over int — counts share this encoding.
func (d *dumpState) dumpSize(x uint64) {
	var buff [dibs]byte
	n := 0
	for {
		buff[dibs-1-n] = byte(x & 0x7f) // fill buffer in reverse order
		n++
		x >>= 7
		if x == 0 {
			break
		}
	}
	buff[dibs-1] |= 0x80 // mark last byte
	d.dumpBlock(buff[dibs-n:])
}

// dumpString mirrors dumpString (ldump.c:92-101): the official NULL
// TString* encodes as dumpSize(0); a string encodes as dumpSize(len+1)
// followed by the raw bytes — the NUL is counted, never written. isNull
// carries the NULL state (strip and source inheritance both produce it;
// BC-002 computes it per field).
func (d *dumpState) dumpString(s string, isNull bool) {
	if isNull {
		d.dumpSize(0)
		return
	}
	d.dumpSize(uint64(len(s)) + 1)
	d.dumpBlock([]byte(s))
}

// dumpInteger and dumpNumber mirror their namesakes (ldump.c:82-89) via
// dumpVar: the raw 8-byte value in native order. golua54 emits
// little-endian explicitly — byte-identical to the official on little-
// endian platforms and deterministic everywhere else (the official format
// is platform-endian; registered boundary, TASKS «Phase 9» prose).
func (d *dumpState) dumpInteger(x int64) {
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], uint64(x))
	d.dumpBlock(b[:])
}

func (d *dumpState) dumpNumber(x float64) {
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], math.Float64bits(x))
	d.dumpBlock(b[:])
}

// dumpHeader mirrors dumpHeader (ldump.c:201-211): the 31-byte chunk
// preamble — signature, version, format, LUAC_DATA, the three sizeof
// bytes, and the two format-sanity values.
func (d *dumpState) dumpHeader() {
	d.dumpLiteral(Signature)
	d.dumpByte(LuacVersion)
	d.dumpByte(LuacFormat)
	d.dumpLiteral(luacData)
	d.dumpByte(4) // sizeof(Instruction)
	d.dumpByte(8) // sizeof(lua_Integer)
	d.dumpByte(8) // sizeof(lua_Number)
	d.dumpInteger(luacInt)
	d.dumpNumber(luacNum)
}

// DumpHeader writes the chunk preamble to w and reports the first writer
// failure (nil when the writer consumed every block). Exported for the
// BC-001 golden test and tooling; the full-chunk entry (BC-002) composes
// the header internally through the same dumpState.
func DumpHeader(w Writer) error {
	d := &dumpState{w: w}
	d.dumpHeader()
	return d.status
}
