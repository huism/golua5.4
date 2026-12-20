package differential

// STD-003 live differential: the official table probe battery tb00-tb07 +
// err1 (testdata/scripts/table_lib — the SAME canonical copies the
// integration battery guards; the twin md5 map follows the string_diff
// t03Script precedent) run against BOTH the official Lua 5.4.9 binary and
// golua54's real compiler+VM+harness. err1 adds the error-propagation
// shapes: seam failures through duck metatables, argument-check arms, the
// funcName registered-name arm with its Where(1) decoration from Lua
// caller frames, and the move-on-string checktab shapes.
//
// Comparison discipline (the vm_prog_diff_test.go shape): exit 0 -> stdout
// byte-equal, first-differing-line diagnosis only; uncaught error ->
// decorated first stderr line (the "<binary>: " prefix stripped) + exit
// class. Every battery probe is pcall/coroutine.resume-wrapped, so the
// completion path is the live path on both sides — the backstop branch
// exists for honesty, not expectation. The chunk name is the bare file name
// on both sides ("tb06.lua"), so the baked-in decorations
// ("tb06.lua:108: boom") are comparable.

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

// tbLibDir is the canonical battery location (twin of the integration
// battery's tbTableDir).
var tbLibDir = filepath.Join("..", "..", "testdata", "scripts", "table_lib")

// tbDiffNames is the official probe battery in capture order.
var tbDiffNames = []string{
	"tb00.lua", "tb01.lua", "tb02.lua", "tb03.lua", "tb04.lua",
	"tb05.lua", "tb06.lua", "tb07.lua", "err1.lua",
}

// tbDiffScriptMD5 are the canonical script hashes (GOLDENS.md5, captured
// 2026-12-16 from the official 5.4.9 reference build) — the provenance
// guard against silent drift between this copy and the integration twin.
var tbDiffScriptMD5 = map[string]string{
	"tb00.lua": "41a7544f7b5db641c909f4785952b6c8",
	"tb01.lua": "2d6ff89b4fea54996de98b7fba045632",
	"tb02.lua": "6be60729eef3cfc194445638b01e500f",
	"tb03.lua": "0924b01ad169668d6a25eaa5f3b83196",
	"tb04.lua": "e49ac4330baaa9efa7944ddc4df8d45d",
	"tb05.lua": "d0a8ca6a7c1196988d7d066f3215866a",
	"tb06.lua": "598aef2b90781bd33547f801e621c115",
	"tb07.lua": "61c4089f19f482626294d3f54a0e0647",
	"err1.lua": "89d83e2751fb5c1fefdf40c8383864f1",
}

func TestTableLibraryDifferential(t *testing.T) {
	lua := refLua(t)
	for _, name := range tbDiffNames {
		t.Run(name, func(t *testing.T) {
			src, err := os.ReadFile(filepath.Join(tbLibDir, name))
			if err != nil {
				t.Fatalf("read battery script: %v", err)
			}
			if sum := fmt.Sprintf("%x", md5.Sum(src)); sum != tbDiffScriptMD5[name] {
				t.Fatalf("%s md5 = %s, want %s — this copy diverged from the canonical capture; re-copy from the md5-verified source before continuing",
					name, sum, tbDiffScriptMD5[name])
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
