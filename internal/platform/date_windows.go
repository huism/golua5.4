//go:build windows

package platform

// DateGmtimeZoneName is the zone abbreviation the host's gmtime arm answers
// for os.date's "!%Z" (loslib.c gmtime branch). Best effort: the windows
// host caliber (MSVC CRT gmtime/strftime) is UNVERIFIED — lua.org ships no
// official Windows binary to probe — so this arm carries the glibc caliber
// of its linux sibling ("GMT"), the same value the pre-split !darwin arm
// applied on this host; the canonical-naming unification (PRJ-023) changes
// no behavior. Registered in docs/compatibility/platform.md «宿主行为事实».
const DateGmtimeZoneName = "GMT"

// DateGmtimeOffsetIsZero reports whether the host's gmtime arm answers %z
// with the UTC offset "+0000" — best effort, glibc caliber, unverified on
// this host (see DateGmtimeZoneName).
const DateGmtimeOffsetIsZero = true
