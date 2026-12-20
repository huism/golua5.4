// Binary chunk dump side (BC-001/BC-002): the verbatim Go mirror of the
// official ldump.c writer primitives, chunk header, and full-proto
// serializer (Lua 5.4.9).
//
// Empirical verification (2026-12-18): the official luac -o captures in
// testdata/bytecode/official/ decode byte-for-byte under the mirrored
// format — header constants, dumpSize base-128 encoding, dumpString
// framing, the raw integer/float payloads, and all seven constant tags
// match the captures; the corpus dump test (dump_full_test.go) pins
// golua54 output byte-identical to those captures.

package bytecode

import (
	"encoding/binary"
	"math"

	"github.com/huism/golua54/internal/value"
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
// BC-001 golden test and tooling; the full-chunk entry Dump composes the
// header internally through the same dumpState.
func DumpHeader(w Writer) error {
	d := &dumpState{w: w}
	d.dumpHeader()
	return d.status
}

// Constant tags — the official makevariant values (lobject.h:42
// `makevariant(t,v) = (t) | ((v) << 4)` over the basic types of lua.h:64-69),
// empirically verified against the official captures on 2026-12-18 (t2/t3
// probe chunks: 0x13 float, 0x04 short string, 0x14 long string, 0x03 int).
// The string tag is length-driven on the dump side: the official stores the
// variant inside the TString itself (lstring.c:223 `l <= LUAI_MAXSHORTLEN`
// is short), golua54's value.Value carries no variant, so len(s) decides.
const (
	tagNil         byte = 0x00 // LUA_VNIL   = makevariant(LUA_TNIL, 0)
	tagFalse       byte = 0x01 // LUA_VFALSE  = makevariant(LUA_TBOOLEAN, 0)
	tagTrue        byte = 0x11 // LUA_VTRUE   = makevariant(LUA_TBOOLEAN, 1)
	tagInt         byte = 0x03 // LUA_VNUMINT = makevariant(LUA_TNUMBER, 0)
	tagFloat       byte = 0x13 // LUA_VNUMFLT = makevariant(LUA_TNUMBER, 1)
	tagShortString byte = 0x04 // LUA_VSHRSTR = makevariant(LUA_TSTRING, 0)
	tagLongString  byte = 0x14 // LUA_VLNGSTR = makevariant(LUA_TSTRING, 1)
)

// Dump writes the complete binary chunk of proto p to w — the Go face of
// the official luaU_dump (ldump.c:217-229): dumpHeader, then the main
// function's upvalue count byte (luaU_undump consumes it for
// luaF_newLclosure, lundump.c), then dumpFunction with a NULL psource.
// strip mirrors D.strip — the string.dump second argument is read as a
// truthy boolean (lstrlib.c str_dump `lua_toboolean(L, 2)`). The returned
// error is the first writer failure (nil when the writer consumed every
// block).
func Dump(p *Proto, w Writer, strip bool) error {
	d := &dumpState{w: w, strip: strip}
	d.dumpHeader()
	d.dumpByte(byte(len(p.Upvalues)))
	d.dumpFunction(p, "", true) // the entry's NULL psource (ldump.c:227)
	return d.status
}

// dumpFunction mirrors dumpFunction (ldump.c:183-198): field order =
// source, linedefined, lastlinedefined, numparams, is_vararg,
// maxstacksize, code, constants, upvalues, nested protos, debug info.
// psource/psourceNil are the enclosing proto's source (the entry call
// passes the official NULL psource, ldump.c:227: dumpFunction(&D, f,
// NULL)). The null-marker condition mirrors the official's three arms
// (ldump.c:184-187 + dumpString's NULL branch, ldump.c:150-153): strip,
// the proto's own NULL source (dumpString(NULL) writes the marker even
// when psource differs), or a pointer-equal non-NULL pair — golua54
// compares source strings; interned short strings are pointer-equal in
// the official, and the content-equality caliber for long duplicates is
// pre-existing. Inheritance keeps the collapse: a child dumped with its
// parent's source (official lparser.c:749 `f->source = ls->source`,
// mirrored by funcstate.go:90) compares equal and collapses to NULL.
func (d *dumpState) dumpFunction(p *Proto, psource string, psourceNil bool) {
	null := d.strip || p.sourceNil || (!psourceNil && p.SourceName == psource)
	d.dumpString(p.SourceName, null)
	d.dumpSize(uint64(p.Linedefined))
	d.dumpSize(uint64(p.Lastlinedefined))
	d.dumpByte(byte(p.NumParams))
	d.dumpByte(byte(p.IsVararg))
	d.dumpByte(byte(p.MaxStacksize))
	d.dumpCode(p)
	d.dumpConstants(p)
	d.dumpUpvalues(p)
	d.dumpProtos(p, p.SourceName, p.sourceNil)
	d.dumpDebug(p)
}

// dumpCode mirrors dumpCode (ldump.c:104-107): the instruction count
// followed by the raw Instruction vector. golua54 encodes each
// instruction little-endian explicitly (the official dumps native memory
// order — LE matches the official on LE platforms; see dumpInteger).
func (d *dumpState) dumpCode(p *Proto) {
	d.dumpSize(uint64(len(p.Code)))
	buf := make([]byte, 4*len(p.Code))
	for i, ins := range p.Code {
		binary.LittleEndian.PutUint32(buf[4*i:], uint32(ins))
	}
	d.dumpBlock(buf)
}

// dumpConstants mirrors dumpConstants (ldump.c:112-135): the count
// followed by the per-constant tag byte and payload. The official's
// default arm carries the no-payload NIL/FALSE/TRUE tags behind a
// lua_assert; golua54's Kind space is exactly those five kinds, so the
// default arm is an internal-invariant panic (ADR-0008 safety net (a)).
func (d *dumpState) dumpConstants(p *Proto) {
	d.dumpSize(uint64(len(p.K)))
	for _, v := range p.K {
		switch v.Kind() {
		case value.KindNil:
			d.dumpByte(tagNil)
		case value.KindBool:
			if v.Bool() {
				d.dumpByte(tagTrue)
			} else {
				d.dumpByte(tagFalse)
			}
		case value.KindInt:
			d.dumpByte(tagInt)
			d.dumpInteger(v.Int())
		case value.KindFloat:
			d.dumpByte(tagFloat)
			d.dumpNumber(v.Float())
		case value.KindString:
			s := v.Str()
			if len(s) <= maxShortLen {
				d.dumpByte(tagShortString)
			} else {
				d.dumpByte(tagLongString)
			}
			d.dumpString(s, false)
		default:
			panic("bytecode: dumpConstants: unknown constant kind")
		}
	}
}

// dumpUpvalues mirrors dumpUpvalues (ldump.c:147-155): the count
// followed by the instack/idx/kind byte triple of every descriptor.
func (d *dumpState) dumpUpvalues(p *Proto) {
	d.dumpSize(uint64(len(p.Upvalues)))
	for _, u := range p.Upvalues {
		var inStack byte
		if u.InStack {
			inStack = 1
		}
		d.dumpByte(inStack)
		d.dumpByte(byte(u.Idx))
		d.dumpByte(byte(u.Kind))
	}
}

// dumpProtos mirrors dumpProtos (ldump.c:138-144: dumpFunction(D,
// f->p[i], f->source)): the nested protos are dumped with the parent's
// source as their psource — the parent's NULL state travels with it, so
// a stripped dump's children re-encode as the null marker the official
// writes for them (lundump.c:259-261 inheritance mirror).
func (d *dumpState) dumpProtos(p *Proto, psource string, psourceNil bool) {
	d.dumpSize(uint64(len(p.P)))
	for _, child := range p.P {
		d.dumpFunction(child, psource, psourceNil)
	}
}

// dumpDebug mirrors dumpDebug (ldump.c:158-180): the official per-field
// pattern `n = (D->strip) ? 0 : size`, then the count and the payload
// loop over n entries — under strip the four counts collapse to zero and
// the payload vectors are skipped (dumpBlock's zero-size guard). The
// upvalue-names count mirrors the reader-side quirk it must satisfy:
// non-zero only when it equals the descriptor count (lundump.c
// loadDebug `if (n != 0) n = f->sizeupvalues`).
func (d *dumpState) dumpDebug(p *Proto) {
	n := 0
	if !d.strip {
		n = len(p.LineInfo)
	}
	d.dumpSize(uint64(n))
	if n > 0 {
		buf := make([]byte, n)
		for i := range p.LineInfo {
			buf[i] = byte(p.LineInfo[i])
		}
		d.dumpBlock(buf)
	}

	n = 0
	if !d.strip {
		n = len(p.AbsLineInfo)
	}
	d.dumpSize(uint64(n))
	for i := 0; i < n; i++ {
		d.dumpSize(uint64(p.AbsLineInfo[i].Pc))
		d.dumpSize(uint64(p.AbsLineInfo[i].Line))
	}

	n = 0
	if !d.strip {
		n = len(p.LocVars)
	}
	d.dumpSize(uint64(n))
	for i := 0; i < n; i++ {
		d.dumpString(p.LocVars[i].Name, false)
		d.dumpSize(uint64(p.LocVars[i].StartPc))
		d.dumpSize(uint64(p.LocVars[i].EndPc))
	}

	n = 0
	if !d.strip {
		n = len(p.Upvalues)
	}
	d.dumpSize(uint64(n))
	for i := 0; i < n; i++ {
		d.dumpString(p.Upvalues[i].Name, false)
	}
}
