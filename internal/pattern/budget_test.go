package pattern

import (
	"strings"
	"testing"
)

// SEC-002 matcher-step budget battery (StepsLeft/step): the three charge
// sites (a Match attempt at the entry, a singleMatch character comparison,
// one matchBalance scan byte), the exhaustion marker and its re-arm across
// ReprepState, the whole-operation sharing (ReprepState does NOT reset
// StepsLeft — every retry attempt of a find/gsub sweep, and the whole
// iteration sequence of a gmatch generator, share one ceiling), and the
// unlimited default. The budget is golua54's own — the official bounds
// complexity only through the matchdepth recursion cap — and is registered
// in docs/compatibility/security.md.

// TestStepBudgetRegisteredWording pins the registered message: the battery
// assertions compare against the constant, so the constant itself must
// carry the security.md wording.
func TestStepBudgetRegisteredWording(t *testing.T) {
	if errPatternBudget != "pattern complexity budget exhausted" {
		t.Errorf("errPatternBudget = %q, want the registered wording", errPatternBudget)
	}
}

// TestStepBudgetUnlimitedDefault pins the default mode: StepsLeft 0 (unset)
// runs no ceiling — a 5000-repetition expansion of "a+" completes with no
// error.
func TestStepBudgetUnlimitedDefault(t *testing.T) {
	var ms MatchState
	ms.PrepState([]byte(strings.Repeat("a", 5000)), []byte("a+"))
	ms.ReprepState()
	if got := ms.Match(0, 0); got < 0 {
		t.Fatalf("Match = %d, want a match (Err = %q)", got, ms.Err)
	}
	if ms.Err != "" {
		t.Errorf("Err = %q, want empty", ms.Err)
	}
	if ms.StepsLeft != 0 {
		t.Errorf("StepsLeft = %d, want the untouched 0 (unlimited)", ms.StepsLeft)
	}
}

// TestStepBudgetFires pins the charge sites and the boundary calibers:
// the budget counts steps, and when the remaining count reaches zero the
// registered error is recorded and the marker goes negative. The fixtures
// stay far from the exact per-pattern step counts on purpose — the
// assertions pin the MESSAGE and the abort, not the grammar's precise
// step arithmetic.
func TestStepBudgetFires(t *testing.T) {
	cases := []struct {
		name    string
		src     string
		pat     string
		budget  int64
		wantErr bool
	}{
		{
			// The entry charge alone exhausts a budget of 1: Match's first
			// step takes the count to zero and the attempt aborts.
			name: "entry step exhausts a budget of 1",
			src:  "abc", pat: "abc", budget: 1, wantErr: true,
		},
		{
			// "a+" scans the subject through singleMatch — one step per
			// character comparison: a 200-byte scan under a budget of 50
			// fires mid-scan.
			name: "scan exceeds a small budget",
			src:  strings.Repeat("a", 200), pat: "a+", budget: 50, wantErr: true,
		},
		{
			name: "generous budget completes",
			src:  strings.Repeat("a", 200), pat: "a+", budget: 100000,
		},
		{
			name: "unlimited default completes",
			src:  strings.Repeat("a", 200), pat: "a+", budget: 0,
		},
		{
			// %b scans the subject byte by byte through matchBalance: the
			// 101-byte balance scan of "x(xy)x50 y" under a budget of 10
			// fires mid-scan.
			name: "balance scan charged per byte",
			src:  "x" + strings.Repeat("xy", 50) + "y", pat: "%bxy", budget: 10, wantErr: true,
		},
		{
			name: "balance within a generous budget",
			src:  "x" + strings.Repeat("xy", 50) + "y", pat: "%bxy", budget: 100000,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var ms MatchState
			ms.PrepState([]byte(c.src), []byte(c.pat))
			ms.StepsLeft = c.budget
			ms.ReprepState()
			res := ms.Match(0, 0)
			if c.wantErr {
				if res >= 0 {
					t.Errorf("Match = %d under a budget of %d, want the abort", res, c.budget)
				}
				if ms.Err != errPatternBudget {
					t.Errorf("Err = %q, want the registered budget wording", ms.Err)
				}
				if ms.StepsLeft >= 0 {
					t.Errorf("StepsLeft = %d, want the exhausted marker (negative)", ms.StepsLeft)
				}
				return
			}
			if res < 0 {
				t.Fatalf("Match = %d (Err = %q), want a match", res, ms.Err)
			}
		})
	}
}

// TestStepBudgetExhaustionPersists pins the marker's re-arm: ReprepState
// clears Err per attempt but NOT StepsLeft — a later attempt on an
// exhausted budget fails at its first step instead of matching.
func TestStepBudgetExhaustionPersists(t *testing.T) {
	var ms MatchState
	ms.PrepState([]byte("abc"), []byte("abc"))
	ms.StepsLeft = 1
	ms.ReprepState()
	if res := ms.Match(0, 0); res >= 0 || ms.Err != errPatternBudget {
		t.Fatalf("first attempt: res = %d, Err = %q, want the abort", res, ms.Err)
	}
	// The next attempt on the exhausted budget: the cleared Err lets the
	// entry pass, the negative marker re-arms it, and the attempt fails.
	ms.ReprepState()
	if res := ms.Match(0, 0); res >= 0 || ms.Err != errPatternBudget {
		t.Fatalf("second attempt: res = %d, Err = %q — exhaustion did not persist", res, ms.Err)
	}
	if ms.StepsLeft != -1 {
		t.Errorf("StepsLeft = %d, want the exhausted marker -1", ms.StepsLeft)
	}
}

// TestStepBudgetSharedAcrossAttempts pins the whole-operation caliber: the
// find/gsub sweep shape (one PrepState, many Reprep+Match attempts) shares
// ONE ceiling — the driver sets StepsLeft once and ReprepState does not
// reset it. Each failed "%x" attempt costs ~2 steps (the entry plus one
// singleMatch), under the budget of 6; the 11-position sweep total (~22)
// exceeds it — with a per-attempt reset the budget would never fire and
// the sweep would complete, which is the failure this pins.
func TestStepBudgetSharedAcrossAttempts(t *testing.T) {
	var ms MatchState
	ms.PrepState([]byte(strings.Repeat("a", 10)), []byte("%x")) // literal 'x': never matches
	ms.StepsLeft = 6
	attempts := 0
	for s := 0; s <= ms.SrcEnd; s++ {
		ms.ReprepState()
		ms.Match(s, 0)
		attempts++
		if ms.Err != "" {
			// The accumulated sweep count fired — the sharing held.
			if attempts < 2 {
				t.Fatalf("fired at attempt %d — a single attempt exhausted the budget of 6?", attempts)
			}
			return
		}
	}
	t.Fatal("the 11-position sweep completed under a shared budget of 6 — StepsLeft was reset per attempt?")
}
