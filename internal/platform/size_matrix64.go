//go:build (linux || darwin) && (amd64 || arm64)

package platform

// The ADR-0009 matrix targets, LP64 data model (linux/darwin × amd64/arm64):
//
//	SizeLong        sizeof(long) = 8 (lstrlib.c 'l'/'L' option width)
//	SizeSizeT       sizeof(size_t) = 8 ('T' option; 's' default width)
//	MaxAlignDefault offsetof(struct cD, u) = 8 — LUAI_MAXALIGN (luaconf.h:782:
//	                lua_Number n; double u; void *s; lua_Integer i; long l)
//	                members are all 8-aligned, so the bare '!' pack option
//	                defaults the maximum alignment to 8 (lstrlib.c:1520-1524).
const (
	SizeLong        = 8
	SizeSizeT       = 8
	MaxAlignDefault = 8
)
