//go:build darwin

package platform

// UnknownErrnoFormat is the host's own fallback rendering for errno numbers
// outside the table (C probe 2026-12-20: macOS strerror(999) = "Unknown
// error: 999" — WITH the colon, unlike glibc).
const UnknownErrnoFormat = "Unknown error: %d"

// errnoMessages is the macOS C-locale strerror table, keyed by darwin's
// errno numbering (authoritative capture: a host cc probe over <errno.h>
// names + strerror(1..80), 2026-12-20). The name set matches the glibc
// table; the differences from glibc are:
//
//   - numbering: EDEADLK 11 (glibc 35), EAGAIN 35 (glibc 11), ELOOP 62
//     (glibc 40), ENAMETOOLONG 63 (glibc 36), ENOTEMPTY 66 (glibc 39),
//     ENOLCK 77 (glibc 37), ENOSYS 78 (glibc 38);
//   - strings: ENXIO "Device not configured", EBUSY "Resource busy",
//     EXDEV "Cross-device link", ENODEV "Operation not supported by device",
//     ERANGE "Result too large".
//
// Numbers 36-40 on darwin are socket errnos (EINPROGRESS/EALREADY/ENOTSOCK/
// EDESTADDRREQ/EMSGSIZE) unreachable from a file operation, so they carry
// no entry — the glibc table's file-op range ends at the same names.
var errnoMessages = map[int]string{
	1:  "Operation not permitted",           // EPERM
	2:  "No such file or directory",         // ENOENT
	3:  "No such process",                   // ESRCH
	4:  "Interrupted system call",           // EINTR
	5:  "Input/output error",                // EIO
	6:  "Device not configured",             // ENXIO
	7:  "Argument list too long",            // E2BIG
	8:  "Exec format error",                 // ENOEXEC
	9:  "Bad file descriptor",               // EBADF
	10: "No child processes",                // ECHILD
	11: "Resource deadlock avoided",         // EDEADLK
	12: "Cannot allocate memory",            // ENOMEM
	13: "Permission denied",                 // EACCES
	14: "Bad address",                       // EFAULT
	15: "Block device required",             // ENOTBLK
	16: "Resource busy",                     // EBUSY
	17: "File exists",                       // EEXIST
	18: "Cross-device link",                 // EXDEV
	19: "Operation not supported by device", // ENODEV
	20: "Not a directory",                   // ENOTDIR
	21: "Is a directory",                    // EISDIR
	22: "Invalid argument",                  // EINVAL
	23: "Too many open files in system",     // ENFILE
	24: "Too many open files",               // EMFILE
	25: "Inappropriate ioctl for device",    // ENOTTY
	26: "Text file busy",                    // ETXTBSY
	27: "File too large",                    // EFBIG
	28: "No space left on device",           // ENOSPC
	29: "Illegal seek",                      // ESPIPE
	30: "Read-only file system",             // EROFS
	31: "Too many links",                    // EMLINK
	32: "Broken pipe",                       // EPIPE
	33: "Numerical argument out of domain",  // EDOM
	34: "Result too large",                  // ERANGE
	35: "Resource temporarily unavailable",  // EAGAIN
	62: "Too many levels of symbolic links", // ELOOP
	63: "File name too long",                // ENAMETOOLONG
	66: "Directory not empty",               // ENOTEMPTY
	77: "No locks available",                // ENOLCK
	78: "Function not implemented",          // ENOSYS
}
