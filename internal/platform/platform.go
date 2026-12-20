// Package platform isolates the target-dependent facts of the C data model
// that golua54 mirrors (ADR-0009: 平台特有行为集中在 internal/platform/，以
// //go:build 标签隔离；公共路径不含平台分支).
//
// The facts live in build-tagged files so the common path stays branch-free:
//
//   - SizeLong         sizeof(long)   — the 'l'/'L' pack option width
//   - SizeSizeT        sizeof(size_t) — the 'T' option / 's' default width
//   - MaxAlignDefault  offsetof(struct cD, u) — the bare '!' pack option
//     default (LUAI_MAXALIGN, luaconf.h:782)
//   - NativeLittleEndian  the nativeendian union probe (lstrlib.c:1408-1411)
//
// The validated target matrix (ADR-0009) is linux/darwin/windows ×
// amd64/arm64 — all six are 64-bit; windows is LLP64 (long stays 4 bytes),
// the rest are LP64. GOOS/GOARCH combinations outside the matrix fall into
// size_other.go / endian_big.go, which carry their assumptions in comments;
// extending the matrix must revisit them.
//
// Beyond the data-model facts the package carries the stdlib platform
// channels under the same discipline (PRJ-020): CPUSeconds (the os.clock
// processor-time channel — cpu_unix/cpu_windows/cpu_other arms), ExpandExecDir
// and ErrModuleFileName (the loadlib.c setprogdir "!" expansion — Windows
// arm), and the luaconf.h path constants LuaDirSep / LuaPathDefault /
// LuaCpathDefault (the package library). Registered in
// docs/compatibility/platform.md «平台通道族».
package platform
