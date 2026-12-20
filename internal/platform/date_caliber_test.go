package platform

// Host-conditional pins for the os.date caliber channels (date_caliber_*).
// The expected values: the official loslib.c source (the option blocks,
// loslib.c:31-43) and the MSVC-reference probe captures (the window
// constants — bisected to the exact second, TZ-independent, 2026-12-21).

import (
	stdruntime "runtime"
	"testing"
)

func TestStrftimeOptsBlocks(t *testing.T) {
	if stdruntime.GOOS == "windows" {
		// loslib.c:33-34 — the LUA_USE_WINDOWS arm.
		if StrftimeOpts1 != "aAbBcdHIjmMpSUwWxXyYzZ%" {
			t.Errorf("StrftimeOpts1 = %q, want the Windows block", StrftimeOpts1)
		}
		if StrftimeOpts2 != "#c#x#d#H#I#j#m#M#S#U#w#W#y#Y" {
			t.Errorf("StrftimeOpts2 = %q, want the Windows '#' block", StrftimeOpts2)
		}
		return
	}
	// loslib.c:41-42 — the C99 arm (glibc/BSD hosts).
	if StrftimeOpts1 != "aAbBcCdDeFgGhHIjmMnprRStTuUVwWxXyYzZ%" {
		t.Errorf("StrftimeOpts1 = %q, want the C99 block", StrftimeOpts1)
	}
	if StrftimeOpts2 != "EcECExEXEyEY"+"OdOeOHOIOmOMOSOuOUOVOwOWOy" {
		t.Errorf("StrftimeOpts2 = %q, want the C99 E/O blocks", StrftimeOpts2)
	}
}

func TestDateWindowOK(t *testing.T) {
	if stdruntime.GOOS == "windows" {
		cases := []struct {
			sec   int64
			isUTC bool
			want  bool
		}{
			{-43201, true, false}, // probe: first-ERR
			{-43200, true, true},  // probe: last-OK (1969-12-31 12:00:00 UTC)
			{0, true, true},
			{1700000000, true, true},
			{32536850399, true, true},  // probe: last-OK
			{32536850400, true, false}, // probe: first-ERR
			{-1, false, false},         // localtime rejects every negative second
			{0, false, true},
			{1, false, true},            // TZ=EST5 probe: OK with the local date still 1969
			{32536799999, false, true},  // probe: last-OK
			{32536800000, false, false}, // probe: first-ERR
			{65000000000000000, true, false},
			{-65000000000000000, false, false},
		}
		for _, c := range cases {
			if got := DateWindowOK(c.sec, c.isUTC); got != c.want {
				t.Errorf("DateWindowOK(%d, isUTC=%v) = %v, want %v", c.sec, c.isUTC, got, c.want)
			}
		}
		return
	}
	// The glibc/BSD hosts: the window never fires (the int32 tm_year check
	// carries the boundary in stdlib/os/date.go).
	for _, sec := range []int64{-1000000000000, -43201, -1, 0, 1700000000, 32536850400, 65000000000000000} {
		if !DateWindowOK(sec, true) || !DateWindowOK(sec, false) {
			t.Errorf("DateWindowOK(%d) = false on a non-Windows host", sec)
		}
	}
}
