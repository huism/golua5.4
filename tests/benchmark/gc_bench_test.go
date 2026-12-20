// GC benchmarks (PRJ-014): internal bookkeeping throughput (Link/Sweep
// on a fresh group) and the user-visible face through the public API —
// allocation churn and full-collect cost over a large live set. Honest
// note: physical reclamation is Go GC's job (ADR-0004 caliber) — the
// public-API numbers include Go GC's background tax on allocation-heavy
// workloads.
package benchmark

import (
	"testing"

	"github.com/huism/golua54/internal/gc"
	"github.com/huism/golua54/lua"
)

const (
	gcBookN  = 5000
	gcChurnN = 20000
	gcCollN  = 50000
)

// BenchmarkGCLinkSweep measures the group bookkeeping cycle: Link
// gcBookN headers into a fresh group, then Sweep them all dead. Fresh
// headers are allocated per iteration inside the timer — object
// creation is part of the real cycle, and stale-state reuse across
// iterations is avoided.
func BenchmarkGCLinkSweep(b *testing.B) {
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		g := gc.NewGroup()
		headers := make([]*gc.Header, gcBookN)
		for j := range headers {
			h := &gc.Header{}
			headers[j] = h
			g.Link(h, 64, nil)
		}
		g.Sweep(func(h *gc.Header) bool { return true }, func(h *gc.Header) {}, gc.White0Bit)
	}
}

// gcSrc holds the public-API GC workloads (churn + full collect).
const gcSrc = `
function gcchurn(n)
  local t = {}
  for i = 1, n do
    t[i] = { id = i, name = "obj" .. i }
  end
  return #t
end

function gccoll(n)
  local keep = {}
  for i = 1, n do
    keep[i] = { i, "s" .. i }
  end
  collectgarbage("collect")
  return #keep
end
`

// gcState builds a state with the standard libraries open (the collect
// workload calls collectgarbage — a base-library function) and the GC
// workloads defined.
func gcState(b *testing.B) *lua.State {
	b.Helper()
	s := lua.NewState()
	b.Cleanup(s.Close)
	if err := s.OpenLibs(); err != nil {
		b.Fatal(err)
	}
	if err := s.DoString(gcSrc); err != nil {
		b.Fatal(err)
	}
	return s
}

// BenchmarkGCChurn measures allocation-heavy Lua work through the public
// API (table construction + string concat churn — gcChurnN objects per
// iteration).
func BenchmarkGCChurn(b *testing.B) {
	s := gcState(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		got, err := s.Call("gcchurn", lua.Int(gcChurnN))
		if err != nil {
			b.Fatal(err)
		}
		if len(got) != 1 || got[0].Int() != gcChurnN {
			b.Fatalf("gcchurn returned %v, want %d", got, gcChurnN)
		}
	}
}

// BenchmarkGCCollect measures a full collect cycle over a large live set
// (mark cost on ~gcCollN surviving objects per iteration).
func BenchmarkGCCollect(b *testing.B) {
	s := gcState(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		got, err := s.Call("gccoll", lua.Int(gcCollN))
		if err != nil {
			b.Fatal(err)
		}
		if len(got) != 1 || got[0].Int() != gcCollN {
			b.Fatalf("gccoll returned %v, want %d", got, gcCollN)
		}
	}
}
