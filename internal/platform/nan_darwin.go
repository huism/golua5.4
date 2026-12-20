//go:build darwin

package platform

// PrintfNaN renders f (a NaN — callers check IsNaN) the way macOS libc
// does: "nan" for every NaN regardless of the sign bit (the sign is
// stripped at every conversion — the C probe 2026-12-20 that
// NaNPrintfHasSign documents; no word suffixes either).
func PrintfNaN(float64) string { return "nan" }

// NaNPrintfHasSign reports whether the host C printf renders a sign-bit-set
// NaN with a leading "-". macOS libc strips the NaN sign at EVERY conversion
// and suppresses the NaN sign flags too (C probe 2026-12-20:
// printf("%a/%A/%e/%E/%g/%G/%f/%F", -nan) -> "nan"/"NAN" with no sign, and
// "%+f"(±nan) -> "nan" — the +/space flags do not apply to NaN; infinities
// keep their sign and flags: "%+f"(+inf) -> "+inf"). The official mac build
// therefore prints "nan" for every NaN regardless of the libm/hardware sign
// bit, so golua54's renderers must strip the sign here to keep output parity
// (the internal glibc-shaped NaN convention of the correction helpers stays
// — it is simply unobservable through the renderer on this host).
const NaNPrintfHasSign = false
