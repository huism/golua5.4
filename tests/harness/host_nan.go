package harness

import (
	"math"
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
func HostNaNToken() string {
	z := 0.0
	if math.Signbit(z/z) && platform.NaNPrintfHasSign {
		return "-nan"
	}
	return "nan"
}

// HostNaN maps every "-nan" token in a captured golden to the host's
// rendering (HostNaNToken). The substitution is byte-exact for the affected
// goldens (verified 2026-12-20 against the official macosx build: corpus
// p02-arith-float, math m01/m02/m03/m04/m08, io i06_write); the golden
// files carry no width-padded NaN fields and no "-NAN" tokens, so no
// padding or case variant needs adjustment. The stored goldens stay the
// canonical captures (md5-guarded) — the mapping happens at comparison
// time only.
func HostNaN(s string) string {
	tok := HostNaNToken()
	if tok == "-nan" {
		return s // capture-host caliber — nothing to adjust
	}
	return strings.ReplaceAll(s, "-nan", tok)
}
