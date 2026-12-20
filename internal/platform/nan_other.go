//go:build !linux && !windows && !darwin

package platform

import "math"

// PrintfNaN renders f (a NaN — callers check IsNaN) at the glibc caliber
// (the signbit's "-", no word suffixes) — the same best-effort convention
// NaNPrintfHasSign carries on these hosts (unverified outside the ADR-0009
// matrix).
func PrintfNaN(f float64) string {
	if NaNPrintfHasSign && math.Signbit(f) {
		return "-nan"
	}
	return "nan"
}

// NaNPrintfHasSign reports whether the host C printf renders a sign-bit-set
// NaN with a leading "-". Best-effort arm for targets outside the ADR-0009
// matrix (bsd and friends): it carries the glibc caliber — the same value
// the pre-split !darwin arm applied on these hosts (unification changes no
// behavior); the host printf convention is unverified, registered in
// docs/compatibility/platform.md «矩阵外目标».
const NaNPrintfHasSign = true
