//go:build linux

package platform

// NaNPrintfHasSign reports whether the host C printf renders a sign-bit-set
// NaN with a leading "-". glibc does (printf("%.14g", -nan) -> "-nan";
// verified against the reference host's captures, 2026-12-18). golua54's
// number renderers (value.NumberToString, io.write's %.14g channel,
// string.format's non-finite words) must mirror the host convention or
// every NaN output diverges from the official build on that host.
const NaNPrintfHasSign = true
