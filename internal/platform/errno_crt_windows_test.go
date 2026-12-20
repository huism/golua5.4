//go:build windows

package platform

import "testing"

// TestCrtErrnoMapping pins the win32/Go-internal -> CRT errno translation
// against the official Windows captures (the MSVC-built reference via
// scripts/build-reference-msvc.ps1, probe round 2026-12-21 — KI-053's
// registered gap closed with evidence): the empirical pairs are the
// scenarios observed on BOTH sides with the same input; the name-
// corresponding composites follow the UCRT numbering of the installed
// errno.h.
func TestCrtErrnoMapping(t *testing.T) {
	empirical := []struct {
		goErrno, crt int
		scenario     string
	}{
		{2, 2, "ERROR_FILE_NOT_FOUND: open-nonexist (coincides)"},
		{3, 2, "ERROR_PATH_NOT_FOUND: file-component open -> ENOENT"},
		{5, 13, "ERROR_ACCESS_DENIED: readonly-write/dir-remove/rename-to-dir -> EACCES"},
		{32, 13, "ERROR_SHARING_VIOLATION: dir-remove('.') -> EACCES"},
		{123, 2, "ERROR_INVALID_NAME: over-length name -> ENOENT (not ENAMETOOLONG)"},
		{131, 22, "negative file seek -> EINVAL"},
		{0x20000009, 9, "Go EBADF: write-to-r/write-to-stdin -> EBADF"},
		{0x20000073, 29, "Go ESPIPE: non-file host channel seek -> ESPIPE"},
	}
	for _, c := range empirical {
		if got := CrtErrno(c.goErrno); got != c.crt {
			t.Errorf("CrtErrno(%d) = %d, want %d (%s)", c.goErrno, got, c.crt, c.scenario)
		}
	}
	// Name-corresponding composites (UCRT numbering from errno.h).
	named := []struct{ goErrno, crt int }{
		{0x20000027, 22},  // EINVAL
		{0x20000001, 13},  // EACCES
		{0x20000065, 1},   // EPERM
		{0x20000028, 5},   // EIO
		{0x2000001e, 17},  // EEXIST
		{0x2000002a, 21},  // EISDIR
		{0x2000005a, 41},  // ENOTEMPTY
		{0x20000039, 114}, // ELOOP
		{0x2000003f, 38},  // ENAMETOOLONG
		{0x2000003b, 24},  // EMFILE
		{0x20000054, 28},  // ENOSPC
		{0x20000070, 30},  // EROFS
		{0x20000080, 18},  // EXDEV
	}
	for _, c := range named {
		if got := CrtErrno(c.goErrno); got != c.crt {
			t.Errorf("CrtErrno(0x%x) = %d, want %d", c.goErrno, got, c.crt)
		}
	}
	// Passthrough: numbers outside the table (no verified official
	// counterpart on the reachable surfaces) are unchanged.
	for _, en := range []int{0, 1, 267, 1921, 999} {
		if got := CrtErrno(en); got != en {
			t.Errorf("CrtErrno(%d) = %d, want passthrough", en, got)
		}
	}
}

// TestStrErrorWindowsCaliber pins the UCRT rendering through the full
// channel (CrtErrno -> StrError) against the official captures: the
// glibc-identical core (ENOENT/EBADF/EACCES/EINVAL) and the UCRT-
// divergent names (ESPIPE "Invalid seek" etc.), plus the numberless
// unknown fallback.
func TestStrErrorWindowsCaliber(t *testing.T) {
	cases := []struct {
		goErrno int
		want    string
	}{
		{2, "No such file or directory"},
		{3, "No such file or directory"},              // file-component -> ENOENT
		{123, "No such file or directory"},            // over-length -> ENOENT
		{5, "Permission denied"},                      // access denied -> EACCES
		{131, "Invalid argument"},                     // negative seek -> EINVAL
		{0x20000009, "Bad file descriptor"},           // EBADF
		{0x20000073, "Invalid seek"},                  // ESPIPE — UCRT text, not glibc's "Illegal seek"
		{0x2000003f, "Filename too long"},             // ENAMETOOLONG — UCRT text
		{0x20000039, "too many symbolic link levels"}, // ELOOP — UCRT text
	}
	for _, c := range cases {
		if got := StrError(CrtErrno(c.goErrno)); got != c.want {
			t.Errorf("StrError(CrtErrno(%d)) = %q, want %q", c.goErrno, got, c.want)
		}
	}
	// The numberless unknown fallback (C probe: the UCRT renders no
	// number where glibc/macOS append one).
	if got := StrError(999); got != "Unknown error" {
		t.Errorf("StrError(999) = %q, want the bare UCRT fallback", got)
	}
}
