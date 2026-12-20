package integration

import (
	"runtime"
	"strings"
)

// adjustNaNForHost folds the rendered sign of a hardware NaN to the host
// caliber before golden comparison. A quiet NaN produced by an invalid
// hardware operation carries an architecture-defined sign, not a
// language-defined one (IEEE 754 leaves the NaN payload
// implementation-defined; the Lua manual is silent): x86's QNaN indefinite
// sets the sign bit (glibc renders "-nan"), ARM's default NaN does not
// ("nan"). The goldens are official x86-64 captures; on ARM hosts the
// official itself renders the ARM-native sign, and golua54 faithfully
// mirrors the host bits — so off x86 both sides fold "-nan" -> "nan"
// before comparing. On x86 hosts the comparison stays byte-strict,
// preserving the sign pin there. CI evidence 2026-12-20 (run
// 50625138111): linux/amd64 strict "-nan" matched; macos/arm64 rendered
// "nan" for the same operations (std004 m01-m08, std007 i06, e2e p02).
func adjustNaNForHost(s string) string {
	if runtime.GOARCH == "amd64" || runtime.GOARCH == "386" {
		return s
	}
	return strings.ReplaceAll(s, "-nan", "nan")
}
