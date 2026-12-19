//go:build windows

package platform

import "os"

// IsTTY reports whether f is a console handle — the pure-Go stand-in for
// the official _isatty(_fileno(stdin)) probe (lua.c:432-436, the
// LUA_USE_WINDOWS arm). The CLI's interactive-mode decision (lua.c:659-664)
// keys on it.
//
// The no-unsafe caliber (ADR-0009): Go's os file stat maps the Win32
// GetFileType FILE_TYPE_CHAR result onto ModeCharDevice, so the mode bit
// separates console handles from pipes and regular files without a
// GetConsoleMode syscall. Registered deviation (docs/KNOWN_ISSUES.md,
// CLI-001): the NUL: device and other character-device edges answer with
// the mode bit alone (the official _isatty is exact); they are not
// refined here because the CLI's stdin is the process console.
func IsTTY(f *os.File) bool {
	st, err := f.Stat()
	if err != nil {
		return false // an unstatable channel is not a usable terminal
	}
	return st.Mode()&os.ModeCharDevice != 0
}
