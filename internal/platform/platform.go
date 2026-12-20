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
//   - StrError / UnknownErrno  the host C-locale strerror(3) table and its
//     unknown-number fallback rendering (per-OS arms strerror_linux /
//     strerror_darwin / strerror_windows / strerror_other numbering and
//     strings; the UCRT fallback carries no number, so the caliber is a
//     function, not a format string)
//   - CrtErrno  the Windows win32/Go-composite -> CRT errno translation
//     the official MSVC build surfaces through its fileresult/errfile
//     channels (KI-053's captured mapping; identity on POSIX hosts)
//   - EmptyNameErrno / DirTargetErrno / ReadOnlyRemoveErrno  the CRT's
//     open/erase-target verdicts the official fails at open (EINVAL for
//     an empty name, EACCES for a directory target or a read-only
//     erase) where Go's surface differs (opentarget_windows /
//     opentarget_other; inert on POSIX hosts)
//   - System / ShellAvail / Popen / PopenModeValid / Proc  the host shell
//     spawn channel the official's system(3)/_popen(popen)/l_checkmodep
//     macros mirror (shell_windows — the verbatim "cmd /c <cmd>" command
//     line through syscall.StartProcess's CmdLine, the explicit
//     environment-block inheritance the CRT caliber demands (StartProcess
//     hands an unset Env's child an empty block), the COMSPEC NULL arm,
//     the "[rw][bt]?" grammar, the exit-code passthrough; shell_other —
//     the "sh -c" exec wiring and the l_inspectstat wait mapping)
//   - WoReadErrno  the read-on-write-only-stream errno caliber (the
//     Windows CRT fails the mode check without setting errno — 0, the
//     "(no extra info)" arm; POSIX glibc sets EBADF — woread_windows /
//     woread_other)
//   - NaNPrintfHasSign  the host printf's NaN sign convention (glibc keeps
//     the signbit's "-"; macOS strips the sign at every conversion)
//   - DateGmtimeZoneName / DateGmtimeOffsetIsZero  the os.date "!" (gmtime)
//     arm's %Z name and %z offset behavior (the macOS AND Windows CRT
//     strftime fall back to the zone's standard-time offset; the Windows
//     %Z display name is a registered non-mirrorable divergence)
//   - StrftimeOpts1 / StrftimeOpts2 / DateWindowOK  the os.date host
//     caliber: the official LUA_STRFTIMEOPTIONS validation blocks (the
//     Windows C89-era set + '#' family vs the C99 E/O blocks) and the
//     gmtime/localtime representability window (the MSVC CRT's exact
//     epoch-second bounds vs the glibc int32 tm_year limit enforced in
//     stdlib/os/date.go — date_caliber_windows / date_caliber_other)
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
//
// Beyond the data-model facts the package carries the stdlib platform
// channels under the same discipline (PRJ-020): CPUSeconds (the os.clock
// processor-time channel — cpu_linux/cpu_darwin/cpu_windows/cpu_other
// arms), ExpandExecDir
// and ErrModuleFileName (the loadlib.c setprogdir "!" expansion — Windows
// arm), TempName (the os.tmpname host shape — the POSIX mkstemp
// "/tmp/lua_XXXXXX" with the file created, the Windows CRT tmpnam
// "<TEMP>\s<3 random>.<counter>" with no file — tmpname_windows /
// tmpname_other), and the luaconf.h path constants LuaDirSep /
// LuaPathDefault / LuaCpathDefault (the package library). Registered in
// docs/compatibility/platform.md «平台通道族».
package platform
