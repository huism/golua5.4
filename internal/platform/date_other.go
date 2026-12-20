//go:build !linux && !windows && !darwin

package platform

// DateGmtimeZoneName is the zone abbreviation the host's gmtime arm answers
// for os.date's "!%Z" (loslib.c gmtime branch); DateGmtimeOffsetIsZero
// reports whether that arm answers %z with "+0000". Best-effort arm for
// targets outside the ADR-0009 matrix (bsd and friends): both constants
// carry the glibc caliber — the same values the pre-split !darwin arm
// applied on these hosts (unification changes no behavior); the host
// strftime convention is unverified, registered in
// docs/compatibility/platform.md «矩阵外目标».
const DateGmtimeZoneName = "GMT"

const DateGmtimeOffsetIsZero = true
