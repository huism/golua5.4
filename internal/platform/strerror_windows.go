//go:build windows

package platform

// errnoNames: the Windows UCRT numbering — captured from the installed
// UCRT headers (Windows Kits 10.0.26100.0 ucrt/errno.h) and verified
// against the MSVC-built official reference (scripts/build-reference-
// msvc.ps1, 2026-12-21): the official Windows build's lauxlib errfile/
// fileresult render through the CRT strerror, so golua54's Windows arm
// must carry the CRT numbers and strings, not the glibc caliber the
// former !linux&&!darwin fallback table guessed at (its header comment
// registered exactly this gap: "when native-windows evidence exists,
// this table gets evidence-based entries rather than speculation").
//
// UCRT numbering divergences from glibc: EDEADLK 36 (glibc 35),
// ENAMETOOLONG 38 (36), ENOLCK 39 (37), ENOSYS 40 (38), ENOTEMPTY 41
// (39), EILSEQ 42 (84), ELOOP 114 (40, POSIX-supplement block);
// ENOTBLK/ETXTBSY do not exist in the UCRT main set (no entries — the
// reachable-set caliber, same as the darwin arm's exclusion note).
// Numbers 15/26/35/37 are unassigned in UCRT and deliberately fall
// through to the host fallback — the CRT probe confirms
// strerror(35)/strerror(999) = "Unknown error" there. EILSEQ (UCRT 42)
// is unreachable from a file operation (the same reachable-set
// caliber as the darwin arm's socket-errno exclusion) — no entry.
var errnoNames = map[int]string{
	1:   "EPERM",
	2:   "ENOENT",
	3:   "ESRCH",
	4:   "EINTR",
	5:   "EIO",
	6:   "ENXIO",
	7:   "E2BIG",
	8:   "ENOEXEC",
	9:   "EBADF",
	10:  "ECHILD",
	11:  "EAGAIN",
	12:  "ENOMEM",
	13:  "EACCES",
	14:  "EFAULT",
	16:  "EBUSY",
	17:  "EEXIST",
	18:  "EXDEV",
	19:  "ENODEV",
	20:  "ENOTDIR",
	21:  "EISDIR",
	22:  "EINVAL",
	23:  "ENFILE",
	24:  "EMFILE",
	25:  "ENOTTY",
	27:  "EFBIG",
	28:  "ENOSPC",
	29:  "ESPIPE",
	30:  "EROFS",
	31:  "EMLINK",
	32:  "EPIPE",
	33:  "EDOM",
	34:  "ERANGE",
	36:  "EDEADLK",
	38:  "ENAMETOOLONG",
	39:  "ENOLCK",
	40:  "ENOSYS",
	41:  "ENOTEMPTY",
	114: "ELOOP",
}

// UnknownErrno is the host's own fallback rendering for errno numbers
// outside the table: the UCRT renders a BARE "Unknown error" with no
// number (C probe 2026-12-21 over the MSVC-built toolchain:
// strerror(999)/strerror(131)/strerror(536870921)/strerror(-1) all
// answer "Unknown error" — glibc appends the number, macOS appends it
// after a colon). The number-carrying arms keep their format constants;
// this arm's rendering carries none, so the shared caliber is a function
// (UnknownErrnoFormat could not express it).
func UnknownErrno(n int) string { return "Unknown error" }

// errnoStringOverrides: the UCRT renders eleven names of the shared
// glibc-caliber table with its own text (authoritative capture: the
// MSVC-toolchain C probe over errno.h's names + strerror(1..131),
// 2026-12-21 — the same probe discipline as the darwin arm). Names not
// listed here agree with the glibc caliber (ENOENT/EBADF/EACCES/EINVAL/
// EISDIR/ENOTDIR/... verified string-identical in the probe).
var errnoStringOverrides = map[string]string{
	"EINTR":        "Interrupted function call",
	"E2BIG":        "Arg list too long",
	"ENOMEM":       "Not enough space",
	"EBUSY":        "Resource device",
	"ENOTTY":       "Inappropriate I/O control operation",
	"EXDEV":        "Improper link",
	"ESPIPE":       "Invalid seek",                  // glibc: "Illegal seek"
	"ENAMETOOLONG": "Filename too long",             // glibc: "File name too long"
	"ELOOP":        "too many symbolic link levels", // glibc: "Too many levels of symbolic links"
	"EDOM":         "Domain error",                  // glibc: "Numerical argument out of domain"
	"ERANGE":       "Result too large",              // glibc: "Numerical result out of range"
}
