//go:build windows

package platform

// The os.date host caliber of the official Windows branch — empirically
// captured against the MSVC-built Lua 5.4.9 reference (2026-12-21, the
// /tmp/bound*.lua probe series; loslib.c source for the option blocks).

// StrftimeOpts1 is the one-char LUA_STRFTIMEOPTIONS block of the official
// Windows build (loslib.c:33 — the LUA_USE_WINDOWS arm): the C89-era set.
// The C99-only specifiers (C, e, F, g, h, n, r, R, s, t, T, V) are rejected
// by checkoption with "invalid conversion specifier '<rest-of-format>'"
// (probe: o2 dies at "%e", o4 at "%C", o12 at "%e|%d", o14 at "%e|%d").
const StrftimeOpts1 = "aAbBcdHIjmMpSUwWxXyYzZ%"

// StrftimeOpts2 is the two-char block of the official Windows build
// (loslib.c:34): the '#' family — loslib.c carries literal '#' bytes
// (hexdump-verified). Validation accepts them; the UCRT rendering differs
// from the base forms (unpadded numerics, full-name c/x long forms) and is
// mirrored by stdlib/os/date.go renderHashSpec from the probe captures.
const StrftimeOpts2 = "#c#x#d#H#I#j#m#M#S#U#w#W#y#Y"

// DateWindowOK reports whether the host's gmtime/localtime can represent
// sec — the NULL arm the official os_date turns into "date result cannot
// be represented in this installation" (loslib.c:318-321). The MSVC CRT
// window, bisected to the exact second (2026-12-21) and TZ-independent
// (identical under unset/UTC/EST5 — the bounds are epoch-second constants,
// not calendar instants):
//
//	UTC ("!"): -43200 <= sec <= 32536850399
//	  lower = 1969-12-31 12:00:00 UTC (an hour-index floor artifact);
//	  upper = 3001-01-19 21:59:59 UTC (the next second, an exact hour
//	  boundary, fails).
//	local:     0 <= sec <= 32536799999
//	  localtime rejects EVERY negative epoch second (t=1 OK with the
//	  local date still in 1969 under TZ=EST5; t=-1 fails); the upper
//	  sits one hour-block below the UTC upper.
//
// glibc/BSD hosts answer true here: their representability limit is the
// int32 tm_year boundary, enforced by stdlib/os/date.go dateRepresentable
// (probe o17 calibrated).
func DateWindowOK(sec int64, isUTC bool) bool {
	if isUTC {
		return sec >= -43200 && sec <= 32536850399
	}
	return sec >= 0 && sec <= 32536799999
}
