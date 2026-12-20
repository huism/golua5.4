package harness

import (
	"math"
	stdruntime "runtime"
	"strings"

	"github.com/huism/golua54/internal/platform"
)

// HostNaNToken reports how the golden captures' "-nan" token renders on the
// current host. The captures were taken on the x86-64 + glibc reference
// host, where both factors carry the sign: hardware 0/0 yields -nan and the
// C printf keeps the signbit's "-". On any host where either factor
// differs — arm64 hardware (0/0 = +nan) or a sign-stripping printf (macOS
// libc, platform.NaNPrintfHasSign = false) — the same Lua expression
// renders "nan".
//
// The Windows arm folds to "nan": the MSVC CRT's NaN words carry more
// than the sign factor — the hardware indefinite and the software domain
// errors render "-nan(ind)" (the suffix strip in HostNaN), while the
// fmod-domain/log10/asin/acos domains render plain "nan" (probe
// 2026-12-21) — so after the strip every "-nan" token folds to the
// unsigned form and the golden comparison stays sign-agnostic on
// Windows. The sign strictness rides the Windows differential battery,
// which pins the live MSVC renderings per case.
func HostNaNToken() string {
	if stdruntime.GOOS == "windows" {
		return "nan"
	}
	z := 0.0
	if math.Signbit(z/z) && platform.NaNPrintfHasSign {
		return "-nan"
	}
	return "nan"
}

// msvcNaNWords maps the MSVC CRT's NaN word suffixes to the base forms —
// the capture host's caliber (probe battery ps10 2026-12-21: %f/%g/
// tostring agree, %G/%A uppercase the whole word). The suffixes carry no
// information the golden batteries compare: the word channel itself
// (platform.PrintfNaN) is pinned by the platform battery's official
// captures. The goldens carry no suffixed tokens, so the strip is a no-op
// on them and only normalizes the Windows-side renderings.
var msvcNaNWords = strings.NewReplacer(
	"-nan(ind)", "-nan",
	"-NAN(IND)", "-NAN",
	"-nan(snan)", "-nan",
	"-NAN(SNAN)", "-NAN",
	"nan(snan)", "nan",
	"NAN(SNAN)", "NAN",
)

// HostNaN maps a captured golden or a host rendering to the comparison
// caliber: first the MSVC word-suffix strip (no-op off Windows — the
// suffixes never appear in the POSIX-capture goldens nor in the glibc/
// macOS renderings), then the sign fold — every "-nan" token becomes the
// host's rendering (HostNaNToken) when the host folds the sign. The
// substitution is byte-exact for the affected goldens (verified 2026-12-20
// against the official macosx build: corpus p02-arith-float, math
// m01/m02/m03/m04/m08, io i06_write; the Windows word forms verified
// against the MSVC-built official 2026-12-21); the golden files carry no
// width-padded NaN fields, so no padding adjustment is needed. The stored
// goldens stay the canonical captures (md5-guarded) — the mapping happens
// at comparison time only.
func HostNaN(s string) string {
	s = msvcNaNWords.Replace(s)
	tok := HostNaNToken()
	if tok == "-nan" {
		return s // capture-host sign caliber — nothing to adjust
	}
	return strings.ReplaceAll(s, "-nan", tok)
}
