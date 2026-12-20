// Standard library benchmarks (PRJ-014): representative workloads per
// library through the public API. Module-level coverage — per-function
// coverage is representative, not exhaustive (see
// docs/development/benchmarks.md). Workloads are Lua functions X(n);
// each timed iteration is one Call with a fixed n (the vm_bench
// discipline). Result checks: exact where the formula is stable, sanity
// where the workload depends on the wall clock or source layout.
package benchmark

import (
	"testing"

	"github.com/huism/golua54/lua"
)

const (
	stdFmtN    = 2000
	stdRepN    = 1000
	stdSortN   = 200
	stdInsertN = 5000
	stdConcatN = 1000
	stdMathN   = 2000
	stdUTF8N   = 2000
	stdBaseN   = 2000
	stdOSN     = 1000
	stdDebugN  = 1000
	stdPkgN    = 1000
)

// stdlibSrc holds one workload function per library. The package
// workload uses the probe-verified searchpath shape (template string,
// probe p13): a miss scans every template — the full-workload path.
const stdlibSrc = `
-- string
function fmtwork(n)
  local acc = 0
  for i = 1, n do
    acc = acc + #string.format("%d-%s-%.2f", i, "str", 1.5)
  end
  return acc
end

function repwork(n)
  local acc = 0
  for i = 1, n do
    acc = acc + #string.rep("ab", 64)
  end
  return acc
end

-- table
function sortwork(n)
  local t = {}
  for i = 1, 1000 do t[#t + 1] = (i * 7919) % 1000 end
  local acc = 0
  for j = 1, n do
    table.sort(t)
    acc = acc + #t
  end
  return acc
end

function insertwork(n)
  local t = {}
  local acc = 0
  for i = 1, n do
    table.insert(t, i)
    acc = acc + #t
  end
  while #t > 0 do
    table.remove(t)
  end
  return acc
end

function concatwork(n)
  local t = {}
  for i = 1, 200 do t[i] = "x" end
  local acc = 0
  for j = 1, n do
    acc = acc + #table.concat(t, ",")
  end
  return acc
end

-- math
function mathwork(n)
  local acc = 0.0
  for i = 1, n do
    acc = acc + math.floor(1.5 * i) + math.sqrt(2.0 * i) + math.max(i, 3) + math.abs(-i)
  end
  return acc
end

-- utf8
function utf8work(n)
  local s = "é中a😀"
  local acc = 0
  for i = 1, n do
    acc = acc + utf8.len(s)
    for _ in utf8.codes(s) do acc = acc + 1 end
    acc = acc + #utf8.char(0x1F600)
  end
  return acc
end

-- base
function basework(n)
  local acc = 0
  for i = 1, n do
    local num = tonumber("42.5")
    if num then acc = acc + 1 end
    acc = acc + #tostring(i)
  end
  return acc
end

-- os (wall-clock dependent — sanity-checked, not exact)
function oswork(n)
  local acc = 0
  for i = 1, n do
    local e = os.getenv("GOLUA54_BENCH_PATH")
    if e then acc = acc + 1 end
    acc = acc + (os.time() % 1000) + math.floor(os.clock() * 100)
  end
  return acc
end

-- debug (line numbers depend on source layout — sanity-checked)
function dbgwork(n)
  local acc = 0
  local info
  for i = 1, n do
    info = debug.getinfo(dbgwork)
    acc = acc + (info.linedefined or 0)
  end
  return acc
end

-- package
function pkgwork(n)
  local acc = 0
  for i = 1, n do
    local p = package.searchpath("golua54_bench_missing", "./bench_?.lua;./bench_alt/?.lua")
    if p == nil then acc = acc + 1 end
  end
  return acc
end
`

// stdlibState builds a state with the standard libraries open and the
// workload functions defined.
func stdlibState(b *testing.B) *lua.State {
	b.Helper()
	s := lua.NewState()
	b.Cleanup(s.Close)
	if err := s.OpenLibs(); err != nil {
		b.Fatal(err)
	}
	if err := s.DoString(stdlibSrc); err != nil {
		b.Fatal(err)
	}
	return s
}

// callWork invokes the workload function with n and returns its single
// result value.
func callWork(b *testing.B, s *lua.State, fn string, n int) lua.Value {
	b.Helper()
	got, err := s.Call(fn, lua.Int(int64(n)))
	if err != nil {
		b.Fatal(err)
	}
	if len(got) != 1 {
		b.Fatalf("%s returned %d values, want 1", fn, len(got))
	}
	return got[0]
}

// BenchmarkStdlibString measures the string library workloads.
func BenchmarkStdlibString(b *testing.B) {
	b.Run("Format", func(b *testing.B) {
		s := stdlibState(b)
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if v := callWork(b, s, "fmtwork", stdFmtN); v.Int() <= 0 {
				b.Fatal("fmtwork produced no output")
			}
		}
	})
	b.Run("Rep", func(b *testing.B) {
		s := stdlibState(b)
		want := int64(stdRepN) * 128 // "ab" × 64 per call
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if v := callWork(b, s, "repwork", stdRepN); v.Int() != want {
				b.Fatalf("repwork returned %d, want %d", v.Int(), want)
			}
		}
	})
}

// BenchmarkStdlibTable measures the table library workloads.
func BenchmarkStdlibTable(b *testing.B) {
	b.Run("Sort", func(b *testing.B) {
		s := stdlibState(b)
		want := int64(stdSortN) * 1000
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if v := callWork(b, s, "sortwork", stdSortN); v.Int() != want {
				b.Fatalf("sortwork returned %d, want %d", v.Int(), want)
			}
		}
	})
	b.Run("Insert", func(b *testing.B) {
		s := stdlibState(b)
		want := int64(stdInsertN) * (int64(stdInsertN) + 1) / 2
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if v := callWork(b, s, "insertwork", stdInsertN); v.Int() != want {
				b.Fatalf("insertwork returned %d, want %d", v.Int(), want)
			}
		}
	})
	b.Run("Concat", func(b *testing.B) {
		s := stdlibState(b)
		want := int64(stdConcatN) * 399 // 200 items + 199 separators
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if v := callWork(b, s, "concatwork", stdConcatN); v.Int() != want {
				b.Fatalf("concatwork returned %d, want %d", v.Int(), want)
			}
		}
	})
}

// BenchmarkStdlibMath measures the math library workload (float
// accumulation — wall-independent sanity check).
func BenchmarkStdlibMath(b *testing.B) {
	s := stdlibState(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if v := callWork(b, s, "mathwork", stdMathN); v.Float() <= 0 {
			b.Fatal("mathwork produced no output")
		}
	}
}

// BenchmarkStdlibUTF8 measures the utf8 library workload (len/codes/char
// over a 4-codepoint mixed-BMP string).
func BenchmarkStdlibUTF8(b *testing.B) {
	s := stdlibState(b)
	want := int64(stdUTF8N) * 12 // 4 (len) + 4 (codes) + 4 (char bytes)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if v := callWork(b, s, "utf8work", stdUTF8N); v.Int() != want {
			b.Fatalf("utf8work returned %d, want %d", v.Int(), want)
		}
	}
}

// BenchmarkStdlibBase measures the base library conversion workload
// (tonumber + tostring — digit counts are layout-dependent, sanity only).
func BenchmarkStdlibBase(b *testing.B) {
	s := stdlibState(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if v := callWork(b, s, "basework", stdBaseN); v.Int() <= 0 {
			b.Fatal("basework produced no output")
		}
	}
}

// BenchmarkStdlibOS measures the os library entry workload (getenv +
// time + clock — wall-clock dependent, no exact check).
func BenchmarkStdlibOS(b *testing.B) {
	s := stdlibState(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		callWork(b, s, "oswork", stdOSN)
	}
}

// BenchmarkStdlibDebug measures the debug library introspection workload
// (getinfo — linedefined depends on source layout, sanity only).
func BenchmarkStdlibDebug(b *testing.B) {
	s := stdlibState(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if v := callWork(b, s, "dbgwork", stdDebugN); v.Int() <= 0 {
			b.Fatal("dbgwork produced no output")
		}
	}
}

// BenchmarkStdlibPackage measures the package library workload
// (searchpath miss path — every template scanned; exact count).
func BenchmarkStdlibPackage(b *testing.B) {
	s := stdlibState(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if v := callWork(b, s, "pkgwork", stdPkgN); v.Int() != stdPkgN {
			b.Fatalf("pkgwork returned %d, want %d", v.Int(), stdPkgN)
		}
	}
}
