package runtime

import (
	"errors"
	"fmt"

	"golua54/internal/value"
)

// Pcall is a protection boundary (official luaD_pcall, ldo.c:976-995, on
// top of luaD_rawrunprotected, ldo.c:136-145): it runs f with the state
// saved so that an error unwinds cleanly:
//
//   - save top, frame chain, ci, and nCcalls;
//   - run f. A Go panic inside f is caught here and converted to a Lua
//     error value (ADR-0008 safety-net case (b): native Go function
//     panics — and internal-invariant panics, case (a) — never cross the
//     API boundary; CLAUDE.md §1);
//   - on error: restore every saved field, close the unwound region (open
//     upvalues + to-be-closed __close methods — official
//     luaD_closeprotected, ldo.c:954-972: a failing __close REPLACES the
//     error in flight, so the returned error may not be f's), and return
//     the error. The *Error's Value is the Lua error object — the official
//     places it at old_top via luaD_seterrorobj (ldo.c:988); golua54
//     carries it on the error instead of the stack, so the boundary reads
//     it from the returned error (the Phase 10 API maps it onto the public
//     stack);
//   - on success: keep the state as f left it (results stay on the stack).
//
// Error taxonomy of the return value:
//
//		*Error        a Lua error value in flight — the official status
//		             != LUA_OK path; Value is the error object any Lua value
//		*YieldError   a coroutine suspension in flight — the official
//		             luaD_throw(L, LUA_YIELD) (ldo.c:926): neither a Lua error
//		             value (nothing is thrown at a handler) nor a Go-level
//		             failure. Pcall passes it through WITHOUT restoring: the
//		             suspended geometry (frames, ci, top, status, depth) must
//	            survive for resume#2, and the official has no intermediate
//		             protection boundary to restore at either — the throw
//		             unwinds straight to lua_resume's rawrunprotected (COR-002)
//		other error  a Go-level failure (e.g. ErrUnimplemented) that is NOT a
//		             Lua value; it must never surface to Lua code as one
//
// The errfunc (xpcall handler) is NOT touched here: the official
// luaD_pcall takes it as a parameter, but golua54 keeps it in L.errfunc
// (SetErrfunc) and the caller sets it around the protected call — the
// Phase 8 xpcall builtin follows exactly that shape. Errors raised inside
// f pass through the handler at their raise site (applyErrfunc), which is
// where the official luaG_errormsg does it too.
//
// Stack policy: the official shrinks the stack after an overflow error
// (luaD_shrinkstack, ldo.c:990). golua54 never shrinks — the grown stack
// is kept (a Go slice cannot cheaply shrink under the live top anyway,
// and the SEC phase bounds actual consumption); documented deviation,
// registered in docs/KNOWN_ISSUES.md.
func (L *State) Pcall(f func() error) error {
	savedTop := L.top
	savedFrames := len(L.frames)
	savedCi := L.ci
	savedNCCalls := L.nCCalls

	err := protectedRun(f)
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
	// back to old_top via luaD_seterrorobj): the frame state the failed run
	// leaked is restored BEFORE the close so the __close methods run on the
	// boundary's own frame chain, and top is reset only after the close
	// (CloseProtected's call areas sit at/above savedTop by level, and the
	// boundary restores the stack underneath the returned error object —
	// carried on the *Error here, mapped onto the stack by the Phase 10 API).
	L.frames = L.frames[:savedFrames]
	L.ci = savedCi
	L.nCCalls = savedNCCalls
	// Official luaD_closeprotected (ldo.c:988 -> lfunc.c:226-237): close
	// every open upvalue at or above the saved top (closures that survived
	// the unwinding observe their captured values, not dead stack slots)
	// AND run the __close methods of the to-be-closed variables registered
	// at or above it, with the replacement/retry semantics of ldo.c:954-972
	// (a failing __close replaces the error in flight — probes t05/t06/u12).
	// A Go-level failure (the taxonomy above) has no Lua error object: the
	// close pass still runs — the unwound region is dead either way — but a
	// Lua error raised BY the close pass does not replace the Go diagnostic
	// (documented divergence: the official has no Go errors to weigh).
	if luaErr, ok := asLuaError(err); ok {
		err = L.CloseProtected(savedTop, luaErr)
	} else {
		_ = L.CloseProtected(savedTop, nil)
	}
	L.top = savedTop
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
func protectedRun(f func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(error); ok {
				var luaErr *Error
				if errors.As(e, &luaErr) {
					err = e // a Lua error value in flight — pass it through
					return
				}
			}
			err = &Error{Value: value.Str(fmt.Sprintf("internal error: %v", r))}
		}
	}()
	return f()
}
