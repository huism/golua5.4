package oslib

import (
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// osClockNative mirrors os_clock (loslib.c:186-189): clock()/CLOCKS_PER_SEC
// pushed as a lua_Number. cpuSeconds is the platform CPU-time source —
// clock_unix.go (Getrusage, the faithful glibc clock() equivalent) or
// clock_windows.go (GetProcessTimes). The value is process CPU time (user +
// system), so it advances only while the process runs — never a wall clock.
func osClockNative(L *runtime.State) (int, error) {
	return 1, L.Push(value.Float(cpuSeconds()))
}
