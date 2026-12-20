package differential

// STD-009 live differential: the debug library runs against BOTH the official
// Lua 5.4.9 binary (refLua, ~/code/lua-ref) and golua54's real
// compiler+VM+harness, over the canonical probe set (testdata/scripts/debug_lib
// — the twin md5 map follows the os_lib_diff precedent). Coverage: the
// 17-function surface (d1), getinfo's function form (d2), the level-form
// getinfo with the frame-name NULL arm (d3), getlocal/setlocal (d4), upvalue
// access including the join semantics (d5), the raw metatable get/set (d6),
// the traceback with the official host's bottom "[C]: in ?" frame (d7), the
// hook arm/disarm cycle (d8), and the uncaught-error channel (d9 — the error
// decoration and the boundary propagation through the runner frame).
//
// d9 is the only probe that exits non-zero: the official prints the decorated
// error plus the msghandler traceback to stderr, and the differential compares
// the decorated FIRST stderr line (the "<binary>: " prefix stripped) against
// golua54's boundary error object — the package_lib_diff/os_lib_diff shape.
// The full msghandler traceback is the host's (lua.c) responsibility, not the
// harness channel's.
//
// The probes are pure computation/output (no filesystem side effects), so —
// unlike the os/io batteries — the golua54 side needs no temp dir; the
// official side still gets a fresh one (runOfficial executes the script from
// cwd, so the official's chunk name is the bare "dN.lua", matching the
// harness's "@dN.lua" short_src).

import (
	"bytes"
	"crypto/md5"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huism/golua54/tests/harness"
)

// debugDiffDir is the canonical battery location (twin of the integration
// battery's debugLibDir).
var debugDiffDir = filepath.Join("..", "..", "testdata", "scripts", "debug_lib")

// debugDiffScriptMD5 are the canonical probe-script hashes (the official 5.4.9
// reference build captures) — the provenance guard against silent drift between
// this copy and the integration twin. d9_err carries no golden (.out): its
// channel is stderr/exit code, differential-only.
var debugDiffScriptMD5 = map[string]string{
	"d1_surface.lua":       "159987014e97f163b5e542ca2577faf6",
	"d2_getinfo.lua":       "78df3a9ccd1b1a1d6f8341acd576e36b",
	"d3_getinfo_level.lua": "81e9defd14ad5d490032c4df6bbf196b",
	"d4_local.lua":         "94e024a056fbf35889bcde5e9d1c1770",
	"d5_upvalue.lua":       "6ea676fe36d7992da241c36fa8a7dd5b",
	"d6_meta.lua":          "7b6c70dd6632642dba15893b6b7a3ba4",
	"d7_traceback.lua":     "a0b4219749db93d0a2e09e2601dff436",
	"d8_hook.lua":          "00256480136365134303b59b92798e49",
	"d9_err.lua":           "b96a5c632cecc9a46966d1cc2918575c",
}

// debugDiffSetup copies the probe into a fresh temp dir and returns the
// md5-guarded source + the dir (the official side's chunk name must be the
// bare "dN.lua").
func debugDiffSetup(t *testing.T, name string) (src, dir string) {
	t.Helper()
	script := name + ".lua"
	raw, err := os.ReadFile(filepath.Join(debugDiffDir, script))
	if err != nil {
		t.Fatalf("read script %s: %v", script, err)
	}
	if sum := fmt.Sprintf("%x", md5.Sum(raw)); sum != debugDiffScriptMD5[script] {
		t.Fatalf("script %s md5 = %s, want %s — the repo copy diverged from the canonical capture",
			script, sum, debugDiffScriptMD5[script])
	}
	dir = t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, script), raw, 0o644); err != nil {
		t.Fatalf("write script: %v", err)
	}
	return string(raw), dir
}

func TestDebugLibraryDifferential(t *testing.T) {
	lua := refLua(t)
	probes := []string{
		"d1_surface", "d2_getinfo", "d3_getinfo_level", "d4_local",
		"d5_upvalue", "d6_meta", "d7_traceback", "d8_hook", "d9_err",
	}
	for _, name := range probes {
		t.Run(name, func(t *testing.T) {
			src, dir := debugDiffSetup(t, name)

			// Official side: the reference binary over the probe.
			stdout, stderr, exitCode := runOfficial(t, lua, name, dir, "", nil)

			// golua54 side: same source through the real compiler+VM+harness.
			var out bytes.Buffer
			runErr := harness.Run(name+".lua", src, &out)
			if runErr != nil && !harness.IsLuaError(runErr) {
				t.Fatalf("harness/compile error: %v", runErr)
			}

			if exitCode == 0 {
				if runErr != nil {
					t.Fatalf("golua54 errored, official did not: %v", runErr)
				}
				got, want := out.String(), stdout
				if got != want {
					t.Errorf("stdout differs from the official output (%d vs %d bytes)",
						len(got), len(want))
					gl, wl := strings.Split(got, "\n"), strings.Split(want, "\n")
					for i := 0; i < len(gl) && i < len(wl); i++ {
						if gl[i] != wl[i] {
							t.Errorf("first difference at line %d:\n golua54: %q\n official: %q",
								i+1, gl[i], wl[i])
							break
						}
					}
				}
				return
			}
			// Uncaught-error channel (d9_err): the decorated first stderr line
			// (the "<binary>: " prefix stripped) vs golua54's boundary error.
			if runErr == nil {
				t.Fatalf("official exited %d, golua54 did not error", exitCode)
			}
			wantMsg := firstLine(stderr)
			wantMsg = strings.TrimPrefix(wantMsg, lua+": ")
			if got := harness.LuaError(runErr).Error(); got != wantMsg {
				t.Errorf("error = %q, want %q", got, wantMsg)
			}
		})
	}
}
