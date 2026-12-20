package differential

// TestCLISandbox pins the --sandbox restricted mode (SEC-003, the
// golua54 CLI extension — no official counterpart exists, so the
// expectations are direct assertions rather than differential). The
// curated posture closes io/os/debug/package wholesale and trims the
// base FS entries, so the CLI-level probes pin the library-level
// messages plus the function-level one (dofile); the process/env
// default postures and the per-function stub family are pinned by the
// embedder battery in lua/capabilities_test.go.
//
// The instruction-budget case spins the curated 100M-dispatch countdown
// to exhaustion (~1s at the measured dispatch rate) — the CLI's only
// end-to-end proof that the budget wiring installs.

import (
	"strings"
	"testing"
)

func TestCLISandbox(t *testing.T) {
	bin := cliLuaBin(t)
	dir := t.TempDir()

	run := func(stdin string, args ...string) (string, string, int) {
		return runCLI(t, bin, dir, "", stdin, args...)
	}

	t.Run("pure-computation", func(t *testing.T) {
		out, errOut, rc := run("", "--sandbox", "-e", `print(1+1)`)
		if rc != 0 || !strings.Contains(out, "2") {
			t.Errorf("out=%q err=%q rc=%d, want 2 on stdout / rc 0", out, errOut, rc)
		}
	})

	t.Run("disabled-libraries", func(t *testing.T) {
		probes := []struct{ name, stmt, want string }{
			{"io", `print(io.read)`, "capability disabled: io"},
			{"os", `os.execute("true")`, "capability disabled: os"},
			{"debug", `print(debug.traceback)`, "capability disabled: debug"},
			{"require", `require("anything")`, "capability disabled: package"},
		}
		for _, p := range probes {
			t.Run(p.name, func(t *testing.T) {
				_, errOut, rc := run("", "--sandbox", "-e", p.stmt)
				if rc == 0 || !strings.Contains(errOut, p.want) {
					t.Errorf("err=%q rc=%d, want the registered raise %q", errOut, rc, p.want)
				}
			})
		}
	})

	t.Run("base-fs-entry-trimmed", func(t *testing.T) {
		// The trim fires BEFORE the file access (the nonexistent path
		// proves the ordering).
		_, errOut, rc := run("", "--sandbox", "-e", `dofile("/nonexistent-sandbox-probe.lua")`)
		if rc == 0 || !strings.Contains(errOut, "capability disabled: _G.dofile") {
			t.Errorf("err=%q rc=%d, want the function-level raise", errOut, rc)
		}
	})

	t.Run("stdin-script", func(t *testing.T) {
		out, _, rc := run("print(2+2)", "--sandbox", "-")
		if rc != 0 || !strings.Contains(out, "4") {
			t.Errorf("out=%q rc=%d, want 4 / rc 0", out, rc)
		}
	})

	t.Run("instruction-budget", func(t *testing.T) {
		// The curated countdown fires mid-spin: the run aborts with the
		// registered instruction message (~1s of dispatch).
		_, errOut, rc := run("", "--sandbox", "-e", `while true do end`)
		if rc == 0 || !strings.Contains(errOut, "instruction budget exhausted") {
			t.Errorf("err=%q rc=%d, want the instruction budget raise", errOut, rc)
		}
	})

	t.Run("sandbox-variant-rejected", func(t *testing.T) {
		// Any other "--xxx" keeps the official rejection shape (the
		// usage block stays verbatim official).
		_, errOut, _ := run("", "--sandboxx")
		if !strings.Contains(errOut, "unrecognized option '--sandboxx'") {
			t.Errorf("err=%q, want the official unrecognized-option shape", errOut)
		}
	})

	t.Run("default-mode-unaffected", func(t *testing.T) {
		// Without the flag the CLI is exactly the official-compatible
		// default (the gates idle).
		out, _, rc := run("", "-e", `print(type(os), type(require))`)
		if rc != 0 || !strings.Contains(out, "table\tfunction") {
			t.Errorf("out=%q rc=%d, want tab-separated table/function (official print separator)", out, rc)
		}
	})
}
