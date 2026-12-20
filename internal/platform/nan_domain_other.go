//go:build !windows

package platform

import "math"

// The math domain-error NaN caliber — the non-Windows arm (glibc caliber,
// the project's reference host; see nan_domain_windows.go for the MSVC
// facts this arm contrasts with). glibc renders the sign-bit-set domain
// NaN "-nan" for the fmod family and for pow/log/trig domains (verified
// against the official POSIX build 2026-12-18/21), and the unsigned
// default "nan" for the log10/asin/acos domains (the Go natives already
// match); macOS strips the sign at the word channel
// (platform.NaNPrintfHasSign = false), so both calibers render "nan"
// there. The common path's values are therefore already the host caliber
// and both channels pass through / carry the glibc constant.

// DomainNaN returns raw unchanged: the common path's domain value is the
// reference-host caliber on every non-Windows target.
func DomainNaN(raw float64) float64 { return raw }

// FmodDomainNaN returns the glibc-caliber domain NaN — the sign-bit-set
// NaN for the whole fmod domain family (zero divisor, infinite dividend;
// the official POSIX prints "-nan" for 1.0%0, -1.0%0, (1/0)%2 and
// fmod(-inf, 2) alike — probes 2026-12-18/21).
func FmodDomainNaN(x, y float64) float64 { return math.Copysign(math.NaN(), -1) }

// FrexpNonFiniteExponent — glibc answers 0 for the non-finite frexp family
// (±inf, NaN); the Go native already matches (probe 2026-12-18/21).
func FrexpNonFiniteExponent() int { return 0 }
