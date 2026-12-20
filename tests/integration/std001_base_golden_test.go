package integration

// STD-001 — the base-library CLOSURE battery: the protect/render/warn surface
// (error/pcall/xpcall/print/tostring/warn) that the STD-001 closure migrated
// out of tests/harness into internal/stdlib/base as verbatim lbaselib.c
// mirrors. The probes (testdata/scripts/base_lib/b1..b7) are the official
// Lua 5.4.9 captures taken BEFORE the expectations were pinned (golden
// discipline, CLAUDE.md §6); the repo copies are md5-guarded below so any
// drift between the testdata and the canonical capture fails loudly rather
// than passing silently.
//
// This battery complements the inline s01..s06 battery in std001_base_test.go
// (the value/iterator/raw-accessor globals) and the bare-state unit tests in
// internal/stdlib/base. It pins the full frame geometry the harness provides:
//
//   - The decoration geometry (b2, b3, b7): the official luaL_error channels
//     its message through luaL_where(L, 1) (lauxlib.c:235-243) — the position
//     of the frame that called the C function. A Lua caller frame decorates
//     "src:line: "; a C caller frame (e.g. a function called directly by pcall,
//     or the pcall frame itself between the raiser and the main chunk) has no
//     line -> "". The s01..s06 battery's bare comparisons hold because every
//     raiser there is called directly by pcall (a C caller); here the Lua-caller
//     (decorated) arm is pinned too. The CLI msghandler (lua.c:135-147) only
//     appends the traceback — it never adds the position prefix.
//   - The error level counting (b2): under pcall(fN) the stack is error's C
//     frame (0), fN (1), pcall's C frame (2), the main chunk (3) — so level 2
//     hits a C frame (bare) and level 3 reaches the main chunk.
//   - The warn channel (b6, b7): the warnfoff/warnfon/warnfcont protocol, the
//     "@on"/"@off" control messages (tocont parts are never control), the
//     check-first argument vocabulary, and __name reachability through the RAW
//     getmetafield.
//
// b6 is a WARN-ONLY probe: the official writes warnings to the process stderr,
// so its golden is the stderr capture. The harness routes both streams to one
// buffer (harness NewEnv SetStreams(_, out, out)), and b6 prints nothing to
// stdout, so the merged buffer equals the stderr capture and the
// stdout/stderr interleaving question (official stdout is block-buffered when
// redirected, stderr unbuffered) does not arise. Every other probe is
// stdout-only (all errors are caught through pcall and printed).
//
// The reference-kind pointer tails (tostring/print of table/function/thread)
// are machine-specific and not byte-comparable across implementations (the cg06
// count caliber; the registered tostring deviation renders v.Object() per
// ADR-0002) — b5 pins only the kind PREFIX via sub(), never the address.

import (
	"bytes"
	"crypto/md5"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/huism/golua54/tests/harness"
)

// baseLibDir is the canonical battery location (the testdata/scripts/<lib>_lib
// convention shared with the STD-003..009 batteries). Resolved to an absolute
// path at init (tests run from the package directory).
var baseLibDir = func() string {
	d, err := filepath.Abs(filepath.Join("..", "..", "testdata", "scripts", "base_lib"))
	if err != nil {
		panic("baseLibDir: " + err.Error()) // the test binary always runs from the package dir
	}
	return d
}()

// baseScriptMD5 are the canonical probe-script hashes (the official 5.4.9
// reference build captures). Drift fails the test — the decoration lines pin
// chunk names AND line numbers.
var baseScriptMD5 = map[string]string{
	"b1_surface.lua":       "943b83b925f53d4a1eaa6fe2f5fbcbc7",
	"b2_error_levels.lua":  "0a893926ac0402bd884ea7c7f5f07909",
	"b3_pcall_xpcall.lua":  "0fa1d4cecbeb5ee4b28e8c8a1c98554a",
	"b4_print.lua":         "065f1ba36e3e41217cd085023d6d13c8",
	"b5_tostring.lua":      "b27bb976c6824d60c54ba7a6237fad90",
	"b6_warn_protocol.lua": "eb7f470e57d8f498ea68d4544b077da9",
	"b7_warn_checks.lua":   "0804aef50bad5ee297b0f6b5d80da218",
}

// baseGoldenMD5 are the canonical golden-output hashes (the reference build's
// exit code is 0 for every probe). b6's golden is the STDERR capture (the
// others are stdout — see the file doc).
var baseGoldenMD5 = map[string]string{
	"b1_surface.out":       "2d31b0c5bc57e0b29203339a50aaafb4",
	"b2_error_levels.out":  "249e0a64c9d91005665e848045b94622",
	"b3_pcall_xpcall.out":  "246462d0450066152622fb192b5f14db",
	"b4_print.out":         "924a75b576e99a1af4ad00e2247883cf",
	"b5_tostring.out":      "eecc9070ecaa838d529f9310a1e33d5d",
	"b6_warn_protocol.out": "d39680119feab0c303004e2597458060",
	"b7_warn_checks.out":   "b35923f035dc20448a5d11730eff3803",
}

// wantBaseHash asserts data's md5 matches want (the provenance-guard shape of
// std009_debug_test.go's wantDebugHash).
func wantBaseHash(t *testing.T, what, name string, data []byte, want string) {
	t.Helper()
	if sum := fmt.Sprintf("%x", md5.Sum(data)); sum != want {
		t.Fatalf("%s %s md5 = %s, want %s — the repo copy diverged from the canonical capture; re-copy from the md5-verified source before continuing",
			what, name, sum, want)
	}
}

// readBaseProbe returns the md5-guarded probe source and golden.
func readBaseProbe(t *testing.T, name string) (src, golden string) {
	t.Helper()
	script := name + ".lua"
	raw, err := os.ReadFile(filepath.Join(baseLibDir, script))
	if err != nil {
		t.Fatalf("read script %s: %v", script, err)
	}
	wantBaseHash(t, "script", script, raw, baseScriptMD5[script])
	goldenName := name + ".out"
	gold, err := os.ReadFile(filepath.Join(baseLibDir, goldenName))
	if err != nil {
		t.Fatalf("read golden %s: %v", goldenName, err)
	}
	wantBaseHash(t, "golden", goldenName, gold, baseGoldenMD5[goldenName])
	return string(raw), string(gold)
}

func TestStd001BaseGoldenProbes(t *testing.T) {
	probes := []string{
		"b1_surface", "b2_error_levels", "b3_pcall_xpcall", "b4_print",
		"b5_tostring", "b6_warn_protocol", "b7_warn_checks",
	}
	for _, name := range probes {
		t.Run(name, func(t *testing.T) {
			src, golden := readBaseProbe(t, name)
			var out bytes.Buffer
			if err := harness.Run(name+".lua", src, &out); err != nil {
				t.Fatalf("harness error: %v\noutput so far:\n%s", err, out.String())
			}
			if got := out.String(); got != golden {
				diffLines(t, got, golden)
			}
		})
	}
}
