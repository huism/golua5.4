//go:build windows

package oslib

import "syscall"

// cpuSeconds mirrors clock()/CLOCKS_PER_SEC on Windows via GetProcessTimes: the
// process CPU time (kernel + user) in seconds. The kernel/user FILETIME values
// are durations counted in 100-nanosecond intervals — NOT 1601-based absolute
// times — so Filetime.Nanoseconds()'s epoch shift does not apply and the raw
// 64-bit counts are summed directly. syscall.GetProcessTimes is the stdlib's own
// pre-wrapped binding, so this file carries no unsafe of its own. Build-verified
// only (the test host is POSIX); the value is faithful where it runs.
func cpuSeconds() float64 {
	handle, err := syscall.GetCurrentProcess()
	if err != nil {
		return 0
	}
	var creation, exit, kernel, user syscall.Filetime
	if err := syscall.GetProcessTimes(handle, &creation, &exit, &kernel, &user); err != nil {
		return 0
	}
	kernelVal := int64(kernel.HighDateTime)<<32 | int64(kernel.LowDateTime)
	userVal := int64(user.HighDateTime)<<32 | int64(user.LowDateTime)
	return float64(kernelVal+userVal) / 1e7 // 100ns intervals -> seconds
}
