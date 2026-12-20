package oslib

import (
	"github.com/huism/golua54/internal/platform"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// osClockNative mirrors os_clock (loslib.c:188-191): clock()/CLOCKS_PER_SEC
// pushed as a lua_Number. platform.CPUSeconds is the platform CPU-time
// channel (cpu_linux.go/cpu_darwin.go Getrusage — the faithful clock()
// equivalents; cpu_windows.go GetProcessTimes; cpu_other.go the
// best-effort arm outside the ADR-0009 matrix). The value is process CPU
// time (user + system), so
// it advances only while the process runs — never a wall clock.
func osClockNative(L *runtime.State) (int, error) {
	return 1, L.Push(value.Float(platform.CPUSeconds()))
}
