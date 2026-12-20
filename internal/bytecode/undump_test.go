package bytecode_test

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"math"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// BC-003 undump tests. Every error string below is the EXACT official
// rendering captured 2026-12-18 from the reference build (Lua 5.4.9,
// scripts/setup-reference.sh) by running the corrupted-chunk battery
// through the official load(): the battery chunks were generated from the
// md5-guarded goldens in testdata/bytecode/official/ exactly as the test
// mutations here rebuild them. Probe outcomes:
//
//   - checkHeader failures: "not a binary chunk" / "version mismatch" /
//     "format mismatch" / "corrupted chunk" / "Instruction size mismatch"
//     / "lua_Integer size mismatch" / "lua_Number size mismatch" /
//     "integer format mismatch" / "float format mismatch"
//   - truncation at every probed structural offset (t1 prefixes 1..80,
//     t3 interior): "truncated chunk"
//   - overflow source-size field (MaxUint64 ten-group encoding):
//     "integer overflow"
//   - name normalization: "@x.lua"→"x.lua", "=xyz"→"xyz", "=(load)"→
//     "(load)", "plain"→"plain", ""→": ...", 0x1b-prefixed→"binary
//     string" (load() on a string source defaults the chunkname to the
//     source text itself — lbaselib.c:395 — so binary data without a
//     name renders "binary string")
//   - tolerated by the official release build (golua54 deviations,
//     probe-verified): unknown constant tag (float 0x13→0xf3 in t2)
//     cascades into "truncated chunk" — the nil-fill default arm loses
//     the payload bytes and misaligns every later section; sizeupvalues
//     byte 0x01→0x02 in t1 loads AND RUNS normally (lua_assert is
//     compiled out). golua54 rejects both deterministically as
//     "corrupted chunk".
//   - the loadDebug upvalue-names quirk (count 0x81→0x85 in t1's tail)
//     is inert in the official too: a non-zero count renormalizes to the
//     descriptor count, so the chunk still loads.

// undumpChunk runs Undump over a FULL chunk (signature included): byte 0
// is the dispatch byte the official f_parser consumes via zgetc before
// entering the binary path, so the reader starts after it.
func undumpChunk(t *testing.T, chunk []byte, name string) (*bytecode.Proto, error) {
	t.Helper()
	rest := chunk
	if len(chunk) > 0 {
		rest = chunk[1:]
	}
	return bytecode.Undump(bytes.NewReader(rest), name)
}

// undumpErrorString asserts err is the *runtime.Error Lua-error channel
// and returns its string value (the official error message).
func undumpErrorString(t *testing.T, err error) string {
	t.Helper()
	if err == nil {
		t.Fatal("expected an error, got nil")
	}
	re, ok := err.(*runtime.Error)
	if !ok {
		t.Fatalf("error type %T (%v), want *runtime.Error (the Lua error channel)", err, err)
	}
	if re.Value.Kind() != value.KindString {
		t.Fatalf("error value kind %v, want string", re.Value.Kind())
	}
	return re.Value.Str()
}

// withByte returns a copy of data with byte at off replaced by val.
func withByte(data []byte, off int, val byte) []byte {
	d := append([]byte{}, data...)
	d[off] = val
	return d
}

// floatLE renders f as the official's native-order payload (little-endian
// on this platform; the registered byte-level convention from dump.go).
func floatLE(f float64) []byte {
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], math.Float64bits(f))
	return b[:]
}

// dumpProto re-dumps a proto for round-trip identity checks.
func dumpProto(t *testing.T, p *bytecode.Proto, strip bool) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := func(data []byte) error {
		_, err := buf.Write(data)
		return err
	}
	if err := bytecode.Dump(p, w, strip); err != nil {
		t.Fatalf("re-dump: %v", err)
	}
	return buf.Bytes()
}

// TestUndumpCorpusRoundTrip is the BC-003 acceptance: every official
// capture undumps and re-dumps byte-identical (dump→undump→dump
// identity). t1s (the luac -s strip shape) round-trips under strip=true;
// additionally the unstripped t1 re-dumped with strip=true must equal the
// official t1s capture (the strip shape is fully determined by the proto).
func TestUndumpCorpusRoundTrip(t *testing.T) {
	for _, name := range []string{"t1", "t2", "t3", "t4", "t5", "t6"} {
		t.Run(name, func(t *testing.T) {
			golden := readCorpusFile(t, name+".luac")
			p, err := undumpChunk(t, golden, "@"+name+".lua")
			if err != nil {
				t.Fatalf("undump %s: %v", name, err)
			}
			got := dumpProto(t, p, false)
			if d := firstDiff(got, golden); d >= 0 {
				lo := max(d-8, 0)
				hig := min(d+16, len(got))
				hiw := min(d+16, len(golden))
				t.Errorf("round-trip %s diverges at offset %d (got len %d, want len %d):\n got[%d:%d]: %x\nwant[%d:%d]: %x",
					name, d, len(got), len(golden), lo, hig, got[lo:hig], lo, hiw, golden[lo:hiw])
			}
		})
	}
	t.Run("t1s-strip", func(t *testing.T) {
		golden := readCorpusFile(t, "t1s.luac")
		p, err := undumpChunk(t, golden, "@t1.lua")
		if err != nil {
			t.Fatalf("undump t1s: %v", err)
		}
		got := dumpProto(t, p, true)
		if d := firstDiff(got, golden); d >= 0 {
			t.Errorf("strip round-trip diverges at offset %d:\n got: %x\nwant: %x", d, got, golden)
		}
	})
	t.Run("t1-strip-cross", func(t *testing.T) {
		// The strip shape of the t1 proto must equal the official luac -s
		// capture of the same source.
		golden := readCorpusFile(t, "t1s.luac")
		t1 := readCorpusFile(t, "t1.luac")
		p, err := undumpChunk(t, t1, "@t1.lua")
		if err != nil {
			t.Fatalf("undump t1: %v", err)
		}
		got := dumpProto(t, p, true)
		if d := firstDiff(got, golden); d >= 0 {
			t.Errorf("t1 strip cross-check diverges at offset %d:\n got: %x\nwant: %x", d, got, golden)
		}
	})
}

// TestUndumpProtoSpotChecks pins the structural facts the corpus carries
// (source inheritance, the main-chunk _ENV upvalue contract the BC-004
// loader relies on) so a regression names the field, not just the bytes.
func TestUndumpProtoSpotChecks(t *testing.T) {
	t.Run("source-inheritance", func(t *testing.T) {
		// t4: `local function f(a) return a+1 end; return f(41)` — the
		// child's source encoding is NULL (inherits the parent's).
		golden := readCorpusFile(t, "t4.luac")
		p, err := undumpChunk(t, golden, "@t4.lua")
		if err != nil {
			t.Fatalf("undump t4: %v", err)
		}
		if p.SourceName != "@t4.lua" {
			t.Errorf("main source = %q, want @t4.lua", p.SourceName)
		}
		if len(p.P) != 1 {
			t.Fatalf("child protos = %d, want 1", len(p.P))
		}
		if p.P[0].SourceName != "@t4.lua" {
			t.Errorf("child source = %q, want inherited @t4.lua", p.P[0].SourceName)
		}
		if p.P[0].NumParams != 1 {
			t.Errorf("child numparams = %d, want 1", p.P[0].NumParams)
		}
	})
	t.Run("main-env-upvalue-contract", func(t *testing.T) {
		// Every official main chunk carries exactly one upvalue
		// descriptor: _ENV captured from the stack register 0 — the
		// contract BC-004's loader asserts for compiled chunks too.
		for _, name := range []string{"t1", "t2", "t3", "t4", "t5", "t6"} {
			golden := readCorpusFile(t, name+".luac")
			p, err := undumpChunk(t, golden, "@"+name+".lua")
			if err != nil {
				t.Fatalf("undump %s: %v", name, err)
			}
			if len(p.Upvalues) != 1 {
				t.Errorf("%s: main upvalues = %d, want 1", name, len(p.Upvalues))
				continue
			}
			u := p.Upvalues[0]
			if u.Name != "_ENV" || !u.InStack || u.Idx != 0 || u.Kind != 0 {
				t.Errorf("%s: main upvalue = %+v, want {_ENV instack idx0 kind0}", name, u)
			}
		}
	})
}

// TestUndumpHeaderErrors pins every checkHeader failure against the
// official probe renderings. Base: the t1 golden with a single byte
// mutated (exactly the battery gen.py ran against the official lua).
func TestUndumpHeaderErrors(t *testing.T) {
	t1 := readCorpusFile(t, "t1.luac")
	cases := []struct {
		off  int
		val  byte
		why  string
		note string
	}{
		{1, 'X', "not a binary chunk", "signature tail"},
		{4, 0x53, "version mismatch", "LUAC_VERSION"},
		{5, 0x01, "format mismatch", "LUAC_FORMAT"},
		{6, 0x00, "corrupted chunk", "LUAC_DATA"},
		{12, 8, "Instruction size mismatch", "sizeof(Instruction)"},
		{13, 4, "lua_Integer size mismatch", "sizeof(lua_Integer)"},
		{14, 4, "lua_Number size mismatch", "sizeof(lua_Number)"},
		{17, 0x01, "integer format mismatch", "LUAC_INT"},
		{28, 0x29, "float format mismatch", "LUAC_NUM"},
	}
	for _, tc := range cases {
		t.Run(tc.note, func(t *testing.T) {
			_, err := undumpChunk(t, withByte(t1, tc.off, tc.val), "@probe.lua")
			want := "probe.lua: bad binary format (" + tc.why + ")"
			if got := undumpErrorString(t, err); got != want {
				t.Errorf("error = %q, want %q", got, want)
			}
		})
	}
}

// TestUndumpTruncation pins "truncated chunk" at every probed structural
// offset: t1 prefixes (header interior, sizeupvalues byte, source,
// function body, debug tail) and t3 interior offsets (constant payloads,
// the 45-char long string). The official probe battery rendered exactly
// this string at all of them (2026-12-18).
func TestUndumpTruncation(t *testing.T) {
	t1 := readCorpusFile(t, "t1.luac")
	t3 := readCorpusFile(t, "t3.luac")
	// Offsets 12/13/14 land exactly on the three sizeof bytes (the
	// official probe rendered "truncated chunk" for every prefix).
	for _, k := range []int{0, 1, 2, 3, 10, 12, 13, 14, 20, 30, 31, 32, 33, 34, 40, 50, 60, 70, 80} {
		t.Run("t1-prefix", func(t *testing.T) {
			_, err := undumpChunk(t, t1[:k], "@probe.lua")
			want := "probe.lua: bad binary format (truncated chunk)"
			if got := undumpErrorString(t, err); got != want {
				t.Errorf("truncate t1 at %d: error = %q, want %q", k, got, want)
			}
		})
	}
	for _, k := range []int{90, 100, 120, 150} {
		t.Run("t3-prefix", func(t *testing.T) {
			_, err := undumpChunk(t, t3[:k], "@probe.lua")
			want := "probe.lua: bad binary format (truncated chunk)"
			if got := undumpErrorString(t, err); got != want {
				t.Errorf("truncate t3 at %d: error = %q, want %q", k, got, want)
			}
		})
	}
}

// headerBytes decodes the official 31-byte chunk preamble (t1[0:31], the
// same literal dump_full_test.go pins).
func headerBytes(t *testing.T) []byte {
	t.Helper()
	h, err := hex.DecodeString("1b4c7561540019930d0a1a0a0408087856" +
		"0000000000000000000000" + "287740")
	if err != nil {
		t.Fatalf("decode header literal: %v", err)
	}
	return h
}

// TestUndumpNumericLimits pins the loadUnsigned/loadInt/loadSize bounds
// with hand-built chunks (no implementation code involved):
//
//   - loadInt (INT_MAX limit): four 7-bit groups decode (max 2^28-1),
//     a fifth trips "integer overflow";
//   - the max-decodable loadInt then fails on the CODE read with
//     "truncated chunk" — proving the count decoded and the reader did
//     NOT allocate 2^28 Instructions (ADR-0010 bounded work);
//   - loadSize (MAX_SIZET limit): nine groups decode (max 2^63-1), the
//     MaxUint64 ten-group encoding trips "integer overflow" (the
//     official asymmetry pinned in BC-001, probe-verified here).
func TestUndumpNumericLimits(t *testing.T) {
	header := headerBytes(t) // official t1[0:31]
	prefix := append([]byte{}, header...)
	prefix = append(prefix,
		0x01,       // main sizeupvalues byte
		0x80,       // source NULL
		0x80, 0x80, // linedefined, lastlinedefined
		0x00, 0x00, 0x00, // numparams, is_vararg, maxstacksize
	)
	fiveGroups := []byte{0x7f, 0x7f, 0x7f, 0x7f, 0xff}                           // loadInt: overflow
	fourGroups := []byte{0x7f, 0x7f, 0x7f, 0xff}                                 // loadInt: 2^28-1
	nineGroups := []byte{0x7f, 0x7f, 0x7f, 0x7f, 0x7f, 0x7f, 0x7f, 0x7f, 0xff}   // 2^63-1
	tenMax := []byte{0x01, 0x7f, 0x7f, 0x7f, 0x7f, 0x7f, 0x7f, 0x7f, 0x7f, 0xff} // MaxUint64 shape

	t.Run("load-int-five-groups-overflow", func(t *testing.T) {
		chunk := append(append([]byte{}, prefix...), fiveGroups...)
		_, err := undumpChunk(t, chunk, "@probe.lua")
		want := "probe.lua: bad binary format (integer overflow)"
		if got := undumpErrorString(t, err); got != want {
			t.Errorf("error = %q, want %q", got, want)
		}
	})
	t.Run("load-int-four-groups-decodes-then-truncates", func(t *testing.T) {
		chunk := append(append([]byte{}, prefix...), fourGroups...)
		_, err := undumpChunk(t, chunk, "@probe.lua")
		// The count decoded to 2^28-1; the code read hits EOF. Bounded
		// work: no 1GB allocation happens (vecPrealloc caps capacity).
		want := "probe.lua: bad binary format (truncated chunk)"
		if got := undumpErrorString(t, err); got != want {
			t.Errorf("error = %q, want %q", got, want)
		}
	})
	t.Run("load-size-nine-groups-source-decodes-then-truncates", func(t *testing.T) {
		// Source-size field with the nine-group encoding (2^63-1): the
		// long-string path reads incrementally and hits EOF.
		chunk := append([]byte{}, header...)
		chunk = append(chunk, 0x01)
		chunk = append(chunk, nineGroups...)
		_, err := undumpChunk(t, chunk, "@probe.lua")
		want := "probe.lua: bad binary format (truncated chunk)"
		if got := undumpErrorString(t, err); got != want {
			t.Errorf("error = %q, want %q", got, want)
		}
	})
	t.Run("load-size-ten-group-maxuint64-overflow", func(t *testing.T) {
		// The official probe (overflow_src.bin): header + sizeupvalues +
		// the MaxUint64 ten-group encoding as the source size.
		chunk := append([]byte{}, header...)
		chunk = append(chunk, 0x01)
		chunk = append(chunk, tenMax...)
		_, err := undumpChunk(t, chunk, "@probe.lua")
		want := "probe.lua: bad binary format (integer overflow)"
		if got := undumpErrorString(t, err); got != want {
			t.Errorf("error = %q, want %q", got, want)
		}
	})
}

// TestUndumpNameNormalization pins the luaU_undump name normalization
// (lundump.c:315-321) through the error decoration, against the official
// probe run: every rendering below was captured from the reference build.
func TestUndumpNameNormalization(t *testing.T) {
	t1 := readCorpusFile(t, "t1.luac")
	bad := withByte(t1, 1, 'X') // "not a binary chunk" fires first
	cases := []struct {
		name string
		want string
	}{
		{"@x.lua", "x.lua: bad binary format (not a binary chunk)"},
		{"=xyz", "xyz: bad binary format (not a binary chunk)"},
		{"=(load)", "(load): bad binary format (not a binary chunk)"},
		{"plain", "plain: bad binary format (not a binary chunk)"},
		{"", ": bad binary format (not a binary chunk)"},
		{"\x1bLuaFake", "binary string: bad binary format (not a binary chunk)"},
		{"\x1b", "binary string: bad binary format (not a binary chunk)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := undumpChunk(t, bad, tc.name)
			if got := undumpErrorString(t, err); got != tc.want {
				t.Errorf("name %q: error = %q, want %q", tc.name, got, tc.want)
			}
		})
	}
}

// TestUndumpDeviationRejections pins the three registered golua54
// deviations (each probe-verified against the official release build):
// the official tolerates what golua54 rejects, and the official's
// tolerance outcome is documented in the test comments.
func TestUndumpDeviationRejections(t *testing.T) {
	t.Run("unknown-constant-tag", func(t *testing.T) {
		// t2's float constant 1.5: tag 0x13 (LUA_VNUMFLT) → 0xf3
		// (unknown variant). Official release: the switch default arm
		// (lua_assert(0), compiled out) leaves the slot nil, the lost
		// 8 payload bytes misalign the cascade, and the probe rendered
		// "truncated chunk". golua54 rejects the malformed tag itself.
		t2 := readCorpusFile(t, "t2.luac")
		pat := append([]byte{0x13}, floatLE(1.5)...)
		idx := bytes.Index(t2, pat)
		if idx < 0 || bytes.Contains(t2[idx+1:], pat) {
			t.Fatalf("float-tag pattern not unique in t2 (idx %d)", idx)
		}
		_, err := undumpChunk(t, withByte(t2, idx, 0xf3), "@probe.lua")
		want := "probe.lua: bad binary format (corrupted chunk)"
		if got := undumpErrorString(t, err); got != want {
			t.Errorf("error = %q, want %q", got, want)
		}
	})
	t.Run("sizeupvalues-byte-mismatch", func(t *testing.T) {
		// t1: main descriptor count 1; the closure byte at offset 31
		// claims 2 (and separately 0). Official release: loads and runs
		// normally (probe-verified; the equality assert is debug-only).
		// golua54 rejects either mismatch.
		t1 := readCorpusFile(t, "t1.luac")
		for _, byteVal := range []byte{0x02, 0x00} {
			_, err := undumpChunk(t, withByte(t1, 31, byteVal), "@probe.lua")
			want := "probe.lua: bad binary format (corrupted chunk)"
			if got := undumpErrorString(t, err); got != want {
				t.Errorf("byte %#x: error = %q, want %q", byteVal, got, want)
			}
		}
	})
	t.Run("upvalue-names-count-quirk-inert", func(t *testing.T) {
		// t1's tail: upvaluenames count 0x81 → 0x85 (5). The official
		// quirk (lundump.c:251-253) renormalizes any non-zero count to
		// the descriptor count, so the chunk still loads — probe-verified
		// LOAD-OK. golua54 mirrors the quirk: same outcome, names intact.
		t1 := readCorpusFile(t, "t1.luac")
		if t1[len(t1)-6] != 0x81 {
			t.Fatalf("t1 tail framing changed: %x", t1[len(t1)-6:])
		}
		p, err := undumpChunk(t, withByte(t1, len(t1)-6, 0x85), "@probe.lua")
		if err != nil {
			t.Fatalf("quirk chunk must load: %v", err)
		}
		if len(p.Upvalues) != 1 || p.Upvalues[0].Name != "_ENV" {
			t.Errorf("upvalues = %+v, want [{_ENV ...}]", p.Upvalues)
		}
	})
}

// TestUndumpStringEdges pins the constant-string slot rules: the NULL
// encoding is a format error in non-nullable slots (loadString), and the
// short/long boundary round-trips at exactly maxShortLen (40).
func TestUndumpStringEdges(t *testing.T) {
	header := headerBytes(t)
	// Canonical minimal chunk: source "@s.lua", no code, one upvalue
	// descriptor (_ENV instack idx0 kind0) named "_ENV", no debug.
	base := append([]byte{}, header...)
	base = append(base,
		0x01,                               // sizeupvalues byte
		0x86, '@', 's', '.', 'l', 'u', 'a', // source "@s.lua" (5 chars + NUL)
		0x80, 0x80, // linedefined, lastlinedefined
		0x00, 0x00, 0x00, // numparams, is_vararg, maxstacksize
		0x80, // sizecode 0
	)
	tail := []byte{
		0x81, 0x01, 0x00, 0x00, // upvalues: 1 descriptor (instack, idx, kind)
		0x80,             // sizeprotos 0
		0x80, 0x80, 0x80, // lineinfo, abslineinfo, locvars counts 0
		0x81, 0x85, '_', 'E', 'N', 'V', // upvaluenames: count 1, name "_ENV"
	}

	t.Run("null-constant-string-rejected", func(t *testing.T) {
		// sizek 1 + tag 0x04 (LUA_VSHRSTR) + size 0x80 (NULL): the
		// official loadString errors "bad format for constant string"
		// (lundump.c:137-142) — a distinct shape from truncation.
		chunk := append([]byte{}, base...)
		chunk = append(chunk, 0x81, 0x04, 0x80)
		chunk = append(chunk, tail...)
		_, err := undumpChunk(t, chunk, "@probe.lua")
		want := "probe.lua: bad binary format (bad format for constant string)"
		if got := undumpErrorString(t, err); got != want {
			t.Errorf("error = %q, want %q", got, want)
		}
	})
	t.Run("short-long-boundary-round-trip", func(t *testing.T) {
		// K = [40 a's (LUA_VSHRSTR, size 0xa9), 41 b's (LUA_VLNGSTR,
		// size 0xaa)] — the maxShortLen boundary from both sides. The
		// chunk is canonical: undump→dump must reproduce it exactly.
		chunk := append([]byte{}, base...)
		chunk = append(chunk, 0x82) // sizek 2
		chunk = append(chunk, 0x04, 0xa9)
		chunk = append(chunk, bytes.Repeat([]byte("a"), 40)...)
		chunk = append(chunk, 0x14, 0xaa)
		chunk = append(chunk, bytes.Repeat([]byte("b"), 41)...)
		chunk = append(chunk, tail...)

		p, err := undumpChunk(t, chunk, "@probe.lua")
		if err != nil {
			t.Fatalf("undump boundary chunk: %v", err)
		}
		if len(p.K) != 2 {
			t.Fatalf("constants = %d, want 2", len(p.K))
		}
		if p.K[0].Kind() != value.KindString || p.K[0].Str() != strings.Repeat("a", 40) {
			t.Errorf("K[0] = %v, want 40 a's", p.K[0].Kind())
		}
		if p.K[1].Kind() != value.KindString || p.K[1].Str() != strings.Repeat("b", 41) {
			t.Errorf("K[1] = %v, want 41 b's", p.K[1].Kind())
		}
		got := dumpProto(t, p, false)
		if d := firstDiff(got, chunk); d >= 0 {
			t.Errorf("boundary round-trip diverges at offset %d:\n got: %x\nwant: %x", d, got, chunk)
		}
	})
}

// TestUndumpMutationBattery is the BC-003 fuzz-resistance sweep: every
// single-byte mutation (XOR 0xff) of every official golden must produce
// either a proto or a well-formed *runtime.Error — never a panic, never
// a raw Go I/O error (bytes.Reader sources fail only at EOF), and never
// an error outside the official "<name>: bad binary format (<reason>)"
// grammar. The full differential fuzz battery lands with BC-006.
func TestUndumpMutationBattery(t *testing.T) {
	for _, name := range []string{"t1", "t2", "t3", "t4", "t5", "t6", "t1s"} {
		golden := readCorpusFile(t, name+".luac")
		loaded, rejected := 0, 0
		for i := 1; i < len(golden); i++ { // byte 0 is the dispatch byte
			mut := withByte(golden, i, golden[i]^0xff)
			p, err := func() (p *bytecode.Proto, err error) {
				defer func() {
					if r := recover(); r != nil {
						t.Fatalf("undump %s mutation at %d panicked: %v", name, i, r)
					}
				}()
				return undumpChunk(t, mut, "@"+name+".lua")
			}()
			if err == nil {
				loaded++
				if p == nil {
					t.Fatalf("undump %s mutation at %d: nil proto with nil error", name, i)
				}
				continue
			}
			rejected++
			msg := undumpErrorString(t, err) // asserts *runtime.Error + string value
			if !strings.Contains(msg, ": bad binary format (") {
				t.Fatalf("undump %s mutation at %d: error outside official grammar: %q", name, i, msg)
			}
		}
		t.Logf("%s: %d mutations loaded, %d rejected", name, loaded, rejected)
	}
}
