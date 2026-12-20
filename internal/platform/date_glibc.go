//go:build !darwin

package platform

// DateGmtimeZoneName is the zone abbreviation the host's gmtime arm answers
// for os.date's "!%Z" (loslib.c gmtime branch): glibc's gmtime name is
// "GMT" (Go's time.UTC would answer "UTC" — the renderers map it back).
const DateGmtimeZoneName = "GMT"

// DateGmtimeOffsetIsZero reports whether the host's gmtime arm answers %z
// with the UTC offset "+0000". glibc does. Non-darwin targets inherit the
// glibc behavior as documented best effort (host strftime unverified —
// docs/compatibility/platform.md).
const DateGmtimeOffsetIsZero = true
