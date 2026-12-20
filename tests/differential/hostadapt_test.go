package differential

// Host adaptation for the reference-execution comparisons (Windows
// program, 2026-12-21): the official MSVC build renders its text-mode
// stdio with CRLF line endings (empirical capture — every stdout/stderr
// byte through a redirected pipe carries "\r\n" where POSIX captures
// carry "\n"), and its printf %p renders addresses WITHOUT the "0x"
// prefix in uppercase hex ("00000189D15B46D0" vs glibc's
// "0x55c23498fcc0"). Line endings and address formatting are host facts,
// not content — the comparisons normalize them so the embedded POSIX
// goldens and the two-sided calibers stay comparable across hosts. The
// conversion behavior ITSELF is pinned by the dedicated Windows
// batteries (file/stdout byte captures), never by these normalizers.

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// normalizeEOL folds the host's text-mode line endings onto '\n'. The
// pair form only (a lone '\r' is content, not a line ending — the CRT
// text mode folds CRLF pairs exclusively).
func normalizeEOL(s string) string {
	if !strings.Contains(s, "\r\n") {
		return s
	}
	return strings.ReplaceAll(s, "\r\n", "\n")
}

// protoAddrAlt is the proto-address token alternation: glibc's %p
// ("0x" + lowercase hex) or the MSVC CRT's %p (bare uppercase hex,
// 8 digits on 32-bit / 16 on 64-bit). Fixed-width per host format, so
// two addresses of one listing can never be substrings of each other
// unless identical (the collision guards in the batteries reject that).
const protoAddrAlt = `(?:0x[0-9a-f]+|[0-9A-F]{8,})`

// Compile-time sanity: the alternation keeps both calibers matchable.
var _ = regexp.MustCompile(`at (` + protoAddrAlt + `)`)

// rewriteExeDir folds an interpreter's executable-directory anchor onto a
// shared token: the official Windows defaults expand the "!" (LUA_EXEC_DIR)
// marker with the official binary's directory (loadlib.c setprogdir —
// GetModuleFileNameA truncated at the last backslash), golua54's with its
// own (platform.ExpandExecDir mirrors the same rule off os.Executable).
// The anchors are environment facts — where each interpreter lives — and
// the template shape is the comparison target. The POSIX arm needs no
// fold: both sides carry the fixed /usr/local defaults, which contain no
// anchor (the replace is a no-op).
func rewriteExeDir(s, root string) string {
	if root == "" {
		return s
	}
	return strings.ReplaceAll(s, root, "<EXEDIR>")
}

// selfExeDir returns the running test binary's directory — golua54's
// executable-directory anchor when the library runs in-process (the
// harness side of the batteries; the CLI batteries use the built binary's
// directory instead).
func selfExeDir(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("executable path: %v", err)
	}
	return filepath.Dir(exe)
}
