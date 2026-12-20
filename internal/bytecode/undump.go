// Binary chunk load side (BC-003): the verbatim Go mirror of the official
// lundump.c reader (Lua 5.4.9).
//
// Every error shape below was probe-verified against the official reference
// build on 2026-12-18 (corrupted-chunk battery: checkHeader failures,
// truncation at every structural offset, integer overflow, name
// normalization, and the two tolerance cases). The official error message
// grammar is "<name>: bad binary format (<reason>)" (lundump.c error(),
// lines 40-43) where <name> is the normalized chunk name.

package bytecode

import (
	"encoding/binary"
	"io"
	"math"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// vecPrealloc caps the up-front slice capacity for file-declared counts.
// Counts come from the chunk (loadInt's INT_MAX wall bounds them to
// 2^31-129), so they are
// never trusted for allocation (ADR-0010 fuzz resistance): vectors grow
// incrementally from the bytes actually present, and a hostile huge count
// deterministically reaches "truncated chunk" instead of exhausting
// memory. The official pre-allocates the declared count
// (luaM_newvectorchecked); a memory-poor host can surface "not enough
// memory" there — a registered deviation of the incremental design.
const vecPrealloc = 1024

// longStrStep bounds each read step of the long-string path (lundump.c
// loadStringN reads the declared size in one loadVector; golua54 grows in
// bounded steps so memory stays proportional to the bytes present).
const longStrStep = 4096

// loadState is the Go face of the official LoadState (lundump.c:33-37:
// L/Z/name). golua54 holds no lua_State: the proto tree is self-contained
// and the Go GC keeps the partially built tree alive physically (the
// official anchors only the in-flight long string for the Lua GC —
// lundump.c:121-126 — and the proto object itself is not GC-chained in
// golua54, gcproto.go).
type loadState struct {
	src  io.Reader
	name string // normalized chunk name (official S.name), error decoration
}

// Undump parses a complete binary chunk from r — the Go face of the
// official luaU_undump (lundump.c:313-334). r must be positioned AFTER
// the signature's first byte: the official caller f_parser (ldo.c)
// consumes it via zgetc before dispatching to the binary path, and
// golua54's loader dispatches the same way (the binarySignature check).
//
// name is the chunk name for error decoration, normalized exactly as the
// official luaU_undump does (lundump.c:316-321): a leading '@' or '=' is
// stripped; a name starting with the signature byte (0x1b) renders as
// "binary string"; anything else is used as-is. (Official note: load()
// on a string source defaults the chunkname to the source text itself —
// lbaselib.c:394 — so loading binary data without a name renders
// "binary string".)
//
// Errors route on two channels (ADR-0008): a malformed chunk produces
// *runtime.Error carrying the official Lua error value
// "<name>: bad binary format (<reason>)" — the official throws
// LUA_ERRSYNTAX and the load boundary converts it — while a source I/O
// failure other than EOF propagates as a raw Go error (the loader routes
// it per the KI-031 convention). EOF at a structural read is the
// official "truncated chunk".
//
// Registered deviations from the official release behavior (all
// probe-verified 2026-12-18, all on inputs the official dumper never
// produces):
//
//   - an unknown constant tag is rejected immediately as "corrupted
//     chunk"; the official release leaves the slot nil (switch default
//     arm lua_assert(0), compiled out) and the lost payload bytes
//     misalign every later section, typically ending in "truncated
//     chunk" (debug builds abort on the assert);
//   - a main-chunk upvalue count byte disagreeing with the descriptor
//     count is rejected as "corrupted chunk"; the official checks
//     equality only under lua_assert and release builds load and run
//     such a chunk normally;
//   - a NULL source/name encoding renders as the empty Go string (Go
//     strings cannot distinguish NULL from ""); the official dumper
//     never emits NULL names for real protos, and a NULL main source
//     keeps the official's NULL psource only for handcrafted chunks.
func Undump(r io.Reader, name string) (*Proto, error) {
	s := &loadState{src: r, name: undumpName(name)}
	if err := s.checkHeader(); err != nil {
		return nil, err
	}
	// The main-chunk upvalue count byte: the official reads it for
	// luaF_newLclosure before the function body (lundump.c:325, raw
	// loadByte — not base-128).
	nupvalues, err := s.readByte()
	if err != nil {
		return nil, err
	}
	p := &Proto{}
	// The entry passes the official NULL psource (lundump.c:330:
	// loadFunction(&S, cl->p, NULL)) — a top-level chunk whose dump
	// carries no source stays sourceNil (its renderers substitute "=?").
	if err := s.loadFunction(p, "", true); err != nil {
		return nil, err
	}
	// The official equality check is debug-only (lua_assert,
	// lundump.c:331); golua54 rejects the mismatch explicitly —
	// registered deviation, see the Undump doc comment.
	if int(nupvalues) != len(p.Upvalues) {
		return nil, s.formatError("corrupted chunk")
	}
	return p, nil
}

// undumpName mirrors the luaU_undump name normalization (lundump.c:316-321).
// The empty name is used as-is (the official C string always exists; the
// error message then starts with the bare ": bad binary format" prefix —
// probe-verified 2026-12-18).
func undumpName(name string) string {
	if name == "" {
		return name
	}
	switch {
	case name[0] == '@' || name[0] == '=':
		return name[1:] // ignore the first char
	case name[0] == Signature[0]:
		return "binary string"
	default:
		return name
	}
}

// formatError builds the official error value: "<name>: bad binary
// format (<why>)" as a *runtime.Error (the official error() throws
// LUA_ERRSYNTAX with that string; the load boundary converts).
func (s *loadState) formatError(why string) error {
	return &runtime.Error{
		Value: value.Str(s.name + ": bad binary format (" + why + ")"),
	}
}

// readExact fills buf from the source: a clean read returns nil; EOF (or
// a short read) is the official "truncated chunk"; any other I/O failure
// propagates as a raw Go error for the loader to route (KI-031).
func (s *loadState) readExact(buf []byte) error {
	if len(buf) == 0 {
		return nil
	}
	_, err := io.ReadFull(s.src, buf)
	switch err {
	case nil:
		return nil
	case io.EOF, io.ErrUnexpectedEOF:
		return s.formatError("truncated chunk")
	default:
		return err
	}
}

// readByte mirrors loadByte (lundump.c:61-66): zgetc; EOZ becomes
// "truncated chunk".
func (s *loadState) readByte() (byte, error) {
	var b [1]byte
	if err := s.readExact(b[:]); err != nil {
		return 0, err
	}
	return b[0], nil
}

// loadUnsigned mirrors loadUnsigned (lundump.c:69-80): the limit is
// shifted right by 7 once up front; each iteration reads a byte, guards
// the accumulated value against the shifted limit, then folds in 7 bits;
// the 0x80 mark byte ENDS the sequence. Non-canonical encodings (leading
// zero groups) decode exactly as the official — the accumulation is
// value-driven, not group-count-driven.
func (s *loadState) loadUnsigned(limit uint64) (uint64, error) {
	limit >>= 7
	x := uint64(0)
	for {
		b, err := s.readByte()
		if err != nil {
			return 0, err
		}
		if x >= limit {
			return 0, s.formatError("integer overflow")
		}
		x = (x << 7) | uint64(b&0x7f)
		if b&0x80 != 0 {
			return x, nil
		}
	}
}

// loadSize mirrors loadSize (lundump.c:83-85): the MAX_SIZET limit. The
// official loader rejects decoding values in [2^57-1 shifted wall,
// MaxUint64] — the accumulation wall is 2^57-1, so a ten-group canonical
// encoding trips "integer overflow" at the tenth iteration exactly when
// its nine-group accumulation (the value >> 7) reaches it (pinned in
// BC-001's dump tests); the guard here reproduces that asymmetry
// verbatim.
func (s *loadState) loadSize() (uint64, error) {
	return s.loadUnsigned(math.MaxUint64)
}

// loadInt mirrors loadInt (lundump.c:88-90): cast_int(loadUnsigned(S,
// INT_MAX)). The limit shifts to a 2^24-1 wall on the pre-fold
// accumulation: a fourth group always passes it (the accumulation is at
// most 2^21-1), so every value up to 2^28-1 decodes; a fifth iteration
// trips "integer overflow" once the accumulation reaches the wall —
// the maximum decodable value is (2^24-2)<<7|0x7f = 2^31-129, and the
// canonical five-group encodings at or above 2^31-128 (INT_MAX itself
// included — the official dumper's own dumpInt(INT_MAX) output would be
// rejected by its own loader; latent, since no official site dumps
// INT_MAX as an int) are rejected. Leading-zero encodings decode
// value-identically at any group count.
func (s *loadState) loadInt() (int, error) {
	v, err := s.loadUnsigned(math.MaxInt32)
	if err != nil {
		return 0, err
	}
	return int(v), nil
}

// loadNumber and loadInteger mirror their namesakes (lundump.c:93-104):
// the raw 8-byte payload in native order. golua54 reads little-endian
// explicitly — the registered platform boundary from the dump side
// (dumpInteger). A NaN payload never equals LUAC_NUM in checkHeader, so
// the header comparison needs no bit-pattern special case.
func (s *loadState) loadNumber() (float64, error) {
	var b [8]byte
	if err := s.readExact(b[:]); err != nil {
		return 0, err
	}
	return math.Float64frombits(binary.LittleEndian.Uint64(b[:])), nil
}

func (s *loadState) loadInteger() (int64, error) {
	var b [8]byte
	if err := s.readExact(b[:]); err != nil {
		return 0, err
	}
	return int64(binary.LittleEndian.Uint64(b[:])), nil
}

// loadStringN mirrors loadStringN (lundump.c:110-130): size 0 is the
// NULL encoding (isNull true); the remaining size-1 bytes (the NUL is
// counted, never written) load into a short buffer at or below
// LUAI_MAXSHORTLEN, or directly into place above it. golua54 reads
// incrementally instead of allocating the declared size up front
// (ADR-0010, vecPrealloc/longStrStep) — a hostile huge size reaches
// "truncated chunk" with memory proportional to the bytes present.
func (s *loadState) loadStringN() (str string, isNull bool, err error) {
	size, err := s.loadSize()
	if err != nil {
		return "", false, err
	}
	if size == 0 {
		return "", true, nil // official: no string? return NULL
	}
	size-- // adjust for the included NUL
	if size <= maxShortLen {
		buf := make([]byte, size)
		if err := s.readExact(buf); err != nil {
			return "", false, err
		}
		return string(buf), false, nil
	}
	var buf []byte
	for uint64(len(buf)) < size {
		step := min(size-uint64(len(buf)), longStrStep)
		chunk := make([]byte, step)
		if err := s.readExact(chunk); err != nil {
			return "", false, err
		}
		buf = append(buf, chunk...)
	}
	return string(buf), false, nil
}

// loadString mirrors loadString (lundump.c:136-141): the NULL encoding
// is a format error in the non-nullable constant-string slots.
func (s *loadState) loadString() (string, error) {
	str, isNull, err := s.loadStringN()
	if err != nil {
		return "", err
	}
	if isNull {
		return "", s.formatError("bad format for constant string")
	}
	return str, nil
}

// loadCode mirrors loadCode (lundump.c:144-149) with incremental growth:
// the official allocates n Instructions from the file's count and reads
// the vector in one loadBlock; golua54 appends as bytes arrive. The
// consumed-byte accounting is identical, so every input (valid or not)
// produces the same outcome; an empty count leaves Code nil, matching
// the compiler's zero value.
func (s *loadState) loadCode(f *Proto) error {
	n, err := s.loadInt()
	if err != nil {
		return err
	}
	if n == 0 {
		return nil
	}
	f.Code = make([]Instruction, 0, min(n, vecPrealloc))
	for range n {
		var b [4]byte
		if err := s.readExact(b[:]); err != nil {
			return err
		}
		f.Code = append(f.Code, Instruction(binary.LittleEndian.Uint32(b[:])))
	}
	return nil
}

// loadConstants mirrors loadConstants (lundump.c:155-188): the official
// nil-fills the whole array first, then fills each slot by tag. golua54's
// value space starts at KindNil (the zero Value), so incremental appends
// reproduce the nil-fill order without the up-front allocation. An
// unknown tag is rejected immediately as "corrupted chunk" — registered
// deviation (the official release misaligns the cascade, typically
// ending in "truncated chunk"; probe-verified 2026-12-18).
func (s *loadState) loadConstants(f *Proto) error {
	n, err := s.loadInt()
	if err != nil {
		return err
	}
	if n == 0 {
		return nil
	}
	f.K = make([]value.Value, 0, min(n, vecPrealloc))
	for range n {
		tag, err := s.readByte()
		if err != nil {
			return err
		}
		switch tag {
		case tagNil:
			f.K = append(f.K, value.Nil())
		case tagFalse:
			f.K = append(f.K, value.Bool(false))
		case tagTrue:
			f.K = append(f.K, value.Bool(true))
		case tagFloat:
			v, err := s.loadNumber()
			if err != nil {
				return err
			}
			f.K = append(f.K, value.Float(v))
		case tagInt:
			v, err := s.loadInteger()
			if err != nil {
				return err
			}
			f.K = append(f.K, value.Int(v))
		case tagShortString, tagLongString:
			str, err := s.loadString()
			if err != nil {
				return err
			}
			f.K = append(f.K, value.Str(str))
		default:
			return s.formatError("corrupted chunk")
		}
	}
	return nil
}

// loadUpvalues mirrors loadUpvalues (lundump.c:212-224): the official
// two-phase fill (NULL names first for GC consistency, then the byte
// triples) exists because C struct fields hold garbage until assigned;
// golua54's zero Upvaldesc is already nil-named, so the descriptors are
// built in one pass. The read order is identical — count, then
// instack/idx/kind per entry — and the names arrive later from loadDebug
// exactly where the official fills them.
func (s *loadState) loadUpvalues(f *Proto) error {
	n, err := s.loadInt()
	if err != nil {
		return err
	}
	if n == 0 {
		return nil
	}
	f.Upvalues = make([]Upvaldesc, 0, min(n, vecPrealloc))
	for range n {
		inStack, err := s.readByte()
		if err != nil {
			return err
		}
		idx, err := s.readByte()
		if err != nil {
			return err
		}
		kind, err := s.readByte()
		if err != nil {
			return err
		}
		f.Upvalues = append(f.Upvalues, Upvaldesc{
			InStack: inStack != 0,
			Idx:     int(idx),
			Kind:    int(kind),
		})
	}
	return nil
}

// loadProtos mirrors loadProtos (lundump.c:191-203): each child inherits
// the parent's source when its own encoding is NULL (the official parser
// sets the child's source to the parent's at parse time, lparser.c:749;
// the dump collapses an inherited source to NULL, ldump.c:183-198).
func (s *loadState) loadProtos(f *Proto) error {
	n, err := s.loadInt()
	if err != nil {
		return err
	}
	if n == 0 {
		return nil
	}
	f.P = make([]*Proto, 0, min(n, vecPrealloc))
	for range n {
		child := &Proto{}
		if err := s.loadFunction(child, f.SourceName, f.sourceNil); err != nil {
			return err
		}
		f.P = append(f.P, child)
	}
	return nil
}

// loadDebug mirrors loadDebug (lundump.c:227-255): the lineinfo raw
// vector, the abslineinfo (pc, line) pairs, the locvars (nullable name +
// start/end pc), then the upvalue names under the official quirk — a
// non-zero count is replaced by the descriptor count ("does it have
// debug information?"), so only zero or the descriptor count ever read
// names. Locvar and upvalue names accept the NULL encoding; golua54
// renders NULL as "" (registered edge — the official dumper never emits
// NULL names for real protos).
func (s *loadState) loadDebug(f *Proto) error {
	n, err := s.loadInt()
	if err != nil {
		return err
	}
	if n > 0 {
		f.LineInfo = make([]int8, 0, min(n, vecPrealloc))
		for range n {
			b, err := s.readByte()
			if err != nil {
				return err
			}
			f.LineInfo = append(f.LineInfo, int8(b))
		}
	}

	n, err = s.loadInt()
	if err != nil {
		return err
	}
	if n > 0 {
		f.AbsLineInfo = make([]AbsLineInfo, 0, min(n, vecPrealloc))
		for range n {
			pc, err := s.loadInt()
			if err != nil {
				return err
			}
			line, err := s.loadInt()
			if err != nil {
				return err
			}
			f.AbsLineInfo = append(f.AbsLineInfo, AbsLineInfo{Pc: pc, Line: line})
		}
	}

	n, err = s.loadInt()
	if err != nil {
		return err
	}
	if n > 0 {
		f.LocVars = make([]LocVar, 0, min(n, vecPrealloc))
		for range n {
			name, _, err := s.loadStringN() // varname is NULLable
			if err != nil {
				return err
			}
			startPc, err := s.loadInt()
			if err != nil {
				return err
			}
			endPc, err := s.loadInt()
			if err != nil {
				return err
			}
			f.LocVars = append(f.LocVars, LocVar{Name: name, StartPc: startPc, EndPc: endPc})
		}
	}

	n, err = s.loadInt()
	if err != nil {
		return err
	}
	if n != 0 { // official quirk: does it have debug information?
		n = len(f.Upvalues) // must be this many (lundump.c:251-253)
	}
	for i := 0; i < n; i++ {
		name, _, err := s.loadStringN()
		if err != nil {
			return err
		}
		f.Upvalues[i].Name = name
	}
	return nil
}

// loadFunction mirrors loadFunction (lundump.c:258-272): the source
// inherits psource when its encoding is NULL (lundump.c:259-261), then
// the two line fields, the three header bytes, and the five section
// loaders in official order. The entry call passes ("", true) for the
// official's NULL psource (lundump.c:330) — an inherited NULL keeps
// sourceNil set, so the top-level stripped chunk and its nested protos
// render the official "=?" (a genuine empty-string source is distinct:
// SourceName "" with sourceNil false, probe dbprobe2 case 5).
func (s *loadState) loadFunction(f *Proto, psource string, psourceNil bool) error {
	src, isNull, err := s.loadStringN()
	if err != nil {
		return err
	}
	if isNull {
		src = psource            // no source in dump? reuse the parent's source
		f.sourceNil = psourceNil // the inherited source may itself be NULL
	} else {
		f.sourceNil = false
	}
	f.SourceName = src
	f.Linedefined, err = s.loadInt()
	if err != nil {
		return err
	}
	f.Lastlinedefined, err = s.loadInt()
	if err != nil {
		return err
	}
	numParams, err := s.readByte()
	if err != nil {
		return err
	}
	isVararg, err := s.readByte()
	if err != nil {
		return err
	}
	maxStacksize, err := s.readByte()
	if err != nil {
		return err
	}
	f.NumParams = int(numParams)
	f.IsVararg = int(isVararg)
	f.MaxStacksize = int(maxStacksize)
	if err := s.loadCode(f); err != nil {
		return err
	}
	if err := s.loadConstants(f); err != nil {
		return err
	}
	if err := s.loadUpvalues(f); err != nil {
		return err
	}
	if err := s.loadProtos(f); err != nil {
		return err
	}
	return s.loadDebug(f)
}

// checkLiteral mirrors checkLiteral (lundump.c:275-281): read len bytes
// (EOF is "truncated chunk") and compare; a mismatch reports why.
func (s *loadState) checkLiteral(lit, why string) error {
	buf := make([]byte, len(lit))
	if err := s.readExact(buf); err != nil {
		return err
	}
	if string(buf) != lit {
		return s.formatError(why)
	}
	return nil
}

// checkSize mirrors fchecksize/checksize (lundump.c:284-290): the sizeof
// byte must equal the platform value, else "<tname> size mismatch".
func (s *loadState) checkSize(size int, tname string) error {
	b, err := s.readByte()
	if err != nil {
		return err
	}
	if int(b) != size {
		return s.formatError(tname + " size mismatch")
	}
	return nil
}

// checkHeader mirrors checkHeader (lundump.c:292-307): the signature's
// first byte was consumed by the caller's dispatch (the official f_parser
// zgetc — "skip 1st char (already read and checked)"), then the literal
// tail, the version and format bytes, LUAC_DATA, the three sizeof bytes,
// and the two format-sanity values.
func (s *loadState) checkHeader() error {
	if err := s.checkLiteral(Signature[1:], "not a binary chunk"); err != nil {
		return err
	}
	b, err := s.readByte()
	if err != nil {
		return err
	}
	if b != LuacVersion {
		return s.formatError("version mismatch")
	}
	b, err = s.readByte()
	if err != nil {
		return err
	}
	if b != LuacFormat {
		return s.formatError("format mismatch")
	}
	if err := s.checkLiteral(luacData, "corrupted chunk"); err != nil {
		return err
	}
	if err := s.checkSize(4, "Instruction"); err != nil {
		return err
	}
	if err := s.checkSize(8, "lua_Integer"); err != nil {
		return err
	}
	if err := s.checkSize(8, "lua_Number"); err != nil {
		return err
	}
	x, err := s.loadInteger()
	if err != nil {
		return err
	}
	if x != luacInt {
		return s.formatError("integer format mismatch")
	}
	f, err := s.loadNumber()
	if err != nil {
		return err
	}
	if f != luacNum {
		return s.formatError("float format mismatch")
	}
	return nil
}
