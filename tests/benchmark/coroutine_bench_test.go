// Coroutine benchmarks (PRJ-014): fills the coroutine-workload gap
// registered in docs/development/profiling.md §8 (NOT MEASURED). Lua
// side: resume/yield cycles and creation churn through the coroutine
// library. Go side: the CreateThread/Resume/CloseThread handle cycle
// through the public API.
package benchmark

import (
	"testing"

	"github.com/huism/golua54/lua"
)

const (
	corCycleN  = 1000 // resume+yield cycles per timed iteration
	corCreateN = 2000 // coroutine creations per timed iteration
	corGoLimit = 50   // body yield count on the Go-side bench
)

const coroutineSrc = `
function corcycle(n)
  local co = coroutine.create(function()
    local i = 0
    while i < n do
      i = i + 1
      coroutine.yield(i)
    end
    return n
  end)
  local sum = 0
  for i = 1, n do
    local ok, v = coroutine.resume(co)
    if not ok then
      return -1
    end
    sum = sum + v
  end
  return sum
end

function corcreate(n)
  local sum = 0
  for i = 1, n do
    local co = coroutine.create(function()
      coroutine.yield(1)
      return 2
    end)
    local ok, v = coroutine.resume(co)
    if not ok then
      return -1
    end
    sum = sum + v
  end
  return sum
end
`

// coroutineState builds a state with the coroutine workloads defined.
func coroutineState(b *testing.B) *lua.State {
	b.Helper()
	s := lua.NewState()
	b.Cleanup(s.Close)
	if err := s.OpenLibs(); err != nil {
		b.Fatal(err)
	}
	if err := s.DoString(coroutineSrc); err != nil {
		b.Fatal(err)
	}
	return s
}

// BenchmarkCoroutineResumeYield measures resume/yield cycle throughput
// (corCycleN cycles per iteration; the body yields 1..n, so the sum is
// n(n+1)/2).
func BenchmarkCoroutineResumeYield(b *testing.B) {
	s := coroutineState(b)
	want := int64(corCycleN) * (int64(corCycleN) + 1) / 2
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		got, err := s.Call("corcycle", lua.Int(corCycleN))
		if err != nil {
			b.Fatal(err)
		}
		if len(got) != 1 || got[0].Int() != want {
			b.Fatalf("corcycle returned %v, want %d", got, want)
		}
	}
}

// BenchmarkCoroutineCreate measures creation churn (corCreateN creates +
// first resumes + closure allocations per iteration).
func BenchmarkCoroutineCreate(b *testing.B) {
	s := coroutineState(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		got, err := s.Call("corcreate", lua.Int(corCreateN))
		if err != nil {
			b.Fatal(err)
		}
		if len(got) != 1 || got[0].Int() != corCreateN {
			b.Fatalf("corcreate returned %v, want %d", got, corCreateN)
		}
	}
}

// BenchmarkCoroutineGoHandles measures the Go-side thread handle cycle:
// CreateThread → Resume until the body completes → CloseThread. The body
// yields corGoLimit times, so completion takes corGoLimit+1 resumes
// (resume#k delivers yield#k; the final resume runs the body's return —
// resume arguments beyond the first are ignored by the bare yield
// calls).
func BenchmarkCoroutineGoHandles(b *testing.B) {
	s := lua.NewState()
	b.Cleanup(s.Close)
	if err := s.OpenLibs(); err != nil {
		b.Fatal(err)
	}
	if err := s.DoString(`
function goBody(limit)
  local i = 0
  while i < limit do
    i = i + 1
    coroutine.yield(i)
  end
  return limit
end`); err != nil {
		b.Fatal(err)
	}
	body, err := s.Gets("goBody")
	if err != nil {
		b.Fatal(err)
	}
	resumesWanted := corGoLimit + 1
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		co, err := s.CreateThread(body)
		if err != nil {
			b.Fatal(err)
		}
		resumed := 0
		for {
			_, status, err := s.Resume(co, lua.Int(corGoLimit))
			if err != nil {
				b.Fatal(err)
			}
			resumed++
			if status == lua.StatusOK {
				break
			}
			if status != lua.StatusYield {
				b.Fatalf("unexpected thread status %d", status)
			}
			if resumed > resumesWanted {
				b.Fatal("resume loop did not terminate")
			}
		}
		if resumed != resumesWanted {
			b.Fatalf("completion took %d resumes, want %d", resumed, resumesWanted)
		}
		if err := s.CloseThread(co); err != nil {
			b.Fatal(err)
		}
	}
}
