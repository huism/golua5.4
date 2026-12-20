// Package benchmark holds the performance batteries (SEC-001's
// near-zero-overhead verification and the Phase 12 regression record).
//
// The default-mode workloads measure the VM dispatch hot path with no
// limits configured — the mode whose overhead ADR-0010 promises stays
// near zero when the budget machinery is absent or idle. The limits-on
// variants measure the budget-mode cost (the gate branches and the
// shared budget cell) against the same workloads.
//
// FIN-001 (2026-12-20) completes the polymorphic matrix promised in
// docs/compatibility/security.md «双模式声明»: four modes (default /
// SEC-001 instruction budget / SEC-002 resource limits / SEC-003
// capability surface) × four workloads (fib, loop, table, and the
// extended string/pattern workload strwork). Every gate sits at a
// chokepoint — dispatch-level budgets gate every instruction (the
// Limited column), the resource gates fire at construction/matching
// boundaries (the Sec002 column: concat/rep/format builders, table
// growth projections, matcher steps), and the capability gates fire at
// stdlib entries (the Sec003 column — the string library is untrimmable,
// capabilities.go:37-39, so strwork's os.getenv touch is the measurable
// gate surface).
package benchmark

import (
	"testing"

	"github.com/huism/golua54/lua"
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

// ---- FIN-001 polymorphic matrix (SEC-002 / SEC-003 columns) ----

// strworkSrc is the extended workload (FIN-001): string construction
// (the concat builder gate + memory projection), pattern matching (the
// matcher step charging — "a.c" carries the "." special, so the plain-
// find fast path does NOT apply and the matcher runs), and a stdlib
// entry touch (os.getenv — the SEC-003 capability-gate surface; the
// string library itself stays untrimmable, capabilities.go:37-39).
const strworkSrc = `
function strwork(n)
  local s = string.rep("abcXYZ", 64)
  local hits = 0
  for i = 1, n do
    local t = s .. s
    local a = string.find(t, "a.c")
    if a then hits = hits + 1 end
    local e = os.getenv("GOLUA54_BENCH_PATH")
    if e then hits = hits + 1 end
  end
  return hits
end
`

// sec002Limits enables all six SEC-002 resource budgets at generous
// (never-exhausting) values — the ACTIVE-gate branch cost against the
// default mode (security.md «SEC-002 上限同纪律»: 零值 = 关, 每门一次
// 上限字段测试分支). The instruction budget stays OFF to isolate the
// SEC-002 surface — the Limited column measures the dispatch-level gate.
//
// Sizing notes (the whole-run discipline of generousBudget applies):
//   - MemoryBudget never decreases (cumulative accounting, ADR-0004
//     caliber), so it must cover the WHOLE run: the table workload bills
//     ~2MB per iteration (100K-entry array growth) — 8GiB leaves >4000
//     iterations of headroom, far past any realistic b.N;
//   - MaxTableNodes 2M > tabloop's 100K entries, and below the 2^24
//     maxArrayCap ordering edge (security.md SEC-002 登记 9);
//   - the rest sit far past the workload magnitudes (strwork strings
//     < 1KB, sources < 1KB, parser depth < 10, matcher steps < 100).
func sec002Limits() lua.Limits {
	return lua.Limits{
		MemoryBudget:  1 << 33,
		MaxStringLen:  1 << 20,
		MaxTableNodes: 1 << 21,
		MaxChunkSize:  1 << 20,
		MaxParseDepth: 4096,
		PatternBudget: 1 << 24,
	}
}

// newSec002State builds a state with the six resource budgets active
// (generous values — gates branch, nothing exhausts).
func newSec002State(b *testing.B, src string) *lua.State {
	b.Helper()
	s := lua.NewState(lua.WithLimits(sec002Limits()))
	b.Cleanup(s.Close)
	if err := s.DoString(src); err != nil {
		b.Fatal(err)
	}
	return s
}

// newSec003State builds a state with the capability surface ACTIVE at
// the zero-value posture (security.md «能力面（SEC-003）»: 进程启动关、
// 环境变量读取允许、无 jail、无裁剪 — the surface's presence is what
// activates the default-off posture).
func newSec003State(b *testing.B, src string) *lua.State {
	b.Helper()
	s := lua.NewState(lua.WithCapabilities(lua.Capabilities{}))
	b.Cleanup(s.Close)
	if err := s.DoString(src); err != nil {
		b.Fatal(err)
	}
	return s
}

// newStrworkState builds a strwork state with the standard libraries
// open (the workload touches string/os; NewState alone leaves the
// globals nil — the pure-Lua workloads never referenced them) plus the
// mode's option. OpenLibs consults the trim policy for the stub tables
// (cmd/lua/main.go wiring) — the zero-value posture trims nothing.
func newStrworkState(b *testing.B, opts ...lua.Option) *lua.State {
	b.Helper()
	s := lua.NewState(opts...)
	b.Cleanup(s.Close)
	if err := s.OpenLibs(); err != nil {
		b.Fatal(err)
	}
	if err := s.DoString(strworkSrc); err != nil {
		b.Fatal(err)
	}
	return s
}

// BenchmarkVMString measures the extended string/pattern workload in
// default mode (concat builder, matcher steps, stdlib entry).
func BenchmarkVMString(b *testing.B) {
	s := newStrworkState(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := s.Call("strwork", lua.Int(5000)); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkVMStringLimited is BenchmarkVMString under the instruction budget.
func BenchmarkVMStringLimited(b *testing.B) {
	s := newStrworkState(b, lua.WithLimits(lua.Limits{InstructionBudget: generousBudget}))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := s.Call("strwork", lua.Int(5000)); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkVMStringSec002 is BenchmarkVMString with the six resource
// budgets active: the concat builder gate, the memory projection, the
// string-length gate and the matcher step charging all branch.
func BenchmarkVMStringSec002(b *testing.B) {
	s := newStrworkState(b, lua.WithLimits(sec002Limits()))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := s.Call("strwork", lua.Int(5000)); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkVMStringSec003 is BenchmarkVMString with the capability
// surface active at the zero-value posture: os.getenv carries the
// per-call capability check (the string library is untrimmable — no
// gate on the string paths).
func BenchmarkVMStringSec003(b *testing.B) {
	s := newStrworkState(b, lua.WithCapabilities(lua.Capabilities{}))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := s.Call("strwork", lua.Int(5000)); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkVMFibSec002 is BenchmarkVMFib with the six resource budgets
// active. fib(22) creates no tables or closures inside the recursion —
// the expectation is parity (the gates sit at chokepoints the pure
// dispatch loop never crosses).
func BenchmarkVMFibSec002(b *testing.B) {
	s := newSec002State(b, fibSrc)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := s.Call("fib", lua.Int(22)); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkVMLoopSec002 is BenchmarkVMLoop with the six resource budgets
// active (single frame, no construction — parity expected).
func BenchmarkVMLoopSec002(b *testing.B) {
	s := newSec002State(b, loopSrc)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := s.Call("sumloop", lua.Int(200000)); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkVMTableSec002 is BenchmarkVMTable with the six resource budgets
// active: the table-growth projections (node + memory) branch on every
// array growth — the measurable SEC-002 cost on this workload.
func BenchmarkVMTableSec002(b *testing.B) {
	s := newSec002State(b, tableSrc)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := s.Call("tabloop", lua.Int(100000)); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkVMFibSec003 is BenchmarkVMFib with the capability surface
// active: no stdlib entry in the workload — parity expected (the gates
// are stdlib-entry level).
func BenchmarkVMFibSec003(b *testing.B) {
	s := newSec003State(b, fibSrc)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := s.Call("fib", lua.Int(22)); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkVMLoopSec003 is BenchmarkVMLoop with the capability surface
// active (parity expected — same reasoning).
func BenchmarkVMLoopSec003(b *testing.B) {
	s := newSec003State(b, loopSrc)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := s.Call("sumloop", lua.Int(200000)); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkVMTableSec003 is BenchmarkVMTable with the capability surface
// active (parity expected — the table library is untrimmable).
func BenchmarkVMTableSec003(b *testing.B) {
	s := newSec003State(b, tableSrc)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := s.Call("tabloop", lua.Int(100000)); err != nil {
			b.Fatal(err)
		}
	}
}
