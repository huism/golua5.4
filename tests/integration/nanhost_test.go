package integration

import (
	"github.com/huism/golua54/tests/harness"
)

// adjustNaNForHost folds the rendered sign of a hardware NaN to the host
// caliber before golden comparison. A quiet NaN produced by an invalid
// hardware operation carries an architecture-defined sign, not a
// language-defined one (IEEE 754 leaves the NaN payload
// implementation-defined; the Lua manual is silent): x86's QNaN indefinite
// sets the sign bit (glibc renders "-nan"), ARM's default NaN does not
// ("nan"). The goldens are official x86-64 captures; on hosts where the
// official itself renders a different token, golua54 mirrors the host
// faithfully — so off the capture host both sides fold "-nan" -> the host
// token before comparing. On the capture host (x86-64 + glibc) the
// comparison stays byte-strict, preserving the sign pin there.
//
// The fold oracle is harness.HostNaN — two factors: the hardware sign AND
// the host printf's sign convention (platform.NaNPrintfHasSign; macOS
// strips the sign at every conversion, C probe 2026-12-20, so darwin/
// amd64 folds too — a GOARCH-only rule mispredicts that cell and would
// leave the golden unfolded against the host render). CI evidence
// 2026-12-20 (run 50625138111): linux/amd64 strict "-nan" matched;
// macos/arm64 rendered "nan" for the same operations (std004 m01-m08,
// std007 i06, e2e p02). The mapping is byte-exact for the affected
// goldens, verified against the official macosx build 2026-12-20 (corpus
// p02, math m01-m08, io i06_write); the stored goldens stay the canonical
// x86-64 captures (md5-guarded) — the fold happens at comparison time.
func adjustNaNForHost(s string) string {
	return harness.HostNaN(s)
}
