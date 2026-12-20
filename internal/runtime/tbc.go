package runtime

// VM-008: the to-be-closed (<close>) machinery — official lfunc.c:95-240
// (callclosemethod / checkclosemth / prepcallclosemth / luaF_newtbcupval /
// poptbclist / luaF_close) plus the protected error path ldo.c:932-972
// (CloseP / closepaux / luaD_closeprotected).
//
// Data structure: the official keeps the list INSIDE the stack — each slot
// overlays a delta field on its TValue storage (StackValue.tbclist,
// lobject.h:151-157) and links to the previous entry with MAXDELTA dummy
// nodes for gaps larger than the field width (lfunc.c:163-167, 212-220).
// That is a C-implementation artifact of fitting the chain into the stack
// allocation. golua54 keeps an explicit []int of ascending stack indices
// (head = last element = official tbclist.p): observationally identical —
// LIFO traversal (probe t03), relocation-safe by construction (a Go slice
// move copies indices, never slots) — and the delta bookkeeping simply does
// not exist here.
//
// Close-status mapping (official prepcallclosemth, lfunc.c:145-158):
//   - CLOSEKTOP (CloseTop): errobj = nil REGARDLESS of any error in
//     flight, call area pushed at L->top (RETURN k=1, lvm.c:1724-1744);
//   - LUA_OK / real error status (CloseOK): the error object (nil when no
//     error is in flight) is written AT level+1 (luaD_seterrorobj) and the
//     call area sits RIGHT ABOVE it at level+2 — "everything after that
//     won't be used again" (lfunc.c:141-144). golua54 carries the error
//     object on *Error instead of the stack top, so the status collapses
//     into "err != nil" for the errobj choice; the two placements remain
//     the only observable difference.

import (
	"strconv"

	"github.com/huism/golua54/internal/value"
)

// Close statuses (official lfunc.h:47 CLOSEKTOP = -1; LUA_OK = 0).
const (
	// CloseTop is the official CLOSEKTOP: the __close call area is pushed
	// at the current top and the error object is forced to nil (RETURN
	// k=1 / OP_CLOSE at frame teardown with nothing in flight).
	CloseTop = -1
	// CloseOK is the official LUA_OK placement: the call area sits directly
	// above the closing slot; a non-nil err supplies the error object the
	// __close method receives as its second argument.
	CloseOK = 0
)

// tbcVarNamer builds the variable name for the non-closable error message
// (official checkclosemth, lfunc.c:127-131: luaG_findlocal(L, ci, idx,
// NULL), NULL -> "?"). idx is the 0-based register of the closing slot
// (level - ci.Func - 1); the VM implementation resolves it through the
// frame's prototype (objname.go). Unset (or returning "") selects the
// official NULL branch: "?".
var tbcVarNamer func(L *State, ci *CallInfo, idx int) string

// SetTbcVarNamer registers the non-closable variable namer (write-once
// seam, same pattern as SetCallExtraNamer; the vm package registers its
// implementation at init, wire.go).
func SetTbcVarNamer(fn func(L *State, ci *CallInfo, idx int) string) {
	tbcVarNamer = fn
}

// NewTbcUpvalue inserts the variable at level into the to-be-closed list
// (official luaF_newtbcupval, lfunc.c:169-179):
//
//	lua_assert(level > L->tbclist.p);
//	if (l_isfalse(s2v(level))) return;  // false doesn't need to be closed
//	checkclosemth(L, level);            // value must have a close method
//	... delta chain ...
//	L->tbclist.p = level;
//
// The ordering invariant (level strictly above the head) is a caller
// contract the compiler guarantees — its CLOSE emission keeps the list
// drained on every jump path (movegotosout lparser.c:625-640, createlabel
// lparser.c:608-624, probes u05/u07/u08). A hand-built proto that violates
// it is an internal bug: panic (ADR-0008 case (a) — protection boundaries
// convert it to a Lua error rather than corrupting the chain). The MAXDELTA
// dummy-node loop has no golua54 counterpart (index list).
func (L *State) NewTbcUpvalue(level int) error {
	if head, ok := L.TbcHead(); ok && level <= head {
		panic("runtime: to-be-closed level " + strconv.Itoa(level) +
			" not above list head " + strconv.Itoa(head) +
			" (luaF_newtbcupval invariant, lfunc.c:170)")
	}
	if v := L.Get(level); v.IsFalse() {
		return nil // nil/false need no close (lfunc.c:171-173)
	}
	if err := L.checkCloseMth(level); err != nil {
		return err
	}
	// The MAXDELTA dummy-node loop (lfunc.c:174-177) has no counterpart:
	// appending the index keeps the list ascending by construction.
	L.tbcList = append(L.tbcList, level)
	return nil
}

// checkCloseMth is official checkclosemth (lfunc.c:124-133): the value
// must carry a __close metamethod, else raise "variable '<name>' got a
// non-closable value". The name resolution mirrors luaG_findlocal
// (ldebug.c): the namer seam (the VM's prototype lookup — luaF_getlocalname)
// first; when it yields nothing, the official's geometry layer applies — a
// valid slot inside the frame window is named "(temporary)" ("(C
// temporary)" for a C frame), otherwise NULL and checkclosemth reports
// "?". A NON-FUNCTION __close passes here — the official ttisnil test only
// rejects nil — and fails at close time when callclosemethod pushes it as
// the callee (probe t13's sibling shape: "attempt to call a <type> value").
func (L *State) checkCloseMth(level int) error {
	if _, ok := lookupTM(L.Get(level), "__close"); ok {
		return nil
	}
	ci := L.Ci()
	vname := ""
	if tbcVarNamer != nil {
		vname = tbcVarNamer(L, ci, level-ci.Func-1)
	}
	if vname == "" {
		// luaG_findlocal's fallback (ldebug.c): limit = L->top for the
		// current frame (checkclosemth always names L->ci); the 1-based
		// local index is lfunc.c:127.
		n := level - ci.Func
		base := ci.Func + 1
		limit := L.Top()
		switch {
		case n <= 0:
			vname = "?" // official NULL branch
		case limit-base >= n:
			if ci.IsLua() {
				vname = "(temporary)"
			} else {
				vname = "(C temporary)"
			}
		default:
			vname = "?"
		}
	}
	return L.RaiseRunError("variable '" + vname + "' got a non-closable value")
}

// TbcHead returns the list head (the highest registered level — official
// tbclist.p) and whether the list is non-empty. Exported for the VM's
// TAILCALL guard (lvm.c:1714 lua_assert(tbclist.p < base)) and tests.
func (L *State) TbcHead() (int, bool) {
	if len(L.tbcList) == 0 {
		return 0, false
	}
	return L.tbcList[len(L.tbcList)-1], true
}

// Close closes every open upvalue at or above level AND calls the
// __close method of every to-be-closed variable at or above level, in LIFO
// order (official luaF_close, lfunc.c:226-237):
//
//	luaF_closeupval(L, level);  // first, close the upvalues
//	while (L->tbclist.p >= level) {
//	  StkId tbc = L->tbclist.p;
//	  poptbclist(L);  // remove it from list BEFORE calling the method
//	  prepcallclosemth(L, tbc, status, yy);
//	  level = restorestack(L, levelrel);
//	}
//
// The pop-before-call order is load-bearing: a failing __close is never
// retried (the protected boundary closes the REMAINING entries with the
// new error — CloseProtected below; probe u12). The official re-restores
// 'level' after each method call because __close can move the stack;
// golua54 stack indices survive slice growth, and the reachable Phase 5/6
// __close paths never relocate a live entry below the traversal point.
//
// An error returned here is the FIRST failing __close's error; the entries
// below it stay registered for the caller's retry loop.
//
// yy (COR-005) is the official luaF_close's yieldable flag (lfunc.c:227,
// threaded to callclosemethod lfunc.c:114-117): yy=true calls the method
// through luaD_call (yieldable — a __close may suspend); yy=false through
// luaD_callnoyield (nyci — a yield inside the method raises the official
// boundary error). The official sites (COR-005 verified verbatim):
// closepaux yy=0 (ldo.c:946 — the protected close of luaD_closeprotected /
// luaE_resetthread), finishpcallk yy=1 (ldo.c:708), moveresults yy=1 with
// CIST_CLSRET (ldo.c:478-481 — producer lua_toclose, Phase 10 C API), and
// the VM's normal closes OP_CLOSE / OP_RETURN k=1 yy=1 (lvm.c:1598, 1735).
func (L *State) Close(level, status int, err *Error, yy bool) error {
	L.CloseUpvalues(level) // luaF_closeupval FIRST (lfunc.c:228)
	for {
		head, ok := L.TbcHead()
		if !ok || head < level {
			return nil
		}
		// poptbclist: remove the head BEFORE the method call (the delta
		// chain's dummy-node skip has no index-list counterpart).
		L.tbcList = L.tbcList[:len(L.tbcList)-1]
		if e := L.callCloseMethod(head, status, err, yy); e != nil {
			return e
		}
	}
}

// callCloseMethod is official prepcallclosemth + callclosemethod
// (lfunc.c:106-119, 145-158): place the call area (metamethod, self,
// error object), raise top over it, and invoke through the call machinery —
// luaD_call when yy (yieldable, lfunc.c:114-115), luaD_callnoyield when not
// (lfunc.c:116-117; COR-005 wires the flag; probe c06 pins the yy=0 ban).
//
// The __close metamethod is re-fetched AT CLOSE TIME (lfunc.c:110
// luaT_gettmbyobj): a metamethod removed after registration pushes nil and
// the call itself fails — probe t13 "attempt to call a nil value
// (metamethod 'close')" (the suffix comes from the VM's call-error namer,
// whose OP_CLOSE/OP_RETURN arm names the close event, ldebug.c:652).
func (L *State) callCloseMethod(level, status int, err *Error, yy bool) error {
	obj := L.Get(level) // read BEFORE the call-area writes (aliasing safety)
	var top int
	var errobj value.Value // nil default: CLOSEKTOP forces nil (lfunc.c:149-150)
	if status == CloseTop {
		top = L.Top() // "pushed at the top of the stack" (lfunc.c:141-144)
	} else {
		if err != nil {
			errobj = err.Value // luaD_seterrorobj copies the error object
		}
		L.Set(level+1, errobj) // the error object goes after 'uv' (lfunc.c:152-155)
		if e := L.SetTopUnfilled(level + 2); e != nil {
			return e
		}
		top = level + 2
	}
	tm, _ := lookupTM(obj, "__close") // nil when removed -> the call fails
	// callclosemethod "assumes EXTRA_STACK" (lfunc.c:105): golua54
	// bound-checks the three slots instead (the same policy as tryFuncTM).
	if e := L.CheckStack(3); e != nil {
		return e
	}
	L.Set(top, tm)       // will call metamethod...
	L.Set(top+1, obj)    // with 'self' as the 1st argument
	L.Set(top+2, errobj) // and error msg. as 2nd argument
	if e := L.SetTopUnfilled(top + 3); e != nil {
		return e
	}
	if yy {
		return L.Call(top, 0) // luaD_call(L, top, 0) — yieldable (lfunc.c:115)
	}
	return L.CallNoYield(top, 0) // luaD_callnoyield — nyci (lfunc.c:117)
}

// CloseProtected runs Close in protected mode with the replacement and
// retry semantics of official luaD_closeprotected (ldo.c:954-972):
//
//	CallInfo *old_ci = L->ci;
//	for (;;) {  /* keep closing upvalues until no more errors */
//	  pcl.level = level; pcl.status = status;
//	  status = luaD_rawrunprotected(L, &closepaux, &pcl);
//	  if (status == LUA_OK) return pcl.status;  // original or LAST status
//	  L->ci = old_ci;  // an error occurred: restore and repeat
//	}
//
// A failing __close REPLACES the error in flight, and the retry closes the
// entries that the failed pass did not reach WITH the new error object
// (probe u12: b closed with the original, a fails, the boundary reports
// the failure; probe t06: the replacement wins). The frame state the failed
// call leaked (precallC leaks its frame on error) is restored per
// iteration — the official restores L->ci the same way. protectedRun is
// the ADR-0008 safety net: a Go panic inside a native __close converts to
// an "internal error" *Error like every other panic at a boundary.
//
// The return is the official's: the error the last SUCCESSFUL close pass
// saw — the original when nothing failed, the LAST replacement otherwise.
// Full fidelity: the official carries the errcode on the longjmp channel,
// separate from the object (luaD_closeprotected returns pcl.status
// verbatim, ldo.c:954-972), and golua54's errcode rides the error TYPE
// (an ErrErrHandling stays distinct from a plain Error for errcodeOf) —
// so the error goes in and comes out as the SAME value: neither the
// original nor the replacement is flattened to its inner *Error on the
// way through. Callers pass an untyped nil for "nothing in flight" (a
// nil *Error boxed in the error interface is NON-nil — the typed-nil
// trap). A Go-level (non-Lua) failure has no official counterpart (C has
// no Go errors): it returns immediately, unrestored-retried, because
// "retry with a non-Lua error" has no defined meaning.
func (L *State) CloseProtected(level int, err error) error {
	savedFrames := len(L.frames)
	savedCi := L.ci
	savedNCCalls := L.nCCalls
	for {
		// The object carrier Close needs (errobj for the __close call area,
		// lfunc.c:149-155) — extracted per iteration from the full-fidelity
		// error in flight; nil when nothing is in flight.
		var obj *Error
		if err != nil {
			obj, _ = asLuaError(err)
		}
		// closepaux (ldo.c:944-947) calls luaF_close with yy=0: the protected
		// close is NOT yieldable — a __close that yields here raises the
		// official boundary error (probe c06). COR-005 wires the flag.
		closeErr := protectedRun(L, func() error { return L.Close(level, CloseOK, obj, false) })
		if closeErr == nil {
			if err == nil {
				// Untyped nil on purpose: a nil *Error sitting in an error
				// interface is NON-nil (the classic typed-nil trap), and
				// Pcall assigns the result straight back into its error.
				return nil
			}
			return err
		}
		L.frames = L.frames[:savedFrames]
		L.ci = savedCi
		L.nCCalls = savedNCCalls
		if _, ok := asLuaError(closeErr); ok {
			err = closeErr // replacement: retry the remaining entries with it —
			// full fidelity (the replacement's own type rides through too)
			continue
		}
		return closeErr
	}
}

// CloseRaw is the raw luaF_close call — the lua_settop/lua_pop truncation
// close (lapi.c:200-203: luaF_close(L, newtop, CLOSEKTOP, 0)). CloseProtected's
// replacement/retry semantics belong to the error boundary (ldo.c:954-972),
// not to luaF_close, so CloseRaw runs Close bare.
//
// The one addition over Close is the failure path's state hygiene. The call
// machinery leaks its frame state when a __close method raises (precallC;
// the official longjmp carries that leak to the enclosing protection
// boundary, which restores frames/ci/nCCalls/top — ldo.c:984-990). A
// host-level caller (the public lua package's SetTop/Pop/Remove at base
// level) has no protection boundary above it, so this seam restores the
// saved state before returning the error — mirroring the boundary's
// restore so the caller never observes dirty frame state. The remaining
// tbc entries stay registered for the next close pass, exactly as the
// official keeps them for the boundary's closeprotected retry.
func (L *State) CloseRaw(level, status int, err *Error, yy bool) error {
	savedTop := L.top
	savedFrames := len(L.frames)
	savedCi := L.ci
	savedNCCalls := L.nCCalls
	e := L.Close(level, status, err, yy)
	if e == nil {
		return nil
	}
	L.frames = L.frames[:savedFrames]
	L.ci = savedCi
	L.nCCalls = savedNCCalls
	L.top = savedTop
	return e
}
