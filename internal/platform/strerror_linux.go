//go:build linux

package platform

import (
	"fmt"
	"syscall"
)

// errnoNames: Linux/glibc numbering — the host whose C strings were
// captured authoritatively through a gcc strerror(3) probe over the whole
// table range (2026-12-18, KI-032 closure). The constants come from the
// syscall package itself, so the table cannot drift from the kernel's
// numbering. Note the Linux ordering: EAGAIN=11, EDEADLK=35,
// ENAMETOOLONG=36, ENOLCK=37, ENOSYS=38, ENOTEMPTY=39, ELOOP=40.
var errnoNames = map[int]string{
	int(syscall.EPERM):        "EPERM",
	int(syscall.ENOENT):       "ENOENT",
	int(syscall.ESRCH):        "ESRCH",
	int(syscall.EINTR):        "EINTR",
	int(syscall.EIO):          "EIO",
	int(syscall.ENXIO):        "ENXIO",
	int(syscall.E2BIG):        "E2BIG",
	int(syscall.ENOEXEC):      "ENOEXEC",
	int(syscall.EBADF):        "EBADF",
	int(syscall.ECHILD):       "ECHILD",
	int(syscall.EAGAIN):       "EAGAIN",
	int(syscall.ENOMEM):       "ENOMEM",
	int(syscall.EACCES):       "EACCES",
	int(syscall.EFAULT):       "EFAULT",
	int(syscall.ENOTBLK):      "ENOTBLK",
	int(syscall.EBUSY):        "EBUSY",
	int(syscall.EEXIST):       "EEXIST",
	int(syscall.EXDEV):        "EXDEV",
	int(syscall.ENODEV):       "ENODEV",
	int(syscall.ENOTDIR):      "ENOTDIR",
	int(syscall.EISDIR):       "EISDIR",
	int(syscall.EINVAL):       "EINVAL",
	int(syscall.ENFILE):       "ENFILE",
	int(syscall.EMFILE):       "EMFILE",
	int(syscall.ENOTTY):       "ENOTTY",
	int(syscall.ETXTBSY):      "ETXTBSY",
	int(syscall.EFBIG):        "EFBIG",
	int(syscall.ENOSPC):       "ENOSPC",
	int(syscall.ESPIPE):       "ESPIPE",
	int(syscall.EROFS):        "EROFS",
	int(syscall.EMLINK):       "EMLINK",
	int(syscall.EPIPE):        "EPIPE",
	int(syscall.EDOM):         "EDOM",
	int(syscall.ERANGE):       "ERANGE",
	int(syscall.EDEADLK):      "EDEADLK",
	int(syscall.ENAMETOOLONG): "ENAMETOOLONG",
	int(syscall.ENOLCK):       "ENOLCK",
	int(syscall.ENOSYS):       "ENOSYS",
	int(syscall.ENOTEMPTY):    "ENOTEMPTY",
	int(syscall.ELOOP):        "ELOOP",
}

// UnknownErrno is the host's own fallback rendering for errno numbers
// outside the table (C probe 2026-12-18: glibc strerror(999) = "Unknown
// error 999" — no colon; macOS appends the number after a colon,
// strerror_darwin.go; the UCRT renders a bare "Unknown error" with no
// number, strerror_windows.go — the rendering is a function because the
// format-string caliber cannot express the numberless form).
func UnknownErrno(n int) string { return fmt.Sprintf("Unknown error %d", n) }

// errnoStringOverrides: darwin-only divergence — the glibc text for this
// set IS the shared errnoStrings caliber, so linux overrides nothing.
var errnoStringOverrides map[string]string
