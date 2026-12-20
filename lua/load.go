package lua

import (
	"io"

	"github.com/huism/golua54/internal/loader"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// Mode constants for the load family — the official lua_load mode-string
// caliber (lapi.c:1087-1108): ModeNil is the official NULL (no mode
// check; luaL_loadstring and luaL_loadfilex pass it), ModeDefault is the
// official's "bt" default (text and binary both accepted). An explicit
// "t"/"b"/"bt" restricts the chunk kind; the loader reports a mismatch as
// a Lua error value (the official "attempt to load a ... chunk" family).
const (
	ModeNil     = loader.ModeNil
	ModeDefault = loader.ModeDefault
)

// LoadString compiles src as a Lua chunk and returns it unexecuted — the
// official luaL_loadstring caliber (lauxlib.c:865-867): chunkname is the
// source string itself (the runtime renders "[string ...]" in messages,
// probe 2026-12-18), mode NULL, _ENV bound to the state's globals.
//
// A syntax error surfaces as *Error with the decorated message (the
// chunkname:line prefix) and an empty Traceback (the parse phase has no
// execution frames); the returned chunk is composed with PCall (or
// DoString for the run-and-discard convenience).
func (s *State) LoadString(src string) (Value, error) {
	if s.closed {
		return Nil(), ErrStateClosed
	}
	return s.loadSrc(src)
}

// LoadFile compiles a file as a Lua chunk — the official luaL_loadfilex
// caliber (lauxlib.c:797-837): chunkname "@filename", the leading BOM and
// first-line comment stripped, mode NULL, _ENV bound to the globals. An
// open/read failure surfaces as *Error with the official errfile wording
// "cannot open <name>: <reason>" (lauxlib.c:750-759, 811, 833 — the
// loader's strerror table renders the glibc strings; probe 2026-12-18).
// A syntax error surfaces as *Error like LoadString's.
func (s *State) LoadFile(filename string) (Value, error) {
	if s.closed {
		return Nil(), ErrStateClosed
	}
	return s.loadFile(filename)
}

// LoadReader compiles from an io.Reader — the official lua_load's
// reader-protocol role (lapi.c:1087-1108, the streaming form) over
// internal/loader's reader seam (loader.LoadReader). chunkname follows
// the official convention ('@file', '=name', or plain); mode takes
// ModeNil, ModeDefault, or an explicit "t"/"b"/"bt" string.
//
// Documented deviations (the loader's LoadStdin precedent, ADR-0006 R2):
// the reader is drained in one call (io.ReadAll — the official streams
// incrementally, but a Lua chunk's lexer consumes the whole buffer
// anyway) and a mid-stream read failure is a Go-level error rather than
// a truncated-chunk syntax error. The chunkname default when the host
// passes "" is the plain form: the official renders it as "[string ...]"
// (luaO_chunkid's else arm) — matching luaL_loadstring's caliber.
func (s *State) LoadReader(r io.Reader, chunkname, mode string) (Value, error) {
	if s.closed {
		return Nil(), ErrStateClosed
	}
	chunk, errObj, goErr := loader.LoadReader(s.L, readerFunction(r), chunkname, mode, s.L.Globals().Wrap())
	return s.finishLoad(chunk, errObj, goErr)
}

// loadSrc is the luaL_loadstring path: chunkname = the source itself
// (the official passes s as its own name), mode NULL.
func (s *State) loadSrc(src string) (Value, error) {
	chunk, errObj, goErr := loader.Load(s.L, src, src, loader.ModeNil, s.L.Globals().Wrap())
	return s.finishLoad(chunk, errObj, goErr)
}

// loadFile is the luaL_loadfilex(filename, NULL) path.
func (s *State) loadFile(filename string) (Value, error) {
	chunk, errObj, goErr := loader.LoadFile(s.L, filename, loader.ModeNil, s.L.Globals().Wrap())
	return s.finishLoad(chunk, errObj, goErr)
}

// finishLoad applies the loader's three-way contract to the public shape:
// a Go-level error passes through untouched (ADR-0008's taxonomy); a
// successful chunk wraps into Value; a Lua-level load error becomes
// *Error — the object preserved as-is (the official decoration is the
// loader's own), Traceback empty because the parse phase has no execution
// frames.
func (s *State) finishLoad(chunk, errObj value.Value, goErr error) (Value, error) {
	if goErr != nil {
		return Nil(), goErr
	}
	if !chunk.IsNil() {
		return Value{v: chunk}, nil
	}
	return Nil(), &Error{Value: Value{v: errObj}, inner: &runtime.Error{Value: errObj}}
}

// readerFunction adapts an io.Reader to the loader's reader protocol
// (loader.LoadReader calls it through CallNoYield): the first call
// delivers the drained content as one string, later calls report EOF
// (nil — the pump's stop signal; an empty first delivery is the pump's
// EOZ arm, semantically identical). A read failure returns the Go error
// through the native channel — the loader's protection boundary classifies
// it as a Go-level failure and passes it through (the LoadStdin
// precedent; the official's streaming reader has no Go-error channel).
func readerFunction(r io.Reader) value.Value {
	delivered := false
	return runtime.WrapFunction(&runtime.Function{
		Native: func(L *runtime.State) (int, error) {
			if delivered {
				return 1, L.Push(value.Nil())
			}
			delivered = true
			data, err := io.ReadAll(r)
			if err != nil {
				return 0, err
			}
			return 1, L.Push(value.Str(string(data)))
		},
	})
}
