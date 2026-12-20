//go:build !linux && !darwin && !windows

package platform

import "fmt"

// errnoNames: fallback for platforms without a pinned table (the other
// Go ports — bsd and friends). The literals mirror the Linux/glibc
// numbering — byte-for-byte the historical table that predates the
// per-OS split, so behavior on these platforms is unchanged by the
// split. Windows carries its own evidence-based arm
// (strerror_windows.go: the UCRT numbering + strings captured from the
// MSVC-built official reference, 2026-12-21).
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

// UnknownErrno is the fallback rendering for platforms without a pinned
// table — the historical glibc-form caliber kept byte-for-byte (the
// function caliber exists for the UCRT's numberless form,
// strerror_windows.go).
func UnknownErrno(n int) string { return fmt.Sprintf("Unknown error %d", n) }

// errnoStringOverrides: no pinned divergence data for this table's hosts.
var errnoStringOverrides map[string]string
