//go:build !windows

package platform

// The os.date host caliber of the official non-Windows builds — the C99
// branch of LUA_STRFTIMEOPTIONS (loslib.c:41-42), verified against the
// glibc reference build (WSL) and the macOS reference captures.

// StrftimeOpts1 is the C99 one-char LUA_STRFTIMEOPTIONS block. Note the
// block carries no 'E' or 'O' — those appear only as the first char of the
// two-char block below, which is why a bare "%E"/"%O" is an invalid
// specifier (probe o16).
const StrftimeOpts1 = "aAbBcCdDeFgGhHIjmMnprRStTuUVwWxXyYzZ%"

// StrftimeOpts2 is the C99 two-char E and O block. In the C locale the
// modifier is the identity of its base (renderSpec strips the prefix).
const StrftimeOpts2 = "EcECExEXEyEY" + "OdOeOHOIOmOMOSOuOUOVOwOWOy"

// DateWindowOK is always true on these hosts: the official gmtime/
// localtime representability limit there is the int32 tm_year boundary,
// enforced by stdlib/os/date.go dateRepresentable (probe o17 calibrated:
// 6.5e16 OK, 6.8e16 errors, -6e16 OK, -7e16 errors). The CRT-style window
// of the Windows arm does not apply.
func DateWindowOK(sec int64, isUTC bool) bool { return true }
