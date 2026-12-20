package harness

// Regression pin for the Run lifecycle fix (windows CI round, 2026-12-20):
// Run closes its State — mirroring the official host (lua.exe exits through
// lua_close, whose finalizer pass (GCSTPCLS + freeAllObjects, lgc.c:1515)
// runs every pending __gc, the io library's file-close finalizer included).
// Before the fix a probe that left a file handle unanchored kept the fd
// open until the Go GC collected it; POSIX tolerates unlinking open files
// (the leak stayed invisible), while Windows temp-dir cleanup fails on the
// live handle — the std007 golden battery's TempDir, interop evidence
// 2026-12-20 (windows test build under WSL interop).
//
// The observation is linux-specific (/proc/self/fd): by the time Run
// returns, the leaked handle's fd must be gone.

import (
	"bytes"
	"os"
	"path/filepath"
	stdruntime "runtime"
	"testing"
)

// countOpenFDs returns the process's open-fd count (the /proc/self/fd
// directory entries).
func countOpenFDs(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Fatalf("/proc/self/fd unreadable: %v", err)
	}
	return len(entries)
}

func TestRunClosesStateFileHandles(t *testing.T) {
	if stdruntime.GOOS != "linux" {
		t.Skip("/proc/self/fd fd observation is linux-specific")
	}
	dir := t.TempDir()
	leak := filepath.Join(dir, "leak.txt")
	if err := os.WriteFile(leak, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	base := countOpenFDs(t)
	var out bytes.Buffer
	// The chunk opens the file and leaves the handle unanchored — the
	// official i13 fixture's shape (testdata/scripts/io_lib/i13_funcname.lua
	// opens two handles and closes neither).
	if err := runChunk("leak.lua", `io.open("`+leak+`")`, nil, &out); err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := countOpenFDs(t); got > base {
		t.Errorf("open fds after Run = %d, baseline = %d — the leaked handle "+
			"survived the run; Run must close the state so the finalizer "+
			"pass releases the file handle (windows TempDir cleanup depends "+
			"on it)", got, base)
	}
}
