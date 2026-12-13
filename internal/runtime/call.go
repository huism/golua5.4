package runtime

import (
	"golua54/internal/value"
)

// MultRet mirrors LUA_MULTRET (lua.h:87): a request for all results. The
// official also encodes to-be-closed counts and MULTRET-with-close into
// nresults (ldo.c:483-497); that encoding arrives with Phase 5's
// <close> support — Phase 3 accepts MultRet and nresults >= 0 only.
const MultRet = -1

// Call mirrors the official ccall entry point (luaD_call, ldo.c:673): it
// raises the C-call depth, enforces the LUAI_MAXCCALLS budget, then
// dispatches through Precall. Native functions run inline (precallC +
// poscall); a prepared Lua frame would be executed by the VM (Phase 4).
//
// The C-call count follows the official accounting exactly (ccall,
// ldo.c:655-671): increment on entry; on a Lua error the decrement is
// skipped — the count leaks up to the protection boundary, which restores
// it (luaD_rawrunprotected, ldo.c:136-145). That leak is load-bearing:
// it is what drives the error-inside-error-handler recursion to
// "error in error handling" (probe p43 C). Go-level failures that are not
// Lua errors in flight (ErrUnimplemented) restore the count instead — no
// Lua error exists to unwind.
func (L *State) Call(funcIdx, nresults int) error {
	L.nCCalls++
	if L.nCCalls >= MaxCCalls {
		// The official also runs checkstackp(L, 0, func) here to release
		// its EXTRA_STACK margin; golua54 bound-checks every push instead
		// (state.go Push), so there is no margin to release.
		if err := L.checkCStack(); err != nil {
			return err
		}
	}
	ci, err := L.Precall(funcIdx, nresults)
	if err != nil {
		if _, isLuaErr := err.(*Error); !isLuaErr {
			L.nCCalls-- // Go-level failure: nothing Lua-level in flight
		}
		return err
	}
	if ci != nil {
		// Phase 4: luaV_execute(L, ci) runs the prepared frame here
		// (official ccall, ldo.c:666-669); its errors then follow the
		// longjmp leak rule above. Phase 3 has no VM: the frame never ran,
		// so no count leaks, and the boundary is reported explicitly
		// (CLAUDE.md §6: unimplemented features fail loudly).
		L.nCCalls--
		return &ErrUnimplemented{What: "Lua function execution (Call)"}
	}
	L.nCCalls-- // success: decrement (official ccall tail)
	return nil
}

// Precall mirrors luaD_precall (ldo.c:614-652): prepare the call to the
// function value at stack index funcIdx (its arguments sit above it up to
// top). The official dispatch:
//
//   - C closure / light C function -> precallC runs it inline, returns NULL;
//   - Lua closure -> prepCallInfo prepares the frame (nil-pad missing
//     fixed params, savedpc = proto code) and returns it for the VM;
//   - anything else -> tryfuncTM (__call metamethod, ldo.c:438), else
//     luaG_callerror.
//
// Returns (nil, nil) when a native function already ran; (ci, nil) when a
// Lua frame awaits execution (Phase 4); (nil, err) otherwise. The Phase 3
// Lua-closure case reports the unimplemented boundary rather than
// pretending to execute (CLAUDE.md §6).
func (L *State) Precall(funcIdx, nresults int) (*CallInfo, error) {
	v := L.Get(funcIdx)
	f, ok := AsFunction(v)
	if !ok {
		// tryfuncTM is Phase 5 (metamethod dispatch). Until then a
		// non-function value is the official call error.
		return nil, L.callError(v)
	}
	switch {
	case f.Native != nil:
		return nil, L.precallC(funcIdx, nresults, f.Native)
	case f.Closure != nil:
		return nil, &ErrUnimplemented{What: "Lua closure execution"}
	default:
		// A *Function carrying neither payload is a programming error, not
		// a Lua value (ADR-0008 case (a)): panic; protection boundaries
		// convert it to a Lua error.
		panic("runtime: Function value with neither native nor closure payload")
	}
}

// precallC mirrors the official precallC (ldo.c:529-553): ensure
// LUA_MINSTACK free slots, push the C frame (the function slot keeps the
// function value; the frame top reserves MinStack result slots), run the
// native function inline, and poscall on success. On error the frame is
// NOT popped and the C-call count is NOT decremented — faithful to the
// official longjmp, which leaves both to the protection boundary
// (luaD_pcall restores them, ldo.c:976-995).
func (L *State) precallC(funcIdx, nresults int, f NativeFunc) error {
	if err := L.CheckStack(MinStack); err != nil {
		return err
	}
	L.PushFrame(&CallInfo{
		Func:     funcIdx,
		Top:      L.top + MinStack,
		Nresults: nresults,
		Status:   CistC,
	})
	nres, err := f(L)
	if err != nil {
		return err // frame + count leak: the boundary restores them
	}
	L.Poscall(nres)
	return nil
}

// Poscall mirrors luaD_poscall (ldo.c:511-519): move the current frame's
// results down onto its function slot (moveresults) and pop the frame.
// The return hook and the to-be-closed adjustment are Phase 5/6. Exported
// because the VM's frame teardown calls it across files, exactly like the
// official (LUAI_FUNC, ldo.h:78; OP_RETURN/OP_TAILCALL call luaD_poscall
// from lvm.c).
func (L *State) Poscall(nres int) {
	ci := L.Ci()
	L.moveResults(ci.Func, nres, ci.Nresults)
	L.PopFrameTo(ci.Prev)
}

// moveResults mirrors moveresults (ldo.c:459-504): move nres results
// sitting at the top of the stack down to position res, adjusted to the
// wanted count. The official handles the typical cases separately:
//
//	wanted == 0        discard everything: top = res (command-style call)
//	wanted == 1        move the first result (nil when there are none):
//	                   top = res + 1 (expression-style call)
//	wanted == MultRet  take all nres results
//	default            move min(nres, wanted) results, nil-pad the rest
//
// The generic loop copies forward (res+i <- firstresult+i), which is
// overlap-safe because res >= firstresult — the official relies on the
// same direction. The to-be-closed branch (hastocloseCfunc) and the
// return hook are Phase 5/6.
func (L *State) moveResults(res, nres, wanted int) {
	switch wanted {
	case 0:
		L.top = res
		return
	case 1:
		if nres == 0 {
			L.Set(res, value.Nil())
		} else {
			L.Set(res, L.Get(L.top-nres))
		}
		L.top = res + 1
		return
	case MultRet:
		wanted = nres
	}
	// Generic case.
	first := L.top - nres
	if nres > wanted {
		nres = wanted // extra results: don't need them
	}
	for i := 0; i < nres; i++ {
		L.Set(res+i, L.Get(first+i))
	}
	for i := nres; i < wanted; i++ {
		L.Set(res+i, value.Nil())
	}
	L.top = res + wanted
}

// callError raises the official call error for a non-function value
// (luaG_callerror, ldebug.c:772-777): "attempt to call a %s value". The
// optional " (kind 'name')" operand description (funcnamefromcall/varinfo,
// ldebug.c:674-720) needs prototype debug info (local/field/upvalue names
// of the erroring Lua frame) and arrives with Phase 4; probe p39 confirms
// the bare form from a C-frame context. Position decoration follows the
// isLua rule inside raiseRunError (C-frame errors arrive bare).
func (L *State) callError(v value.Value) error {
	return L.raiseRunError("attempt to call a " + v.TypeName() + " value")
}

// --- frame chain management -------------------------------------------------

// PushFrame appends a frame and makes it current (official next_ci +
// prepCallInfo, ldo.c:521-527: L->ci = new frame). Prev chains to the
// frame that was current.
func (L *State) PushFrame(ci *CallInfo) {
	ci.Prev = L.ci
	L.frames = append(L.frames, ci)
	L.ci = len(L.frames) - 1
}

// PopFrameTo restores the frame chain to chain index target (official
// poscall tail: L->ci = ci->previous; the chain is reused, and so is the
// backing array — appending after a pop overwrites the stale frames).
func (L *State) PopFrameTo(target int) {
	L.frames = L.frames[:target+1]
	L.ci = target
}
