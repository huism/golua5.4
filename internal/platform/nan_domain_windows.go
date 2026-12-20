//go:build windows

package platform

import "math"

// The math domain-error NaN caliber — the MSVC CRT arm (ADR-0009: the
// platform-conditional values live here so the consuming libraries keep a
// branch-free common path). Probe battery 2026-12-21 against the MSVC-
// built official reference (every case below is an official capture):
//
//   - pow/log/log10/trig/asin/acos domains answer the negative indefinite
//     — the exact 0xFFF8000000000000 bits, rendered "-nan(ind)";
//   - the fmod domain family splits: a zero divisor and a positive-
//     infinite dividend answer the unsigned default NaN ("nan"), a
//     negative-infinite dividend the negative indefinite ("-nan(ind)" —
//     the dividend's sign rides along);
//   - NaN operands propagate their bits verbatim (the hardware indefinite
//     renders "-nan(ind)"), matching glibc — no arm needed there.
//
// The non-Windows arms carry the glibc caliber in nan_domain_other.go.

// negativeIndefinite is the MSVC CRT's default domain-error NaN: the exact
// negative-indefinite bits (the word channel renders them "-nan(ind)").
func negativeIndefinite() float64 { return math.Float64frombits(0xFFF8000000000000) }

// DomainNaN returns raw as the host-caliber NaN for a math domain-error
// result. The common path computes the reference-host (glibc) caliber
// value — the sign-bit-set negNaN for the pow/log/trig families and Go's
// unsigned native for the log10/asin/acos families (glibc renders both
// "-nan" and "nan" respectively) — and this arm replaces a NaN result with
// the MSVC CRT's negative indefinite (every probed domain case renders
// "-nan(ind)" on the official Windows build). Non-NaN results pass
// through unchanged.
func DomainNaN(raw float64) float64 {
	if math.IsNaN(raw) {
		return negativeIndefinite()
	}
	return raw
}

// FmodDomainNaN returns the host-caliber NaN for the C fmod domain family
// (zero divisor, infinite dividend). The MSVC CRT splits it: zero divisor
// and positive-infinite dividend answer the unsigned default NaN, a
// negative-infinite dividend the negative indefinite (probe 2026-12-21:
// fmod(5,0)/fmod(0,0)/fmod(-3,0)/fmod(huge,2) all "nan", fmod(-huge,2)
// "-nan(ind)"). glibc answers the sign-bit-set NaN for the whole family.
func FmodDomainNaN(x, y float64) float64 {
	if y == 0 || math.IsInf(x, 1) {
		return math.NaN()
	}
	if math.IsInf(x, -1) {
		return negativeIndefinite()
	}
	return math.NaN() // unreachable behind the domain guard; defensive
}

// FrexpNonFiniteExponent returns the exponent frexp reports for a non-finite
// input (±inf, NaN — the mantissa passes through on every host). The MSVC
// CRT answers -1 for the whole non-finite family (probe 2026-12-21:
// frexp(±inf) and frexp(0/0) exponent -1); glibc answers 0 (the Go native
// already matches). The finite family is host-uniform and needs no arm.
func FrexpNonFiniteExponent() int { return -1 }
