package fuzz

import (
	"bytes"
	"testing"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/compiler"
	"github.com/huism/golua54/internal/lexer"
	"github.com/huism/golua54/internal/loader"
	"github.com/huism/golua54/internal/parser"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// seedDump compiles src and returns the complete binary chunk (signature
// included) through the same pipeline the string.dump native rides:
// lexer -> parser -> compiler.CompileMain -> bytecode.Dump. The seed is
// self-contained (no captured hex), so it cannot rot when the compiler or
// the dump layout evolves — a broken seed fails the sanity check below
// instead of silently weakening every mutation derived from it.
func seedDump(t testing.TB, src, chunkname string, strip bool) []byte {
	t.Helper()
	block, perr := parser.Parse(lexer.NewString(src))
	if perr != nil {
		t.Fatalf("seed parse: %v", perr)
	}
	main, cerr := compiler.New(chunkname).CompileMain(block)
	if cerr != nil {
		t.Fatalf("seed compile: %v", cerr)
	}
	var buf []byte
	w := bytecode.Writer(func(b []byte) error { buf = append(buf, b...); return nil })
	if err := bytecode.Dump(main, w, strip); err != nil {
		t.Fatalf("seed dump: %v", err)
	}
	return buf
}

// loadOutcome runs one binary-chunk load and returns a comparable outcome
// token: "fn" for a successful function load, "err:<msg>" for a Lua error
// object. It asserts the BC-006 load contract on every input:
//   - exactly one outcome (a function value, or a Lua error object with a
//     non-empty string message) — never both, never neither;
//   - no Go-level error ever surfaces: the loader's defensive Go-error arm
//     (raw I/O failure past io.EOF) has no official counterpart, and
//     strings.Reader cannot produce one;
//   - a successful outcome carries a function-kind value; an error outcome
//     carries a non-empty string (the undump "<name>: bad binary format
//     (<why>)" family).
func loadOutcome(t testing.TB, src []byte) string {
	t.Helper()
	L := runtime.NewState()
	fn, errObj, gerr := loader.Load(L, string(src), "@fuzz.lua", loader.ModeNil, L.Globals().Wrap())
	if gerr != nil {
		t.Fatalf("Go-level error must never surface: %v", gerr)
	}
	fnNil, errNil := fn.IsNil(), errObj.IsNil()
	switch {
	case !fnNil && errNil:
		if fn.Kind() != value.KindFunction {
			t.Fatalf("success outcome kind = %v, want function", fn.Kind())
		}
		return "fn"
	case fnNil && !errNil:
		if !errObj.IsString() {
			t.Fatalf("error object kind = %v, want string", errObj.Kind())
		}
		if msg := errObj.Str(); msg != "" {
			return "err:" + msg
		}
		t.Fatal("Lua error object with an empty message")
		return ""
	default:
		t.Fatalf("outcome shape: fn nil = %v, error object nil = %v", fnNil, errNil)
		return ""
	}
}

// FuzzChunkLoad asserts the binary-chunk load path never panics, never
// exhausts memory, never hangs, and never lies (BC-006, ADR-0010 bounded
// reads): arbitrary bytes behind the binary signature must always produce
// exactly one well-formed outcome (loadOutcome), deterministically.
//
// The harness prepends the signature byte (LUA_SIGNATURE[0], 0x1b) so
// every input rides the loader's binary dispatch — the text path has its
// own battery (FuzzParser). Seeds: a valid full dump and its stripped
// form (compiled in-test), truncations across every structural offset of
// the seed, all-zeros / all-0xFF payloads, a saturated size-count field
// (max LEB128 continuation — the bounded reader must reject it instead of
// allocating), and fixed junk.
//
// The fuzzed chunk is never executed: a legitimate program may loop
// forever or allocate without bound, so the battery covers the load path
// (undump structure validation) only.
func FuzzChunkLoad(f *testing.F) {
	const seedSrc = "local t = {1, 2, 3}\nreturn t[2] + 1\n"
	full := seedDump(f, seedSrc, "@fuzzseed.lua", false)
	strip := seedDump(f, seedSrc, "@fuzzseed.lua", true)

	// Seed sanity: both valid forms must load as functions, or every
	// mutation derived from them would prove nothing.
	if got := loadOutcome(f, full); got != "fn" {
		f.Fatalf("valid full-dump seed outcome = %q, want fn", got)
	}
	if got := loadOutcome(f, strip); got != "fn" {
		f.Fatalf("valid stripped-dump seed outcome = %q, want fn", got)
	}

	// The harness prepends 0x1b; seeds carry the payload after it.
	f.Add(full[1:])
	f.Add(strip[1:])
	// Truncations across the structural offsets: signature tail, header
	// body (31 bytes), the upvalue-count byte (32), the source-size field,
	// and deep into the proto sections.
	for _, n := range []int{1, 3, 4, 5, 12, 30, 31, 32, 33, 40, 60, len(full) - 2, len(full) - 1} {
		if n > 0 && n <= len(full)-1 {
			f.Add(full[1 : 1+n])
		}
	}
	f.Add(make([]byte, 40))                             // all zeros
	f.Add(bytes.Repeat([]byte{0xFF}, 40))               // all 0xFF
	f.Add([]byte("Lua"))                                // signature tail only
	f.Add(append(bytes.Repeat([]byte{0x41}, 31), 0x01)) // header junk + count byte
	// Saturated size-count seed: the valid 32-byte header (preamble +
	// upvalue count) followed by the source string's size field at its
	// LEB128 maximum (eight continuation bytes + 0x7F). The bounded reader
	// must answer "truncated chunk" / "integer overflow" without allocating
	// proportionally to the claimed size (ADR-0010).
	huge := append(append([]byte{}, full[:32]...), bytes.Repeat([]byte{0xFF}, 8)...)
	huge = append(huge, 0x7F)
	f.Add(huge[1:])

	f.Fuzz(func(t *testing.T, data []byte) {
		src := append([]byte{byte(0x1b)}, data...)
		got1 := loadOutcome(t, src)
		got2 := loadOutcome(t, src)
		if got1 != got2 {
			t.Fatalf("nondeterministic load: %q then %q", got1, got2)
		}
	})
}
