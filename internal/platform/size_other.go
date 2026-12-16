//go:build !windows && !((linux || darwin) && (amd64 || arm64))

package platform

// Targets outside the validated ADR-0009 matrix. The values below assume the
// LP64-style data model of the 64-bit GOARCHes that fall here (riscv64,
// loong64, mips64le, ppc64le, wasm, ...): sizeof(long) = sizeof(size_t) = 8
// and an 8-byte-aligned LUAI_MAXALIGN union.
//
// 32-bit GOARCHes (386, arm, mips, mipsle, wasm's 32-bit cousin...) diverge:
// sizeof(long) = sizeof(size_t) = 4, and offsetof(struct cD, u) is ABI-specific
// (4 on i386, 8 on arm EABI). They are NOT part of the ADR-0009 matrix; if the
// matrix ever extends to them, these constants must be re-derived per target.
const (
	SizeLong        = 8
	SizeSizeT       = 8
	MaxAlignDefault = 8
)
