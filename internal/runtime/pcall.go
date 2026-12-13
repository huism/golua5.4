package runtime

import (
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
//   - on error: restore every saved field and return the error. The
//     *Error's Value is the Lua error object — the official places it at
//     old_top via luaD_seterrorobj (ldo.c:988); golua54 carries it on the
//     error instead of the stack, so the boundary reads it from the
//     returned error (the Phase 10 API maps it onto the public stack);
//   - on success: keep the state as f left it (results stay on the stack).
//
// Error taxonomy of the return value:
//
//	*Error        a Lua error value in flight — the official status
//	             != LUA_OK path; Value is the error object any Lua value
//	other error  a Go-level failure (e.g. ErrUnimplemented) that is NOT a
//	             Lua value; it must never surface to Lua code as one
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
	// Restore (official: rawrunprotected restores nCcalls; luaD_pcall
	// restores ci and closes the stack back to old_top).
	L.top = savedTop
	L.frames = L.frames[:savedFrames]
	L.ci = savedCi
	L.nCCalls = savedNCCalls
	// Official luaD_closeprotected (ldo.c:988 -> lfunc.c:227): close every
	// open upvalue at or above the saved top so closures that survived the
	// unwinding (e.g. stored in a global before the error) observe their
	// captured values, not dead stack slots. The official retries the close
	// when a to-be-closed method errors during it (ldo.c:957-970); Phase 4
	// has no close methods, so a single pass suffices.
	L.CloseUpvalues(savedTop)
	return err
}

// protectedRun runs f, converting a Go panic into a Lua error value
// (ADR-0008 safety net). The official has no equivalent — C has no
// panics — so the conversion message is golua54's own: "internal error:
// <panic summary>". It is an internal diagnostic, not an official message;
// embedders see it only when their own Go code panicked inside a native
// function.
func protectedRun(f func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = &Error{Value: value.Str(fmt.Sprintf("internal error: %v", r))}
		}
	}()
	return f()
}
