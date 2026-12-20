package differential

// VM-005 differential (task line docs/TASKS.md VM-005, acceptance "tests/
// differential 新增 VM 语料（脚本 stdout/exit code vs 官方 5.4.9）"): the
// end-to-end program corpus (tests/harness Corpus) run against BOTH the
// official Lua 5.4.9 interpreter and golua54, comparing
//   - stdout, for programs that complete (exit 0);
//   - the decorated error message (the official's first stderr line minus
//     the interpreter's own "<binary>: " prefix) plus the exit class, for
//     programs that terminate with an uncaught error.
//
// The official side runs the program as a script file with the interpreter
// invoked on the BARE file name inside the program's directory, so the
// official chunk name ("name.lua") matches the golua54 side's "@name.lua" —
// the error-decoration lines are part of the compared output. Skips when the
// reference implementation is absent (refLua).
//
// Harness natives and corpus constraints are documented in the tests/harness
// package doc; the goldens this compares against live are the official's own
// output (captured live here), not the fixed corpus goldens (those gate the
// self-contained tests/integration/e2e_test.go).

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huism/golua54/tests/harness"
)

func TestVMProgramDifferential(t *testing.T) {
	lua := refLua(t)
	for _, p := range harness.Corpus {
		t.Run(p.Name, func(t *testing.T) {
			// Official side: run the same source as a script file.
			dir := t.TempDir()
			script := filepath.Join(dir, p.Name)
			if err := os.WriteFile(script, []byte(p.Src), 0o644); err != nil {
				t.Fatalf("write official script: %v", err)
			}
			var stdout, stderr bytes.Buffer
			cmd := exec.Command(lua, p.Name)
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

			// golua54 side: same source, chunk named after the script.
			var out bytes.Buffer
			gotErr := harness.Run(p.Name, p.Src, &out)
			if gotErr != nil && !harness.IsLuaError(gotErr) {
				t.Fatalf("harness/compile error: %v", gotErr)
			}

			if exitCode == 0 {
				if gotErr != nil {
					t.Fatalf("golua54 errored, official did not: %v", gotErr)
				}
				// The official's stdio rides the CRT text-mode stream
				// (CRLF on Windows — hostadapt_test.go); the golua54 side
				// is the harness buffer (LF by the registered conversion
				// boundary) — fold the official's endings before the
				// comparison.
				wantOut := normalizeEOL(stdout.String())
				if got := out.String(); got != wantOut {
					t.Errorf("stdout = %q, want %q", got, wantOut)
				}
				return
			}
			// Uncaught error: compare the first stderr line (minus the
			// interpreter prefix) and the exit class against the golua54
			// boundary error. The official's stderr rides the text-mode
			// stream — fold the endings first.
			if gotErr == nil {
				t.Fatalf("official exited %d, golua54 did not error", exitCode)
			}
			wantMsg := firstLine(normalizeEOL(stderr.String()))
			wantMsg = strings.TrimPrefix(wantMsg, lua+": ")
			if got := harness.LuaError(gotErr).Error(); got != wantMsg {
				t.Errorf("error = %q, want %q", got, wantMsg)
			}
		})
	}
}
