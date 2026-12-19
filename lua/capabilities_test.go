package lua

// SEC-003 option-surface battery: the programmer-error contract at
// WithCapabilities (the option surface cannot return errors — the same
// shape as TestWithLimitsNegativePanics), the composition story with the
// other options, and the zero-value default posture. Enforcement behavior
// (stubs, jail, process/env gates) is pinned by the integration battery
// that lands with the library wiring.

import (
	"strings"
	"testing"
)

// newCapped builds a state with the capability policy installed (the
// newLimited sibling: OpenLibs + cleanup).
func newCapped(t *testing.T, caps Capabilities) *State {
	t.Helper()
	s := NewState(WithCapabilities(caps))
	t.Cleanup(s.Close)
	if err := s.OpenLibs(); err != nil {
		t.Fatalf("OpenLibs: %v", err)
	}
	return s
}

func TestWithCapabilitiesInvalidPanics(t *testing.T) {
	cases := []struct {
		name string
		caps Capabilities
	}{
		// DisabledLibs: the trimmable set is io/os/debug/package only.
		{"lib core library", Capabilities{DisabledLibs: []string{"string"}}},
		{"lib base", Capabilities{DisabledLibs: []string{"_G"}}},
		{"lib case", Capabilities{DisabledLibs: []string{"IO"}}},
		{"lib empty", Capabilities{DisabledLibs: []string{""}}},
		{"lib unknown", Capabilities{DisabledLibs: []string{"sys"}}},
		// DisabledFuncs: qualified <lib>.<fn> over the trimmable set.
		{"func unqualified", Capabilities{DisabledFuncs: []string{"dofile"}}},
		{"func no name", Capabilities{DisabledFuncs: []string{"io"}}},
		{"func empty name", Capabilities{DisabledFuncs: []string{"io."}}},
		{"func double dot", Capabilities{DisabledFuncs: []string{"io.open.x"}}},
		{"func empty lib", Capabilities{DisabledFuncs: []string{".open"}}},
		{"func core library", Capabilities{DisabledFuncs: []string{"string.rep"}}},
		{"func coroutine", Capabilities{DisabledFuncs: []string{"coroutine.create"}}},
		// FileRoots: no empty entries.
		{"roots empty entry", Capabilities{FileRoots: []string{""}}},
		{"roots mixed empty", Capabilities{FileRoots: []string{"/srv", ""}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			defer func() {
				r := recover()
				if r == nil {
					t.Fatal("the invalid capability entry did not panic")
				}
				msg, ok := r.(string)
				if !ok || !strings.HasPrefix(msg, "golua54: WithCapabilities: ") {
					t.Errorf("panic = %v, want the option-surface friendly shape", r)
				}
			}()
			s := NewState(WithCapabilities(c.caps))
			s.Close()
		})
	}
}

func TestWithCapabilitiesValidEntries(t *testing.T) {
	// The valid names install without panic and the state stays usable
	// (the enforcement wiring pins behavior in the integration battery).
	s := newCapped(t, Capabilities{
		DisabledLibs:  []string{"io", "os", "debug", "package"},
		DisabledFuncs: []string{"io.open", "_G.dofile", "os.execute", "debug.gethook", "package.require"},
		FileRoots:     []string{"/srv/app", "./data"}, // relative resolves at install
	})
	if err := s.DoString(`result = 1 + 1`); err != nil {
		t.Fatalf("the capped state does not run: %v", err)
	}
	if got := globalString(t, s, "result"); got != "2" {
		t.Errorf("result = %q, want 2", got)
	}
}

func TestCapabilitiesDefaultPosture(t *testing.T) {
	// The zero value under the surface: the ADR's default posture — the
	// state constructs, libraries open, pure computation runs (the
	// posture's enforcement — process spawning off — is pinned by the
	// integration battery).
	s := newCapped(t, Capabilities{})
	if err := s.DoString(`result = ("x"):rep(3)`); err != nil {
		t.Fatalf("the zero-capability state does not run: %v", err)
	}
	if got := globalString(t, s, "result"); got != "xxx" {
		t.Errorf("result = %q, want xxx", got)
	}
}

func TestCapabilitiesComposeWithLimitsAndContext(t *testing.T) {
	// The options compose: budgets, capability policy, and cancellation
	// install independently (separate seams on the state).
	s := NewState(
		WithContext(t.Context()),
		WithLimits(Limits{InstructionBudget: 1 << 16}),
		WithCapabilities(Capabilities{DisabledFuncs: []string{"os.execute"}}),
	)
	t.Cleanup(s.Close)
	if err := s.OpenLibs(); err != nil {
		t.Fatalf("OpenLibs: %v", err)
	}
	if err := s.DoString(`result = #("abc")`); err != nil {
		t.Fatalf("the composed state does not run: %v", err)
	}
	if got := globalString(t, s, "result"); got != "3" {
		t.Errorf("result = %q, want 3", got)
	}
}
