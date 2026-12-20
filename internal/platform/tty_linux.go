//go:build linux

package platform

import (
	"os"
	"syscall"
)

// IsTTY reports whether f is a terminal — the pure-Go stand-in for the
// official isatty(0) probe (lua.c:412-415, the LUA_USE_POSIX arm of
// lua_stdin_is_tty). The CLI's interactive-mode decision (lua.c:659-664:
// tty -> version banner + REPL, else read stdin as a script) keys on it.
//
// The no-unsafe caliber (ADR-0009's build-tag isolation, no ioctl syscall):
// a terminal is a character device, so the Stat mode bit ModeCharDevice
// separates terminals from pipes, sockets and regular files. Two
// refinements/limits, in order of reach:
//
//   - /dev/null is a character device that is never a terminal (the
//     official isatty answers 0). Its (Dev, Ino) pair is compared against
//     a stat of /dev/null to reject the common "stdin from null" edge.
//   - Other character devices (/dev/zero, /dev/full, ptmx siblings, ...)
//     cannot be excluded without a TCGETS ioctl — the unsafe-free ceiling
//     of this probe. Registered deviation (docs/KNOWN_ISSUES.md, CLI-001):
//     they answer true where the official isatty answers 0.
//
// This arm shares one mechanism with its darwin sibling.
func IsTTY(f *os.File) bool {
	st, err := f.Stat()
	if err != nil {
		return false // an unstatable channel is not a usable terminal
	}
	if st.Mode()&os.ModeCharDevice == 0 {
		return false // pipe, socket or regular file: isatty = 0
	}
	// Character device: reject /dev/null by (Dev, Ino) identity.
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return true // an unknown stat backend: keep the character-device answer
	}
	if null, err := os.Stat("/dev/null"); err == nil {
		if nsys, ok := null.Sys().(*syscall.Stat_t); ok &&
			sys.Dev == nsys.Dev && sys.Ino == nsys.Ino {
			return false
		}
	}
	return true
}
