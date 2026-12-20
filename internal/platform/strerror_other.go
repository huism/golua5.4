//go:build !linux && !darwin

package platform

// errnoNames: fallback for platforms without a pinned table (windows and
// the other Go ports). The literals mirror the Linux/glibc numbering —
// byte-for-byte the historical table that predates the per-OS split, so
// behavior on these platforms is unchanged by the split.
//
// Windows fidelity is UNVERIFIED and deliberately not guessed at: Go
// surfaces win32 codes (ERROR_FILE_NOT_FOUND=2, ERROR_ACCESS_DENIED=5,
// ...) where an official MSVC build surfaces CRT errnos, and the two
// numbering schemes only partially overlap. The windows CI test step
// never ran to completion before 2026-12-20 (the gofmt gate failed first
// on CRLF checkouts — fixed by .gitattributes), so no native-windows
// evidence exists yet; when it does, this table gets evidence-based
// entries rather than speculation.
var errnoNames = map[int]string{
	1:  "EPERM",
	2:  "ENOENT",
	3:  "ESRCH",
	4:  "EINTR",
	5:  "EIO",
	6:  "ENXIO",
	7:  "E2BIG",
	8:  "ENOEXEC",
	9:  "EBADF",
	10: "ECHILD",
	11: "EAGAIN",
	12: "ENOMEM",
	13: "EACCES",
	14: "EFAULT",
	15: "ENOTBLK",
	16: "EBUSY",
	17: "EEXIST",
	18: "EXDEV",
	19: "ENODEV",
	20: "ENOTDIR",
	21: "EISDIR",
	22: "EINVAL",
	23: "ENFILE",
	24: "EMFILE",
	25: "ENOTTY",
	26: "ETXTBSY",
	27: "EFBIG",
	28: "ENOSPC",
	29: "ESPIPE",
	30: "EROFS",
	31: "EMLINK",
	32: "EPIPE",
	33: "EDOM",
	34: "ERANGE",
	35: "EDEADLK",
	36: "ENAMETOOLONG",
	37: "ENOLCK",
	38: "ENOSYS",
	39: "ENOTEMPTY",
	40: "ELOOP",
}

// UnknownErrnoFormat is the fallback rendering for platforms without a
// pinned table — the historical glibc-form caliber kept byte-for-byte
// (windows CRT fidelity UNVERIFIED, same registration as errnoNames).
const UnknownErrnoFormat = "Unknown error %d"

// errnoStringOverrides: no pinned divergence data for this table's hosts.
var errnoStringOverrides map[string]string
