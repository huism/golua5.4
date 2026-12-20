//go:build windows

package platform

import (
	"os"
	"strings"
	"testing"
)

// TestExpandExecDirWindows pins the Windows-arm expansion against the
// running test binary's directory — the value the official derives from
// GetModuleFileNameA (truncated at the last backslash). The source-derived
// caliber note lives in KI-054 (no official Windows binary exists to
// capture against); the end-to-end behavior through the package library is
// pinned by tests/integration/std006_platform_test.go.
func TestExpandExecDirWindows(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("executable path: %v", err)
	}
	i := strings.LastIndex(exe, `\`)
	if i < 0 {
		t.Fatalf("executable path %q has no directory separator", exe)
	}
	got, err := ExpandExecDir("A!B")
	if err != nil {
		t.Fatalf("ExpandExecDir: %v", err)
	}
	want := "A" + exe[:i] + "B"
	if got != want {
		t.Errorf("ExpandExecDir(\"A!B\") = %q, want %q", got, want)
	}
}
