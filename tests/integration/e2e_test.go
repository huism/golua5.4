package integration

// VM-005 end-to-end (task line docs/TASKS.md VM-005, "端到端：编译 + 执行
// 真实 Lua 程序"): every program in the shared corpus (tests/harness) is
// compiled and executed through the REAL compiler + VM and compared against
// fixed official-derived goldens. This test is self-contained — the goldens
// are the captured official Lua 5.4.9 output checked into harness.Corpus,
// so no reference implementation is required to run it. The live side-by-side
// comparison against the official interpreter lives in
// tests/differential/vm_prog_diff_test.go.
//
// Golden discipline: the goldens come from official runs (probe batch
// /tmp/vm005, 2026-12-14, bare-name invocation so the chunk name matches),
// cross-checked against hand derivations from the cited official sources.
// The implementation is never bent to fit a golden: a mismatch is adjudicated
// against the official sources first.

import (
	"bytes"
	"testing"

	"github.com/huism/golua54/tests/harness"
)

func TestE2EPrograms(t *testing.T) {
	for _, p := range harness.Corpus {
		t.Run(p.Name, func(t *testing.T) {
			var out bytes.Buffer
			err := harness.Run(p.Name, p.Src, &out)
			// A non-Lua error means the corpus program itself is malformed
			// (parse/compile failure) or the harness hit a corpus constraint
			// (e.g. print of a reference kind) — both are test bugs, not Lua
			// errors.
			if err != nil && !harness.IsLuaError(err) {
				t.Fatalf("harness/compile error: %v", err)
			}
			// The host-NaN sign fold (nanhost_test.go) applies to both sides:
			// goldens are x86-64 official captures; an ARM host renders the
			// ARM-native sign (the official on that host does the same).
			got := adjustNaNForHost(out.String())
			if want := adjustNaNForHost(p.WantStdout); got != want {
				t.Errorf("stdout = %q, want %q", got, want)
			}
			if p.WantErr == "" {
				if err != nil {
					t.Fatalf("expected success, got error: %v", err)
				}
				return
			}
			luaErr := harness.LuaError(err)
			if luaErr == nil {
				t.Fatalf("expected error %q, program completed", p.WantErr)
			}
			if got := luaErr.Error(); got != p.WantErr {
				t.Errorf("error = %q, want %q", got, p.WantErr)
			}
		})
	}
}
