//go:build linux

package platform

import "math"

// NaNPrintfHasSign reports whether the host C printf renders a sign-bit-set
// NaN with a leading "-". glibc does (printf("%.14g", -nan) -> "-nan";
// verified against the reference host's captures, 2026-12-18). golua54's
// number renderers (value.NumberToString, io.write's %.14g channel,
// string.format's non-finite words) must mirror the host convention or
// every NaN output diverges from the official build on that host.
const NaNPrintfHasSign = true

// PrintfNaN renders f (a NaN — callers check IsNaN) the way glibc's
// printf special-value channel does: the signbit's "-" (no word suffixes —
// glibc renders every NaN "nan"/"-nan"; the reference host's captures,
// 2026-12-18/19).
func PrintfNaN(f float64) string {
	if NaNPrintfHasSign && math.Signbit(f) {
		return "-nan"
	}
	return "nan"
}
