package lua

// The VM's goroutine stack ceiling (platform.VMGoStackCeiling): the recursive
// VM consumes Go stack per Lua call level (ADR-0001's register-VM design), so
// the runtime's default goroutine stack ceiling can exhaust BEFORE the
// slot-budget guard raises the official catchable "stack overflow" — on
// darwin/arm64 the measured per-level consumption (~1.0–1.25 KB, probe
// 2026-12-20) puts the worst-case budget depth (~1M levels for a
// zero-argument frame) past the default 1 GB ceiling, turning ADR-0008's
// "而非 Go 栈真实溢出" rule into an uncatchable process fatal. Raising the
// ceiling at State creation restores the guard-first order on every supported
// platform (derivation and margin: internal/platform/stack_64bit.go).
//
// The setting is process-wide (runtime/debug semantics) and raised once per
// process (sync.Once); a host that already raised the ceiling higher keeps
// its setting. The ceiling is a backstop only: stacks grow on demand (nothing
// is preallocated), the budget guard decides overflow semantics long before
// it, and hosts that need a lower ceiling may re-lower it after State
// creation (SetMaxStack returns the previous setting).

import (
	"runtime/debug"
	"sync"

	"github.com/huism/golua54/internal/platform"
)

var raiseGoStackOnce sync.Once

// raiseVMGoStackCeiling applies platform.VMGoStackCeiling process-wide (once).
// A non-positive ceiling (platforms outside the supported 64-bit matrix)
// leaves the runtime default standing.
func raiseVMGoStackCeiling() {
	raiseGoStackOnce.Do(func() {
		need := platform.VMGoStackCeiling
		if need <= 0 {
			return
		}
		prev := debug.SetMaxStack(need)
		if prev > need {
			// The host already raised the ceiling higher — keep its setting
			// (SetMaxStack returns the previous value; restore it).
			debug.SetMaxStack(prev)
		}
	})
}
