//go:build windows

package platform

// NaNPrintfHasSign reports whether the host C printf renders a sign-bit-set
// NaN with a leading "-". Best effort: the windows host convention is
// UNVERIFIED (lua.org ships no official Windows binary to probe — reference
// level #2 official source only), so this arm carries the glibc caliber of
// its linux sibling — the same value the pre-split !darwin arm applied on
// this host, so the canonical-naming unification (PRJ-023) changes no
// behavior. Registered in docs/compatibility/platform.md «宿主行为事实».
const NaNPrintfHasSign = true
