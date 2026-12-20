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
//   - StrError / UnknownErrnoFormat  the host C-locale strerror(3) table and
//     its unknown-number fallback format (glibc vs darwin numbering/strings)
//   - NaNPrintfHasSign  the host printf's NaN sign convention (glibc keeps
//     the signbit's "-"; macOS strips the sign at every conversion)
//   - DateGmtimeZoneName / DateGmtimeOffsetIsZero  the os.date "!" (gmtime)
//     arm's %Z name and %z offset behavior (macOS strftime falls back to the
//     zone's standard-time offset)
//   - VMGoStackCeiling  the goroutine stack ceiling the recursive VM needs
//     so the slot-budget guard always fires before the Go runtime's ceiling
//     (ADR-0008: exhaustion surfaces as the catchable "stack overflow", never
//     a process fatal; stack_64bit.go carries the derivation)
//
// The validated target matrix (ADR-0009) is linux/darwin/windows ×
// amd64/arm64 — all six are 64-bit; windows is LLP64 (long stays 4 bytes),
// the rest are LP64. GOOS/GOARCH combinations outside the matrix fall into
// size_other.go / endian_big.go, which carry their assumptions in comments;
// extending the matrix must revisit them.
package platform
