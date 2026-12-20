//go:build windows

package platform

// CrtErrno maps a Go-observed errno (raw win32 code or Go's internal
// 0x20000000-family composite) to the CRT errno number the official
// Windows build surfaces through luaL_fileresult/errfile. Go's file
// operations surface win32 codes where the MSVC CRT surfaces its own
// numbering (KI-053's registered gap); the official Windows caliber has
// now been captured empirically — the MSVC-built reference (scripts/
// build-reference-msvc.ps1, 2026-12-21) answers CRT numbers with
// glibc-identical renderings for the reachable set (ENOENT 2
// "No such file or directory", EACCES 13 "Permission denied", EINVAL
// 22 "Invalid argument", EBADF 9 "Bad file descriptor").
//
// Grounding per entry:
//   - EMPIRICAL: the pair was observed on both sides with the same
//     scenario (official capture vs golua win32 observation).
//   - NAME: Go's internal composite carries the POSIX errno name; the
//     UCRT number for that name comes from the installed errno.h.
//     (EBADF/ESPIPE are empirical; the rest name-corresponding.)
//
// Numbers outside the table pass through unchanged — the reachable
// win32 surfaces that would hit them (directory reads: ERROR_INVALID_
// FUNCTION 1; ERROR_DIRECTORY 267; symlink loops 1921) are eliminated
// by the directory-open-at-open-time arm, and the remaining ones have
// no verified official counterpart (registered boundary: the unknown
// fallback renders the bare UCRT "Unknown error").
var crtErrnoMap = map[int]int{
	// Raw win32 codes Go surfaces from CreateFile/DeleteFile/MoveFileEx/
	// SetFilePointerEx failures.
	2:   2,  // ERROR_FILE_NOT_FOUND -> ENOENT (empirical: coincides)
	3:   2,  // ERROR_PATH_NOT_FOUND -> ENOENT (empirical: file-component probe, official "No such file or directory" 2)
	5:   13, // ERROR_ACCESS_DENIED -> EACCES (empirical: readonly-write / dir-remove / rename-to-dir, official "Permission denied" 13)
	32:  13, // ERROR_SHARING_VIOLATION -> EACCES (empirical: dir-remove ".", official 13)
	123: 2,  // ERROR_INVALID_NAME -> ENOENT (empirical: over-length name probe, official "No such file or directory" 2 — NOT ENAMETOOLONG)
	131: 22, // negative file seek -> EINVAL (empirical: official "Invalid argument" 22)
	// Go internal composites (0x20000000 family — the values Go's
	// syscall package carries on Windows, dumped 2026-12-21).
	0x20000009: 9,   // EBADF -> EBADF (empirical: write-to-r / write-to-stdin, official "Bad file descriptor" 9)
	0x20000073: 29,  // ESPIPE -> ESPIPE (the official Windows pipe seek succeeds instead — mapped for surface completeness; UCRT renders "Invalid seek")
	0x20000027: 22,  // EINVAL -> EINVAL
	0x20000001: 13,  // EACCES -> EACCES
	0x20000065: 1,   // EPERM -> EPERM
	0x20000028: 5,   // EIO -> EIO
	0x2000001e: 17,  // EEXIST -> EEXIST
	0x2000002a: 21,  // EISDIR -> EISDIR
	0x2000005a: 41,  // ENOTEMPTY -> ENOTEMPTY
	0x20000039: 114, // ELOOP -> ELOOP
	0x2000003f: 38,  // ENAMETOOLONG -> ENAMETOOLONG
	0x2000003b: 24,  // EMFILE -> EMFILE
	0x20000054: 28,  // ENOSPC -> ENOSPC
	0x20000070: 30,  // EROFS -> EROFS
	0x20000080: 18,  // EXDEV -> EXDEV
}

// CrtErrno translates a Go-observed errno to the CRT numbering the
// official Windows build surfaces. Unknown numbers pass through
// unchanged (see crtErrnoMap's grounding note).
func CrtErrno(en int) int {
	if crt, ok := crtErrnoMap[en]; ok {
		return crt
	}
	return en
}
