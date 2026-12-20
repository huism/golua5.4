//go:build windows

package platform

// CRT open-target verdicts (empirical captures, the MSVC-built official
// 5.4.9 — scripts/build-reference-msvc.ps1, 2026-12-21, probes p15/p16).
// The official's C runtime checks the target's name validity and DOS
// attributes at open/erase time and fails there; Go's file APIs answer
// the same scenarios differently, so the consumers (loader.LoadFile,
// io.openFile, os.remove, luac's dump target) consult these channels
// BEFORE the Go call and fail with the official's errno:
//
//   - Empty names: the CRT's open family fails at open with EINVAL 22
//     ("Invalid argument") — loadfile(""), io.open("", "r"), luac "".
//     Go surfaces win32 2 there, which the CrtErrno map renders as
//     ENOENT "No such file or directory" — a different errno AND text.
//   - Directory targets: every open mode fails at open with EACCES 13
//     ("Permission denied") — io.open(dir, "r"), io.open(dir, "w"),
//     luac <dir>, loadfile(dir). Go's Windows surface differs:
//     OpenFile(dir, O_RDONLY) succeeds (the failure rides the later
//     read), the write modes fail with a raw win32 the map renders as
//     EISDIR 21, and a non-empty-directory remove surfaces win32 145
//     (ERROR_DIR_NOT_EMPTY), which has no CRT counterpart.
//   - Erase targets: remove() fails on directories (empty or not — DOS
//     erase semantics) and on read-only files, both with EACCES 13.
//     Go's os.Remove succeeds on both (DeleteFileW ignores the
//     read-only attribute; RemoveDirectoryW empties the directory).
//   - Rename targets: rename() fails with EEXIST 17 ("File exists")
//     whenever the destination exists — file onto file, file onto a
//     directory, directory onto a file alike (probe 2026-12-21: the CRT
//     moves without the REPLACE_EXISTING flag). Go's os.Rename silently
//     replaces (MoveFileEx REPLACE_EXISTING) — and even succeeds moving
//     a directory onto an existing file. A missing SOURCE outranks the
//     destination verdict (ENOENT 2 first — probe), and a same-file
//     rename succeeds as a no-op (probe).
//
// A read-only OUTPUT open needs no arm: Go's CreateFile denies
// GENERIC_WRITE on a read-only target (win32 5 -> EACCES 13 through the
// CrtErrno map), coinciding with the official — probe 2026-12-21.

// EmptyNameErrno is the CRT errno the official's open family renders for
// an empty filename (EINVAL 22 "Invalid argument").
func EmptyNameErrno() int { return 22 }

// DirTargetErrno is the CRT errno the official renders for a directory
// target: an open in any mode fails at open with it (EACCES 13
// "Permission denied"), and remove() fails with it for a directory
// (empty or not — DOS erase semantics).
func DirTargetErrno() int { return 13 }

// ReadOnlyRemoveErrno is the CRT errno the official's remove() renders
// for a read-only file (EACCES 13 "Permission denied" — DOS erase
// semantics; the read-only attribute blocks deletion but not reading).
func ReadOnlyRemoveErrno() int { return 13 }

// RenameExistsErrno is the CRT errno the official's rename() renders when
// the destination exists (EEXIST 17 "File exists" — the bare-strerror
// arm: the official's fileresult passes NULL as the filename). 0 means
// "the native surface matches" and the consumer falls through.
func RenameExistsErrno() int { return 17 }
