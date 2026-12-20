package iolib

// The handle operations: io_type/f_tostring (liolib.c:163-184), the close
// family (aux_close/f_close/io_close/f_gc/io_fclose/io_noclose, liolib.c:
// 214-250, 810-816), the default-handle channel (getiofile/g_iofile/io_input/
// io_output, liolib.c:311-345), the flush pair (liolib.c:737-748) and
// f_seek/f_setvbuf (liolib.c:703-733).

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"syscall"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// ioTypeNative mirrors io_type (liolib.c:163-174): checkany, then the
// testudata probe — "file"/"closed file"/nil (pushfail, "not a file").
func ioTypeNative(L *runtime.State) (int, error) {
	const fb = "io.type"
	if err := checkAny(L, 1, fb); err != nil {
		return 0, err
	}
	v, _ := stackArg(L, 1)
	s, ok := filePayload(L, v)
	if !ok {
		return 1, L.Push(value.Nil()) // pushfail — not a file
	}
	if s.isClosed() {
		return 1, L.Push(L.NewString("closed file"))
	}
	return 1, L.Push(L.NewString("file"))
}

// fToStringNative mirrors f_tostring (liolib.c:177-184): "file (closed)" or
// "file (%p)". The official prints the FILE* address; golua54 prints the
// *Stream address (non-deterministic — differential captures normalize it).
func fToStringNative(L *runtime.State) (int, error) {
	const fb = "?"
	s, err := checkFile(L, 1, fb)
	if err != nil {
		return 0, err
	}
	if s.isClosed() {
		return 1, L.Push(L.NewString("file (closed)"))
	}
	return 1, L.Push(L.NewString(fmt.Sprintf("file (%p)", s)))
}

// auxClose mirrors aux_close (liolib.c:214-219): read the close routine, mark
// the stream closed (closef = NULL), then run it — the official's ordering
// (re-entrancy sees the closed state). The results are the caller's (f_close
// returns them; f_gc and io_readline's toclose arm discard them).
func (s *Stream) auxClose(L *runtime.State) (int, error) {
	ck := s.closeKind
	s.closeKind = closeNone
	switch ck {
	case closeFile:
		return ioFClose(L, s)
	case closeStd:
		// io_noclose restores the routine (the handle stays open — the
		// official's p->closef = &io_noclose, liolib.c:812).
		s.closeKind = closeStd
		if err := L.Push(value.Nil()); err != nil {
			return 0, err
		}
		return 2, L.Push(L.NewString("cannot close standard file"))
	case closePopen:
		return ioPClose(L, s)
	case closeNone:
		return 0, nil // defensive: the official NULL-calls (unreachable)
	}
	return 0, nil
}

// ioPClose mirrors io_pclose (liolib.c:284-288): errno = 0 +
// luaL_execresult(pclose(p->f)). pclose is fclose + waitpid (glibc): the
// pipe end closes FIRST — a child blocked on the pipe then terminates
// (SIGPIPE/EOF) instead of deadlocking the wait — and the wait status maps
// through l_inspectstat (lauxlib.c:276-277): WIFEXITED -> the exit code
// ("exit"), WIFSIGNALED -> the signal number ("signal"). execresult's tail:
// exit-0 -> true, anything else -> fail (nil); then (true|nil, what, stat).
func ioPClose(L *runtime.State, s *Stream) (int, error) {
	// A fclose failure is the pclose error arm (stat != 0 && errno != 0 ->
	// fileresult(0, NULL)); pipe-end closes do not fail in practice.
	if en := s.closeFileRaw(); en != 0 {
		return fileResult(L, false, "", en)
	}
	stat, what, err := waitStatus(s.proc)
	if err != nil {
		return fileResultErr(L, err) // the pclose error arm
	}
	if what == "exit" && stat == 0 {
		if err := L.Push(value.Bool(true)); err != nil {
			return 0, err
		}
	} else {
		if err := L.Push(value.Nil()); err != nil {
			return 0, err
		}
	}
	if err := L.Push(L.NewString(what)); err != nil {
		return 0, err
	}
	return 3, L.Push(value.Int(int64(stat)))
}

// waitStatus mirrors l_inspectstat (lauxlib.c:276-277) over Go's wait
// channel: a clean wait is exit 0; *exec.ExitError maps WIFEXITED -> the
// exit code ("exit") and WIFSIGNALED -> the signal number ("signal"). Any
// other wait failure is the pclose error arm (a Go error without an errno
// renders "(no extra info)" — errnoOf's 0 arm).
func waitStatus(proc *exec.Cmd) (int, string, error) {
	if proc == nil {
		return 0, "exit", nil // defensive: a popen handle always carries one
	}
	err := proc.Wait()
	if err == nil {
		return 0, "exit", nil
	}
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return 0, "exit", err
	}
	if ws, ok := ee.Sys().(syscall.WaitStatus); ok {
		switch {
		case ws.Exited():
			return ws.ExitStatus(), "exit", nil
		case ws.Signaled():
			return int(ws.Signal()), "signal", nil
		}
	}
	// Stopped/continued cannot occur without job control, and non-Unix wait
	// statuses carry no signal number; ExitCode's -1 mirrors l_inspectstat
	// leaving an uninterpretable raw status (unobservable).
	return ee.ExitCode(), "exit", nil
}

// ioFClose mirrors io_fclose (liolib.c:246-250): errno = 0; fclose;
// fileresult(fclose == 0, NULL).
func ioFClose(L *runtime.State, s *Stream) (int, error) {
	en := s.closeFileRaw()
	return fileResult(L, en == 0, "", en)
}

// fCloseNative mirrors f_close (liolib.c:222-225): tofile validates, then
// aux_close's results are the return.
func fCloseNative(L *runtime.State) (int, error) {
	const fb = "?"
	s, err := tofile(L, 1, fb)
	if err != nil {
		return 0, err
	}
	return s.auxClose(L)
}

// ioCloseNative mirrors io_close (liolib.c:228-232): a missing argument uses
// the default output (the getfield lands at index 1), then f_close's body.
func ioCloseNative(L *runtime.State) (int, error) {
	const fb = "io.close"
	if _, ok := stackArg(L, 1); !ok {
		if err := L.Push(L.Registry().Get(L.NewString(ioOutput))); err != nil {
			return 0, err
		}
	}
	s, err := tofile(L, 1, fb)
	if err != nil {
		return 0, err
	}
	return s.auxClose(L)
}

// fGcNative mirrors f_gc (liolib.c:235-240): the __gc/__close metamethod —
// close an open handle (ignore the results), return nothing. The finalization
// registration rides SetUserdataMetatable's checkfinalizer seam (A1).
func fGcNative(L *runtime.State) (int, error) {
	const fb = "?"
	s, err := checkFile(L, 1, fb)
	if err != nil {
		return 0, err
	}
	if !s.isClosed() {
		_, _ = s.auxClose(L) // ignore closed and incompletely open files
	}
	return 0, nil
}

// getIoFile mirrors getiofile (liolib.c:311-318): the registry's default
// handle — pushed onto the stack (the official's lua_getfield; the geometry
// g_read/g_write's nargs arithmetic relies on) — and validated. A closed one
// raises "default %s file is closed" (the registry key minus the IO_PREFIX —
// "input"/"output"). The official's lua_touserdata raw-cast is defensive here:
// a non-file payload reads as closed (the slot is always a handle in practice).
func getIoFile(L *runtime.State, key string) (*Stream, error) {
	v := L.Registry().Get(L.NewString(key))
	s, ok := filePayload(L, v)
	if !ok || s.isClosed() {
		return nil, raiseIoError(L, "default "+key[len(ioPrefix):]+" file is closed")
	}
	if err := L.Push(v); err != nil {
		return nil, err
	}
	return s, nil
}

// gIoFile mirrors g_iofile (liolib.c:321-335): io_input/io_output's shared
// body. A string/number argument re-points the registry slot (names go through
// opencheck — RAISES "cannot open file '%s' (%s)" on failure; a file handle
// passes tofile validation); a missing/nil argument leaves the slot alone. The
// current handle is always returned (1 result).
func gIoFile(L *runtime.State, key, mode, fb string) (int, error) {
	v, ok := stackArg(L, 1)
	if ok && !v.IsNil() {
		var handle value.Value
		if name, isName := coerceName(v); isName {
			h, err := opencheck(L, name, mode)
			if err != nil {
				return 0, err
			}
			handle = h
		} else {
			if _, err := tofile(L, 1, fb); err != nil {
				return 0, err
			}
			handle = v
		}
		if err := L.Registry().Set(L.NewString(key), handle); err != nil {
			return 0, err
		}
	}
	return 1, L.Push(L.Registry().Get(L.NewString(key)))
}

// coerceName mirrors the lua_tostring coercion g_iofile applies to argument 1
// (liolib.c:323): strings pass, numbers render through the official's
// tostringbuff (value.NumberToString — probe: io.input(42) -> "42",
// io.input(3.0) -> "3.0"); anything else is not a name.
func coerceName(v value.Value) (string, bool) {
	switch v.Kind() {
	case value.KindString:
		return v.Str(), true
	case value.KindInt, value.KindFloat:
		return value.NumberToString(v), true
	default:
		return "", false
	}
}

// ioInputNative mirrors io_input (liolib.c:338-340).
func ioInputNative(L *runtime.State) (int, error) {
	return gIoFile(L, ioInput, "r", "io.input")
}

// ioOutputNative mirrors io_output (liolib.c:343-345).
func ioOutputNative(L *runtime.State) (int, error) {
	return gIoFile(L, ioOutput, "w", "io.output")
}

// ioFlushNative mirrors io_flush (liolib.c:737-741): getiofile validates the
// default output handle, then fileresult(fflush == 0) — the real flush of the
// pending buffer. File handles buffer per the C-stdio model (Stream.write),
// so the pending bytes go out here; standard host channels never buffer, so
// their flushBuf is a no-op success.
func ioFlushNative(L *runtime.State) (int, error) {
	s, err := getIoFile(L, ioOutput)
	if err != nil {
		return 0, err
	}
	if err := s.flushBuf(); err != nil {
		return fileResult(L, false, "", errnoOf(err))
	}
	return fileResult(L, true, "", 0)
}

// fFlushNative mirrors f_flush (liolib.c:744-748): tofile validates, then
// fileresult(fflush == 0) — the real flush of the pending buffer.
func fFlushNative(L *runtime.State) (int, error) {
	const fb = "?"
	s, err := tofile(L, 1, fb)
	if err != nil {
		return 0, err
	}
	if err := s.flushBuf(); err != nil {
		return fileResult(L, false, "", errnoOf(err))
	}
	return fileResult(L, true, "", 0)
}

// fSeekNative mirrors f_seek (liolib.c:703-720): checkoption(2, "cur",
// {set,cur,end}) + optinteger(3, 0), then the seek. The official's range
// argcheck (l_seeknum round-trip, liolib.c:710-711) is a no-op on 64-bit
// off_t == lua_Integer; golua54's offset is int64 throughout, so the
// round-trip is the identity. Success pushes ftell; failure fileresults.
func fSeekNative(L *runtime.State) (int, error) {
	const fb = "?"
	s, err := tofile(L, 1, fb)
	if err != nil {
		return 0, err
	}
	op, err := checkOption(L, 2, "cur", true, []string{"set", "cur", "end"}, fb)
	if err != nil {
		return 0, err
	}
	p3, err := optInteger(L, 3, 0, fb)
	if err != nil {
		return 0, err
	}
	var whence int
	switch op {
	case 0:
		whence = io.SeekStart
	case 1:
		whence = io.SeekCurrent
	case 2:
		whence = io.SeekEnd
	}
	pos, en := s.seek(p3, whence)
	if en != 0 {
		return fileResult(L, false, "", en)
	}
	return 1, L.Push(value.Int(pos))
}

// fSetvbufNative mirrors f_setvbuf (liolib.c:723-733): checkoption(2, NULL,
// {no,full,line}) + optinteger(3, LUAL_BUFFERSIZE), then setvbuf. Two
// glibc facts shape the body (probes against the reference host, 2026-12-19):
// the switch to "no" flushes the pending buffer first (a pending "xy" was
// visible right after setvbuf(_IONBF); full/full and cross-mode switches
// preserve it), and the size argument never reaches the buffer width — glibc
// ignores size when buf == NULL, the shape the official always uses
// (liolib.c:731 passes NULL), allocating st_blksize at the first I/O instead.
// So vbufSize is recorded (golua54 exposes it via nothing observable — the
// official never reads it back either) while vbufMode drives the routing.
// The official's setvbuf can fail on allocation; golua54's Go-managed buffers
// cannot (registered deviation, iolib package doc).
func fSetvbufNative(L *runtime.State) (int, error) {
	const fb = "?"
	s, err := tofile(L, 1, fb)
	if err != nil {
		return 0, err
	}
	op, err := checkOption(L, 2, "", false, []string{"no", "full", "line"}, fb)
	if err != nil {
		return 0, err
	}
	sz, err := optInteger(L, 3, lualBufferSize, fb)
	if err != nil {
		return 0, err
	}
	mode := []string{"no", "full", "line"}[op]
	if mode == "no" && len(s.wbuf) > 0 {
		// glibc's unbuffered switch flushes the pending bytes first.
		if err := s.flushBuf(); err != nil {
			return fileResult(L, false, "", errnoOf(err))
		}
	}
	s.vbufMode = mode
	s.vbufSize = int(sz)
	return fileResult(L, true, "", 0)
}
