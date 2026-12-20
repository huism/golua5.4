package integration

// Host-adaptation guards for the golden batteries. The goldens are official
// 5.4.9 captures on POSIX hosts: they pin errno renderings (strerror text +
// numeric caliber) and shell-spawn behavior that a Windows host does not
// reproduce. Go surfaces raw win32 codes there, and the official MSVC CRT
// caliber differs (no ENAMETOOLONG/EISDIR/ENOTDIR; divergent message text) —
// no verifiable official Windows capture exists, so pinning golua54's own
// win32 renderings would violate the golden discipline (goldens come from
// the official implementation, never from golua54's output). Registered
// boundary: docs/compatibility/platform.md + KI-053.
//
// Interop ground truth 2026-12-20 (windows test builds under WSL interop):
// a directory open fails at OPEN with win32 1, a file-component path error
// surfaces 3, an over-length name 123, a symlink loop 1921 on the CI
// runner, a negative seek 131, a chmod-0 file still opens for reading
// (read-only does not block reads), geteuid is -1, and sh is absent from
// PATH (the KI-035 popen/os.execute family). The ENOENT family coincides
// with win32 2 and stays pinned in the probes that only touch it.

import (
	stdruntime "runtime"
	"testing"
)

// windowsErrnoSkip skips the calling probe on Windows (POSIX-host golden
// caliber; see the file comment).
func windowsErrnoSkip(t *testing.T) {
	t.Helper()
	if stdruntime.GOOS == "windows" {
		t.Skip("POSIX-host golden caliber (errno renderings / sh spawns); Windows win32 has no verifiable official capture (KI-053)")
	}
}

// windowsHostPathSkip skips the calling probe on Windows. The probe's golden
// is an official POSIX capture whose output embeds the default search-path
// templates or the dirSep-substituted candidate form; the official Windows
// branch renders those differently (LUA_DIRSEP "\", the "!" markers expanded
// with the executable's directory by setprogdir — loadlib.c) and lua.org
// distributes no Windows binary to capture against. The Windows branch is
// pinned instead by the source-derived pins in std006_platform_test.go.
// Registered: KI-054 + docs/compatibility/package.md.
func windowsHostPathSkip(t *testing.T) {
	t.Helper()
	if stdruntime.GOOS == "windows" {
		t.Skip("official POSIX capture; the Windows branch (dirSep '\\' / exe-dir-expanded templates) has no official binary capture (KI-054) — pinned by std006_platform_test.go")
	}
}
