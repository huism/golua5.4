package runtime

import (
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// MultRet mirrors LUA_MULTRET (lua.h:87): a request for all results. The
// official also encodes to-be-closed counts and MULTRET-with-close into
// nresults (ldo.c:483-497); that encoding arrives with Phase 5's
// <close> support — Phase 4 accepts MultRet and nresults >= 0 only.
const MultRet = -1

// --- VM wiring (VM-003) ------------------------------------------------------
//
// The official call machinery lives in one binary: ldo.c (precall/poscall/
// ccall) and lvm.c (luaV_execute, luaD_pretailcall's Lua branch) call each
// other across file boundaries (luaV_execute is LUAI_FUNC, lvm.h; ldo.c's
// ccall invokes it, ldo.c:661-664). golua54 splits the same logic across
// two packages with the dependency direction vm -> runtime (ADR: the runtime
// must not know the bytecode type), so the runtime reaches the VM through
// two registration seams instead of link-time edges:
//
//   - luaFramePrep: prepares a Lua closure frame (the official luaD_precall
//     LUA_VLCL branch, ldo.c:623-636 — inline there; golua54 keeps the frame
//     machinery in internal/vm (VM-001) because it needs *bytecode.Proto);
//   - luaExecute: runs a prepared frame (the official luaV_execute, lvm.c:
//     1159 — ccall's cross-file call, ldo.c:668).
//
// The vm package registers both in its init (vm/wire.go), write-once at
// program start — the database/sql driver-registry pattern. Package runtime
// stays VM-agnostic: its own tests register stubs, and an embedder that links
// runtime without vm gets the explicit ErrUnimplemented boundary below
// (CLAUDE.md §6: unimplemented features fail loudly).

var (
	luaFramePrep func(L *State, funcIdx, nresults int) (*CallInfo, error)
	luaExecute   func(L *State, ci *CallInfo) error
)

// SetLuaFramePrep registers the Lua frame preparation function (official
// luaD_precall's VLCL branch). Called once by the vm package's init; tests
// may override it temporarily (package-internal assignments).
func SetLuaFramePrep(fn func(L *State, funcIdx, nresults int) (*CallInfo, error)) {
	luaFramePrep = fn
}

// SetLuaExecute registers the Lua frame execution function (official
// luaV_execute, lvm.c:1159). Called once by the vm package's init; tests
// may override it temporarily (package-internal assignments).
func SetLuaExecute(fn func(L *State, ci *CallInfo) error) {
	luaExecute = fn
}

// callExtraNamer builds the optional " (kind 'name')" operand description
// of a call error (official funcnamefromcall, ldebug.c:664-678). It needs
// the erroring frame's prototype debug info — the local/field/upvalue/
// global names of the function operand — which only the VM package owns
// (bytecode.Proto); the vm package registers the namer in its init
// (wire.go), same pattern as luaFramePrep/luaExecute. Without a namer
// (a runtime-only embedder, or the runtime package's own tests) the
// message stays bare — the official C-frame form (probes p39/p52k).
var callExtraNamer func(L *State, ci *CallInfo, v value.Value) string

// SetCallExtraNamer registers the call-error operand namer (official
// funcnamefromcall). Called once by the vm package's init; tests may
// override it temporarily (package-internal assignments).
func SetCallExtraNamer(fn func(L *State, ci *CallInfo, v value.Value) string) {
	callExtraNamer = fn
}

// luaFinishOp completes the interrupted instruction of a Lua frame that is
// being resumed after a yield — the official luaV_finishOp (lvm.c:822-885),
// the unroll loop's per-frame step (ldo.c:768-770: finishOp + execute per
// remaining frame). It needs the opcode table, which only the VM package
// owns, so the runtime reaches it through this seam like luaExecute;
// without it, resuming into a Lua frame reports the unimplemented boundary
// (COR-002).
var luaFinishOp func(L *State, ci *CallInfo) error

// SetLuaFinishOp registers the yield re-entry instruction completion
// (official luaV_finishOp). Called once by the vm package's init; tests may
// override it temporarily (package-internal assignments).
func SetLuaFinishOp(fn func(L *State, ci *CallInfo) error) {
	luaFinishOp = fn
}

// nyciInc is the official nyci (lstate.h:117): the ccall increment that
// marks a call as NON-yieldable — (1<<16)|1 adds 1 to the C-call depth
// (the low half, getCcalls) and 1 to the noyield count (the high half),
// which is what makes Yieldable false inside the call. luaD_callnoyield
// (ldo.c:680-682) uses it; luaD_call (ldo.c:672-674) uses the plain 1.
const nyciInc = (1 << 16) | 1

// Yieldable reports the official yieldable predicate (lstate.h:104): no
// non-yieldable C call is in flight — the high 16 bits of nCCalls are zero.
// yield consults it before suspending (lua_yieldk, ldo.c:905-913): false
// inside a coroutine raises "attempt to yield across a C-call boundary";
// false on the main thread raises "attempt to yield from outside a
// coroutine". The resume worker's body call passes inc=0 (ldo.c:826 — it
// touches neither half, keeping the coroutine yieldable); that path arrives
// with COR-002.
func (L *State) Yieldable() bool { return (L.nCCalls & 0xffff0000) == 0 }

// Call mirrors the official ccall entry point (luaD_call, ldo.c:672-674):
// a yieldable call (increment 1). See ccall for the shared machinery.
func (L *State) Call(funcIdx, nresults int) error {
	return L.ccall(funcIdx, nresults, 1)
}

// CallNoYield mirrors luaD_callnoyield (ldo.c:680-682): a ccall whose
// increment is nyci — inside the call Yieldable is false, so a yield raises
// the official boundary error. TD-002 (ADR-0005): native->Lua callbacks
// default to this path — the official lua_call (lapi.c:1020) is
// callnoyield — and yieldable calls are explicit opt-ins (the resume
// worker's body call, ldo.c:826, and the yieldable protected-call path,
// lapi.c:1066-1079 — COR-002/COR-003 wire those consumers).
func (L *State) CallNoYield(funcIdx, nresults int) error {
	return L.ccall(funcIdx, nresults, nyciInc)
}

// ccall is the official ccall (ldo.c:654-666) parameterized by its
// increment: 1 for luaD_call (yieldable), nyciInc for luaD_callnoyield.
// It raises the C-call depth, enforces the LUAI_MAXCCALLS budget, then
// dispatches through Precall. Native functions run inline (precallC +
// poscall); a prepared Lua frame is executed through the registered VM
// executor (official ccall tail, ldo.c:661-664: CIST_FRESH + luaV_execute —
// the CIST_FRESH bit marks the frame boundary for the official 'ret:' label,
// lvm.c:1785; golua54's recursive Execute mirrors that boundary through the
// Go call stack, so the bit has no Phase 4 consumer and is not set).
//
// The C-call count follows the official accounting exactly (ccall,
// ldo.c:655-671): increment on entry; on a Lua error the decrement is
// skipped — the count leaks up to the protection boundary, which restores
// it (luaD_rawrunprotected, ldo.c:136-145). That leak is load-bearing:
// it is what drives the error-inside-error-handler recursion to
// "error in error handling" (probe p43 C). Go-level failures that are not
// Lua errors in flight (ErrUnimplemented, ErrIllegalInstruction) restore
// the count instead — no Lua error exists to unwind. The nyci increment
// travels symmetrically (+= nyciInc / -= nyciInc), so both halves of
// nCCalls restore exactly.
//
// A *YieldError in flight (COR-002) follows the Go-level rule — the count
// restores, it does not leak. The official longjmp skips the decrement, but
// the difference is unobservable: luaD_rawrunprotected restores nCcalls
// unconditionally (ldo.c:145) and lua_resume overwrites it on every resume
// (ldo.c:873), so the suspended thread's depth reads the same on both sides
// (the inherited depth + the resume ++, ldo.c:876-877).
//
// Note the official accounting nuance (VM-003): nCcalls counts calls made
// THROUGH C entry points (luaD_call/lua_call), including Lua callees — but
// VM-internal calls (OP_CALL/OP_TAILCALL, ldo.c's luaD_precall invoked
// directly from lvm.c) never touch it. That is why the VM routes OP_CALL
// through Precall (no count) and OP_TAILCALL's C branch through PrecallC
// (no count), while TFORCALL and the host API route through Call (count).
func (L *State) ccall(funcIdx, nresults, inc int) error {
	L.nCCalls += inc
	if L.NCCalls() >= L.maxCCalls {
		// The official also runs checkstackp(L, 0, func) here to release
		// its EXTRA_STACK margin; golua54 bound-checks every push instead
		// (state.go Push), so there is no margin to release.
		if err := L.checkCStack(); err != nil {
			return err
		}
	}
	ci, err := L.Precall(funcIdx, nresults)
	if err != nil {
		if !isLuaError(err) {
			L.nCCalls -= inc // Go-level failure: nothing Lua-level in flight
		}
		return err
	}
	if ci != nil {
		// Official ccall tail (ldo.c:661-664): run the prepared frame;
		// its errors follow the longjmp leak rule above (a Lua error in
		// flight — *Error, or *ErrErrHandling wrapping one — leaks the
		// count to the boundary; Go-level failures restore it here).
		if luaExecute == nil {
			L.nCCalls -= inc // nothing Lua-level ran: no leak
			return &ErrUnimplemented{What: "Lua frame execution (VM not wired)"}
		}
		if err := luaExecute(L, ci); err != nil {
			if !isLuaError(err) {
				L.nCCalls -= inc // Go-level failure: nothing Lua-level in flight
			}
			return err
		}
		L.nCCalls -= inc // success: decrement (official ccall tail)
		return nil
	}
	L.nCCalls -= inc // native ran inline: decrement (official ccall tail)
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
// Lua frame awaits execution — the frame preparation goes through the
// registered VM seam (luaFramePrep -> vm.PrecallLua, which owns the
// *bytecode.Proto knowledge); (nil, err) otherwise. Without a registered
// preparation function the Lua-closure case reports the unimplemented
// boundary rather than pretending to prepare (CLAUDE.md §6).
//
// The non-function branch is the official 'default' case (ldo.c:639-642):
// tryfuncTM installs the value's "__call" metamethod and the switch retries
// (VM-007; the KI-023 boundary is removed). The chain walk lives in
// ResolveCallChain, shared with luaD_pretailcall's retry (ldo.c:596-601),
// which the VM's OP_TAILCALL reaches through the same method.
func (L *State) Precall(funcIdx, nresults int) (*CallInfo, error) {
	v := L.Get(funcIdx)
	f, ok := AsFunction(v)
	if !ok {
		// Official: func = tryfuncTM(L, func); goto retry (ldo.c:640-642).
		v, _, err := L.ResolveCallChain(funcIdx)
		if err != nil {
			return nil, err // dead end: the official call error; cycle: KI-019 cap
		}
		f, _ = AsFunction(v) // ResolveCallChain's contract: a function on success
	}
	switch {
	case f.Native != nil:
		_, err := L.precallC(funcIdx, nresults, f.Native)
		return nil, err
	case f.Closure != nil:
		if luaFramePrep == nil {
			return nil, &ErrUnimplemented{What: "Lua frame preparation (VM not wired)"}
		}
		return luaFramePrep(L, funcIdx, nresults)
	default:
		// A *Function carrying neither payload is a programming error, not
		// a Lua value (ADR-0008 case (a)): panic; protection boundaries
		// convert it to a Lua error.
		panic("runtime: Function value with neither native nor closure payload")
	}
}

// maxCallChain caps the "__call" retry chain (KI-019). The official has NO
// cap: luaD_precall's 'goto retry' (ldo.c:640-642) with tryfuncTM
// (ldo.c:438-450) follows a cyclic __call chain forever — each hop consumes
// one stack slot and a GC step (checkstackGCp), so the walk degrades into a
// hang long before the stack budget ends it (probes p11/p11b, 2026-12-14:
// the reference build is SIGTERM'd by timeout 8, exit 124, no error).
// golua54 borrows the official MAXTAGLOOP value (lvm.h:49 — the same 2000
// that caps the __index/__newindex chain walks, vm maxTagLoop) and reports
// "'__call' chain too long; possible loop", the official chain-length
// message form (lvm.c:321/374).
const maxCallChain = 2000

// lookupCallTM finds the "__call" metamethod of v — the official
// luaT_gettmbyobj(L, o, TM_CALL) (ltm.c:71-84) with the name from the
// official tmname table (lobject.c). Only tables carry metatables in the
// bare core: string metatables are installed by the string library
// (lstrlib.c:257-299, Phase 8 — KI-020) and userdata metatables arrive
// with the userdata library. The metamethod name is a language constant
// here (the runtime must not know bytecode types — ADR layering), so unlike
// the VM's event-numbered getTMByObj this needs no bytecode.EventName.
// lookupTM is the golua54 shape of luaT_gettmbyobj (lvm.c:274-287): the
// metamethod 'name' of v — a table with a metatable carrying a NON-NIL
// field. ok=false covers every nil branch of the official (non-table value,
// missing metatable, nil field), which callers test with ttisnil.
func lookupTM(v value.Value, name string) (value.Value, bool) {
	var mt *table.Table
	if tbl, ok := table.AsTable(v); ok {
		mt = tbl.Metatable()
	} else {
		// STD-007: the userdata arm (ltm.c:75-77) — Udata.metatable, the
		// per-object slot the io library's file handles carry. Strings keep
		// their type-global default slot out of this path (tryfuncTM never
		// resolves for them: the string metatable carries no __call).
		mt = UserdataMetatable(v)
	}
	if mt == nil {
		return value.Nil(), false
	}
	tm := mt.Get(value.Str(name))
	if tm.IsNil() {
		return value.Nil(), false
	}
	return tm, true
}

// lookupCallTM resolves the __call metamethod (the tryfuncTM event).
func lookupCallTM(v value.Value) (value.Value, bool) {
	return lookupTM(v, "__call")
}

// tryFuncTM performs one official tryfuncTM hop (ldo.c:438-450): the value
// at funcIdx is a non-function; its "__call" metamethod is installed AT
// funcIdx, shifting [funcIdx, top) up one slot — the previous value becomes
// the metamethod's first argument — and raising top by one. The official
// relies on the caller pre-allocating the slot (checkstackGCp(L, 1, func) +
// EXTRA_STACK); golua54 bound-checks with CheckStack, the same policy as
// every other push (state.go). Returns ok=false when the value carries no
// __call — the caller then raises the official call error (luaG_callerror).
func (L *State) tryFuncTM(funcIdx int) (tm value.Value, ok bool, err error) {
	v := L.Get(funcIdx)
	tm, ok = lookupCallTM(v)
	if !ok {
		return value.Nil(), false, nil
	}
	if err := L.CheckStack(1); err != nil { // checkstackGCp(L, 1, func)
		return value.Nil(), false, err
	}
	// for (p = L->top.p; p > func; p--) setobjs2s(L, p, p-1);
	for p := L.top - 1; p >= funcIdx; p-- {
		L.Set(p+1, L.Get(p))
	}
	L.top++ // L->top.p++ (the slot was just checked)
	L.Set(funcIdx, tm)
	return tm, true, nil
}

// ResolveCallChain performs the official tryfuncTM retry chain — the
// 'goto retry' loop of luaD_precall (ldo.c:640-642) and of
// luaD_pretailcall (ldo.c:596-601, which also bumps narg1 per hop; the VM's
// OP_TAILCALL re-derives its argument count from top afterwards). While the
// value at funcIdx is not a function, its "__call" metamethod is installed
// at funcIdx: one stack slot per hop, the previous value shifting up as the
// metamethod's first argument (probe p09: a two-hop chain calls fn(tm1, tm0,
// args...) and a three-hop chain calls fn(tm2, tm1, tm0, args...)).
//
// Returns the terminal function value — always a function on success (the
// callers dispatch native/closure) — and the number of hops taken.
//
// Errors: a value without "__call" raises the official call error
// (luaG_callerror, ldebug.c:772-778 — the blamed value is the one whose
// __call was missing; the VM namer supplies the "(metamethod 'X')" suffix
// from the current instruction, funcnamefromcode ldebug.c:617-660, so a
// dead end inside a metamethod invocation names the INVOKING instruction's
// event: probe p10, __lt dead end under OP_LE reports 'le'); a cyclic chain
// hits the maxCallChain cap (KI-019: the official hangs).
func (L *State) ResolveCallChain(funcIdx int) (value.Value, int, error) {
	v := L.Get(funcIdx)
	hops := 0
	for {
		if _, ok := AsFunction(v); ok {
			return v, hops, nil
		}
		if hops >= maxCallChain {
			return value.Nil(), hops, L.raiseRunError("'__call' chain too long; possible loop")
		}
		tm, ok, err := L.tryFuncTM(funcIdx)
		if err != nil {
			return value.Nil(), hops, err
		}
		if !ok {
			return value.Nil(), hops, L.callError(v)
		}
		v = tm
		hops++
	}
}

// PrecallC runs the native function at funcIdx inline and returns the
// number of results it produced — the official precallC (ldo.c:542-553).
// Exported for the VM's OP_TAILCALL (lvm.c:1717-1721): the official reaches
// precallC from lvm.c through luaD_pretailcall (same file, ldo.c:577-578),
// but golua54 splits those across packages, so the C-frame entry point must
// be visible to vm. The C-call count is NOT touched here — the official
// tail-call path never goes through ccall, and deep native tail-call
// recursion is bounded by the stack budget, not LUAI_MAXCCALLS.
func (L *State) PrecallC(funcIdx, nresults int, f NativeFunc) (int, error) {
	return L.precallC(funcIdx, nresults, f)
}

// precallC mirrors the official precallC (ldo.c:542-562): ensure
// LUA_MINSTACK free slots, push the C frame (the function slot keeps the
// function value; the frame top reserves MinStack result slots), run the
// CALL hook when armed (ldo.c:548-552: after the frame push, before f(),
// with narg = the argument count above the function slot), run the native
// function inline, and poscall on success, returning the result count. On
// error the frame is NOT popped and the C-call count is NOT decremented —
// faithful to the official longjmp, which leaves both to the protection
// boundary (luaD_pcall restores them, ldo.c:976-995). The hook and poscall
// error paths follow the same leak rule.
func (L *State) precallC(funcIdx, nresults int, f NativeFunc) (int, error) {
	if err := L.CheckStack(MinStack); err != nil {
		return 0, err
	}
	L.PushFrame(&CallInfo{
		Func:     funcIdx,
		Top:      L.top + MinStack,
		Nresults: nresults,
		Status:   CistC,
	})
	if L.hookMask&MaskCall != 0 { // ldo.c:548-552: the CALL hook for native calls
		narg := L.top - funcIdx - 1 // cast_int(L->top.p - func) - 1
		if err := L.HookDispatch(EventCall, -1, 1, narg); err != nil {
			return 0, err // frame leaks to the boundary (precallC contract)
		}
	}
	nres, err := f(L)
	if err != nil {
		return 0, err // frame + count leak: the boundary restores them
	}
	// API-003 cancellation check (ADR-0010 "context cancellation runs
	// through the native-call contract"): a host hook polled here surfaces
	// cancellation at the native's return — the official has no analogue
	// (no preemption inside a C body), so the boundary is the native-call
	// return, not the body. The check runs after f's success and before
	// Poscall: a cancelled native leaves its frame unpopped, leaking to
	// the protection boundary exactly like the error paths above (the
	// boundary's frame-state restore owns the unwind). ci is the native's
	// C frame here, so raiseInterrupt decorates via Where(1) — the Lua
	// caller's line, the luaL_error caliber.
	if err := L.CheckInterrupt(); err != nil {
		return 0, err
	}
	if err := L.Poscall(nres); err != nil {
		return 0, err // the return hook threw: frame leaks like the official longjmp
	}
	return nres, nil
}

// Poscall mirrors luaD_poscall (ldo.c:511-519): fire the return hook
// (Reethook, ldo.c:412-429) while any hook is armed, move the current
// frame's results down onto its function slot (moveresults), and pop the
// frame. A return-hook error leaves the frame unpopped — the official
// longjmp skips moveresults and the pop exactly the same way, and the
// protection boundary owns the unwind.
//
// The official's guard suppresses the hook for a lua_toclose-encoded
// wanted count (hastocloseCfunc, lapi.h:46: wanted < LUA_MULTRET — the
// CIST_CLSRET result protocol); golua54 has no producer for that encoding
// (the Phase 10 C API), so the guard mirrors structurally against MultRet
// and never fires. The LANGUAGE-level <close> machinery (VM-008) lives in
// tbc.go and is driven by the VM handlers, not by poscall. Exported
// because the VM's frame teardown calls it across files, exactly like the
// official (LUAI_FUNC, ldo.h:78; OP_RETURN/OP_TAILCALL call luaD_poscall
// from lvm.c).
func (L *State) Poscall(nres int) error {
	ci := L.Ci()
	if L.hookMask != 0 && ci.Nresults >= MultRet { // ldo.c:513
		if err := L.Retrhook(ci, nres); err != nil {
			return err
		}
	}
	L.moveResults(ci.Func, nres, ci.Nresults)
	L.PopFrameTo(ci.Prev)
	return nil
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
// same direction. The to-be-closed marking branch (hastocloseCfunc — the
// lua_toclose/CIST_CLSRET C-API result protocol, ldo.c:477-491: set CIST_CLSRET,
// save nres, luaF_close(yy=1), decode the count) has no golua54 producer yet —
// the lua_toclose nresults encoding (lapi.h:30-38) is the Phase 10 C API, and
// moveresults is void (no error channel for a failing __close, a Phase 10 design
// point). Its consumer arm — finishCcall's CIST_CLSRET poscall redo (ldo.c:
// 736-738) — is implemented (cont.go) and unit-tested through a hand-built
// frame. The return hook fires in Poscall's Retrhook for ordinary frames;
// the CLSRET branch's after-close rethook (moveresults, ldo.c:477-491) has
// no producer to reach it.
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

// ObjTypeName is the official luaT_objtypename (ltm.c:91-100): a table or
// full userdata whose metatable carries a __name STRING metafield reports
// that name as its type; everything else gets the standard type name
// (ttypename). The error family uses it everywhere the official typeerror
// does (ldebug.c:751-755) — including the call error below, so
// "attempt to call a widget value" names a __name="widget" table (the
// Phase 4 VM pin TestExecTmNonFunction verified against the reference).
// The full-userdata arm is reachable since the io library installs its
// FILE* metatable (luaL_newmetatable carries __name, lauxlib.c:317-320):
// "bad 'for' initial value (number expected, got FILE*)" (official
// errors.lua:227, CONF-001/B2). Light userdata has no metatable in the
// official (ttisfulluserdata gate) — UserdataMetatable's kind guard
// mirrors it. The __name probe charges through L.NewString (GC-010):
// the official luaS_new(L, "__name") bills on intern miss (ltm.c:96).
func ObjTypeName(L *State, v value.Value) string {
	if tbl, ok := table.AsTable(v); ok {
		if mt := tbl.Metatable(); mt != nil {
			if name := mt.Get(L.NewString("__name")); name.IsString() { // __name probe charges (GC-010)
				return name.Str()
			}
		}
	} else if mt := UserdataMetatable(v); mt != nil {
		if name := mt.Get(L.NewString("__name")); name.IsString() { // __name probe charges (GC-010)
			return name.Str()
		}
	}
	return value.TypeName(v.Kind())
}

// TypeArgName is the official luaL_typeerror's actual-argument type name
// (lauxlib.c:194-205) — the message channel every library's argument checks
// share (tag_error -> luaL_typeerror, lauxlib.c:208-210): the __name
// metafield when it is a string (luaL_getmetafield's metatable resolution:
// per-object for tables and userdata, the type-default slot for strings —
// the official string metatable carries no __name, so strings fall through
// to the standard name), else the "light userdata" spelling
// (lauxlib.c:199-200 — the public type() name is "userdata" for both
// userdata tags, value.TypeName's note), else the standard type name.
//
// The VM error family uses ObjTypeName (luaT_objtypename, ltm.c:91-100)
// instead — the two channels differ only in the light-userdata spelling
// and the string default-slot probe. CONF-001/B2: math.sin(io.input())
// must read "number expected, got FILE*" (official errors.lua:245) — the
// argument-check channel is __name-aware like every other library's.
func TypeArgName(L *State, v value.Value) string {
	var mt *table.Table
	switch v.Kind() {
	case value.KindTable:
		if t, ok := table.AsTable(v); ok {
			mt = t.Metatable()
		}
	case value.KindUserdata:
		mt = UserdataMetatable(v)
	case value.KindString:
		mt = L.StringMetatable()
	}
	if mt != nil {
		if name := mt.Get(L.NewString("__name")); name.IsString() { // __name probe charges (GC-010)
			return name.Str()
		}
	}
	if v.Kind() == value.KindLightUserdata {
		return "light userdata"
	}
	return v.TypeName()
}

// callError raises the official call error for a non-function value
// (luaG_callerror, ldebug.c:772-778): "attempt to call a %s value" with
// objtypename (ObjTypeName) plus the optional " (kind 'name')" /
// " (metamethod 'X')" operand description built by the registered VM namer
// (funcnamefromcall/funcnamefromcode — local/upvalue/field/global/for-
// iterator/metamethod forms, probes p52b-e/q and p10; the bare form from a
// C-frame context, p39/p52k, and when no namer is registered). Position
// decoration follows the isLua rule inside raiseRunError (C-frame errors
// arrive bare).
func (L *State) callError(v value.Value) error {
	extra := ""
	if callExtraNamer != nil {
		extra = callExtraNamer(L, L.Ci(), v)
	}
	return L.raiseRunError("attempt to call a " + ObjTypeName(L, v) + " value" + extra)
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
