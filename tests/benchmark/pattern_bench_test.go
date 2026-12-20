// Pattern/string-matching benchmarks (PRJ-014) through the public
// string library: the plain-find fast path, the matcher path with a LATE
// match (scan-dominated), gmatch iteration, and gsub replacement. The
// internal matcher (internal/pattern MatchState) is exercised by these
// library paths — the library surface is the user-visible one.
package benchmark

import (
	"testing"

	"github.com/huism/golua54/lua"
)

// Workload sizes (per timed iteration): each Call runs n inner matches
// over a fixed subject — scan-dominated by design.
const (
	patFindN   = 500
	plainFindN = 500
	gmatchN    = 200
	gsubN      = 300
)

const patternSrc = `
function patfind(n)
  local s = string.rep("zzzzz", 100) .. "abc"
  local c = 0
  for i = 1, n do
    if string.find(s, "a.c") then c = c + 1 end
  end
  return c
end

function plainfind(n)
  local s = string.rep("qqqqq", 200) .. "needle"
  local c = 0
  for i = 1, n do
    if string.find(s, "needle", 1, true) then c = c + 1 end
  end
  return c
end

function gmatchwork(n)
  local s = string.rep("a b c ", 100)
  local c = 0
  for i = 1, n do
    for _ in s:gmatch("%w+") do c = c + 1 end
  end
  return c
end

function gsubwork(n)
  local s = string.rep("hello world ", 50)
  local c = 0
  for i = 1, n do
    c = c + select(2, s:gsub("o", "0"))
  end
  return c
end
`

// patternState builds a state with the pattern workloads defined.
func patternState(b *testing.B) *lua.State {
	b.Helper()
	s := lua.NewState()
	b.Cleanup(s.Close)
	if err := s.OpenLibs(); err != nil {
		b.Fatal(err)
	}
	if err := s.DoString(patternSrc); err != nil {
		b.Fatal(err)
	}
	return s
}

// BenchmarkPatternFind measures the matcher path (scan-dominated: the
// match sits at the END of a 500-char filler subject).
func BenchmarkPatternFind(b *testing.B) {
	s := patternState(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		got, err := s.Call("patfind", lua.Int(patFindN))
		if err != nil {
			b.Fatal(err)
		}
		if len(got) != 1 || got[0].Int() != patFindN {
			b.Fatalf("patfind returned %v, want %d hits", got, patFindN)
		}
	}
}

// BenchmarkPatternPlainFind measures the plain-find fast path
// (NoSpecials → the memfind route over a 1000-char filler).
func BenchmarkPatternPlainFind(b *testing.B) {
	s := patternState(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		got, err := s.Call("plainfind", lua.Int(plainFindN))
		if err != nil {
			b.Fatal(err)
		}
		if len(got) != 1 || got[0].Int() != plainFindN {
			b.Fatalf("plainfind returned %v, want %d hits", got, plainFindN)
		}
	}
}

// BenchmarkPatternGmatch measures gmatch iteration (%w+ over a 500-char
// subject — 300 tokens per pass).
func BenchmarkPatternGmatch(b *testing.B) {
	s := patternState(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		got, err := s.Call("gmatchwork", lua.Int(gmatchN))
		if err != nil {
			b.Fatal(err)
		}
		if len(got) != 1 || got[0].Int() != gmatchN*300 {
			b.Fatalf("gmatch returned %v, want %d tokens", got, gmatchN*300)
		}
	}
}

// BenchmarkPatternGsub measures gsub replacement ("o"→"0" over a 600-char
// subject — ~100 replacements per pass: "hello world " carries 2 'o' per
// segment × 50 segments).
func BenchmarkPatternGsub(b *testing.B) {
	s := patternState(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		got, err := s.Call("gsubwork", lua.Int(gsubN))
		if err != nil {
			b.Fatal(err)
		}
		want := int64(gsubN) * 100 // 2 'o' per "hello world " segment × 50 segments
		if len(got) != 1 || got[0].Int() != want {
			b.Fatalf("gsub returned %v, want %d replacements", got, want)
		}
	}
}
