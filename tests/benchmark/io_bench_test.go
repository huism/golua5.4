// io library benchmarks (PRJ-014): file write/read round-trip on a temp
// file. Honest note: the read/write path is page-cache bound — numbers
// are environment-dependent (relative comparison only); what is measured
// is the Lua-side io buffer path, not raw syscalls.
package benchmark

import (
	"path/filepath"
	"strconv"
	"testing"

	"github.com/huism/golua54/lua"
)

// ioLinesN lines written + read back per timed iteration.
const ioLinesN = 500

const ioSrc = `
function iowork(path, n)
  local f = io.open(path, "w")
  if not f then
    return -1
  end
  for i = 1, n do
    f:write("line ", i, " payload text\n")
  end
  f:close()
  f = io.open(path, "r")
  if not f then
    return -1
  end
  local sum = 0
  for line in f:lines() do
    sum = sum + #line
  end
  f:close()
  return sum
end
`

// BenchmarkIOFileRoundTrip measures the io library file path: write n
// lines, close, reopen, iterate lines(), close — one full round-trip per
// timed iteration.
func BenchmarkIOFileRoundTrip(b *testing.B) {
	s := lua.NewState()
	b.Cleanup(s.Close)
	if err := s.OpenLibs(); err != nil {
		b.Fatal(err)
	}
	if err := s.DoString(ioSrc); err != nil {
		b.Fatal(err)
	}
	dir := b.TempDir()
	path := filepath.Join(dir, "io_bench.txt")
	// Expected byte total computed from the workload shape (not
	// hardcoded): lines() strips the newline, so the read-back line is
	// "line " + digits(i) + " payload text".
	want := int64(0)
	for i := 1; i <= ioLinesN; i++ {
		want += int64(len("line ") + len(strconv.Itoa(i)) + len(" payload text"))
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		got, err := s.Call("iowork", lua.Str(path), lua.Int(ioLinesN))
		if err != nil {
			b.Fatal(err)
		}
		if len(got) != 1 || got[0].Int() != want {
			b.Fatalf("iowork returned %v, want %d", got, want)
		}
	}
}
