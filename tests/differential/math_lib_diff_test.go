package differential

// STD-004 live differential: the official math probe battery m00-m08 + err1
// (testdata/scripts/math_lib — the SAME canonical copies the integration
// battery guards; the twin md5 map follows the table_lib_diff precedent) run
// against BOTH the official Lua 5.4.9 binary and golua54's real
// compiler+VM+harness. The battery covers the luaopen_math registration
// shape (m00), the numeric natives incl. the NaN-sign corrections (m01-m04),
// the ult integer comparison (m05), the seeded xoshiro256** RNG streams at
// %.17g (m06), the RNG error shapes (m07), the LUA_COMPAT_5_3 functions
// (m08), and the error-propagation shapes: argument-check arms, the
// funcName registered-name arm with its Where(1) decoration from Lua caller
// frames, the pcall-boundary bare shapes, and the min/max ordererror
// ("attempt to compare ...", undecorated in both frame contexts).
//
// Comparison discipline (the table_lib_diff_test.go shape): exit 0 -> stdout
// byte-equal, first-differing-line diagnosis only; uncaught error ->
// decorated first stderr line (the "<binary>: " prefix stripped) + exit
// class. Every battery probe is pcall-wrapped, so the completion path is the
// live path on both sides — the backstop branch exists for honesty, not
// expectation. The chunk name is the bare file name on both sides
// ("err1.lua"), so the baked-in decorations ("err1.lua:14: ...") are
// comparable. The RNG programs reseed with explicit integer seeds, so their
// streams are deterministic on both sides (the default time+address seed is
// never consumed).

import (
	"bytes"
	"crypto/md5"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huism/golua54/tests/harness"
)

// mathDiffDir is the canonical battery location (twin of the integration
// battery's mathLibDir).
var mathDiffDir = filepath.Join("..", "..", "testdata", "scripts", "math_lib")

// mathDiffNames is the official probe battery in capture order.
var mathDiffNames = []string{
	"m00.lua", "m01.lua", "m02.lua", "m03.lua", "m04.lua",
	"m05.lua", "m06.lua", "m07.lua", "m08.lua", "err1.lua",
	"m09.lua", // KI-030 closure (2026-12-18): the RNG upvalue structure
}

// mathDiffScriptMD5 are the canonical script hashes (GOLDENS.md5, captured
// 2026-12-16 from the official 5.4.9 reference build) — the provenance
// guard against silent drift between this copy and the integration twin.
var mathDiffScriptMD5 = map[string]string{
	"m00.lua":  "52fdaf9a8bb654135138e810bcf9912d",
	"m01.lua":  "d4b996df39aa1c240d09130c0bfe5b4b",
	"m02.lua":  "4e4ec8e02263087bd32f14c9009d279c",
	"m03.lua":  "3e4a20560e6dbd9b16485059c6b79e43",
	"m04.lua":  "4e7151bf49c8139b38340b94d2b41df8",
	"m05.lua":  "abc65ab5921b72360763bd0da6d81fdd",
	"m06.lua":  "fbabc45eefb548750f59495a38c50314",
	"m07.lua":  "bcd225fd90b79057eb96bc447dfcab3b",
	"m08.lua":  "94562b2df2fedae8959e8e742d220ade",
	"err1.lua": "8075e9bd1088d13b8c87a26c4b89dcf6",
	"m09.lua":  "7d731e2806f579141657c31956ce81d5", // KI-030 closure capture
}

func TestMathLibraryDifferential(t *testing.T) {
	lua := refLua(t)
	for _, name := range mathDiffNames {
		t.Run(name, func(t *testing.T) {
			src, err := os.ReadFile(filepath.Join(mathDiffDir, name))
			if err != nil {
				t.Fatalf("read battery script: %v", err)
			}
			if sum := fmt.Sprintf("%x", md5.Sum(src)); sum != mathDiffScriptMD5[name] {
				t.Fatalf("%s md5 = %s, want %s — this copy diverged from the canonical capture; re-copy from the md5-verified source before continuing",
					name, sum, mathDiffScriptMD5[name])
			}

			// Official side: bare file name in the program's directory (the
			// vm_prog_diff_test.go pattern) so the chunk-name decorations match.
			dir := t.TempDir()
			script := filepath.Join(dir, name)
			if err := os.WriteFile(script, src, 0o644); err != nil {
				t.Fatalf("write official script: %v", err)
			}
			var stdout, stderr bytes.Buffer
			cmd := exec.Command(lua, name)
			cmd.Dir = dir
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			runErr := cmd.Run()
			exitCode := 0
			switch e := runErr.(type) {
			case nil:
			case *exec.ExitError:
				exitCode = e.ExitCode()
			default:
				t.Fatalf("official run: %v\n%s", runErr, stderr.String())
			}

			// golua54 side: same source through the real compiler+VM+harness,
			// chunk named the bare file name so the decorations match.
			var out bytes.Buffer
			gotErr := harness.Run(name, string(src), &out)
			if gotErr != nil && !harness.IsLuaError(gotErr) {
				t.Fatalf("harness/compile error: %v", gotErr)
			}

			if exitCode == 0 {
				if gotErr != nil {
					t.Fatalf("golua54 errored, official did not: %v", gotErr)
				}
				got, want := out.String(), normalizeEOL(stdout.String()) // CRT text-mode stdio
				if got != want {
					t.Errorf("stdout differs from the official output (%d vs %d bytes)",
						len(got), len(want))
					// First differing line, for diagnosis — never dump whole batteries.
					gl, wl := strings.Split(got, "\n"), strings.Split(string(want), "\n")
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
			// Uncaught-error backstop (no battery probe expects it):
			if gotErr == nil {
				t.Fatalf("official exited %d, golua54 did not error", exitCode)
			}
			wantMsg := firstLine(stderr.String())
			wantMsg = strings.TrimPrefix(wantMsg, lua+": ")
			if got := harness.LuaError(gotErr).Error(); got != wantMsg {
				t.Errorf("error = %q, want %q", got, wantMsg)
			}
		})
	}
}
