//go:build !windows

package platform

import "testing"

// TestExpandExecDirNoop pins the non-Windows arm: the official setprogdir
// is a no-op stub there, so an environment-supplied "!" stays literal.
func TestExpandExecDirNoop(t *testing.T) {
	got, err := ExpandExecDir("A!B")
	if err != nil {
		t.Fatalf("ExpandExecDir: %v", err)
	}
	if got != "A!B" {
		t.Errorf("ExpandExecDir(\"A!B\") = %q, want %q (the no-op stub arm)", got, "A!B")
	}
}
