package loader

// BC-004 binary-chunk battery: the loader's integration with
// bytecode.Undump (the luaU_undump / lundump.c mirror). Every expectation
// traces to a probe-verified official outcome — nothing here is invented:
//
//   - the p37 capture (2026-12-18, official Lua 5.4.9 reference build;
//     testdata/scripts/package_lib/p37_binary_load.lua + .out, golden md5
//     fb32696f3f8b3c1522fac7f2cef0660e): the loadfile / function-reader /
//     string-path arms, the checkmode membership semantics ('t'/'b'/'tb'),
//     the lundump error decorations ("=bad" -> "bad", "=(load)" ->
//     "(load)", binary-data default chunkname -> "binary string"), and the
//     load() env binding (the official-compiled "return x" reads env.x);
//   - the BC-003 probe battery (33 chunks, /tmp capture 2026-12-18): the
//     exact "bad binary format (<reason>)" strings reproduced below;
//   - the corpus luac captures (md5-guarded in readBinFixture, the same
//     provenance as internal/bytecode's corpusMD5): t1-t6 execute through
//     the loader exactly as the official executes them.
//
// The official lua_load binding contract (lapi.c:1095-1104): the slot-0
// binding is GUARDED with nupvalues >= 1 — a 0-upvalue main chunk is simply
// left unbound (no UB on the binding path); luaF_initupvals (lfunc.c:48-59)
// makes every other slot a closed nil upvalue. The 0-upvalue arm below is
// pathological input (the official luac always emits the _ENV upvalue for
// main chunks); the registered deviation is the VM-side bounds-checked
// diagnostic where a release-build official would read upvals[0] out of
// bounds.

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
	// The VM wiring seam (vm/wire.go init): the execution arms below run
	// the loaded closures for real, exactly as the harness links it
	// (harness.go:91). vm imports neither loader nor the stdlib, so there
	// is no cycle.
	_ "github.com/huism/golua54/internal/vm"
)

const (
	binCorpusDir = "../../testdata/bytecode/official"
	binPkgDir    = "../../testdata/scripts/package_lib"
)

// readBinFixture reads an md5-guarded fixture (the drift-fails-the-test
// provenance guard shape shared with the corpus and probe batteries).
func readBinFixture(t *testing.T, path, wantMD5 string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture %s: %v", path, err)
	}
	sum := md5.Sum(data)
	if got := hex.EncodeToString(sum[:]); got != wantMD5 {
		t.Fatalf("fixture %s md5 = %s, want %s — the copy diverged from the md5-verified source; re-copy before continuing",
			path, got, wantMD5)
	}
	return data
}

// callLoaded executes fn with args and nresults (the funcIdx pattern: push
// at Top, Call, read back at funcIdx) and returns the result values. The
// stack is popped back to funcIdx on every path the test reaches.
func callLoaded(t *testing.T, L *runtime.State, fn value.Value, args []value.Value, nresults int) []value.Value {
	t.Helper()
	funcIdx := L.Top()
	if err := L.Push(fn); err != nil {
		t.Fatalf("push fn: %v", err)
	}
	for _, a := range args {
		if err := L.Push(a); err != nil {
			t.Fatalf("push arg: %v", err)
		}
	}
	if err := L.Call(funcIdx, nresults); err != nil {
		t.Fatalf("call: %v", err)
	}
	out := make([]value.Value, nresults)
	for i := range out {
		out[i] = L.Get(funcIdx + i)
	}
	if err := L.SetTop(funcIdx); err != nil {
		t.Fatalf("pop: %v", err)
	}
	return out
}

// sameObject reports whether a and b denote the same object (nil arms
// compare nilness; non-nil arms compare kind + payload identity — the
// wrapped-table identity the slot-0 binding preserves).
func sameObject(a, b value.Value) bool {
	if a.IsNil() || b.IsNil() {
		return a.IsNil() && b.IsNil()
	}
	return a.Kind() == b.Kind() && a.Object() == b.Object()
}

// withBinByte returns a copy of data with byte off replaced (the mutation
// shape shared with the BC-003 header-error battery).
func withBinByte(data []byte, off int, val byte) []byte {
	out := append([]byte{}, data...)
	out[off] = val
	return out
}

// TestLoadBinaryCorpusExecute loads the corpus chunks through Load (the
// collected-source path — what LoadFile/LoadStdin funnel into) and executes
// them: the official .luac captures run end-to-end through the loader, with
// the results the official reference build produces for the same sources.
// t2/t5/t6 execute through the p37 battery arms 10/11/12 instead: they read
// stdlib globals (string.rep / print / select), and the internal test
// package cannot import the stdlib (base imports loader — the cycle); the
// probe channels run them against the full library set on both sides.
func TestLoadBinaryCorpusExecute(t *testing.T) {
	chunks := []struct {
		name string
		md5  string
	}{
		{"t1", "e91fb3e36934a9cf48ad5130cedb0229"},
		{"t3", "2d8b5a4ca0ee5f7cf878b1577827b4e5"},
		{"t4", "4722339f0d56c96a7177895399e24ea8"},
	}
	for _, c := range chunks {
		t.Run(c.name, func(t *testing.T) {
			chunk := readBinFixture(t, binCorpusDir+"/"+c.name+".luac", c.md5)
			L := runtime.NewState()
			top, frames := L.Top(), L.FrameCount()
			// Load takes the FULL chunk (the signature byte dispatches
			// internally; ldo.c:1021 reads it first).
			fn, errObj, gerr := Load(L, string(chunk), "@"+c.name+".lua", ModeNil, L.Globals().Wrap())
			if gerr != nil {
				t.Fatalf("Load: %v", gerr)
			}
			if !errObj.IsNil() {
				t.Fatalf("Load: unexpected error object %v", errObj)
			}
			if fn.IsNil() {
				t.Fatal("Load returned no function")
			}
			if L.Top() != top || L.FrameCount() != frames {
				t.Errorf("state not balanced after Load: top %d/%d, frames %d/%d", L.Top(), L.FrameCount(), top, frames)
			}
			switch c.name {
			case "t1": // return 1
				got := callLoaded(t, L, fn, nil, 1)
				if s := value.ToString(got[0]); s != "1" {
					t.Errorf("t1 result = %q, want %q", s, "1")
				}
			case "t3": // return 2147483648, 1.5, "hello", <45 x's>
				got := callLoaded(t, L, fn, nil, 4)
				want := []string{"2147483648", "1.5", "hello", strings.Repeat("x", 45)}
				for i := range got {
					if s := value.ToString(got[i]); s != want[i] {
						t.Errorf("result %d = %q, want %q", i+1, s, want[i])
					}
				}
			case "t4": // local function f(a) return a+1 end; return f(41)
				got := callLoaded(t, L, fn, nil, 1)
				if s := value.ToString(got[0]); s != "42" {
					t.Errorf("t4 result = %q, want %q", s, "42")
				}
			}
			if top2, frames2 := L.Top(), L.FrameCount(); top2 != top || frames2 != frames {
				t.Errorf("state not balanced after execute: top %d/%d, frames %d/%d", top2, frames2, top, frames)
			}
		})
	}
}

// TestLoadBinaryReaderStreaming feeds the t4 capture through LoadReader at
// three pump geometries. The undump is structure-driven: it reads exactly
// the bytes the chunk declares and never requests one past the last section
// (no trailing EOF call — unlike the text path, where the main chunk needs
// EOF; ldo.c:1024 hands the ZIO straight to luaU_undump). The truncated,
// mid-stream-raise and goFail-priority arms pin the pumpReader error
// routing: the format error rides the errObj channel so the goFail
// priority survives exactly as the text path's parse-error routing gives
// it, and a reader raise panics *runtime.Error through Undump's frame to
// the protection boundary (the official longjmp mirror).
func TestLoadBinaryReaderStreaming(t *testing.T) {
	t4 := readBinFixture(t, binCorpusDir+"/t4.luac", "4722339f0d56c96a7177895399e24ea8")

	t.Run("single-fill", func(t *testing.T) {
		L := runtime.NewState()
		top, frames := L.Top(), L.FrameCount()
		reader, calls := chunkReader(string(t4))
		fn, errObj, gerr := LoadReader(L, reader, "(load)", ModeDefault, L.Globals().Wrap())
		if gerr != nil || !errObj.IsNil() || fn.IsNil() {
			t.Fatalf("LoadReader = (%v, %v, %v); want a loaded function", fn, errObj, gerr)
		}
		if *calls != 1 {
			t.Errorf("reader calls = %d, want 1 (structure-driven: no EOF call)", *calls)
		}
		got := callLoaded(t, L, fn, nil, 1)
		if s := value.ToString(got[0]); s != "42" {
			t.Errorf("result = %q, want %q", s, "42")
		}
		if L.Top() != top || L.FrameCount() != frames {
			t.Errorf("state not balanced: top %d/%d, frames %d/%d", L.Top(), L.FrameCount(), top, frames)
		}
	})

	t.Run("one-byte-fills", func(t *testing.T) {
		L := runtime.NewState()
		var chunks []string
		for _, b := range t4 {
			chunks = append(chunks, string([]byte{b}))
		}
		reader, calls := chunkReader(chunks...)
		fn, errObj, gerr := LoadReader(L, reader, "(load)", ModeDefault, L.Globals().Wrap())
		if gerr != nil || !errObj.IsNil() || fn.IsNil() {
			t.Fatalf("LoadReader = (%v, %v, %v); want a loaded function", fn, errObj, gerr)
		}
		if *calls != len(t4) {
			t.Errorf("reader calls = %d, want %d (one per byte)", *calls, len(t4))
		}
		got := callLoaded(t, L, fn, nil, 1)
		if s := value.ToString(got[0]); s != "42" {
			t.Errorf("result = %q, want %q", s, "42")
		}
	})

	t.Run("irregular-fills", func(t *testing.T) {
		L := runtime.NewState()
		// A deterministic irregular split of the 138-byte chunk (sums to 138).
		sizes := []int{7, 1, 30, 2, 13, 41, 5, 22, 9, 8}
		var chunks []string
		off := 0
		for _, n := range sizes {
			chunks = append(chunks, string(t4[off:off+n]))
			off += n
		}
		if off != len(t4) {
			t.Fatalf("split geometry bug: %d != %d", off, len(t4))
		}
		reader, calls := chunkReader(chunks...)
		fn, errObj, gerr := LoadReader(L, reader, "(load)", ModeDefault, L.Globals().Wrap())
		if gerr != nil || !errObj.IsNil() || fn.IsNil() {
			t.Fatalf("LoadReader = (%v, %v, %v); want a loaded function", fn, errObj, gerr)
		}
		if *calls != len(sizes) {
			t.Errorf("reader calls = %d, want %d (one per chunk)", *calls, len(sizes))
		}
		got := callLoaded(t, L, fn, nil, 1)
		if s := value.ToString(got[0]); s != "42" {
			t.Errorf("result = %q, want %q", s, "42")
		}
	})

	t.Run("truncated-stream", func(t *testing.T) {
		// 20 of 138 bytes: the header cannot complete -> the official
		// "truncated chunk" at the reader-path default decoration (p37 arm
		// 7 pinned "(load): bad binary format (truncated chunk)").
		L := runtime.NewState()
		top, frames := L.Top(), L.FrameCount()
		reader, calls := chunkReader(string(t4[:20]))
		fn, errObj, gerr := LoadReader(L, reader, "(load)", ModeDefault, L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("LoadReader: %v", gerr)
		}
		if !fn.IsNil() {
			t.Errorf("fn = %v; want nil on a truncated chunk", fn)
		}
		want := "(load): bad binary format (truncated chunk)"
		if !errObj.IsString() || errObj.Str() != want {
			t.Errorf("errObj = %v, want %q", errObj, want)
		}
		if *calls != 2 {
			t.Errorf("reader calls = %d, want 2 (the fill + the EOF call)", *calls)
		}
		if L.Top() != top || L.FrameCount() != frames {
			t.Errorf("state not balanced: top %d/%d, frames %d/%d", L.Top(), L.FrameCount(), top, frames)
		}
	})

	t.Run("mid-stream-raise", func(t *testing.T) {
		// A raise from the reader unwinds through pumpReader.Read and
		// Undump's frame to the protection boundary — the official longjmp
		// from inside luaZ_fill to luaD_protectedparser (the p31
		// discipline), with the state balanced.
		L := runtime.NewState()
		top, frames := L.Top(), L.FrameCount()
		calls := 0
		reader := runtime.WrapFunction(&runtime.Function{
			Native: func(L *runtime.State) (int, error) {
				calls++
				if calls == 1 {
					_ = L.Push(value.Str(string(t4[:10])))
					return 1, nil
				}
				return 0, &runtime.Error{Value: value.Str("late")}
			},
		})
		fn, errObj, gerr := LoadReader(L, reader, "(load)", ModeDefault, L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("LoadReader: %v", gerr)
		}
		if !fn.IsNil() {
			t.Errorf("fn = %v; want nil on a reader raise", fn)
		}
		if !errObj.IsString() || errObj.Str() != "late" {
			t.Errorf("errObj = %v, want the string \"late\" (the object passes through unchanged)", errObj)
		}
		if calls != 2 {
			t.Errorf("reader calls = %d, want 2", calls)
		}
		if L.Top() != top || L.FrameCount() != frames {
			t.Errorf("state not balanced: top %d/%d, frames %d/%d", L.Top(), L.FrameCount(), top, frames)
		}
	})

	t.Run("go-fail-priority", func(t *testing.T) {
		// A Go-level failure inside a reader call has no official
		// counterpart: the truncated undump's format error must NOT
		// preempt it — the goFail priority the text path gives (the outer
		// check below the boundary) survives the errObj-channel routing.
		L := runtime.NewState()
		goErr := errors.New("go-fail")
		calls := 0
		reader := runtime.WrapFunction(&runtime.Function{
			Native: func(L *runtime.State) (int, error) {
				calls++
				if calls == 1 {
					_ = L.Push(value.Str(string(t4[:10])))
					return 1, nil
				}
				return 0, goErr
			},
		})
		fn, errObj, gerr := LoadReader(L, reader, "(load)", ModeDefault, L.Globals().Wrap())
		if !fn.IsNil() {
			t.Errorf("fn = %v; want nil on a Go failure", fn)
		}
		if !errObj.IsNil() {
			t.Errorf("errObj = %v; want nil (a Go failure is not a Lua value)", errObj)
		}
		if gerr == nil || gerr.Error() != "go-fail" {
			t.Errorf("gerr = %v, want the recorded Go failure", gerr)
		}
	})
}

// TestPumpReaderContract pins the pumpReader io.Reader geometry directly
// (the unit level the streaming test above covers end-to-end): a
// zero-length read never pumps and never EOFs (the io.Reader contract —
// io.ReadFull never passes an empty dst in practice), a short serve leaves
// the remainder for the next read, the refill pumps on exhaustion, and a
// post-EOZ stream keeps answering io.EOF.
func TestPumpReaderContract(t *testing.T) {
	chunks := [][]byte{[]byte("abc"), []byte("de")}
	i, calls := 0, 0
	pr := &pumpReader{pump: func() ([]byte, bool) {
		calls++
		if i >= len(chunks) {
			return nil, false // EOZ (the pump's nil/empty result)
		}
		c := chunks[i]
		i++
		return c, true
	}}
	if n, err := pr.Read(nil); n != 0 || err != nil || calls != 0 {
		t.Errorf("zero-length Read = (%d, %v) with %d pump calls; want (0, nil) and no pump", n, err, calls)
	}
	if n, err := pr.Read(make([]byte, 5)); n != 3 || err != nil {
		t.Errorf("partial serve = (%d, %v); want (3, nil)", n, err)
	}
	if n, err := pr.Read(make([]byte, 5)); n != 2 || err != nil {
		t.Errorf("refill serve = (%d, %v); want (2, nil)", n, err)
	}
	if n, err := pr.Read(make([]byte, 1)); n != 0 || err != io.EOF {
		t.Errorf("post-EOZ Read = (%d, %v); want (0, io.EOF)", n, err)
	}
	if calls != 3 {
		t.Errorf("pump calls = %d, want 3 (one per chunk + the EOZ decider; the empty read never pumps)", calls)
	}
}

// TestLoadBinaryModeArms pins the checkmode membership semantics through
// the Load surface (p37 arms 3/4): ModeNil skips the check (the loadfile
// NULL default), any mode containing 'b' accepts binary, and a mode
// without it renders the bare official message (no chunkname decoration —
// checkmode throws via luaO_pushfstring + luaD_throw, ldo.c:1009-1015).
func TestLoadBinaryModeArms(t *testing.T) {
	t1 := readBinFixture(t, binCorpusDir+"/t1.luac", "e91fb3e36934a9cf48ad5130cedb0229")
	cases := []struct {
		label string
		mode  string
		ok    bool
		want  string
	}{
		{"nil", ModeNil, true, ""},
		{"b", "b", true, ""},
		{"bt", "bt", true, ""},
		{"tb", "tb", true, ""},
		{"t", "t", false, "attempt to load a binary chunk (mode is 't')"},
		{"empty", "", false, "attempt to load a binary chunk (mode is '')"},
	}
	for _, c := range cases {
		t.Run("mode-"+c.label, func(t *testing.T) {
			L := runtime.NewState()
			fn, errObj, gerr := Load(L, string(t1), "@t1.lua", c.mode, L.Globals().Wrap())
			if gerr != nil {
				t.Fatalf("Load: %v", gerr)
			}
			if c.ok {
				if fn.IsNil() {
					t.Fatalf("mode %q: fn = nil, errObj = %v; want a loaded function", c.mode, errObj)
				}
				got := callLoaded(t, L, fn, nil, 1)
				if s := value.ToString(got[0]); s != "1" {
					t.Errorf("mode %q: result = %q, want %q", c.mode, s, "1")
				}
				return
			}
			if !fn.IsNil() {
				t.Errorf("mode %q: fn = %v; want nil", c.mode, fn)
			}
			if !errObj.IsString() || errObj.Str() != c.want {
				t.Errorf("mode %q: errObj = %v, want %q", c.mode, errObj, c.want)
			}
		})
	}

	// The reader path accepts the membership mode too (the flipped
	// loader_test subtest pins the 't' rejection through LoadReader).
	t.Run("reader-tb-accepts", func(t *testing.T) {
		t4 := readBinFixture(t, binCorpusDir+"/t4.luac", "4722339f0d56c96a7177895399e24ea8")
		L := runtime.NewState()
		reader, _ := chunkReader(string(t4))
		fn, errObj, gerr := LoadReader(L, reader, "(load)", "tb", L.Globals().Wrap())
		if gerr != nil || !errObj.IsNil() || fn.IsNil() {
			t.Fatalf("LoadReader = (%v, %v, %v); want a loaded function", fn, errObj, gerr)
		}
		got := callLoaded(t, L, fn, nil, 1)
		if s := value.ToString(got[0]); s != "42" {
			t.Errorf("result = %q, want %q", s, "42")
		}
	})
}

// TestLoadBinaryErrorRouting reproduces the BC-003 probe battery's exact
// reason strings through the Load surface: every structural failure rides
// the Lua channel (fn nil + errObj the decorated message + gerr nil), the
// chunkname decoration being the '@'-stripped name (lundump.c:312-318).
func TestLoadBinaryErrorRouting(t *testing.T) {
	t1 := readBinFixture(t, binCorpusDir+"/t1.luac", "e91fb3e36934a9cf48ad5130cedb0229")
	mutations := []struct {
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
	for _, m := range mutations {
		t.Run(m.note, func(t *testing.T) {
			L := runtime.NewState()
			fn, errObj, gerr := Load(L, string(withBinByte(t1, m.off, m.val)), "@t1.lua", ModeNil, L.Globals().Wrap())
			if gerr != nil {
				t.Fatalf("Load: %v (a format failure is a Lua value, never a Go error)", gerr)
			}
			if !fn.IsNil() {
				t.Errorf("fn = %v; want nil", fn)
			}
			want := "t1.lua: bad binary format (" + m.why + ")"
			if !errObj.IsString() || errObj.Str() != want {
				t.Errorf("errObj = %v, want %q", errObj, want)
			}
		})
	}
	// k=0 is not in the list: through Load an empty source is the TEXT path
	// (the valid empty program), not a truncation — the k=0 truncation shape
	// is pinned at the undump level by the BC-003 battery.
	for _, k := range []int{5, 20, 30, 31, 40, 80} {
		t.Run("truncated", func(t *testing.T) {
			L := runtime.NewState()
			fn, errObj, gerr := Load(L, string(t1[:k]), "@t1.lua", ModeNil, L.Globals().Wrap())
			if gerr != nil {
				t.Fatalf("Load: %v", gerr)
			}
			if !fn.IsNil() {
				t.Errorf("fn = %v; want nil", fn)
			}
			want := "t1.lua: bad binary format (truncated chunk)"
			if !errObj.IsString() || errObj.Str() != want {
				t.Errorf("truncate at %d: errObj = %v, want %q", k, errObj, want)
			}
		})
	}
}

// TestLoadBinaryChunknameNormalization pins the undumpName renderings
// through Load (lundump.c:312-318; p37 arms 6/8): '@'/'=' strip the marker,
// a binary-data default chunkname (load()'s string path defaults to the
// source itself, lbaselib.c:395) normalizes to "binary string", and a bare
// name passes through verbatim.
func TestLoadBinaryChunknameNormalization(t *testing.T) {
	t1 := readBinFixture(t, binCorpusDir+"/t1.luac", "e91fb3e36934a9cf48ad5130cedb0229")
	bad := withBinByte(t1, 4, 0x00) // version mismatch payload
	trunc := t1[:20]                // truncated payload
	cases := []struct {
		name      string
		chunk     []byte
		chunkname string
		want      string
	}{
		{"equals-strip", bad, "=bad", "bad: bad binary format (version mismatch)"},
		{"at-strip", bad, "@x/y.lua", "x/y.lua: bad binary format (version mismatch)"},
		{"bare-name", bad, "plain", "plain: bad binary format (version mismatch)"},
		{"binary-string", trunc, string(trunc), "binary string: bad binary format (truncated chunk)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			L := runtime.NewState()
			fn, errObj, gerr := Load(L, string(c.chunk), c.chunkname, ModeNil, L.Globals().Wrap())
			if gerr != nil {
				t.Fatalf("Load: %v", gerr)
			}
			if !fn.IsNil() {
				t.Errorf("fn = %v; want nil", fn)
			}
			if !errObj.IsString() || errObj.Str() != c.want {
				t.Errorf("errObj = %v, want %q", errObj, c.want)
			}
		})
	}
}

// TestLoadBinaryEnvBinding pins the slot-0 binding through both loader
// paths (p37 arm 9 + lapi.c:1095-1104): the official-compiled "return x"
// reads its global through the _ENV upvalue — a custom env table yields
// its x, the globals (x unset) yield nil. The reader arm proves the same
// binding on the streaming path.
func TestLoadBinaryEnvBinding(t *testing.T) {
	t7 := readBinFixture(t, binPkgDir+"/t7env.bin", "2f8d0395a567c29f3ba0d5d72c7d5758")

	newEnv := func(t *testing.T) value.Value {
		t.Helper()
		envT := table.New()
		if err := envT.Set(value.Str("x"), value.Int(99)); err != nil {
			t.Fatalf("set x: %v", err)
		}
		return envT.Wrap()
	}

	t.Run("load-custom-env", func(t *testing.T) {
		L := runtime.NewState()
		fn, errObj, gerr := Load(L, string(t7), "@t7env.bin", ModeNil, newEnv(t))
		if gerr != nil || !errObj.IsNil() || fn.IsNil() {
			t.Fatalf("Load = (%v, %v, %v); want a loaded function", fn, errObj, gerr)
		}
		got := callLoaded(t, L, fn, nil, 1)
		if s := value.ToString(got[0]); s != "99" {
			t.Errorf("result = %q, want %q (env.x through the slot-0 binding)", s, "99")
		}
	})

	t.Run("load-globals-nil", func(t *testing.T) {
		L := runtime.NewState()
		fn, errObj, gerr := Load(L, string(t7), "@t7env.bin", ModeNil, L.Globals().Wrap())
		if gerr != nil || !errObj.IsNil() || fn.IsNil() {
			t.Fatalf("Load = (%v, %v, %v); want a loaded function", fn, errObj, gerr)
		}
		got := callLoaded(t, L, fn, nil, 1)
		if !got[0].IsNil() {
			t.Errorf("result = %v, want nil (globals carry no x; `return x` yields nil, not an error)", got[0])
		}
	})

	t.Run("reader-custom-env", func(t *testing.T) {
		L := runtime.NewState()
		reader, _ := chunkReader(string(t7))
		fn, errObj, gerr := LoadReader(L, reader, "@t7env.bin", ModeDefault, newEnv(t))
		if gerr != nil || !errObj.IsNil() || fn.IsNil() {
			t.Fatalf("LoadReader = (%v, %v, %v); want a loaded function", fn, errObj, gerr)
		}
		got := callLoaded(t, L, fn, nil, 1)
		if s := value.ToString(got[0]); s != "99" {
			t.Errorf("result = %q, want %q (the streaming path binds slot 0 the same way)", s, "99")
		}
	})
}

// TestLoadFileBinaryArms runs the file path end-to-end: a temp-dir fixture
// loads and executes, the corruption decoration carries the bare file path
// (the '@'-stripped chunkname), and the mode check precedes the undump.
func TestLoadFileBinaryArms(t *testing.T) {
	t1 := readBinFixture(t, binCorpusDir+"/t1.luac", "e91fb3e36934a9cf48ad5130cedb0229")
	dir := t.TempDir()
	path := filepath.Join(dir, "chunk.bin")
	if err := os.WriteFile(path, t1, 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	t.Run("load-and-execute", func(t *testing.T) {
		L := runtime.NewState()
		fn, errObj, gerr := LoadFile(L, path, ModeNil, L.Globals().Wrap())
		if gerr != nil || !errObj.IsNil() || fn.IsNil() {
			t.Fatalf("LoadFile = (%v, %v, %v); want a loaded function", fn, errObj, gerr)
		}
		got := callLoaded(t, L, fn, nil, 1)
		if s := value.ToString(got[0]); s != "1" {
			t.Errorf("result = %q, want %q", s, "1")
		}
	})

	t.Run("corrupted-decoration", func(t *testing.T) {
		badPath := filepath.Join(dir, "bad.bin")
		if err := os.WriteFile(badPath, withBinByte(t1, 4, 0x00), 0o644); err != nil {
			t.Fatalf("write fixture: %v", err)
		}
		L := runtime.NewState()
		fn, errObj, gerr := LoadFile(L, badPath, ModeNil, L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("LoadFile: %v", gerr)
		}
		if !fn.IsNil() {
			t.Errorf("fn = %v; want nil", fn)
		}
		want := badPath + ": bad binary format (version mismatch)"
		if !errObj.IsString() || errObj.Str() != want {
			t.Errorf("errObj = %v, want %q", errObj, want)
		}
	})

	t.Run("mode-check-first", func(t *testing.T) {
		L := runtime.NewState()
		fn, errObj, gerr := LoadFile(L, path, "t", L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("LoadFile: %v", gerr)
		}
		if !fn.IsNil() {
			t.Errorf("fn = %v; want nil", fn)
		}
		want := "attempt to load a binary chunk (mode is 't')"
		if !errObj.IsString() || errObj.Str() != want {
			t.Errorf("errObj = %v, want %q", errObj, want)
		}
	})
}

// TestLoadFileBinaryAfterComment pins the files.lua:572-579 shape ("loading
// binary file with initial comment", CONF-001): the official loadfilex tests
// the first VALID character for the binary signature AFTER skipping a leading
// '#' comment (lauxlib.c:814-822), so a comment line followed by the
// signature makes the whole file binary. The pre-fix strip collapsed the
// comment to a '\n' placeholder unconditionally, the signature never reached
// Load's dispatch, and the payload parsed as text — files.lua died at :577
// ("unexpected symbol near '<\27>'"). The fixture is the official-compiled
// t1.luac corpus chunk (returns 1).
func TestLoadFileBinaryAfterComment(t *testing.T) {
	t1 := readBinFixture(t, binCorpusDir+"/t1.luac", "e91fb3e36934a9cf48ad5130cedb0229")
	dir := t.TempDir()
	path := filepath.Join(dir, "commented.bin")
	// The official comment line carries a NUL before its newline
	// (files.lua:573); the skip scans to the '\n' regardless.
	payload := append([]byte("#this is a comment for a binary file\x00\n"), t1...)
	if err := os.WriteFile(path, payload, 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	L := runtime.NewState()
	fn, errObj, gerr := LoadFile(L, path, ModeNil, L.Globals().Wrap())
	if gerr != nil || !errObj.IsNil() || fn.IsNil() {
		t.Fatalf("LoadFile = (%v, %v, %v); want a loaded function", fn, errObj, gerr)
	}
	got := callLoaded(t, L, fn, nil, 1)
	if s := value.ToString(got[0]); s != "1" {
		t.Errorf("result = %q, want %q", s, "1")
	}
}

// TestWrapUndumpedMain pins the binding shape directly (lfunc.c:48-59 +
// lapi.c:1095-1104): every slot a closed upvalue, slot 0 the env when at
// least one descriptor exists, the remaining slots nil. The 0-slot arm is
// the pathological input the official luac never emits (the binding is
// guarded, not UB — the deviation is the VM-side diagnostic on reference).
func TestWrapUndumpedMain(t *testing.T) {
	L := runtime.NewState()
	envW := L.Globals().Wrap()
	descSets := [][]bytecode.Upvaldesc{
		nil,
		{{Name: "_ENV", InStack: true, Idx: 0, Kind: 0}},
		{
			{Name: "_ENV", InStack: true, Idx: 0, Kind: 0},
			{Name: "a", InStack: false, Idx: 0, Kind: 1},
			{Name: "b", InStack: false, Idx: 1, Kind: 1},
		},
	}
	for _, descs := range descSets {
		t.Run("slots", func(t *testing.T) {
			fn := wrapUndumpedMain(&bytecode.Proto{SourceName: "@w.lua", Upvalues: descs}, envW)
			f, ok := runtime.AsFunction(fn)
			if !ok {
				t.Fatalf("wrapUndumpedMain returned a non-function value")
			}
			cl := f.Closure
			if cl == nil {
				t.Fatal("closure is nil")
			}
			if len(cl.Upvalues) != len(descs) {
				t.Fatalf("upvalue slots = %d, want %d", len(cl.Upvalues), len(descs))
			}
			if len(descs) >= 1 {
				uv := cl.Upvalues[0]
				if uv.Owner != nil {
					t.Errorf("slot 0 is open (Owner set); want the closed shape")
				}
				if !sameObject(uv.Value, envW) {
					t.Errorf("slot 0 = %v; want the env binding", uv.Value)
				}
			}
			for j := 1; j < len(descs); j++ {
				uv := cl.Upvalues[j]
				if uv.Owner != nil {
					t.Errorf("slot %d is open (Owner set); want the closed shape", j)
				}
				if !uv.Value.IsNil() {
					t.Errorf("slot %d = %v; want closed nil (luaF_initupvals)", j, uv.Value)
				}
			}
		})
	}
}

// TestLoadBinaryMultiUpvalueChunk runs the binding through the full
// Undump path on a handcrafted two-descriptor main proto (dumped through
// golua54's own BC-002 writer — the official luac never emits a
// multi-upvalue MAIN chunk, so this arm is golua54-internal geometry: the
// binding contract, not an official-capture shape). The 0-descriptor arm
// pins that a pathological chunk loads without error and loads unbound.
func TestLoadBinaryMultiUpvalueChunk(t *testing.T) {
	dumpChunk := func(t *testing.T, p *bytecode.Proto) []byte {
		t.Helper()
		var buf bytes.Buffer
		w := func(data []byte) error {
			_, err := buf.Write(data)
			return err
		}
		if err := bytecode.Dump(p, w, false); err != nil {
			t.Fatalf("Dump: %v", err)
		}
		return buf.Bytes()
	}

	t.Run("two-descriptors", func(t *testing.T) {
		chunk := dumpChunk(t, &bytecode.Proto{
			SourceName: "@multi.lua",
			Upvalues: []bytecode.Upvaldesc{
				{Name: "_ENV", InStack: true, Idx: 0, Kind: 0},
				{Name: "outer", InStack: false, Idx: 1, Kind: 1},
			},
		})
		L := runtime.NewState()
		envW := L.Globals().Wrap()
		fn, errObj, gerr := Load(L, string(chunk), "@multi.lua", ModeNil, envW)
		if gerr != nil || !errObj.IsNil() || fn.IsNil() {
			t.Fatalf("Load = (%v, %v, %v); want a loaded function", fn, errObj, gerr)
		}
		f, ok := runtime.AsFunction(fn)
		if !ok {
			t.Fatal("loaded value is not a function")
		}
		cl := f.Closure
		if len(cl.Upvalues) != 2 {
			t.Fatalf("upvalue slots = %d, want 2", len(cl.Upvalues))
		}
		if cl.Upvalues[0].Owner != nil || !sameObject(cl.Upvalues[0].Value, envW) {
			t.Errorf("slot 0 = %v (open=%v); want the closed env binding", cl.Upvalues[0].Value, cl.Upvalues[0].Owner != nil)
		}
		if cl.Upvalues[1].Owner != nil || !cl.Upvalues[1].Value.IsNil() {
			t.Errorf("slot 1 = %v; want closed nil (luaF_initupvals)", cl.Upvalues[1].Value)
		}
	})

	t.Run("zero-descriptors", func(t *testing.T) {
		chunk := dumpChunk(t, &bytecode.Proto{SourceName: "@zero.lua"})
		L := runtime.NewState()
		fn, errObj, gerr := Load(L, string(chunk), "@zero.lua", ModeNil, L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("Load: %v (the guarded binding makes a 0-upvalue main chunk loadable)", gerr)
		}
		if !errObj.IsNil() || fn.IsNil() {
			t.Fatalf("Load = (%v, %v); want a loaded function", fn, errObj)
		}
		f, ok := runtime.AsFunction(fn)
		if !ok {
			t.Fatal("loaded value is not a function")
		}
		if len(f.Closure.Upvalues) != 0 {
			t.Errorf("upvalue slots = %d, want 0 (unbound — lua_load's nupvalues >= 1 guard)", len(f.Closure.Upvalues))
		}
	})
}
