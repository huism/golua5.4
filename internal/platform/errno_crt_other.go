//go:build !windows

package platform

// CrtErrno is the identity on non-Windows hosts: the official POSIX
// builds surface the host C library's own errno numbers (glibc/BSD),
// which are exactly what Go's syscall package carries there — the
// win32-to-CRT translation exists only on Windows (KI-053's registered
// gap; see errno_crt_windows.go for the captured mapping).
func CrtErrno(en int) int { return en }
