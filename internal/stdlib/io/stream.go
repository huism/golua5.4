package iolib

import (
	"bytes"
	"errors"
	"io"
	"os"
	"strings"
	"syscall"

	"github.com/huism/golua54/internal/platform"
	"github.com/huism/golua54/internal/runtime"
)

// Stream is the file-handle payload — the official LStream (typedef
// luaL_Stream; liolib.c:155): the close-routine selector (the official's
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
// The official's FILE buffering is mirrored for file handles (the glibc
// model, probe-verified against the reference host 2026-12-19): writes
// buffer per the setvbuf mode (full default / line / no), the width is the
// regular file's st_blksize (BUFSIZ otherwise — the setvbuf size argument
// is record-only, glibc ignores it when buf == NULL, the shape the official
// always uses), and the pending data flushes at newline (line mode), buffer
// full, seek, explicit flush, close, and the switch to "no". Standard host
// channels stay write-through (the registered simplification — the
// official's stdout/stderr stdio buffering is unobservable through
// host-owned channels: the capture-at-exit ordering and the popen
// fflush(NULL) sequence both come out identical).
type Stream struct {
	// file is the backing *os.File for regular/tmpfile handles and — as one
	// pipe end — popen handles; nil for standard handles (host channels).
	file *os.File

	// rd/wr are the handle's channel ends as the host text-mode caliber
	// sees them: the platform conversion wrappers (TextReader/TextWriter)
	// for the file/popen handles whose mode grammar selects text, nil when
	// the mode is binary or the direction is blocked (channels() then falls
	// back to file). textRead records the read-side conversion — the seek
	// path's ftell adjustment ("cur") and buffer discard ("set"/"end")
	// ride it.
	rd       io.Reader
	wr       io.Writer
	textRead bool

	// proc is the popen child process (io.popen, liolib.c:291-300) — the
	// platform shell channel's Proc (the host spawn arm: the "sh -c" exec
	// wiring or the verbatim cmd.exe command line). nil for every other
	// handle kind. io_pclose (auxClose's closePopen arm) closes the pipe
	// end first, then waits on this (the official's fclose+waitpid).
	proc platform.Proc

	// host resolves a standard handle's channels through the owning State
	// at access time. nil for file handles (file is used instead).
	host func() (io.Reader, io.Writer)

	// closeKind mirrors the official LStream.closef (lauxlib.h:247): the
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

	// ro marks a handle with no write direction (the bare "r" fopen mode,
	// the popen read end): glibc fails every write on such a stream
	// immediately with EBADF — buffering never applies, and the check is
	// per call (probe popenbuf2, 2026-12-19: even an explicit user-buffer
	// setvbuf does not change it, and clearerr does not re-enable writes).
	// Set at construction from the mode grammar; standard host handles leave
	// it false — their direction rides the host resolver's nil writer
	// (writeRaw's EBADF arm).
	ro bool

	// wo marks a handle with no read direction (a bare "w"/"a" fopen mode,
	// the popen write end, the stdout/stderr standard handles): the
	// official fails every read on such a stream, and the hosts' calibers
	// differ (platform.WoReadErrno — the Windows CRT fails the mode check
	// without setting errno, empirical capture 2026-12-21: a read answers
	// (nil, "(no extra info)", 0); POSIX glibc sets EBADF, golden-verified
	// i11_modes/zz8). The guard precedes the channel resolution — a file
	// handle carries one *os.File for both ends, so on Windows the
	// direction never reaches the OS there (the raw win32 has no official
	// counterpart).
	wo bool

	// vbufMode/vbufSize record the last successful f_setvbuf (liolib.c:
	// 723-733). vbufMode drives the write routing ("no" direct, "line"
	// newline-flushed, "full"/unset buffered — the glibc default for
	// regular files); vbufSize is RECORD-ONLY: glibc ignores the size when
	// buf == NULL (the shape the official always uses, liolib.c:731 —
	// probe: a size-100 request still buffered to the st_blksize width),
	// so the effective width comes from bufSize instead.
	vbufMode string
	vbufSize int

	// wbuf is the pending write buffer of a file handle (the official
	// FILE*'s stdio buffer). Standard host channels never buffer — their
	// writes go straight through (writeRaw).
	wbuf []byte

	// bufSizeVal caches bufSize's first resolution (the width is fixed per
	// handle: st_blksize does not change under setvbuf).
	bufSizeVal int

	// tmpPath is the tmpfile()'s on-disk path — the official's tmpfile()
	// (liolib.c:303-308) creates an unlinked file that fclose removes; Go's
	// os.CreateTemp keeps it linked, so closeFileRaw removes it at close.
	tmpPath string
}

// closeKind mirrors the official LStream.closef family (liolib.c:246-250,
// 810-816, 284-288): which close routine the handle carries. closeNone is
// the official's closef == NULL (isclosed).
type closeKind int

const (
	closeNone  closeKind = iota // closed (the official's closef == NULL)
	closeFile                   // io_fclose (liolib.c:246-250)
	closeStd                    // io_noclose (liolib.c:810-816)
	closePopen                  // io_pclose (liolib.c:284-288)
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
// chunk width. It is also the setvbuf size argument's default (liolib.c:728
// luaL_optinteger(L, 3, LUAL_BUFFERSIZE)) — recorded, not applied (glibc
// ignores the size when buf == NULL; bufSize is the effective width).
const lualBufferSize = 1024

// glibcBufsiz is glibc's BUFSIZ (stdio.h:100 = 8192) — the _IO_file_
// doallocate fallback width for non-regular files (pipes, sockets, unknown
// stat backends); regular files take st_blksize instead (bufSize).
const glibcBufsiz = 8192

// isClosed mirrors isclosed (liolib.c:160): closef == NULL.
func (s *Stream) isClosed() bool { return s.closeKind == closeNone }

// channels resolves the read/write ends of the handle: the host resolver for
// standard handles (access-time State slots — the CLI wraps the process
// channels through the platform conversion), the conversion wrappers (rd/wr)
// for file/popen handles in a text mode, the raw *os.File otherwise. A nil
// end means the channel does not carry that direction — the official's
// stdin is open read-only and stdout/stderr write-only, so the opposite
// direction fails with EBADF (probe zz7: reading io.stdout latches "Bad file
// descriptor" 9 through ferror).
func (s *Stream) channels() (io.Reader, io.Writer) {
	if s.host != nil {
		return s.host()
	}
	if s.file != nil {
		rd, wr := s.rd, s.wr
		if rd == nil {
			rd = s.file
		}
		if wr == nil {
			wr = s.file
		}
		return rd, wr
	}
	return nil, nil
}

// getc mirrors l_getc (liolib.c:95-107): the direction guard first (a
// handle with no read direction latches the wo sentinel — Stream.wo), then
// the pushback slot, then one byte from the read channel. ok=false covers
// both EOF and error (the official's getc returns EOF for both); a non-EOF
// error latches into readErr (the ferror mirror g_read's tail checks). A
// write-only channel (nil reader) latches EBADF as the defensive arm — the
// official's getc on a non-readable FILE* fails the same way (probe zz7).
func (s *Stream) getc() (byte, bool) {
	if s.wo {
		s.latchReadErr(errWriteOnly)
		return 0, false
	}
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
	if s.wo {
		// The direction guard (Stream.wo): a write-only handle's read latches
		// the wo sentinel — errnoOf maps it through platform.WoReadErrno.
		s.latchReadErr(errWriteOnly)
		return 0, errWriteOnly
	}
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

// writeRaw is fwrite's immediate channel shape (the official's unbuffered
// mode and every flush point's underlying write): writes all of p or fails
// partway; returns the count and the error (nil on success). Write failures
// do NOT latch into readErr (the official's ferror is read-side; g_write
// checks fwrite's count). A write-only channel restriction (nil writer)
// fails with EBADF — the official's fwrite on a non-writable FILE* (probe:
// writing io.stdin) fails the same way at the g_write status level.
func (s *Stream) writeRaw(p []byte) (int, error) {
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

// write mirrors fwrite into the FILE's stdio buffer (the g_write channel,
// liolib.c:681): file handles buffer per the C-stdio model; standard host
// channels write straight through (writeRaw). The model, probe-verified
// against glibc on the reference host (2026-12-19 — files.lua:669-694, the
// /tmp/setvbuf* battery, and the /tmp/popenbuf* direction probes):
//
//   - read-only handles (ro) fail immediately with EBADF whatever the mode
//     (glibc's direction rule — probe popenbuf2: buffering and even an
//     explicit user-buffer setvbuf do not change it).
//   - "no" mode: direct I/O, errors immediate (the official's _IONBF).
//   - buffered modes ("full" default, "line"): p appends to wbuf; in line
//     mode a '\n' flushes the buffer up to and including it (probe: a
//     pending "x" plus "a\n" reached the disk as "xa\n" in one write);
//     then the buffer-full flush loop runs — glibc's fill loop (probe: 5000
//     bytes into a 4096 width flushed 4096 and kept 904 pending; 9000
//     flushed 2x4096 + 808; a 4095-byte pending plus 2 flushed 4096).
//   - errors surface where the actual I/O happens: a buffered append never
//     fails on its own (the official's fwrite buffers — the I/O error shows
//     up at the next flush point), while a newline/buffer-full flush that
//     fails returns the error here (g_write's status arm -> fileresult).
func (s *Stream) write(p []byte) (int, error) {
	if s.host != nil {
		return s.writeRaw(p) // standard handles: write-through
	}
	if s.ro {
		// glibc's direction rule (probe popenbuf2 A/B/C): a stream with no
		// write direction fails every write immediately with EBADF —
		// buffering never applies, and the check is per call (clearerr
		// does not re-enable writes).
		return 0, syscall.EBADF
	}
	if s.vbufMode == "no" {
		return s.writeRaw(p) // unbuffered: direct I/O, immediate errors
	}
	s.wbuf = append(s.wbuf, p...)
	if s.vbufMode == "line" {
		if i := bytes.IndexByte(s.wbuf, '\n'); i >= 0 {
			if _, err := s.writeRaw(s.wbuf[:i+1]); err != nil {
				return 0, err // the remainder stays pending (retry at a flush point)
			}
			s.wbuf = append(s.wbuf[:0], s.wbuf[i+1:]...)
		}
	}
	size := s.bufSize()
	for len(s.wbuf) >= size {
		if _, err := s.writeRaw(s.wbuf[:size]); err != nil {
			return 0, err // the remainder stays pending
		}
		s.wbuf = append(s.wbuf[:0], s.wbuf[size:]...)
	}
	return len(p), nil
}

// flushBuf writes the pending buffer — every flush point's shared body (the
// official fflush's effect at close, seek, explicit flush, the switch to
// "no"). Returns the write error (nil when nothing is pending). A failed
// flush drops the pending bytes (the official loses them at the failing
// fflush/fclose too — last-error semantics ride the caller's channel).
func (s *Stream) flushBuf() error {
	if len(s.wbuf) == 0 {
		return nil
	}
	buf := s.wbuf
	s.wbuf = nil
	_, err := s.writeRaw(buf)
	return err
}

// bufSize is the effective write-buffer width — glibc's
// _IO_file_doallocate: a regular file takes st_blksize, everything else
// (pipes, sockets, unknown stat backends) BUFSIZ (8192). The setvbuf size
// argument never reaches the width: glibc ignores it when buf == NULL (the
// shape the official always uses, liolib.c:731 — probe: a size-100 request
// still buffered a 5000-byte write to the st_blksize width, and a size-
// 8192 request flushed at 4096). Cached at the first resolution; the
// standard handles never ask (write-through).
func (s *Stream) bufSize() int {
	if s.bufSizeVal > 0 {
		return s.bufSizeVal
	}
	size := glibcBufsiz
	if st, err := s.file.Stat(); err == nil && st.Mode().IsRegular() {
		if bs, ok := platform.FileBlksize(s.file); ok && bs > 0 {
			size = int(bs)
		}
	}
	s.bufSizeVal = size
	return size
}

// seek mirrors l_fseek/l_ftell (liolib.c:116-143, 703-720): regular files
// seek through the *os.File (fseeko/ftello — 64-bit off_t == golua54's
// int64 offset, so the official's range argcheck is the identity); standard
// handles resolve their host channel and follow its fd semantics
// (seekHostChannel). glibc's fseek flushes the pending buffer before
// repositioning (probe: a buffered write reached the disk at the seek,
// before any close), so the flush runs first — a failing flush reports its
// errno (the official's fseek error arm). The standard handles write
// straight through (writeRaw), so no flush rides their seek path.
func (s *Stream) seek(offset int64, whence int) (int64, int) {
	if s.file == nil {
		return s.seekHostChannel(offset, whence)
	}
	if err := s.flushBuf(); err != nil {
		return 0, errnoOf(err)
	}
	pos, err := s.file.Seek(offset, whence)
	if err != nil {
		return 0, errnoOf(err)
	}
	if s.textRead {
		if whence == io.SeekCurrent {
			// The ftell caliber: the fd position minus the unserved raw read
			// buffer (the official's ftell reports the logical position —
			// probe ps8 2026-12-21: read(2) consumed the 3 raw bytes of the
			// "a\r\n" pair and ftell answered 3 = fdPos − buf).
			pos -= int64(platform.BufferedBytes(s.rd))
		} else {
			// fseek discards the read buffer (the C-stdio shape): regenerate
			// the conversion wrapper so no undecided fold leaks across the
			// position change.
			s.rd = platform.TextReader(s.file)
		}
	}
	return pos, 0
}

// seekHostChannel resolves a standard handle's host channel and seeks through
// it when the channel is file-backed. The official's stdin/stdout/stderr are
// FILE* on the process fds, so seekability is the fd's lseek semantics — not
// a channel-kind constant: a pipe or terminal fails ESPIPE; a regular file
// succeeds (and, on macOS, so does /dev/null — BSD lseek accepts the offset
// there; probe 2026-12-20: official io.stdin:seek("set", 1000) answers the
// offset on /dev/null and a regular-file stdin, ESPIPE 29 only on a pipe).
// The former caliber ("host channels are not seekable", probe zz6) over-
// generalized the probe's pipe context: with a seekable ambient stdin the
// official succeeds where golua54 answered ESPIPE unconditionally —
// files.lua:83-84 then diverged by invocation context (official fails the
// not-seekable assert on a seekable stdin; golua54 passed it and diverged
// later). A non-file host channel (embedder buffer, harness swap) has no fd
// to position — ESPIPE stays the registered approximation for that
// golua54-specific surface (the official always has an fd there).
func (s *Stream) seekHostChannel(offset int64, whence int) (int64, int) {
	if s.host == nil {
		return 0, platform.CrtErrno(int(syscall.ESPIPE))
	}
	r, w := s.host()
	f, ok := channelAsFile(r, w)
	if !ok {
		return 0, platform.CrtErrno(int(syscall.ESPIPE))
	}
	pos, err := f.Seek(offset, whence)
	if err != nil {
		return 0, errnoOf(err)
	}
	if whence == io.SeekCurrent {
		// The host channel may carry the conversion wrapper (the CLI's
		// standard slots) — the ftell caliber subtracts its raw depth.
		pos -= int64(platform.BufferedBytes(r))
	}
	return pos, 0
}

// channelAsFile picks the file-backed side of a host channel pair (the
// resolver nils the unused direction), unwrapping the text-conversion
// wrappers first (platform.TextioAsFile — the CLI's standard slots ride
// them; the official's FILE* seeks ride the raw process fds).
func channelAsFile(r io.Reader, w io.Writer) (*os.File, bool) {
	if f, ok := platform.TextioAsFile(r); ok {
		return f, true
	}
	if f, ok := platform.TextioAsFile(w); ok {
		return f, true
	}
	return nil, false
}

// closeFileRaw performs the raw fclose (io_fclose's body, liolib.c:246-250):
// the pending buffer flushes first (the official's fclose flushes — probe:
// the close made a buffered write visible; a flush failure sets the errno
// and the close still happens, glibc's fclose shape), then the file close,
// then a tmpfile's unlinked-on-close semantics (os.CreateTemp keeps the path
// linked — the official's tmpfile() unlinks immediately, so removal rides
// close). Returns the errno (0 = success).
func (s *Stream) closeFileRaw() int {
	var en int
	if err := s.flushBuf(); err != nil && en == 0 {
		en = errnoOf(err)
	}
	if s.file != nil {
		if err := s.file.Close(); err != nil && en == 0 {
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
	// The official's stdin is open read-only and stdout/stderr write-only:
	// the write direction rides the host resolver's nil writer (writeRaw's
	// EBADF arm), and a read on the write-only handles takes the wo
	// caliber (Stream.wo + platform.WoReadErrno).
	s := &Stream{closeKind: closeStd, wo: !input}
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
// inert (the official's fopen treats it as a no-op). Returns the errno on
// failure (0 = success). The open-target arms below answer what the
// official's CRT fails at open but Go's surface differs on (an empty
// name, a directory target — opentarget_*.go, empirical 2026-12-21);
// POSIX leaves them inert: there a directory opened for writing fails
// with EISDIR (probe zz5: io.open("adir", "w") -> 21) and one opened for
// reading succeeds (the read then fails with EISDIR through ferror).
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
		return nil, platform.CrtErrno(int(syscall.EINVAL)) // unreachable: l_checkmode gates first
	}
	// The CRT target arms precede the open: the official's fopen("")
	// fails with EINVAL 22 and fopen(dir, any mode) with EACCES 13,
	// while Go's Windows surface answers ENOENT / a succeeding read
	// open / a raw-win32 write failure (rendered EISDIR 21). The arms
	// are inert on POSIX (the native surface matches the official).
	if en := platform.EmptyNameErrno(); en != 0 && filename == "" {
		return nil, en
	}
	if en := platform.DirTargetErrno(); en != 0 {
		if st, serr := os.Stat(filename); serr == nil && st.IsDir() {
			return nil, en
		}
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

// errnoOf extracts the errno from a Go filesystem error (syscall.Errno
// through *fs.PathError / *os.SyscallError). 0 means "no errno" — the
// official's errno == 0 fileresult arm ("(no extra info)"). On Windows
// the number passes through platform.CrtErrno: Go surfaces raw win32
// codes / its 0x20000000-family composites there, the official MSVC
// build surfaces CRT errnos (KI-053's captured mapping — the number is
// observable in the fileresult third value, so the translation rides
// the extraction, not the rendering).
// errWriteOnly is the read-direction sentinel: a read on a handle with no
// read direction latches it (Stream.wo's guard); errnoOf maps it through
// platform.WoReadErrno — the host caliber the official surfaces there.
var errWriteOnly = errors.New("write-only stream")

func errnoOf(err error) int {
	if err == nil {
		return 0
	}
	if errors.Is(err, errWriteOnly) {
		return platform.WoReadErrno()
	}
	var e syscall.Errno
	if errors.As(err, &e) {
		return platform.CrtErrno(int(e))
	}
	return 0
}

// strerror renders the errno through platform.StrError — the per-OS table
// of C strerror(3) strings the reference build produces on that host (the
// captures pin ENOENT 2 "No such file or directory", EISDIR 21 "Is a
// directory", EINVAL 22 "Invalid argument", ESPIPE 29 "Illegal seek",
// EBADF 9 "Bad file descriptor"; ADR-0009 — darwin's numbering and its
// BSD-divergent strings live in internal/platform). The table covers the
// errnos a file operation can raise and is host-number-aware: darwin swaps
// EDEADLK/EAGAIN to 11/35 and moves ELOOP/ENAMETOOLONG to 62/63 (mac CI
// run 50625138111 — the former linux-only table rendered "Unknown error
// 62/63" there). Unknown numbers take the host's own fallback
// (platform.UnknownErrno — a function caliber: glibc renders "Unknown
// error %d", macOS adds a colon, the UCRT fallback carries no number —
// C probes 2026-12-20/21). Entries EIO/EXDEV carried musl-style strings until the
// KI-032 audit corrected them; both are latent for io's file operations
// (EXDEV unreachable, EIO device-only) but the table must not drift from
// the official's rendering if they surface.
func strerror(en int) string { return platform.StrError(en) }
