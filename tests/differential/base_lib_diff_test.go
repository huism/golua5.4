package differential

// STD-001 live differential: the base-library closure surface (error/pcall/
// xpcall/print/tostring/warn) runs against BOTH the official Lua 5.4.9 binary
// (refLua, ~/code/lua-ref) and golua54's real compiler+VM+harness, over the
// canonical probe set (testdata/scripts/base_lib — the twin md5 map follows the
// debug_lib_diff precedent). Coverage: the 23-name surface (b1), the error
// level counting + the luaL_where decoration geometry (b2), the pcall/xpcall
// check vocabulary + result flow (b3), print's streaming write caliber (b4),
// tostring's arms + the reference-kind prefix (b5), the warn channel protocol
// (b6), warn's check vocabulary + __name reachability (b7), and the uncaught
// error channel (b8).
//
// Stream caliber: every probe writes to EXACTLY ONE stream — b1..b5 and b7 are
// stdout-only (all errors are caught through pcall and printed), b6 is the
// warn-only probe (the official writes warnings to the process stderr). The
// harness routes both streams to one buffer (NewEnv SetStreams(_, out, out)),
// so for an exit-0 probe the merged golua54 buffer equals the official's
// stdout+stderr concatenation byte-for-byte (the other stream is empty, so the
// merge order is unambiguous). b6's golden-side stream is therefore the
// official's stderr.
//
// b8 is the only probe that exits non-zero (the d9_err shape): the official
// prints the decorated error plus the msghandler traceback to stderr, and the
// differential compares the decorated FIRST stderr line (the "<binary>: "
// prefix stripped) against golua54's boundary error object. The full
// msghandler traceback is the host's (lua.c) responsibility, not the harness
// channel's. b8 carries no stdout golden (.out) — it is differential-only.
//
// The probes are pure computation/output (no filesystem side effects), so —
// unlike the os/io batteries — the golua54 side needs no temp dir; the
// official side still gets a fresh one (runOfficial executes the script from
// cwd, so the official's chunk name is the bare "bN.lua", matching the
// harness's "@bN.lua" short_src).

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

// baseDiffDir is the canonical battery location (twin of the integration
// battery's baseLibDir).
var baseDiffDir = filepath.Join("..", "..", "testdata", "scripts", "base_lib")

// baseDiffScriptMD5 are the canonical probe-script hashes (the official 5.4.9
// reference build captures) — the provenance guard against silent drift between
// this copy and the integration twin. b8_uncaught carries no golden (.out):
// its channel is stderr/exit code, differential-only.
var baseDiffScriptMD5 = map[string]string{
	"b1_surface.lua":       "943b83b925f53d4a1eaa6fe2f5fbcbc7",
	"b2_error_levels.lua":  "0a893926ac0402bd884ea7c7f5f07909",
	"b3_pcall_xpcall.lua":  "0fa1d4cecbeb5ee4b28e8c8a1c98554a",
	"b4_print.lua":         "065f1ba36e3e41217cd085023d6d13c8",
	"b5_tostring.lua":      "b27bb976c6824d60c54ba7a6237fad90",
	"b6_warn_protocol.lua": "eb7f470e57d8f498ea68d4544b077da9",
	"b7_warn_checks.lua":   "0804aef50bad5ee297b0f6b5d80da218",
	"b8_uncaught.lua":      "642c4afa228e2028e1b7587bf182457a",
}

// baseDiffSetup copies the probe into a fresh temp dir and returns the
// md5-guarded source + the dir (the official side's chunk name must be the
// bare "bN.lua").
func baseDiffSetup(t *testing.T, name string) (src, dir string) {
	t.Helper()
	script := name + ".lua"
	raw, err := os.ReadFile(filepath.Join(baseDiffDir, script))
	if err != nil {
		t.Fatalf("read script %s: %v", script, err)
	}
	if sum := fmt.Sprintf("%x", md5.Sum(raw)); sum != baseDiffScriptMD5[script] {
		t.Fatalf("script %s md5 = %s, want %s — the repo copy diverged from the canonical capture",
			script, sum, baseDiffScriptMD5[script])
	}
	dir = t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, script), raw, 0o644); err != nil {
		t.Fatalf("write script: %v", err)
	}
	return string(raw), dir
}

func TestBaseLibraryDifferential(t *testing.T) {
	lua := refLua(t)
	probes := []string{
		"b1_surface", "b2_error_levels", "b3_pcall_xpcall", "b4_print",
		"b5_tostring", "b6_warn_protocol", "b7_warn_checks", "b8_uncaught",
	}
	for _, name := range probes {
		t.Run(name, func(t *testing.T) {
			src, dir := baseDiffSetup(t, name)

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
				// Each probe writes to exactly one stream (see the file doc),
				// so the harness's merged buffer equals the official's
				// stdout+stderr concatenation byte-for-byte.
				got, want := out.String(), stdout+stderr
				if got != want {
					t.Errorf("output differs from the official (%d vs %d bytes)",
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
			// Uncaught-error channel (b8_uncaught): the decorated first stderr
			// line (the "<binary>: " prefix stripped) vs golua54's boundary error.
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
