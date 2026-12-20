//go:build !windows

package platform

// POSIX open-target verdicts: every arm is inert (0) — Go's native
// surface matches the official glibc/BSD behavior one for one, so the
// consumers fall through to it:
//
//   - open("") fails with ENOENT on both sides;
//   - open(dir, "r") succeeds on both (the read fails later with EISDIR);
//     open(dir, "w") fails with EISDIR on both;
//   - remove() succeeds on read-only files (POSIX unlink ignores the
//     file's permission bits — the directory's write bit governs) and on
//     empty directories (rmdir semantics), failing with ENOTEMPTY on a
//     non-empty directory.
//   - rename() replaces an existing destination on both sides (POSIX
//     overwrite semantics — a file onto an existing file moves and
//     overwrites; the source's content lands at the destination).
//
// The Windows arms (opentarget_windows.go) capture the DOS-attribute
// caliber the MSVC CRT enforces instead (empirical, 2026-12-21).

// EmptyNameErrno is 0 on POSIX hosts (the native surface matches the
// official — see the file comment).
func EmptyNameErrno() int { return 0 }

// DirTargetErrno is 0 on POSIX hosts (the native surface matches the
// official — see the file comment).
func DirTargetErrno() int { return 0 }

// ReadOnlyRemoveErrno is 0 on POSIX hosts (the native surface matches
// the official — see the file comment).
func ReadOnlyRemoveErrno() int { return 0 }

// RenameExistsErrno is 0 on POSIX hosts (rename() replaces an existing
// destination one for one — see the file comment).
func RenameExistsErrno() int { return 0 }
