//go:build linux

package platform

import "syscall"

// CPUSeconds mirrors clock()/CLOCKS_PER_SEC: the process's total CPU time
// (user + system) in seconds. Getrusage(RUSAGE_SELF) is the faithful
// equivalent of glibc clock() (CLOCK_PROCESS_CPUTIME_ID semantics) — pure
// stdlib, no cgo. Rusage's Timeval fields differ in width across unix
// (linux Sec/Usec are int64; darwin Usec is int32), so both are widened
// through float64; this arm shares one mechanism with its darwin sibling.
// The os library's os.clock consumes this channel (loslib.c:188-191).
func CPUSeconds() float64 {
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		return 0
	}
	utime := float64(ru.Utime.Sec) + float64(ru.Utime.Usec)/1e6
	stime := float64(ru.Stime.Sec) + float64(ru.Stime.Usec)/1e6
	return utime + stime
}
