package platform

// The os.tmpname host-shape channel pins (tmpname_*). The expected values:
// the official loslib.c source (the POSIX mkstemp arm "/tmp/lua_XXXXXX"
// loslib.c:104-118; the Windows ISO-C tmpnam arm loslib.c:120-126) + the
// MSVC-reference captures (the "s"+3-random [0-9a-z] per-process base, the
// counter from 0, no file created — 2026-12-21).

import (
	"os"
	"path/filepath"
	"regexp"
	stdruntime "runtime"
	"strings"
	"testing"
)

func TestTempNameShape(t *testing.T) {
	name, err := TempName()
	if err != nil {
		t.Fatalf("TempName: %v", err)
	}
	if dir := filepath.Dir(name); !strings.EqualFold(filepath.Clean(dir), filepath.Clean(os.TempDir())) {
		t.Errorf("TempName dir = %q, want the host temp dir %q", dir, os.TempDir())
	}
	base := filepath.Base(name)

	if stdruntime.GOOS == "windows" {
		// CRT tmpnam: "s<3 [0-9a-z]>.<counter>", NO file created.
		if matched, _ := regexp.MatchString(`^s[0-9a-z]{3}\.\d+$`, base); !matched {
			t.Errorf("windows tmpname base = %q, want the CRT shape", base)
		}
		if _, err := os.Stat(name); !os.IsNotExist(err) {
			t.Errorf("windows tmpnam created the file (stat err = %v)", err)
		}
		// Per-process caliber: the second call shares the base and bumps
		// the counter (probe: s4o8.0 -> s4o8.1 within one run). This test
		// is the process's first TempName call, so the counter starts 0.
		name2, err := TempName()
		if err != nil {
			t.Fatalf("TempName second call: %v", err)
		}
		b2 := filepath.Base(name2)
		if len(base) < 5 || len(b2) < 5 {
			t.Fatalf("tmpname bases too short: %q %q", base, b2)
		}
		if base[:4] != b2[:4] {
			t.Errorf("per-process base changed: %q -> %q", base, b2)
		}
		c1 := base[strings.IndexByte(base, '.')+1:]
		c2 := b2[strings.IndexByte(b2, '.')+1:]
		if c1 != "0" || c2 != "1" {
			t.Errorf("counters = %q, %q; want 0, 1", c1, c2)
		}
		return
	}

	// POSIX mkstemp shape: the "lua_" prefix, the file created and closed.
	if !strings.HasPrefix(base, "lua_") {
		t.Errorf("posix tmpname base = %q, want the lua_ prefix", base)
	}
	if _, err := os.Stat(name); err != nil {
		t.Errorf("posix mkstemp must create the file: %v", err)
	}
	_ = os.Remove(name)
}
