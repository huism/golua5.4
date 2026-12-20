//go:build darwin

package platform

// DateGmtimeZoneName is the zone abbreviation the host's gmtime arm answers
// for os.date's "!%Z" (loslib.c gmtime branch): macOS's gmtime name is
// "UTC" (C probe + official macosx build probe, 2026-12-20: TZ=Australia/
// Sydney and TZ unset alike answer "UTC"; glibc answers "GMT").
const DateGmtimeZoneName = "UTC"

// DateGmtimeOffsetIsZero reports whether the host's gmtime arm answers %z
// with the UTC offset "+0000". macOS strftime does NOT: with tm_gmtoff == 0
// (the gmtime arm) it falls back to the C `timezone` global — the zone's
// STANDARD-time offset (C probe 2026-12-20: TZ=Australia/Sydney
// os.date("!%z") -> "+1000" while the DST-active local offset is +1100;
// TZ=America/New_York -> "-0500" standard EST at any t; the local arm
// honors tm_gmtoff and stays DST-aware). golua54 reproduces the quirk on
// darwin (internal/stdlib/os/date.go) so the differential stays byte-exact
// against the official mac build.
const DateGmtimeOffsetIsZero = false
