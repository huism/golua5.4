package bytecode_test

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"os"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/compiler"
	"github.com/huism/golua54/internal/lexer"
	"github.com/huism/golua54/internal/parser"
	"github.com/huism/golua54/internal/value"
)

// BC-002 corpus tests: golua54's Dump output must be byte-identical to
// the official Lua 5.4.9 luac -o captures in testdata/bytecode/official/
// (md5-guarded; provenance in that directory's README). The compiler
// pipeline runs the real lexer/parser/compiler over the captured source
// chunks with the official chunkname convention ("@<name>.lua").

const officialDir = "../../testdata/bytecode/official"

// corpusMD5 guards the official .luac captures (the .lua sources are the
// capture inputs, listed in testdata/bytecode/official/README.md).
var corpusMD5 = map[string]string{
	"t1.luac":  "e91fb3e36934a9cf48ad5130cedb0229",
	"t2.luac":  "7087e36a779a93a48b845852a6ea36ef",
	"t3.luac":  "2d8b5a4ca0ee5f7cf878b1577827b4e5",
	"t4.luac":  "4722339f0d56c96a7177895399e24ea8",
	"t5.luac":  "37ef85cc63ce7f5df60c6b45530386f3",
	"t6.luac":  "27442f21efd893bc6d995355e70162f1",
	"t1s.luac": "70a5969be2037134cffe9e06b3673aff",
}

func readCorpusFile(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(officialDir + "/" + name)
	if err != nil {
		t.Fatalf("read corpus file %s: %v", name, err)
	}
	if want, ok := corpusMD5[name]; ok {
		sum := md5.Sum(data)
		if got := hex.EncodeToString(sum[:]); got != want {
			t.Fatalf("corpus %s md5 = %s, want %s (golden corrupted or tampered)",
				name, got, want)
		}
	}
	return data
}

// dumpCompiled runs the real pipeline over src and dumps the main proto.
func dumpCompiled(t *testing.T, chunkname, src string, strip bool) []byte {
	t.Helper()
	block, perr := parser.Parse(lexer.NewString(src))
	if perr != nil {
		t.Fatalf("parse %q: %v", chunkname, perr)
	}
	main, cerr := compiler.New(chunkname).CompileMain(block)
	if cerr != nil {
		t.Fatalf("compile %q: %v", chunkname, cerr)
	}
	var buf bytes.Buffer
	w := func(data []byte) error {
		_, err := buf.Write(data)
		return err
	}
	if err := bytecode.Dump(main, w, strip); err != nil {
		t.Fatalf("dump %q: %v", chunkname, err)
	}
	return buf.Bytes()
}

// firstDiff returns the first differing offset, or min(len) when one side
// is a strict prefix of the other, or -1 when equal.
func firstDiff(got, want []byte) int {
	for i := 0; i < len(got) && i < len(want); i++ {
		if got[i] != want[i] {
			return i
		}
	}
	if len(got) != len(want) {
		return min(len(got), len(want))
	}
	return -1
}

// TestDumpCorpusByteIdentical is the BC-002 acceptance: every corpus
// chunk dumps byte-identical to the official capture. The corpus pins
// source inheritance (t4/t5/t6), nested protos, locvars (incl. the
// numeric-for "(for state)" trio, t5), lineinfo deltas, abslineinfo
// anchors (t6), upvalue descriptors and names (_ENV, t5's captured x),
// constants of every reachable kind (t2/t3), long-string tagging (t3),
// and the main-chunk shape (all).
func TestDumpCorpusByteIdentical(t *testing.T) {
	for _, name := range []string{"t1", "t2", "t3", "t4", "t5", "t6"} {
		t.Run(name, func(t *testing.T) {
			src := string(readCorpusFile(t, name+".lua"))
			want := readCorpusFile(t, name+".luac")
			got := dumpCompiled(t, "@"+name+".lua", src, false)
			if d := firstDiff(got, want); d >= 0 {
				lo := max(d-8, 0)
				hig := min(d+16, len(got))
				hiw := min(d+16, len(want))
				t.Errorf("chunk %s diverges at offset %d (got len %d, want len %d):\n got[%d:%d]: %x\nwant[%d:%d]: %x",
					name, d, len(got), len(want), lo, hig, got[lo:hig], lo, hiw, want[lo:hiw])
			}
		})
	}
}

// TestDumpStripGolden pins the strip shape against the official
// `luac -s` capture: the source collapses to NULL and the four debug
// counts go to zero while code, constants, and the upvalue descriptors
// survive (t1s.luac, 65 bytes).
func TestDumpStripGolden(t *testing.T) {
	src := string(readCorpusFile(t, "t1.lua"))
	want := readCorpusFile(t, "t1s.luac")
	got := dumpCompiled(t, "@t1.lua", src, true)
	if d := firstDiff(got, want); d >= 0 {
		t.Errorf("strip dump diverges at offset %d (got len %d, want len %d):\n got: %x\nwant: %x",
			d, len(got), len(want), got, want)
	}
}

// TestDumpHandcraftedConstantTags exercises the constant-tag arms the
// compiler never emits (NIL/FALSE/TRUE — the official reserves dedicated
// opcodes for those, verified on t2) plus the short/long string boundary
// at maxShortLen. The expected bytes are hand-computed from the format
// (no implementation code involved).
func TestDumpHandcraftedConstantTags(t *testing.T) {
	p := &bytecode.Proto{
		SourceName: "@x.lua",
		K: []value.Value{
			value.Nil(),
			value.Bool(false),
			value.Bool(true),
			value.Int(42),
			value.Float(1.5),
			value.Str(strings.Repeat("a", 40)), // short boundary: 40 == maxShortLen
			value.Str(strings.Repeat("b", 41)), // long: 41 > maxShortLen
		},
	}
	var buf bytes.Buffer
	w := func(data []byte) error {
		_, err := buf.Write(data)
		return err
	}
	if err := bytecode.Dump(p, w, false); err != nil {
		t.Fatalf("Dump: %v", err)
	}
	header, _ := hex.DecodeString("1b4c7561540019930d0a1a0a0408087856" +
		"0000000000000000000000" + "287740") // 31 bytes, official capture t1[0:31]
	want := append([]byte{}, header...)
	want = append(want,
		0x00,                               // main sizeupvalues: raw dumpByte (luaU_dump ldump.c:226; reader loadByte)
		0x87, '@', 'x', '.', 'l', 'u', 'a', // source "@x.lua": 6 chars + NUL = size 7
		0x80, 0x80, // linedefined, lastlinedefined
		0x00, 0x00, 0x00, // numparams, is_vararg, maxstacksize
		0x80,             // sizecode 0
		0x87,             // sizek 7
		0x00, 0x01, 0x11, // LUA_VNIL / LUA_VFALSE / LUA_VTRUE — no payloads
		0x03, 0x2a, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, // LUA_VNUMINT 42 LE
		0x13, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0xf8, 0x3f, // LUA_VNUMFLT 1.5 LE
		0x04, 0xa9, // LUA_VSHRSTR + size 41
	)
	want = append(want, strings.Repeat("a", 40)...)
	want = append(want, 0x14, 0xaa) // LUA_VLNGSTR + size 42
	want = append(want, strings.Repeat("b", 41)...)
	want = append(want, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80) // upvalues, protos, 4 debug counts
	if !bytes.Equal(buf.Bytes(), want) {
		d := firstDiff(buf.Bytes(), want)
		t.Errorf("handcrafted dump diverges at offset %d:\n got: %x\nwant: %x", d, buf.Bytes(), want)
	}
}
