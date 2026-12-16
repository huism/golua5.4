//go:build windows

package platform

// Windows matrix targets (amd64/arm64): the LLP64 data model — 'long' stays
// 4 bytes on every Windows target, so the pack 'l'/'L' option is 4 bytes wide
// there (the official C build behaves identically: sizeof(long) = 4 under
// MSVC). Pointers, double and lua_Integer remain 8 bytes, so sizeof(size_t) =
// 8 and the LUAI_MAXALIGN union (luaconf.h:782) keeps its 8-byte alignment:
//
//	SizeLong        sizeof(long) = 4  (LLP64)
//	SizeSizeT       sizeof(size_t) = 8
//	MaxAlignDefault offsetof(struct cD, u) = 8
//
// windows/386 is outside the ADR-0009 matrix: there sizeof(size_t) is 4, not
// 8. The constants below are the matrix values; if the matrix ever extends to
// 32-bit Windows they must be re-derived for it.
const (
	SizeLong        = 4
	SizeSizeT       = 8
	MaxAlignDefault = 8
)
