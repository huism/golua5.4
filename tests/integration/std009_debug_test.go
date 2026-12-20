package integration

// STD-009 — the debug library end-to-end through the REAL compiler + VM +
// harness. The probes (testdata/scripts/debug_lib/d1..d8) are the official
// Lua 5.4.9 captures taken BEFORE the implementation ran (golden discipline,
// CLAUDE.md §6); the repo copies are md5-guarded below so any drift between
// the testdata and the canonical capture fails loudly rather than passing
// silently.
//
// The captures pin the official HOST frame structure: the official
// interpreter executes the main chunk inside its C main body 'pmain'
// (lua.c:626-668, invoked via lua_pcall at lua.c:682), so the bottom frame
// visible to Lua code is a C frame rendered "\t[C]: in ?" in tracebacks (d7)
// and counted by level queries (d3's level 2 = the main frame, whose caller
// is non-Lua -> NULL name/namewhat). The harness reproduces that structure
// with a pmain-mirror runner native (tests/harness runChunk).
//
// d6 avoids printing the default string-metatable ADDRESS (the non-
// deterministic "table: 0x..." rendering) — it pins type() and the __index
// presence instead, so the golden stays byte-stable.
//
// The probes are pure computation/output (no file side effects), so unlike
// the os battery they need no fixture chdir.

import (
	"bytes"
	"crypto/md5"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/huism/golua54/tests/harness"
)

// debugLibDir is the canonical battery location (the testdata/scripts/<lib>_lib
// convention shared with the STD-003..008 batteries). Resolved to an absolute
// path at init (tests run from the package directory).
var debugLibDir = func() string {
	d, err := filepath.Abs(filepath.Join("..", "..", "testdata", "scripts", "debug_lib"))
	if err != nil {
		panic("debugLibDir: " + err.Error()) // the test binary always runs from the package dir
	}
	return d
}()

// debugScriptMD5 are the canonical probe-script hashes (the official 5.4.9
// reference build captures). Drift fails the test — the traceback frame lines
// and decorated queries pin chunk names AND line numbers.
var debugScriptMD5 = map[string]string{
	"d1_surface.lua":       "159987014e97f163b5e542ca2577faf6",
	"d2_getinfo.lua":       "78df3a9ccd1b1a1d6f8341acd576e36b",
	"d3_getinfo_level.lua": "81e9defd14ad5d490032c4df6bbf196b",
	"d4_local.lua":         "94e024a056fbf35889bcde5e9d1c1770",
	"d5_upvalue.lua":       "6ea676fe36d7992da241c36fa8a7dd5b",
	"d6_meta.lua":          "7b6c70dd6632642dba15893b6b7a3ba4",
	"d7_traceback.lua":     "a0b4219749db93d0a2e09e2601dff436",
	"d8_hook.lua":          "00256480136365134303b59b92798e49",
}

// debugGoldenMD5 are the canonical golden-output hashes (the capture's pure
// stdout — the reference build's exit code is 0 for every probe).
var debugGoldenMD5 = map[string]string{
	"d1_surface.out":       "d2296e0169db8581ed57531b347cf7cb",
	"d2_getinfo.out":       "d40eab98b307f4314f243c3716421e5c",
	"d3_getinfo_level.out": "118e6c71a46549699ae7d7b1caee118a",
	"d4_local.out":         "eb3ec7abf8c3ada3288f98122bda8d3c",
	"d5_upvalue.out":       "0a78b4a0c513e5b30588161ad3095103",
	"d6_meta.out":          "1697a4765601e7356a937458eeebb224",
	"d7_traceback.out":     "c9758ece6c03a519cf4b286bf637b5fe",
	"d8_hook.out":          "779a55571441c5a3a204afd0306dbc10",
}

// wantDebugHash asserts data's md5 matches want (the provenance-guard shape of
// std008_os_test.go's wantOSHash).
func wantDebugHash(t *testing.T, what, name string, data []byte, want string) {
	t.Helper()
	if sum := fmt.Sprintf("%x", md5.Sum(data)); sum != want {
		t.Fatalf("%s %s md5 = %s, want %s — the repo copy diverged from the canonical capture; re-copy from the md5-verified source before continuing",
			what, name, sum, want)
	}
}

// readDebugProbe returns the md5-guarded probe source and golden.
func readDebugProbe(t *testing.T, name string) (src, golden string) {
	t.Helper()
	script := name + ".lua"
	raw, err := os.ReadFile(filepath.Join(debugLibDir, script))
	if err != nil {
		t.Fatalf("read script %s: %v", script, err)
	}
	wantDebugHash(t, "script", script, raw, debugScriptMD5[script])
	goldenName := name + ".out"
	gold, err := os.ReadFile(filepath.Join(debugLibDir, goldenName))
	if err != nil {
		t.Fatalf("read golden %s: %v", goldenName, err)
	}
	wantDebugHash(t, "golden", goldenName, gold, debugGoldenMD5[goldenName])
	return string(raw), string(gold)
}

func TestStd009GoldenProbes(t *testing.T) {
	probes := []string{
		"d1_surface", "d2_getinfo", "d3_getinfo_level", "d4_local",
		"d5_upvalue", "d6_meta", "d7_traceback", "d8_hook",
	}
	for _, name := range probes {
		t.Run(name, func(t *testing.T) {
			src, golden := readDebugProbe(t, name)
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
