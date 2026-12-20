//go:build windows

package platform

import "math"

// NaNPrintfHasSign reports whether the host C printf renders a sign-bit-set
// NaN with a leading "-". The MSVC CRT does (probe battery 2026-12-21,
// the MSVC-built official reference: the NaN renders carry the signbit's
// "-") — the flag-level caliber matches its glibc sibling; the WORD differs
// (see PrintfNaN). The arm previously carried the glibc caliber as an
// unverified best effort (KI-053's no-Windows-capture premise); the
// MSVC-built reference superseded it.
const NaNPrintfHasSign = true

// PrintfNaN renders f (a NaN — callers check IsNaN) the way the host C
// printf's special-value channel does, sign included. The MSVC CRT
// (empirical probe battery 2026-12-21, ps10: %f/%g/tostring agree and
// %G/%A uppercase the whole word):
//
//   - the exact negative-indefinite bits (0xFFF8000000000000): "-nan(ind)"
//   - a signaling NaN (quiet bit clear, payload nonzero): "[−]nan(snan)"
//   - every other QNaN: "[−]nan" (the signbit's "-" when set)
//
// A positive-indefinite QNaN renders plain "nan" — the "(ind)" suffix is
// the negative-indefinite case only (probe: %f(0x7FF8...) -> "nan"). The
// +/-/space flag interaction rides the caller (string.format's
// renderNonFinite): the signbit suppresses them, a sign-clear NaN takes
// +/" " (probe: %+f(+nan) -> "+nan", %+f(-nan-ind) -> "-nan(ind)" — the
// flag adds nothing under a signbit).
func PrintfNaN(f float64) string {
	bits := math.Float64bits(f)
	const (
		signBit    = 0x8000000000000000
		quietBit   = 0x0008000000000000
		payloadMsk = 0x0007FFFFFFFFFFFF
	)
	if bits == 0xFFF8000000000000 {
		return "-nan(ind)"
	}
	if bits&quietBit == 0 && bits&payloadMsk != 0 {
		if bits&signBit != 0 {
			return "-nan(snan)"
		}
		return "nan(snan)"
	}
	if bits&signBit != 0 {
		return "-nan"
	}
	return "nan"
}
