package runtime

import (
	"errors"
	"fmt"
)

// Pcall runs f at a protection boundary whose close level is the stack top
// at entry — the official luaD_pcall old_top for the boundaries whose
// protected region starts at the top (the host entry points, the protected
// parser, the loader's reader frame). See PcallAt for the full contract and
// the official's per-boundary old_top values.
func (L *State) Pcall(f func() error) error {
	return L.PcallAt(L.top, f)
}

// PcallAt is a protection boundary (official luaD_pcall, ldo.c:976-995, on
// top of luaD_rawrunprotected, ldo.c:136-145): it runs f with the state
// saved so that an error unwinds cleanly. oldTop is the official old_top
// parameter (ldo.c:976): the stack level at which the error path closes the
// unwound region — luaD_closeprotected (ldo.c:954-972) closes every open
// upvalue at or above oldTop and runs the __close methods of the
// to-be-closed variables registered at or above it.
//
// The official passes old_top per boundary (CONF-001 audit 2026-12-19):
//
//   - lua_pcallk path 1 (lapi.c:1063-1066): old_top = c.func — the
//     PROTECTED FUNCTION'S SLOT, below the entry top (function +
//     arguments). The callee's parameter slots (funcIdx+1..) sit between
//     the two: a closure capturing a parameter must be closed at the
//     boundary, or the surviving closure reads a reused slot after the
//     unwinding (the official closure.lua:126 failure — closing at the
//     entry top instead leaked exactly those parameter upvalues).
//   - GCTM's __gc finalizer call (lgc.c:925): old_top = top-2 — the
//     finalizer function's slot (the argument slot above it is the
//     finalizer's first parameter — same leak class).
//   - luaD_protectedparser (ldo.c:1045): old_top = the entry top.
//   - the host entry points (lua/execute.go protectedCall): the body
//     pushes the called function at the entry top, so c.func = the entry
//     top — Pcall's default level.
//
// The boundary mechanics:
//
//   - save top, frame chain, ci, and nCcalls;
//   - run f. A Go panic inside f is caught here and converted to a Lua
//     error value (ADR-0008 safety-net case (b): native Go function
//     panics — and internal-invariant panics, case (a) — never cross the
//     API boundary; CLAUDE.md §1);
//   - on error: restore every saved field, close the unwound region at
//     oldTop (a failing __close REPLACES the error in flight, so the
//     returned error may not be f's), and return the error. The *Error's
//     Value is the Lua error object — the official places it at old_top
//     via luaD_seterrorobj (ldo.c:988); golua54 carries it on the error
//     instead of the stack, so the boundary reads it from the returned
//     error (the Phase 10 API maps it onto the public stack). Callers
//     that mirror seterrorobj (PcallK path 1, GCTM) place the object and
//     reset top themselves after the boundary returns.
//   - on success: keep the state as f left it (results stay on the stack).
//
// Error taxonomy of the return value:
//
//	*Error        a Lua error value in flight — the official status
//	             != LUA_OK path; Value is the error object any Lua value
//	*YieldError   a coroutine suspension in flight — the official
//	             luaD_throw(L, LUA_YIELD) (ldo.c:926): neither a Lua error
//	             value (nothing is thrown at a handler) nor a Go-level
//	             failure. Pcall passes it through WITHOUT restoring: the
//	             suspended geometry (frames, ci, top, status, depth) must
//	             survive for resume#2, and the official has no intermediate
//	             protection boundary to restore at either — the throw
//	             unwinds straight to lua_resume's rawrunprotected (COR-002)
//	other error   a Go-level failure (e.g. ErrUnimplemented) that is NOT a
//	             Lua value; it must never surface to Lua code as one
//
// The errfunc (xpcall handler) is NOT touched here: the official
// luaD_pcall takes it as a parameter, but golua54 keeps it in L.errfunc
// (SetErrfunc) and the caller sets it around the protected call — the
// Phase 8 xpcall builtin follows exactly that shape. Errors raised inside
// f pass through the handler at their raise site (applyErrfunc), which is
// where the official luaG_errormsg does it too.
//
// Stack policy: the official shrinks the stack after an error return
// (luaD_shrinkstack, ldo.c:990 — "restore stack size in case of
// overflow"), so a repeated deep recursion overflows again instead of
// tripping growStack's already-handling arm; golua54 mirrors that here
// (shrinkStack, state.go — CONF-001/B2, resolving the former KI-017
// deviation). The error-path top reset goes to
// the ENTRY top (not the official's old_top+1): the host contract restores
// the pre-call state and the error object rides the *Error; the callers
// whose official old_top differs (PcallK path 1, GCTM) reset top to the
// old_top+1 equivalent themselves right after.
func (L *State) PcallAt(oldTop int, f func() error) error {
	savedTop := L.top
	savedFrames := len(L.frames)
	savedCi := L.ci
	savedNCCalls := L.nCCalls

	err := protectedRun(L, f)
	if err == nil {
		return nil
	}
	// A yield in flight is not an error (ADR-0008's third category, see the
	// taxonomy above): pass it through untouched — no restore, no close.
	var yieldErr *YieldError
	if errors.As(err, &yieldErr) {
		return err
	}
	// Restore, in the official order (luaD_pcall error branch, ldo.c:984-
	// 990: ci first, then closeprotected(old_top, status), then the stack
	// back via luaD_seterrorobj): the frame state the failed run leaked is
	// restored BEFORE the close so the __close methods run on the boundary's
	// own frame chain, and top is reset only after the close
	// (CloseProtected's call areas sit at/above oldTop by level, and the
	// boundary restores the stack underneath the returned error object —
	// carried on the *Error here, mapped onto the stack by the Phase 10 API).
	L.frames = L.frames[:savedFrames]
	L.ci = savedCi
	L.nCCalls = savedNCCalls
	// Official luaD_closeprotected (ldo.c:988 -> lfunc.c:226-237): close
	// every open upvalue at or above oldTop (closures that survived the
	// unwinding observe their captured values, not dead stack slots) AND run
	// the __close methods of the to-be-closed variables registered at or
	// above it, with the replacement/retry semantics of ldo.c:954-972 (a
	// failing __close replaces the error in flight — probes t05/t06/u12).
	// A Go-level failure (the taxonomy above) has no Lua error object: the
	// close pass still runs — the unwound region is dead either way — but a
	// Lua error raised BY the close pass does not replace the Go diagnostic
	// (documented divergence: the official has no Go errors to weigh).
	if _, ok := asLuaError(err); ok {
		// Full fidelity through the close: the official carries the errcode
		// on the longjmp channel, separate from the object (luaD_pcall's
		// closeprotected returns pcl.status verbatim, ldo.c:954-972/988) —
		// and golua54's errcode rides the error TYPE, so the in-flight error
		// goes in whole: a successful close hands it back untouched (an
		// ErrErrHandling in flight stays ErrErrHandling for the caller's
		// errcodeOf), a raising __close replaces it with the full
		// replacement.
		err = L.CloseProtected(oldTop, err)
	} else {
		_ = L.CloseProtected(oldTop, nil)
	}
	L.top = savedTop
	// luaD_shrinkstack (ldo.c:990): restore the stack size in case of
	// overflow. The official runs it for any status != LUA_OK; a Go-level
	// failure has no official status, but the shrink only fires on an
	// overflow-sized stack (len > 3x live usage), so running it here is
	// indistinguishable from the official's caliber.
	L.shrinkStack()
	return err
}

// asLuaError classifies a boundary error: ok=true carries the Lua error
// object (*Error — the official status != LUA_OK path); ok=false is a
// Go-level failure that must never surface to Lua code as one.
func asLuaError(err error) (*Error, bool) {
	var luaErr *Error
	if errors.As(err, &luaErr) {
		return luaErr, true
	}
	return nil, false
}

// protectedRun runs f, converting a Go panic into a Lua error value
// (ADR-0008 safety net). The official has no equivalent — C has no
// panics — so the conversion message is golua54's own: "internal error:
// <panic summary>". It is an internal diagnostic, not an official message;
// embedders see it only when their own Go code panicked inside a native
// function.
//
// The one exception is a panic carrying an *Error — a Lua error value in
// flight (the Pcall taxonomy's first category). It passes through with its
// object intact: that is the non-local exit of the reader protocol (the
// official's lua_call inside luaZ_fill longjmps straight to the protected
// parser, lbaselib.c:376 -> ldo.c:1009-1052, and the reader raise unwinds
// through the lexer/parser mid-token without ever becoming a return
// value). Wrapping it would stringify the error object; the taxonomy, the
// restore, and the close pass all treat it exactly as a returned *Error.
//
// The conversion string charges through L.NewString (GC-010): it surfaces
// as a Lua error value, and the official has no counterpart (no panics) —
// the charge runs in the conservative direction (the NewString caliber
// note, gc.go: the collector steps at least as often as the official).
func protectedRun(L *State, f func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(error); ok {
				var luaErr *Error
				if errors.As(e, &luaErr) {
					err = e // a Lua error value in flight — pass it through
					return
				}
			}
			err = &Error{Value: L.NewString(fmt.Sprintf("internal error: %v", r))} // GC-010
		}
	}()
	return f()
}
