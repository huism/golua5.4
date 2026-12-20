package platform

import "testing"

// TestErrnoTableNameConsistency guards the per-OS tables against
// transcription drift: every number in the host's errnoNames must map to
// an existing errnoStrings message. The second assertion pins the
// cross-platform constant of the reachable set — 2 renders ENOENT's string
// on every host (ENOENT on linux/darwin; the fallback table keeps the
// historical rendering for win32 ERROR_FILE_NOT_FOUND=2 until native
// windows evidence arrives).
func TestErrnoTableNameConsistency(t *testing.T) {
	for n, name := range errnoNames {
		if _, ok := errnoStrings[name]; !ok {
			t.Errorf("errnoNames[%d] = %q has no errnoStrings entry", n, name)
		}
	}
	if got, ok := ErrnoString(2); !ok || got != "No such file or directory" {
		t.Errorf("ErrnoString(2) = %q, %v — want ENOENT's string on every host", got, ok)
	}
	// The reachable-set arms that broke on darwin before the per-OS split
	// (CI run 50625138111): on this host, whichever number the OS uses for
	// ELOOP/ENAMETOOLONG must render the canonical strings.
	for _, want := range []struct {
		name string
		msg  string
	}{
		{"ELOOP", "Too many levels of symbolic links"},
		{"ENAMETOOLONG", "File name too long"},
	} {
		var found bool
		for _, n := range errnoNames {
			if n == want.name {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("errnoNames lacks %s on this host", want.name)
		}
		if got := errnoStrings[want.name]; got != want.msg {
			t.Errorf("errnoStrings[%s] = %q, want %q", want.name, got, want.msg)
		}
	}
}
