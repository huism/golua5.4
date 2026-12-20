//go:build windows

package platform

// DateGmtimeZoneName is the zone abbreviation the host's gmtime arm answers
// for os.date's "!%Z" (loslib.c gmtime branch). VERIFIED against the MSVC
// -built official reference (2026-12-21): the Windows CRT answers the
// system zone's LOCALE-D display name — the probe host answered
// "中国标准时间" for both "!%Z" and local "%Z", and "UTC" under TZ=UTC.
// A pure-Go mirror is not viable (the display name is machine/locale
// registry data; golua54 carries no registry/locale layer), so this arm
// keeps the glibc caliber ("GMT") as a registered divergence — KI-058,
// docs/compatibility/platform.md «宿主行为事实». The differential
// battery never reaches the line: the official Windows strftime option
// set rejects %e (o2 dies at line 8, before its "%Z %z" line), and the
// golden battery skips o2 on Windows.
const DateGmtimeZoneName = "GMT"

// DateGmtimeOffsetIsZero reports whether the host's gmtime arm answers %z
// with the UTC offset "+0000". VERIFIED false on this host (2026-12-21):
// the MSVC CRT's gmtime arm falls back to the C `timezone` global — the
// zone's STANDARD-time offset — the same mechanism as the macOS quirk
// (date_darwin.go). Probe: TZ=EST5EDT with the summer instant
// t=1689379200 (2023-07-15) → os.date("!%z") = "-0500" (standard) while
// the local arm os.date("%z") = "-0400" (DST-aware); the winter instant
// answers "-0500" on both arms. golua54 reproduces the caliber through
// the standard-offset path in stdlib/os/date.go renderSpec.
const DateGmtimeOffsetIsZero = false
