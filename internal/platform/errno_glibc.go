//go:build !darwin

package platform

// UnknownErrnoFormat is the host's own fallback rendering for errno numbers
// outside the table (C probe 2026-12-18: glibc strerror(999) = "Unknown
// error 999" — no colon).
const UnknownErrnoFormat = "Unknown error %d"

// errnoMessages is the glibc C-locale strerror table for the errno range a
// file open/read/remove/rename can raise (errno.h, Linux/glibc — the strings
// are the host glibc's own, captured authoritatively through C strerror(3)
// probes over the whole range, 2026-12-18). The range reaches 40 because
// open(2) raises ENAMETOOLONG (36) and ELOOP (40) beyond the 34 an io-level
// operation surfaces.
//
// This table applies to linux (verified). Other non-darwin targets inherit
// it as documented best effort: their host numbering and strings are
// unverified (ADR-0009 matrix note — see docs/compatibility/platform.md;
// windows carries system error codes, which no glibc-keyed table renders
// faithfully).
var errnoMessages = map[int]string{
	1:  "Operation not permitted",           // EPERM
	2:  "No such file or directory",         // ENOENT
	3:  "No such process",                   // ESRCH
	4:  "Interrupted system call",           // EINTR
	5:  "Input/output error",                // EIO
	6:  "No such device or address",         // ENXIO
	7:  "Argument list too long",            // E2BIG
	8:  "Exec format error",                 // ENOEXEC
	9:  "Bad file descriptor",               // EBADF
	10: "No child processes",                // ECHILD
	11: "Resource temporarily unavailable",  // EAGAIN
	12: "Cannot allocate memory",            // ENOMEM
	13: "Permission denied",                 // EACCES
	14: "Bad address",                       // EFAULT
	15: "Block device required",             // ENOTBLK
	16: "Device or resource busy",           // EBUSY
	17: "File exists",                       // EEXIST
	18: "Invalid cross-device link",         // EXDEV
	19: "No such device",                    // ENODEV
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
	34: "Numerical result out of range",     // ERANGE
	35: "Resource deadlock avoided",         // EDEADLK
	36: "File name too long",                // ENAMETOOLONG
	37: "No locks available",                // ENOLCK
	38: "Function not implemented",          // ENOSYS
	39: "Directory not empty",               // ENOTEMPTY
	40: "Too many levels of symbolic links", // ELOOP
}
