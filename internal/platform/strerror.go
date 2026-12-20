package platform

// errnoStrings is the C strerror(3) message set shared by every platform:
// glibc (Linux) and the macOS/BSD libc render identical text for this set —
// both descend from the same 4.4BSD strerror strings. The host-native errno
// NUMBER reaches a message through the per-OS errnoNames maps
// (strerror_linux.go, strerror_darwin.go, strerror_other.go): the same errno
// NAME carries different numbers across platforms (Linux EAGAIN=11/
// EDEADLK=35 vs darwin EDEADLK=11/EAGAIN=35; darwin also moves ELOOP to 62,
// ENAMETOOLONG to 63, ENOTEMPTY to 66, ENOLCK to 77, ENOSYS to 78), so a
// single number-keyed table would render the wrong message — or "Unknown
// error" — on the other OS. Keying by name with per-OS number maps keeps one
// message source and makes the numbering drift impossible (the linux/darwin
// maps use the syscall package constants directly).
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
// errnoNames table translates number -> name and errnoStrings renders
// name -> message. Numbers outside the reachable file-operation set report
// false — callers keep C's own "Unknown error %d" fallback, matching what
// the official's strerror(3) does for unmapped numbers on that host.
func ErrnoString(en int) (string, bool) {
	name, ok := errnoNames[en]
	if !ok {
		return "", false
	}
	msg, ok := errnoStrings[name]
	return msg, ok
}
