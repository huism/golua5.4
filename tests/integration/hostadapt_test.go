package integration

// Host-adaptation guards for the golden batteries. The goldens are official
// 5.4.9 captures on POSIX hosts: they pin errno renderings (strerror text +
// numeric caliber) and shell-spawn behavior that a Windows host does not
// reproduce. Go surfaces raw win32 codes there, and the official MSVC CRT
// caliber differs (no ENAMETOOLONG/EISDIR/ENOTDIR; divergent message text).
// No FROZEN Windows golden capture exists (the MSVC reference build —
// scripts/setup-reference.sh — powers the LIVE differential comparison in
// tests/differential, which is the Windows caliber's coverage), so pinning
// golua54's own win32 renderings in the golden batteries would violate the
// golden discipline (goldens come from the official implementation, never
// from golua54's output). Registered boundary:
// docs/compatibility/platform.md + KI-053 + KI-058.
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

// windowsDateCaliberSkip skips the calling probe on Windows. The golden is an
// official POSIX capture, but the official Windows build's os.date host
// caliber diverges from it: the C89-era strftime option block (loslib.c:33-34)
// rejects the C99-only specifiers — the probe dies at its first one, before
// the golden's full rendering; the MSVC CRT representability window is far
// narrower than glibc's int32 tm_year bound; and the CRT tmpnam shape carries
// no "lua" prefix and creates no file. The Windows caliber is pinned instead
// by the LIVE differential against the MSVC reference build
// (tests/differential o2/o4/o5/o9/o12/o13/o14/o16/o17) and by the
// internal/stdlib/os unit battery (the '#' family renderings, the CRT window).
// Registered: KI-058 + docs/compatibility/platform.md.
func windowsDateCaliberSkip(t *testing.T) {
	t.Helper()
	if stdruntime.GOOS == "windows" {
		t.Skip("official POSIX capture; the Windows official os.date caliber diverges (strftime set / CRT window / tmpnam shape) — covered by the MSVC live differential (KI-058)")
	}
}

// windowsMathFrexpSkip skips the calling math probe on Windows. The golden
// is the official x86-64/glibc capture: frexp's non-finite exponent is 0
// there (glibc), while the MSVC CRT answers -1 (probe 2026-12-21 — the
// host fact platform.FrexpNonFiniteExponent carries; golua54 mirrors the
// host, so the m08 golden's frexp(math.huge) line cannot hold on
// Windows). The live differential covers m08 against the MSVC reference
// byte-exact (exponent included — verified 2026-12-21). Registered:
// KI-059.
func windowsMathFrexpSkip(t *testing.T) {
	t.Helper()
	if stdruntime.GOOS == "windows" {
		t.Skip("glibc-capture golden: frexp non-finite exponent 0; the MSVC CRT answers -1 (platform.FrexpNonFiniteExponent) — the differential covers m08 live (KI-059)")
	}
}
