//go:build linux

package platform

// DateGmtimeZoneName is the zone abbreviation the host's gmtime arm answers
// for os.date's "!%Z" (loslib.c gmtime branch): glibc's gmtime name is
// "GMT" (Go's time.UTC would answer "UTC" — the renderers map it back).
// Verified against the official linux reference build (differential
// battery, byte-exact).
const DateGmtimeZoneName = "GMT"

// DateGmtimeOffsetIsZero reports whether the host's gmtime arm answers %z
// with the UTC offset "+0000". glibc does.
const DateGmtimeOffsetIsZero = true
