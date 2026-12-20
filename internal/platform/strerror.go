package platform

// errnoStrings is the C strerror(3) message set shared by every platform:
// glibc (Linux) and the macOS/BSD libc descend from the same 4.4BSD
// strerror strings and agree on most of this set — but NOT all of it: the
// host C probes (2026-12-18 glibc / 2026-12-20 macOS) found five names
// where darwin's BSD libc renders its own text (ENXIO/EBUSY/EXDEV/ENODEV/
// ERANGE). Those ride the per-OS errnoStringOverrides map (nil on
// linux/other, populated on darwin — strerror_darwin.go), so the shared
// table stays the glibc caliber and the host divergence is applied at
// lookup time.
//
// The host-native errno NUMBER reaches a message through the per-OS
// errnoNames maps (strerror_linux.go, strerror_darwin.go,
// strerror_other.go): the same errno NAME carries different numbers across
// platforms (Linux EAGAIN=11/EDEADLK=35 vs darwin EDEADLK=11/EAGAIN=35;
// darwin also moves ELOOP to 62, ENAMETOOLONG to 63, ENOTEMPTY to 66,
// ENOLCK to 77, ENOSYS to 78), so a single number-keyed table would render
// the wrong message — or "Unknown error" — on the other OS. Keying by name
// with per-OS number maps keeps one message source and makes the numbering
// drift impossible (the linux/darwin maps use the syscall package
// constants directly).
var errnoStrings = map[string]string{
	"EPERM":        "Operation not permitted",
	"ENOENT":       "No such file or directory",
	"ESRCH":        "No such process",
	"EINTR":        "Interrupted system call",
	"EIO":          "Input/output error",
	"ENXIO":        "No such device or address",
	"E2BIG":        "Argument list too long",
	"ENOEXEC":      "Exec format error",
	"EBADF":        "Bad file descriptor",
	"ECHILD":       "No child processes",
	"EAGAIN":       "Resource temporarily unavailable",
	"ENOMEM":       "Cannot allocate memory",
	"EACCES":       "Permission denied",
	"EFAULT":       "Bad address",
	"ENOTBLK":      "Block device required",
	"EBUSY":        "Device or resource busy",
	"EEXIST":       "File exists",
	"EXDEV":        "Invalid cross-device link",
	"ENODEV":       "No such device",
	"ENOTDIR":      "Not a directory",
	"EISDIR":       "Is a directory",
	"EINVAL":       "Invalid argument",
	"ENFILE":       "Too many open files in system",
	"EMFILE":       "Too many open files",
	"ENOTTY":       "Inappropriate ioctl for device",
	"ETXTBSY":      "Text file busy",
	"EFBIG":        "File too large",
	"ENOSPC":       "No space left on device",
	"ESPIPE":       "Illegal seek",
	"EROFS":        "Read-only file system",
	"EMLINK":       "Too many links",
	"EPIPE":        "Broken pipe",
	"EDOM":         "Numerical argument out of domain",
	"ERANGE":       "Numerical result out of range",
	"EDEADLK":      "Resource deadlock avoided",
	"ENAMETOOLONG": "File name too long",
	"ENOLCK":       "No locks available",
	"ENOSYS":       "Function not implemented",
	"ENOTEMPTY":    "Directory not empty",
	"ELOOP":        "Too many levels of symbolic links",
}

// ErrnoString maps a host-native errno number to the C strerror(3) string
// the official Lua build renders in errfile (lauxlib.c:754). The number is
// the host's own (syscall.Errno values are platform-native); the per-OS
// errnoNames table translates number -> name, errnoStringOverrides applies
// the host's divergent text when it has one (darwin), and errnoStrings
// renders name -> message. Numbers outside the reachable file-operation
// set report false — callers use StrError's host fallback
// (UnknownErrnoFormat), matching what the official's strerror(3) does for
// unmapped numbers on that host.
func ErrnoString(en int) (string, bool) {
	name, ok := errnoNames[en]
	if !ok {
		return "", false
	}
	if msg, ok := errnoStringOverrides[name]; ok {
		return msg, true
	}
	msg, ok := errnoStrings[name]
	return msg, ok
}

// StrError renders the full host caliber of errno number n: the mapped
// C strerror(3) message, or the host's own unknown-number fallback
// (UnknownErrno — glibc "Unknown error %d", macOS "Unknown error: %d"
// with the colon, the UCRT a bare "Unknown error" with no number; C
// probes 2026-12-18/2026-12-20/2026-12-21). The loader/io/os strerror
// channels share this one caliber (ADR-0009). On Windows n must arrive
// in CRT numbering — the CrtErrno translation runs at extraction (the
// official never surfaces a raw win32 code).
func StrError(n int) string {
	if msg, ok := ErrnoString(n); ok {
		return msg
	}
	return UnknownErrno(n)
}
