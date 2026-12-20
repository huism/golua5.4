//go:build !windows

package platform

import "testing"

// TestCrtErrnoIdentity pins the non-Windows arm: the official POSIX
// builds surface the host C library's own errno numbers — exactly what
// Go's syscall package carries there — so the translation is the
// identity (the win32-to-CRT mapping is Windows-only;
// errno_crt_windows.go).
func TestCrtErrnoIdentity(t *testing.T) {
	for _, en := range []int{0, 1, 2, 5, 9, 13, 22, 29, 999, 536870921} {
		if got := CrtErrno(en); got != en {
			t.Errorf("CrtErrno(%d) = %d, want identity on POSIX hosts", en, got)
		}
	}
}
