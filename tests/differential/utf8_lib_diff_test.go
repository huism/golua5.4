package differential

// STD-005 live differential: the official utf8 probe battery u00-u07 + err1
// (testdata/scripts/utf8_lib — the SAME canonical copies the integration
// battery guards; the twin md5 map follows the math_lib_diff precedent) run
// against BOTH the official Lua 5.4.9 binary and golua54's real
// compiler+VM+harness. The battery covers the luaopen_utf8 registration
// shape (u00), the char encoder boundaries and error vocabulary (u01), the
// len counting/fail+position/lax-strict split (u02), the codepoint interval
// semantics and structural rejects (u03), the offset walk incl. one-past-end
// and continuation-byte errors (u04), the codes iterator protocol with
// mid-iteration errors and control coercion (u05), the charpattern usage
// through the pattern engine (u06), the wide-form lax decoder + float
// coercions + checkstack guard (u07), and the error-propagation shapes: the
// funcName registered-name arm with its Where(1) decoration from Lua caller
// frames, the pcall-boundary 'utf8.X' names, the bare luaL_error shapes, and
// the iterator's unnamed "?" at the C boundary.
//
// Comparison discipline (the math_lib_diff_test.go shape): exit 0 -> stdout
// byte-equal, first-differing-line diagnosis only; uncaught error ->
// decorated first stderr line (the "<binary>: " prefix stripped) + exit
// class. Every battery probe is pcall-wrapped, so the completion path is the
// live path on both sides — the backstop branch exists for honesty, not
// expectation. The chunk name is the bare file name on both sides
// ("err1.lua"), so the baked-in decorations ("err1.lua:16: ...") are
// comparable. Function values are never printed (the official renders them
// as pointer addresses); the protocol is pinned through type()/select("#").
// The two known deviation channels (the iterator's Lua-frame call-site name
// and local-alias call sites, KI-026 family) are deliberately not probed.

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

// utf8DiffDir is the canonical battery location (twin of the integration
// battery's utf8LibDir).
var utf8DiffDir = filepath.Join("..", "..", "testdata", "scripts", "utf8_lib")

// utf8DiffNames is the official probe battery in capture order.
var utf8DiffNames = []string{
	"u00.lua", "u01.lua", "u02.lua", "u03.lua", "u04.lua",
	"u05.lua", "u06.lua", "u07.lua", "err1.lua",
}

// utf8DiffScriptMD5 are the canonical script hashes (GOLDENS.md5, captured
// 2026-12-16 from the official 5.4.9 reference build) — the provenance
// guard against silent drift between this copy and the integration twin.
var utf8DiffScriptMD5 = map[string]string{
	"u00.lua":  "b9da324b864f27a5105607dd37ddcfcb",
	"u01.lua":  "1aa9a3760f066c3fa0834689cbea6ea3",
	"u02.lua":  "2d61999106bc3b1752a2c20d093a5f8b",
	"u03.lua":  "fb46f29a1c236bb8a469d7eadaa34e9d",
	"u04.lua":  "eed22e26234d2fea32a44e4ae67b8a32",
	"u05.lua":  "9974cd773456b29f0df8992f0249ee81",
	"u06.lua":  "10f80699a2bc488bc92b677c1db625ba",
	"u07.lua":  "1657e4663b6f6d1c5bc412ed80ffa06d",
	"err1.lua": "c348839ff6f34948d4451c281dbf7006",
}

func TestUTF8LibraryDifferential(t *testing.T) {
	lua := refLua(t)
	for _, name := range utf8DiffNames {
		t.Run(name, func(t *testing.T) {
			src, err := os.ReadFile(filepath.Join(utf8DiffDir, name))
			if err != nil {
				t.Fatalf("read battery script: %v", err)
			}
			if sum := fmt.Sprintf("%x", md5.Sum(src)); sum != utf8DiffScriptMD5[name] {
				t.Fatalf("%s md5 = %s, want %s — this copy diverged from the canonical capture; re-copy from the md5-verified source before continuing",
					name, sum, utf8DiffScriptMD5[name])
			}

			// Official side: bare file name in the program's directory (the
			// math_lib_diff_test.go pattern) so the chunk-name decorations match.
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
