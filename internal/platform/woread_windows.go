//go:build windows

package platform

// WoReadErrno is the errno the official surfaces when a read hits a
// stream with no read direction (a bare "w"/"a" fopen mode, the popen
// write end, the stdout/stderr standard handles). The MSVC CRT fails the
// mode check WITHOUT setting errno — empirical capture 2026-12-21
// (probes ps3/ps4): io.popen cmd "w" then f:read("a") ->
// (nil, "(no extra info)", 0), and reads on the io.stdout/io.stderr
// handles answer the same shape (ferror latches, errno stays 0 — the
// fileresult "(no extra info)" arm).
func WoReadErrno() int { return 0 }
