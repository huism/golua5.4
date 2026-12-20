package lua

// TestNewStateRaisesGoStackCeiling pins the guard-first invariant of the
// recursive VM (ADR-0008's stack-overflow rule): after NewState the process
// goroutine stack ceiling is at least platform.VMGoStackCeiling, so the VM's
// slot-budget guard — the official catchable "stack overflow" — always fires
// before the Go runtime's ceiling can turn exhaustion into an uncatchable
// process fatal. Query caliber: SetMaxStack returns the previous setting —
// set to the required ceiling, read it back, restore. The end-to-end gate
// (catchable overflow past the old crash window) lives in
// tests/regression/deep_recursion_stack_test.go (!race: the -race job's
// inflated frames would exceed this resource profile).

import (
	"runtime/debug"
	"testing"

	"github.com/huism/golua54/internal/platform"
)

func TestNewStateRaisesGoStackCeiling(t *testing.T) {
	need := platform.VMGoStackCeiling
	if need <= 0 {
		t.Skip("platform outside the supported 64-bit matrix keeps the runtime default ceiling")
	}
	s := NewState()
	t.Cleanup(s.Close)
	prev := debug.SetMaxStack(need)
	debug.SetMaxStack(prev)
	if prev < need {
		t.Errorf("goroutine stack ceiling after NewState = %d, want >= %d (platform.VMGoStackCeiling)", prev, need)
	}
}
