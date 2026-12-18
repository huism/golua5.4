package iolib

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"

	"golua54/internal/runtime"
)

// Stream is the file-handle payload — the official LStream (typedef
// luaL_Stream; liolib.c:153-155): the close-routine selector (the official's
// closef field; isclosed == closef == NULL) plus the channel. golua54's
// channels are host-owned (the official's FILE* is process-global C stdio),
// so the payload carries:
//
//   - file: the *os.File for regular/tmpfile handles and — as one pipe end —
//     popen handles (nil for the standard handles);
//   - host: the standard handles' channel resolver — reads the owning
//     State's stdin/stdout/stderr slots AT ACCESS TIME (the official's FILE*
//     slots are process-global and re-pointable by the host; the per-State
//     injection keeps coroutines and test harnesses honest — a coroutine
//     inherits the creator's channels at creation, newState's copy arm);
//   - proc: the popen child process (io_pclose waits on it after closing the
//     pipe end); nil for every other handle kind;
//   - closeKind: the closef mirror (which close routine the handle carries);
//   - the read-side mechanics: the ungetc pushback slot, the ferror latch
//     (readErr), the setvbuf record, the tmpfile path.
//
// The official's FILE buffering has no golua54 counterpart: the channels are
// unbuffered by construction (writes go straight through — the harness's
// ordering contract depends on it), so flush is a no-op success and setvbuf
// validates + records only (registered deviations — see the package doc).
type Stream struct {
	// file is the backing *os.File for regular/tmpfile handles and — as one
	// pipe end — popen handles; nil for standard handles (host channels).
	file *os.File

	// proc is the popen child process (io.popen, liolib.c:291-300). nil for
	// every other handle kind. io_pclose (auxClose's closePopen arm) closes
	// the pipe end first, then waits on this (the official's fclose+waitpid).
	proc *exec.Cmd

	// host resolves a standard handle's channels through the owning State
	// at access time. nil for file handles (file is used instead).
	host func() (io.Reader, io.Writer)

	// closeKind mirrors the official LStream.closef (liolib.c:154): the
	// isclosed test is closef == NULL, and aux_close reads-then-nils it
	// before running it (liolib.c:214-219).
	closeKind closeKind

	// pb/hasPB are the ungetc pushback slot (l_getc/ungetc, liolib.c:95-107,
	// 502/516). The official FILE* keeps a pushback stack; liolib never
	// pushes back more than one byte at a time (read_number's lookahead,
	// test_eof's probe), so one slot is observationally identical.
	pb    [1]byte
	hasPB bool

	// readErr mirrors ferror: a non-EOF read failure latches here (last-error
	// semantics — the official's errno is the last failing syscall) until
	// clearerr (g_read's entry, liolib.c:572). Write failures are reported
	// through g_write's status/fileresult channel, never latched here (the
	// official's ferror is read-side).
	readErr error

	// vbufMode/vbufSize record the last successful f_setvbuf (liolib.c:
	// 723-733). The official's setvbuf changes the FILE's buffering; the
	// golua54 channels are unbuffered, so the call validates and records
	// only (registered deviation — buffering is host-owned).
	vbufMode string
	vbufSize int

	// tmpPath is the tmpfile()'s on-disk path — the official's tmpfile()
	// (liolib.c:303-308) creates an unlinked file that fclose removes; Go's
	// os.CreateTemp keeps it linked, so closeFileRaw removes it at close.
	tmpPath string
}

// closeKind mirrors the official LStream.closef family (liolib.c:246-250,
// 810-816, 285-289): which close routine the handle carries. closeNone is
// the official's closef == NULL (isclosed).
type closeKind int

const (
	closeNone  closeKind = iota // closed (the official's closef == NULL)
	closeFile                   // io_fclose (liolib.c:246-250)
	closeStd                    // io_noclose (liolib.c:810-816)
	closePopen                  // io_pclose (liolib.c:284-289)
)

// Standard-handle selectors for newStdStream.
const (
	stdIn = iota
	stdOut
	stdErr
)

// lualBufferSize is LUAL_BUFFERSIZE (luaconf.h: 16*sizeof(void*)*sizeof(
// lua_Number) = 1024 on the reference build) — the read chunk size. The
// official's chunking is unobservable (read_line accumulates across chunks;
// read_all/read_chars stop at a short read), so golua54 uses it only as its
// chunk width.
const lualBufferSize = 1024

// isClosed mirrors isclosed (liolib.c:155): closef == NULL.
func (s *Stream) isClosed() bool { return s.closeKind == closeNone }

// channels resolves the read/write ends of the handle: the host resolver for
// standard handles (access-time State slots), the *os.File for file handles.
// A nil end means the channel does not carry that direction — the official's
// stdin is open read-only and stdout/stderr write-only, so the opposite
// direction fails with EBADF (probe zz7: reading io.stdout latches "Bad file
// descriptor" 9 through ferror).
func (s *Stream) channels() (io.Reader, io.Writer) {
	if s.host != nil {
		return s.host()
	}
	if s.file != nil {
		return s.file, s.file
	}
	return nil, nil
}

// getc mirrors l_getc (liolib.c:95-107): the pushback slot first, then one
// byte from the read channel. ok=false covers both EOF and error (the
// official's getc returns EOF for both); a non-EOF error latches into readErr
// (the ferror mirror g_read's tail checks). A write-only channel (nil reader)
// latches EBADF — the official's getc on a non-readable FILE* fails the same
// way (probe zz7).
func (s *Stream) getc() (byte, bool) {
	if s.hasPB {
		s.hasPB = false
		return s.pb[0], true
	}
	r, _ := s.channels()
	if r == nil {
		s.latchReadErr(syscall.EBADF)
		return 0, false
	}
	var buf [1]byte
	n, err := r.Read(buf[:])
	if n > 0 {
		return buf[0], true
	}
	if err != nil && err != io.EOF {
		s.latchReadErr(err)
	}
	return 0, false
}

// ungetc mirrors the official ungetc (liolib.c:502/516): a real byte pushes
// back into the slot; EOF is a no-op (callers pass ok=false — the official's
// ungetc(c, f) with c == EOF does nothing).
func (s *Stream) ungetc(b byte, ok bool) {
	if ok {
		s.pb[0] = b
		s.hasPB = true
	}
}

// read mirrors fread (liolib.c:543-566): fills p to its length or stops at
// EOF/error; returns the count. A non-EOF error latches into readErr (the
// ferror mirror); a clean EOF does not. The caller uses the count for content
// and the ferror check for the error channel.
//
// The pushback slot is consumed first: the official's fread and getc share the
// FILE pushback buffer (probe rf — read(0) pushes '3' back via test_eof's
// ungetc and read(100) sees "3.14..."; skipping the slot loses the byte).
func (s *Stream) read(p []byte) (int, error) {
	total := 0
	// Consume the pushback slot first (ungetc'd bytes precede channel reads).
	if s.hasPB && len(p) > 0 {
		p[0] = s.pb[0]
		s.hasPB = false
		total = 1
	}
	if total == len(p) {
		return total, nil
	}
	r, _ := s.channels()
	if r == nil {
		s.latchReadErr(syscall.EBADF)
		return total, syscall.EBADF
	}
	for total < len(p) {
		n, err := r.Read(p[total:])
		total += n
		if err != nil {
			if err != io.EOF {
				s.latchReadErr(err)
			}
			return total, err
		}
	}
	return total, nil
}

// write mirrors fwrite (liolib.c:681): writes all of p or fails partway;
// returns the count and the error (nil on success). Write failures do NOT
// latch into readErr (the official's ferror is read-side; g_write checks
// fwrite's count). A write-only channel restriction (nil writer) fails with
// EBADF — the official's fwrite on a non-writable FILE* (probe: writing
// io.stdin) fails the same way at the g_write status level.
func (s *Stream) write(p []byte) (int, error) {
	_, w := s.channels()
	if w == nil {
		return 0, syscall.EBADF
	}
	total := 0
	for total < len(p) {
		n, err := w.Write(p[total:])
		total += n
		if err != nil {
			return total, err
		}
		if n == 0 {
			return total, io.ErrShortWrite
		}
	}
	return total, nil
}

// seek mirrors l_fseek/l_ftell (liolib.c:116-143, 703-720): regular files
// seek through the *os.File (fseeko/ftello — 64-bit off_t == golua54's
// int64 offset, so the official's range argcheck is the identity); host
// channels are not seekable — the official's stdin/stdout on a pipe/terminal
// fail with ESPIPE (probe zz6: io.output().seek -> "Illegal seek" 29).
func (s *Stream) seek(offset int64, whence int) (int64, int) {
	if s.file == nil {
		return 0, int(syscall.ESPIPE)
	}
	pos, err := s.file.Seek(offset, whence)
	if err != nil {
		return 0, errnoOf(err)
	}
	return pos, 0
}

// closeFileRaw performs the raw fclose (io_fclose's body, liolib.c:246-250):
// a tmpfile's unlinked-on-close semantics (os.CreateTemp keeps the path
// linked — the official's tmpfile() unlinks immediately, so removal rides
// close). Returns the errno (0 = success).
func (s *Stream) closeFileRaw() int {
	var en int
	if s.file != nil {
		if err := s.file.Close(); err != nil {
			en = errnoOf(err)
		}
		s.file = nil
	}
	if s.tmpPath != "" {
		if err := os.Remove(s.tmpPath); err != nil && en == 0 {
			en = errnoOf(err)
		}
		s.tmpPath = ""
	}
	return en
}

// clearErr mirrors clearerr (g_read's entry, liolib.c:572): the ferror latch
// resets at the start of every read group.
func (s *Stream) clearErr() { s.readErr = nil }

// latchReadErr records a read-side error (last-error semantics — the
// official's errno is the last failing syscall; ferror is the sticky flag).
func (s *Stream) latchReadErr(err error) {
	if err != nil {
		s.readErr = err
	}
}

// newStdStream builds a standard handle wrapping the owning State's channel
// slot, resolved at access time (the official's process-global FILE*). input
// selects stdin (read-only); which selects stdout/stderr (write-only) — the
// official's stdin/stdout FILE* modes make the opposite direction fail with
// EBADF (probe zz7).
func newStdStream(L *runtime.State, input bool, which int) *Stream {
	s := &Stream{closeKind: closeStd}
	s.host = func() (io.Reader, io.Writer) {
		switch {
		case input:
			return L.Stdin(), nil
		case which == stdErr:
			return nil, L.Stderr()
		default:
			return nil, L.Stdout()
		}
	}
	return s
}

// openFile mirrors fopen(filename, mode) (liolib.c:263/276): the mode grammar
// is l_checkmode's ([rwa] + optional '+' + [b]*, liolib.c:40-44); 'b' is
// inert on Linux (the official's fopen treats it as a no-op). Returns the
// errno on failure (0 = success). A directory opened for writing fails with
// EISDIR (probe zz5: io.open("adir", "w") -> 21); a directory opened for
// reading succeeds (the official's fopen("dir", "r") — the read then fails
// with EISDIR through ferror).
func openFile(filename, mode string) (*os.File, int) {
	base := strings.TrimRight(mode, "b") // the grammar allows only trailing 'b's
	var flag int
	switch base {
	case "r":
		flag = syscall.O_RDONLY
	case "r+":
		flag = syscall.O_RDWR
	case "w":
		flag = syscall.O_WRONLY | syscall.O_CREAT | syscall.O_TRUNC
	case "w+":
		flag = syscall.O_RDWR | syscall.O_CREAT | syscall.O_TRUNC
	case "a":
		flag = syscall.O_WRONLY | syscall.O_CREAT | syscall.O_APPEND
	case "a+":
		flag = syscall.O_RDWR | syscall.O_CREAT | syscall.O_APPEND
	default:
		return nil, int(syscall.EINVAL) // unreachable: l_checkmode gates first
	}
	f, err := os.OpenFile(filename, flag, 0666)
	if err != nil {
		return nil, errnoOf(err)
	}
	return f, 0
}

// tmpFile mirrors tmpfile() (liolib.c:303-308): an unlinked O_RDWR temp file
// removed at close. Go's os.CreateTemp keeps the path linked, so the removal
// rides closeFileRaw (tmpPath).
func tmpFile() (*os.File, string, int) {
	f, err := os.CreateTemp("", "lua")
	if err != nil {
		return nil, "", errnoOf(err)
	}
	return f, f.Name(), 0
}

// lPopen mirrors the POSIX l_popen (liolib.c:56-57): fflush(NULL) +
// popen(cmd, mode). golua54 spawns "sh -c cmd" and keeps one end of a pipe
// (the *os.File the Stream carries — the read/write directions ride the same
// file-channel path, so the wrong direction fails with EBADF exactly like
// the official's read-only/write-only popen FILE*); the child holds the
// dup'd other end, which the parent closes right after Start (the official's
// popen never holds both ends). Mode "r" reads the child's stdout; "w"
// writes to the child's stdin (l_checkmodep admits exactly these two,
// liolib.c:90-92). fflush is unobservable — golua54's channels are
// unbuffered.
//
// A spawn failure returns the errno (0 = success): the official's
// fileresult(0, filename) arm keys off popen returning NULL. On a host
// without sh the spawn fails through the same channel (the official's ISO C
// arm instead raises "'popen' not supported" — golua54 fails loudly rather
// than mimicking a platform that does not apply; registered deviation).
func lPopen(cmd, mode string) (*os.File, *exec.Cmd, int) {
	c := exec.Command("sh", "-c", cmd)
	r, w, err := os.Pipe()
	if err != nil {
		return nil, nil, errnoOf(err)
	}
	if mode == "r" {
		c.Stdout = w
	} else {
		c.Stdin = r
	}
	if err := c.Start(); err != nil {
		r.Close()
		w.Close()
		return nil, nil, errnoOf(err)
	}
	if mode == "r" {
		w.Close() // the child holds the write end; the parent reads r
		return r, c, 0
	}
	r.Close() // the child holds the read end; the parent writes w
	return w, c, 0
}

// errnoOf extracts the errno from a Go filesystem error (syscall.Errno
// through *fs.PathError / *os.SyscallError). 0 means "no errno" — the
// official's errno == 0 fileresult arm ("(no extra info)").
func errnoOf(err error) int {
	if err == nil {
		return 0
	}
	var e syscall.Errno
	if errors.As(err, &e) {
		return int(e)
	}
	return 0
}

// strerror renders the errno through the glibc C-locale table (strerror(3)):
// the messages the reference build produces (the captures pin ENOENT 2 "No
// such file or directory", EISDIR 21 "Is a directory", EINVAL 22 "Invalid
// argument", ESPIPE 29 "Illegal seek", EBADF 9 "Bad file descriptor"). The
// table covers the errnos a file operation can raise; unknown numbers take
// glibc's "Unknown error %d" fallback.
func strerror(en int) string {
	if msg, ok := errnoMessages[en]; ok {
		return msg
	}
	return fmt.Sprintf("Unknown error %d", en)
}

// errnoMessages is the glibc C-locale strerror table for the errno range a
// file operation can raise (errno.h, Linux/glibc). Entries 5 (EIO) and 18
// (EXDEV) carried musl-style strings until the KI-032 audit corrected them to
// the host glibc's authoritative rendering (C strerror(3) probe, 2026-12-18);
// both are latent for io's file operations (EXDEV unreachable, EIO device-only)
// but the table must not drift from the official's rendering if they surface.
var errnoMessages = map[int]string{
	1:  "Operation not permitted",          // EPERM
	2:  "No such file or directory",        // ENOENT
	3:  "No such process",                  // ESRCH
	4:  "Interrupted system call",          // EINTR
	5:  "Input/output error",               // EIO
	6:  "No such device or address",        // ENXIO
	7:  "Argument list too long",           // E2BIG
	8:  "Exec format error",                // ENOEXEC
	9:  "Bad file descriptor",              // EBADF
	10: "No child processes",               // ECHILD
	11: "Resource temporarily unavailable", // EAGAIN
	12: "Cannot allocate memory",           // ENOMEM
	13: "Permission denied",                // EACCES
	14: "Bad address",                      // EFAULT
	15: "Block device required",            // ENOTBLK
	16: "Device or resource busy",          // EBUSY
	17: "File exists",                      // EEXIST
	18: "Invalid cross-device link",        // EXDEV
	19: "No such device",                   // ENODEV
	20: "Not a directory",                  // ENOTDIR
	21: "Is a directory",                   // EISDIR
	22: "Invalid argument",                 // EINVAL
	23: "Too many open files in system",    // ENFILE
	24: "Too many open files",              // EMFILE
	25: "Inappropriate ioctl for device",   // ENOTTY
	26: "Text file busy",                   // ETXTBSY
	27: "File too large",                   // EFBIG
	28: "No space left on device",          // ENOSPC
	29: "Illegal seek",                     // ESPIPE
	30: "Read-only file system",            // EROFS
	31: "Too many links",                   // EMLINK
	32: "Broken pipe",                      // EPIPE
	33: "Numerical argument out of domain", // EDOM
	34: "Numerical result out of range",    // ERANGE
}
