// Package benchmark holds the performance batteries (SEC-001's
// near-zero-overhead verification and the Phase 12 regression record).
//
// The default-mode workloads measure the VM dispatch hot path with no
// limits configured — the mode whose overhead ADR-0010 promises stays
// near zero when the budget machinery is absent or idle. The limits-on
// variants measure the budget-mode cost (the gate branches and the
// shared budget cell) against the same workloads.
package benchmark

import (
	"testing"

	"golua54/lua"
)

// fibSrc defines the recursive workload: CALL/RETURN/test/arith-heavy
// dispatch (the register VM's hot path).
const fibSrc = `
function fib(n)
  if n < 2 then return n end
  return fib(n - 1) + fib(n - 2)
end
`

// loopSrc defines the busy-loop workload: LOAD/ADD/JMP-style dispatch
// with a single frame (the tightest inner loop).
const loopSrc = `
function sumloop(n)
  local s = 0
  for i = 1, n do
    s = s + i
  end
  return s
end
`

// tableSrc defines the table workload: construction, GETTABUP/SETTABLE
// dispatch and hash/array probing.
const tableSrc = `
function tabloop(n)
  local t = {}
  for i = 1, n do
    t[i] = i * 2
  end
  local s = 0
  for i = 1, n do
    s = s + t[i]
  end
  return s
end
`

// BenchmarkVMFib measures recursive-call dispatch at a fixed depth.
func BenchmarkVMFib(b *testing.B) {
	s := lua.NewState()
	defer s.Close()
	if err := s.DoString(fibSrc); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := s.Call("fib", lua.Int(22)); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkVMLoop measures the tight numeric loop dispatch.
func BenchmarkVMLoop(b *testing.B) {
	s := lua.NewState()
	defer s.Close()
	if err := s.DoString(loopSrc); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := s.Call("sumloop", lua.Int(200000)); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkVMTable measures the table build/probe dispatch.
func BenchmarkVMTable(b *testing.B) {
	s := lua.NewState()
	defer s.Close()
	if err := s.DoString(tableSrc); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := s.Call("tabloop", lua.Int(100000)); err != nil {
			b.Fatal(err)
		}
	}
}

// generousBudget outlasts the WHOLE benchmark run: the instruction budget
// is a group-shared countdown across every call on the state (the budget
// bounds total work — SEC-001's enforcement semantics), so the ceiling has
// to cover b.N iterations, not one. Measured per-call dispatch counts
// (2026-12-19, bisection probe against the exhaustion error): fib(22) =
// 315,222, sumloop(200000) = 400,010, tabloop(100000) = 600,015 — at any
// realistic b.N the run stays far below 1<<40 (a million iterations of the
// heaviest workload would still need ~6·10^11). The budget's magnitude
// does not change the per-dispatch gate cost — the countdown decrements
// identically — it only decides when exhaustion fires, and a budget short
// of the run exhausts mid-benchmark and fails loudly rather than silently
// truncating the measurement.
const generousBudget int64 = 1 << 40

// newLimitedState builds a state under the instruction budget (the
// restricted-mode gate: the shared budget cell + the per-dispatch countdown
// — ADR-0010's budget-mode cost against the default-mode nil check).
func newLimitedState(b *testing.B, src string) *lua.State {
	b.Helper()
	s := lua.NewState(lua.WithLimits(lua.Limits{InstructionBudget: generousBudget}))
	b.Cleanup(s.Close)
	if err := s.DoString(src); err != nil {
		b.Fatal(err)
	}
	return s
}

// BenchmarkVMFibLimited is BenchmarkVMFib under the instruction budget:
// the same workload with the restricted-mode gate active.
func BenchmarkVMFibLimited(b *testing.B) {
	s := newLimitedState(b, fibSrc)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := s.Call("fib", lua.Int(22)); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkVMLoopLimited is BenchmarkVMLoop under the instruction budget.
func BenchmarkVMLoopLimited(b *testing.B) {
	s := newLimitedState(b, loopSrc)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := s.Call("sumloop", lua.Int(200000)); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkVMTableLimited is BenchmarkVMTable under the instruction budget.
func BenchmarkVMTableLimited(b *testing.B) {
	s := newLimitedState(b, tableSrc)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := s.Call("tabloop", lua.Int(100000)); err != nil {
			b.Fatal(err)
		}
	}
}
