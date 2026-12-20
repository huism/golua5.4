package lua

import (
	"errors"

	"github.com/huism/golua54/internal/runtime"
	dbglib "github.com/huism/golua54/internal/stdlib/debug"
)

// The protection boundary (ADR-0008) shared by every host-facing execution
// entry point. The official's protected call (luaD_pcall, ldo.c:976-993)
// saves top/ci/nCCalls, runs the call, and on error restores the frame
// state and runs the closeprotected pass; golua54's runtime.Pcall mirrors
// exactly that contract. What the public layer adds is the ADR-0008
// conversion and the traceback capture:
//
//   - a Lua error arrives as a Go error RETURN (the run loop uses explicit
//     control flow — ADR-0008's propagation rule), with the frame chain
//     still intact: errors leak frames to the boundary by design (the
//     official longjmp never pops them either), so the boundary can render
//     the raise-point snapshot before Pcall restores;
//   - a Go panic (a host native failing, an internal invariant) unwinds
//     the Go stack — the deferred recover below captures the snapshot
//     during the unwind (the frame data is untouched by Go unwinding) and
//     re-panics, so runtime protectedRun performs the ADR-0008 (b)
//     conversion untouched: "internal error: <panic summary>" becomes a
//     Lua error value and never crosses the API as a panic.
//
// Capture level: 0 — the innermost frame is the error point itself (the
// official debug.traceback's default level 1 skips the handler's own C
// frame; the boundary closure sits outside the frame chain, so ci already
// names the raise frame — probe 2026-12-18 pinned both calibers).

// Call invokes the global Lua function name with the given arguments and
// returns all its results (the official lua_call/lua_register consumer
// path, under the API's protection caliber — see PCall). A missing global
// calls nil: the official "attempt to call a nil value" error (probe
// 2026-12-18), delivered as *Error like any Lua error.
//
// The call is non-yieldable (the official lua_call caliber — lua_callk's
// k == NULL path, lapi.c:1014-1020): a yield attempt inside raises the
// C-call boundary error rather than suspending the host.
func (s *State) Call(name string, args ...Value) ([]Value, error) {
	if s.closed {
		return nil, ErrStateClosed
	}
	fn, err := s.Gets(name)
	if err != nil {
		return nil, err
	}
	return s.PCall(fn, args...)
}

// PCall invokes a function value with the given arguments under the
// protection boundary — the official lua_pcall's role (function + args →
// results, state restored on error). Both Call and PCall are protected at
// the host boundary (the official unprotected lua_call has no Go public
// counterpart: a dirty-state contract is not embeddable), so the P prefix
// marks the by-value form rather than a protection difference — ADR-0006
// revision R2.
//
// All results are collected (the official LUA_MULTRET caliber: lua_call's
// result area keeps every return value, probe 2026-12-18); zero results
// yield a nil slice. On error the stack is restored to the pre-call state
// and the error takes the host shape (errors.go's *Error).
func (s *State) PCall(fn Value, args ...Value) ([]Value, error) {
	if s.closed {
		return nil, ErrStateClosed
	}
	var out []Value
	err := s.protectedCall(func() error {
		funcIdx := s.L.Top()
		if err := s.L.Push(fn.v); err != nil {
			return err
		}
		for _, a := range args {
			if err := s.L.Push(a.v); err != nil {
				return err
			}
		}
		if err := s.L.CallNoYield(funcIdx, runtime.MultRet); err != nil {
			return err
		}
		top := s.L.Top()
		out = make([]Value, 0, top-funcIdx)
		for i := funcIdx; i < top; i++ {
			out = append(out, Value{v: s.L.Get(i)})
		}
		// Pop the function and its results: on success the stack is
		// exactly as the caller left it (the results travel in `out`).
		// A raw truncation is correct here — values returned from a
		// frame were already closed at that frame's teardown (the
		// <close> entries live at the callee's level), so no finalizer
		// belongs to the host-level discard.
		return s.L.SetTop(funcIdx)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// DoString executes src as a Lua chunk — the official luaL_dostring
// caliber (lapi.c/lauxlib.c): the source compiles under the chunkname
// convention of the source string itself (rendered "[string ...]" in
// messages), then runs protected with no arguments. Its results are
// discarded: the official leaves a MULTRET result area on the stack for
// the caller, but a Go host's script-run entry point has no use for stray
// stack (documented deviation, ADR-0006 R2); hosts wanting the results
// compose LoadString + PCall.
//
// A load failure (syntax error, mode mismatch) surfaces as *Error with an
// empty Traceback — the parse phase has no execution frames. An I/O or
// Go-level failure passes through as a Go error (ADR-0008's taxonomy).
func (s *State) DoString(src string) error {
	if s.closed {
		return ErrStateClosed
	}
	chunk, err := s.loadSrc(src)
	if err != nil {
		return err
	}
	_, err = s.PCall(chunk)
	return err
}

// DoFile loads and executes a file — the official luaL_dofile caliber
// (lauxlib.h:144-145: loadfilex(filename, NULL) + pcall(0, MULTRET, 0)).
// An open/read failure surfaces as *Error with the official errfile
// wording (the LoadFile caliber — lauxlib.c:750-759). Results are
// discarded like DoString's.
func (s *State) DoFile(filename string) error {
	if s.closed {
		return ErrStateClosed
	}
	chunk, err := s.loadFile(filename)
	if err != nil {
		return err
	}
	_, err = s.PCall(chunk)
	return err
}

// protectedCall runs body inside the protection boundary and converts the
// outcome to the host shape (the mechanics documented above). body reports
// errors through the runtime's Go channels: *runtime.Error (or a chain
// containing one) is the Lua-error category; anything else is a Go-level
// failure that passes through untouched. The traceback snapshot is taken
// at the error point — on the error-return path (frames intact) or during
// panic unwinding (frame data intact) — and the re-panic hands the
// original value back to protectedRun so the ADR-0008 conversion stays
// single-sourced.
//
// The errfunc caliber (the official lua_pcall, lapi.c -> luaD_pcall
// ldo.c:982/991): the host boundary is the ef = 0 form — it installs
// "no handler" for the duration of the protected region and restores the
// previous errfunc afterward (unconditionally, on both the success and
// error paths). A raise inside the region therefore does NOT fire an
// enclosing xpcall handler: the nested boundary catches the raw object
// (probe nest 2026-12-19 — the official stays silent where golua54
// previously fired the outer handler and let its result replace the caught
// object). The Lua-side pcall/xpcall builtins carry their own save/
// install/restore through PcallK (cont.go path 1), so this only governs
// the host entry points (PCall/Call/DoString/DoFile).
func (s *State) protectedCall(body func() error) error {
	var tb string
	var orig *runtime.Error
	panicked := false
	savedErr := s.L.ErrfuncSlot()
	s.L.SetErrfunc(runtime.SlotNone)
	err := s.L.Pcall(func() error {
		defer func() {
			if r := recover(); r != nil {
				tb = s.captureTraceback() // the frames survive Go unwinding
				panicked = true
				panic(r) // protectedRun performs the ADR-0008 conversion
			}
		}()
		err := body()
		var re *runtime.Error
		if errors.As(err, &re) {
			orig = re
			tb = s.captureTraceback() // the error-return point: frames intact
		}
		return err
	})
	s.L.SetErrfunc(savedErr)
	if err == nil {
		return nil
	}
	// A coroutine suspension is neither a Lua error value nor a Go-level
	// failure (the Pcall taxonomy's third category): the host boundary is
	// non-yieldable by construction (CallNoYield), so this never fires
	// today — API-003's coroutine surface owns suspensions.
	var yield *runtime.YieldError
	if errors.As(err, &yield) {
		return err
	}
	inFlight := false
	var re *runtime.Error
	if errors.As(err, &re) {
		inFlight = re == orig // the <close> pass may have replaced the error
	}
	return classifyBoundaryError(err, tb, inFlight, panicked)
}

// captureTraceback renders the frame-chain snapshot (debug.traceback
// caliber, level 0 = the error point, no message prefix) for the
// boundary's *Error.Traceback. It is a diagnostic aid and never panics:
// an internal failure degrades to "" rather than masking the error being
// classified (capture runs both on the error-return path and inside a
// panic unwind, where replacing the in-flight value would be worse than
// losing the snapshot).
func (s *State) captureTraceback() (tb string) {
	defer func() {
		if recover() != nil {
			tb = ""
		}
	}()
	out, err := dbglib.TracebackString(s.L, 0)
	if err != nil {
		return ""
	}
	return out
}
