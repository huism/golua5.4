package platform

import "fmt"

// StrError renders errno number n through the host's C-locale strerror(3)
// table — the rendering the official C build produces for the errnos its
// file operations surface (lauxlib.c:754 errfile → strerror). The per-GOOS
// tables and the unknown-number fallback format live in the build-tagged
// errno files (ADR-0009); a number outside a table takes that host's own
// fallback (glibc "Unknown error %d", macOS "Unknown error: %d" — with the
// colon; C probes 2026-12-18/2026-12-20).
func StrError(n int) string {
	if msg, ok := errnoMessages[n]; ok {
		return msg
	}
	return fmt.Sprintf(UnknownErrnoFormat, n)
}
