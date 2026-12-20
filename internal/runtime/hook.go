package runtime

// Debug hook machinery (STD-009): the official hook dispatch (luaD_hook,
// ldo.c:354-387), the call/return hook wrappers (luaD_hookcall, ldo.c:
// 395-407; rethook, ldo.c:412-429), the VM tracing entry points
// (luaG_tracecall, ldebug.c:901-915; luaG_traceexec, ldebug.c:928-970)
// and the lua_sethook accessor family (ldebug.c:133-160). The stdlib
// debug library (internal/stdlib/debug) installs hooks through SetHook and
// serves lua_gethook/mask/count through the accessors below; the VM
// consults TraceCall/TraceExec at its frame entry and fetch gate.
//
// Offset mapping (the load-bearing deviation, vm.go package doc): the
// official ci->u.l.savedpc points ONE PAST the current instruction and
// every consumer subtracts one (pcRel, ldebug.h:14; currentpc, ldebug.c:
// 44-47). golua54's CallInfo.SavedPc IS the current instruction index, so
// luaG_traceexec's `npci = pcRel(pc, p)` with the internally incremented
// pc maps to golua54's pc parameter directly, and hookcall's savedpc++/--
// bracket ("hooks assume 'pc' is already incremented", ldo.c:402-405) has
// no counterpart — during a hook the frame's current instruction reads as
// the entry/resume pc on both sides.
//
// allowhook discipline: the official clears L->allowhook around the hook
// call and restores it after (ldo.c:376/382); on a hook error the longjmp
// skips the restore, which is why luaD_pcall/closeprotected save and
// restore the flag (ldo.c:956-986), lua_pcallk path 2 parks it in
// CIST_OAH (lapi.c:1074) and finishpcallk reads it back (ldo.c:707), and
// GCTM clears it around finalizers (lgc.c:920-929). golua54's HookDispatch
// restores through a defer on EVERY path (Go errors unwind explicitly; no
// restore is ever skipped), so the compensation machinery is unneeded —
// only GCTM's genuine disable (the __gc arm, gcfin.go) is mirrored. The
// CIST_OAH bit (lstate.h:210) therefore has no golua54 counterpart.

import "github.com/huism/golua54/internal/value"

// Hook event numbers — the official LUA_HOOK* constants (lua.h:441-446).
const (
	EventCall     = 0 // LUA_HOOKCALL
	EventReturn   = 1 // LUA_HOOKRET
	EventLine     = 2 // LUA_HOOKLINE
	EventCount    = 3 // LUA_HOOKCOUNT
	EventTailCall = 4 // LUA_HOOKTAILCALL
)

// Hook mask bits — the official LUA_MASK* constants (lua.h:448-454).
const (
	MaskCall   = 1 << 0 // LUA_MASKCALL
	MaskReturn = 1 << 1 // LUA_MASKRET
	MaskLine   = 1 << 2 // LUA_MASKLINE
	MaskCount  = 1 << 3 // LUA_MASKCOUNT
)

// HookFn is the Go shape of the official lua_Hook (lua.h:456-457:
// void (*)(lua_State *L, lua_Debug *ar)). Returning a non-nil error aborts
// the call with the Lua error value it carries — the official channel is
// the longjmp (ADR-0008). The stdlib debug library's hookf wraps Lua hook
// functions: it pushes the thread, the event name and the line, then calls
// the function through CallNoYield (the official lua_call, ldblib.c:
// hooknames/hookf) — a yield inside a Lua hook function surfaces as the
// "attempt to yield across a C-call boundary" error (probe-verified).
type HookFn func(L *State, ar *Debug) error

// Hook is a hook-function identity wrapper. Go function values are not
// comparable (≠), and the official debug.gethook distinguishes the library
// hookf sentinel from a host-installed "external hook" by POINTER
// comparison (ldblib.c: db_gethook: `if (hook != hookf) pushfail`). One
// *Hook per installed function; internal/stdlib/debug owns the sentinel.
type Hook struct {
	Fn HookFn
}

// Debug mirrors the official lua_Debug (lua.h:568-590) — the record the
// hook receives and debug.getinfo fills. During a hook dispatch only
// Event/Currentline/I_ci are set (the official luaD_hook fills exactly
// those three, ldo.c:364-366; the transfer description rides the frame's
// CIST_TRAN/FTransfer/NTransfer fields instead); the remaining fields
// serve the introspection paths (auxgetinfo, ldebug.c:333-395), which
// debuginfo.go fills.
type Debug struct {
	// Event is the hook event (the Event* constants) or, for the
	// introspection paths, zero.
	Event int
	// Currentline is the hook's line argument (the line hook's source
	// line; -1 for call/return/count/tail-call events, ldo.c:402/423/
	// traceexec's -1 arms).
	Currentline int
	// I_ci is ar.i_ci — the frame the hook/getinfo refers to (the official
	// stores the CallInfo pointer, lua.h:589).
	I_ci *CallInfo

	// --- introspection fields (auxgetinfo 'S'/'n'/'u'/'t'/'l'; zero
	// during hook dispatch) ---

	// Name / NameWhat are the 'n' option (getfuncname, ldebug.c:361-367).
	// The official carries a NULL const char* name; golua54 uses "" for NULL,
	// and the invariant name == NULL <=> namewhat == "" (auxgetinfo sets both
	// together) lets the stdlib recover the nil (debug.getinfo pushes nil for
	// an absent name, "" for the empty namewhat).
	Name            string // (n) function name
	NameWhat        string // (n) name kind (the argname resolver vocabulary; "" = NULL)
	What            string // (S) "Lua" / "C" / "main" (funcinfo, ldebug.c:257-283)
	Source          string // (S) short_src content source (raw chunk name)
	SrcLen          int    // (S) official srclen (the chunkid length)
	LineDefined     int    // (S) linedefined (FirstLineDefined)
	LastLineDefined int    // (S) lastlinedefined
	NUps            int    // (u) number of upvalues
	NParams         int    // (u) number of parameters
	IsVararg        bool   // (u) vararg flag
	IsTailCall      bool   // (t) CIST_TAIL flag (istailcall)
	FTransfer       int    // (r) first transferred value offset (unsigned short caliber)
	NTransfer       int    // (r) number of transferred values
	ShortSrc        string // (S) short_src (luaO_chunkid, ldebug.c:270-281)
}

// frameProto returns the debug-info view of the prototype a Lua frame runs
// — the official ci_func(ci)->p (lstate.h:239). nil for a C frame (the
// hook callers only reach it for Lua frames; the nil arms are defensive).
func (L *State) frameProto(ci *CallInfo) ProtoInfo {
	f, ok := AsFunction(L.Get(ci.Func))
	if !ok || f.Closure == nil {
		return nil
	}
	return f.Closure.Proto
}

// --- the lua_sethook accessor family (ldebug.c:133-160) -------------------

// SetHook mirrors lua_sethook (ldebug.c:133-144): a nil function or zero
// mask turns the hook off; otherwise the function, the base period and the
// mask are installed and — when any mask bit is armed — every frame from
// the current one down is trap-marked so a mid-execution sethook reaches
// frames already running ("to trace inside 'luaV_execute'", ldebug.c:142).
// The signal-safety comment (ldebug.c:122-132) has no golua54 counterpart:
// hooks run on the thread's own goroutine (ADR-0006).
func (L *State) SetHook(h *Hook, mask, count int) {
	if h == nil || mask == 0 { // turn off hooks? (ldebug.c:134)
		mask = 0
		h = nil
	}
	L.hook = h
	L.baseHookCount = count
	L.ResethookCount()
	L.hookMask = mask
	if mask != 0 {
		L.SetTraps(L.Ci())
	}
}

// ResethookCount mirrors the resethookcount macro (ldebug.h:21):
// hookcount = basehookcount. Called at sethook (ldebug.c:139), on a fired
// COUNT hook (ldebug.c:942) and on newthread inheritance (lstate.c:310).
func (L *State) ResethookCount() { L.hookCount = L.baseHookCount }

// GetHook returns the installed hook function (lua_gethook, ldebug.c:147-
// 149); nil when no hook is armed.
func (L *State) GetHook() *Hook { return L.hook }

// GetHookMask returns the active event masks (lua_gethookmask, ldebug.c:
// 152-154).
func (L *State) GetHookMask() int { return L.hookMask }

// GetHookCount mirrors lua_gethookcount (ldebug.c:158-160): it returns
// basehookcount — the PERIOD the hook was installed with — not the live
// countdown. debug.gethook's third result reads this.
func (L *State) GetHookCount() int { return L.baseHookCount }

// SetOldPc overwrites the line hook's pc memory (L->oldpc). The only site
// is OP_VARARGPREP's `L->oldpc = 1` (lvm.c:1894, "next opcode will be seen
// as a 'new' line"): the frame's first real instruction is the second
// one (VARARGPREP shifts the frame first), so the line check must treat
// the next instruction as a line change regardless of where it is.
func (L *State) SetOldPc(n int) { L.oldPc = n }

// SetTraps mirrors settraps (ldebug.c:117-121): mark every frame from ci
// down to the base sentinel as trapping. The walk stops AT the sentinel
// (its Prev is the Go zero value — self-referential; the official's
// previous==NULL terminates the same walk).
func (L *State) SetTraps(ci *CallInfo) {
	for ci != nil {
		ci.Trap = true
		if ci == L.frames[0] { // base sentinel terminus
			break
		}
		ci = L.frames[ci.Prev]
	}
}

// --- the dispatch core ------------------------------------------------------

// HookDispatch mirrors luaD_hook (ldo.c:354-387): the gated hook call.
// The gate (hook && allowhook) turns the dispatch into a no-op when no
// hook is armed or one is already running (hooks cannot nest, ldo.c:376).
// Before the call the frame's activation register is protected (top lifted
// to ci.Top for a Lua frame) and LUA_MINSTACK slots are ensured for the
// hook's own call area; the CIST_HOOKED (and CIST_TRAN when a transfer
// description rides along) bits mark the frame for the duration. The
// official restores allowhook/tops/callstatus after the call (ldo.c:381-
// 385) and skips the restore on a hook error (the longjmp — the protection
// boundary owns the unwind); golua54 keeps the same observable state with
// a defer covering every path (see the package comment).
//
// The transfer fields carry the official's unsigned-short storage caliber
// (lstate.h:200-201): ftransfer/ntransfer truncate at the store, and the
// CIST_TRAN gate keys off the UNtruncated ntransfer parameter.
func (L *State) HookDispatch(event, line, ftransfer, ntransfer int) error {
	hook := L.hook
	if hook == nil || !L.allowHook { // make sure there is a hook (ldo.c:357)
		return nil
	}
	ci := L.Ci()
	top := L.top    // preserve original 'top' (ldo.c:361)
	ciTop := ci.Top // idem for 'ci->top' (ldo.c:362)
	mask := CistHooked
	if ntransfer != 0 { // 'ci' has transfer information (ldo.c:367-370)
		mask |= CistTran
		ci.FTransfer = int(uint16(ftransfer))
		ci.NTransfer = int(uint16(ntransfer))
	}
	if ci.IsLua() && L.top < ci.Top { // protect entire activation register (ldo.c:371-372)
		L.top = ci.Top
	}
	if err := L.CheckStack(MinStack); err != nil { // ensure minimum stack size (ldo.c:373)
		return err // the official luaD_checkstack throws; the top lift above is skipped by the longjmp too
	}
	if ci.Top < L.top+MinStack { // room for the hook's call area (ldo.c:374-375)
		ci.Top = L.top + MinStack
	}
	L.allowHook = false // cannot call hooks inside a hook (ldo.c:376)
	ci.Status |= mask
	defer func() {
		L.allowHook = true // the official's unconditional restore (ldo.c:382)
		ci.Top = ciTop     // (ldo.c:383-385, in the official order)
		L.top = top
		ci.Status &^= mask
	}()
	return hook.Fn(L, &Debug{Event: event, Currentline: line, I_ci: ci})
}

// HookCall mirrors luaD_hookcall (ldo.c:395-407): the CALL event wrapper.
// oldpc resets for the new function (the line hook's first-instruction
// rule), the event is TAILCALL for a tail-entered frame (CIST_TAIL), and
// ntransfer is the callee's fixed-parameter count. The official's
// savedpc++/-- bracket has no golua54 counterpart (SavedPc IS the current
// instruction — the offset-mapping note above).
func (L *State) HookCall(ci *CallInfo) error {
	L.oldPc = 0                   // set 'oldpc' for new function (ldo.c:397)
	if L.hookMask&MaskCall == 0 { // is call hook on? (ldo.c:398)
		return nil
	}
	event := EventCall
	if ci.Status&CistTail != 0 {
		event = EventTailCall // LUA_HOOKTAILCALL (ldo.c:400)
	}
	p := L.frameProto(ci)
	if p == nil {
		return nil // defensive: hookcall runs for Lua frames only
	}
	return L.HookDispatch(event, -1, 1, p.ParamCount())
}

// Retrhook mirrors rethook (ldo.c:412-429): the RETURN event wrapper, run
// by Poscall before the results move (ldo.c:513). For a vararg frame the
// virtual func slot is temporarily restored so the transfer offset reads
// against the ORIGINAL function position (ftransfer = firstres - func).
// The oldpc correction at the tail runs EVEN WHEN the return hook is off
// ("this correction is needed by the line hook", ldo.c:426-428): it
// re-points oldpc at the caller's current instruction so the caller's next
// line-hook check sees a valid pc. golua54's SavedPc ≡ the official
// pcRel(savedpc) (the offset-mapping note above), so the correction is the
// caller's SavedPc verbatim.
func (L *State) Retrhook(ci *CallInfo, nres int) error {
	if L.hookMask&MaskReturn != 0 { // is return hook on? (ldo.c:413)
		firstRes := L.top - nres // index of first result (ldo.c:415)
		delta := 0               // correction for vararg functions (ldo.c:416)
		if ci.IsLua() {
			if p := L.frameProto(ci); p != nil && p.HasVararg() {
				delta = ci.NextraArgs + p.ParamCount() + 1 // ldo.c:419-420
			}
		}
		ci.Func += delta // if vararg, back to virtual 'func' (ldo.c:422)
		err := L.HookDispatch(EventReturn, -1, firstRes-ci.Func, nres)
		ci.Func -= delta // (ldo.c:424)
		if err != nil {
			// The official longjmp skips the restore; golua54 restores
			// anyway — the frame is dying at the protection boundary
			// either way (unobservable; keeps the chain geometry clean).
			return err
		}
	}
	if prev := L.frames[ci.Prev]; prev.IsLua() { // ldo.c:427-428
		L.oldPc = prev.SavedPc
	}
	return nil
}

// --- the VM tracing entry points (ldebug.c:901-970) -------------------------

// TraceCall mirrors luaG_tracecall (ldebug.c:901-915), run at VM frame
// entry (the official startfunc, lvm.c:1176-1177: `if (trap) trap =
// luaG_tracecall(L)`). The frame is trap-marked unconditionally ("ensure
// hooks will be checked", ldebug.c:905) so the VARARGPREP handler's
// ProtectNT sync picks the mark up for vararg functions; a frame starting
// at instruction 0 (not resuming) and not vararg fires the call hook now
// — vararg functions defer to OP_VARARGPREP ("otherwise, they could call
// a line/count hook before the call hook", ldebug.c:898-900), and a
// frame resuming from a hook yield already fired it (CistHookYield).
// The returned bool is the official's keep-trap value.
func (L *State) TraceCall(ci *CallInfo) (bool, error) {
	ci.Trap = true       // ensure hooks will be checked (ldebug.c:905)
	if ci.SavedPc == 0 { // first instruction (not resuming)? (ldebug.c:906)
		p := L.frameProto(ci)
		if p == nil {
			return true, nil // defensive: Lua frames only
		}
		if p.HasVararg() {
			return false, nil // hooks will start at VARARGPREP (ldebug.c:908)
		} else if ci.Status&CistHookYield == 0 { // not yielded? (ldebug.c:910)
			if err := L.HookCall(ci); err != nil {
				return false, err
			}
		}
	}
	return true, nil // keep 'trap' on (ldebug.c:913)
}

// TraceExec mirrors luaG_traceexec (ldebug.c:928-970), run at the VM fetch
// gate (vmfetch, lvm.c:1146-1152) before every instruction while the frame
// traps. pc is the CURRENT instruction index (the official's post-
// increment savedpc maps to it 1:1 — the offset-mapping note above); isIT
// is the official isIT(current instruction) (lopcodes.h:396: the 'IT'
// opmode flag && B == 0) — a top-reading instruction keeps the top its
// producer set, everything else gets the ci.Top correction ("top not being
// used?", ldebug.c:951-952).
//
// The COUNT hook decrements hookCount per call and resets on fire; the
// LINE hook fires on a backward jump (npci <= oldpc: loops) or a line
// change (changedline ≡ LineAt(oldpc) != LineAt(npci) — the official's
// delta walk and its getfuncline fallback both compute the same difference,
// ldebug.c:873-895; a proto without line info yields -1 on both sides,
// matching the official's lineinfo==NULL "no change" arm). oldpc beyond
// the code size is invalid ("use zero in this case", ldebug.c:955).
//
// The status==LUA_YIELD arm (ldebug.c:966-971) detects a host hook that
// suspended the thread (YieldK's hook branch returns without throwing —
// ldo.c:918-922): the mark is set, the count decrement undone, and the
// *YieldError throws — the golua54 channel for the official
// luaD_throw(L, LUA_YIELD). Unreachable from Lua hook functions (CallNoYield
// turns their yields into the boundary error, probe-verified).
func (L *State) TraceExec(ci *CallInfo, pc int, isIT bool) (bool, error) {
	mask := L.hookMask
	p := L.frameProto(ci)
	if p == nil {
		return false, nil // defensive: Lua frames only
	}
	if mask&(MaskLine|MaskCount) == 0 { // no hooks? (ldebug.c:934-937)
		ci.Trap = false // don't need to stop again
		return false, nil
	}
	ci.SavedPc = pc // save 'pc' (ldebug.c:940; official stores next, golua54 stores current)
	counthook := false
	if mask&MaskCount != 0 {
		L.hookCount--
		if L.hookCount == 0 {
			counthook = true
			L.ResethookCount() // reset count (ldebug.c:941-942)
		}
	}
	if !counthook && mask&MaskLine == 0 { // no line hook and count != 0 (ldebug.c:943-944)
		return true, nil // nothing to be done now
	}
	if ci.Status&CistHookYield != 0 { // hook yielded last time? (ldebug.c:946)
		ci.Status &^= CistHookYield // erase mark
		return true, nil            // do not call hook again (VM yielded, so it did not move)
	}
	if !isIT { // top not being used? (ldebug.c:951-952)
		// L->top.p = ci->top.p: the raw correction (SetTopUnfilled is the
		// no-nil-fill set, vm.go's mapping table).
		if err := L.SetTopUnfilled(ci.Top); err != nil {
			return false, err
		}
	}
	if counthook {
		if err := L.HookDispatch(EventCount, -1, 0, 0); err != nil { // ldebug.c:953-954
			return false, err
		}
	}
	if mask&MaskLine != 0 {
		oldpc := L.oldPc
		if oldpc >= p.SizeCode() { // 'L->oldpc' may be invalid (ldebug.c:955-956)
			oldpc = 0
		}
		npci := pc // pcRel(savedpc) with savedpc = current+1 == the current index
		if npci <= oldpc || p.LineAt(oldpc) != p.LineAt(npci) {
			// call hook when jump back (loop), or when enter new line
			// (ldebug.c:957-960); newline = luaG_getfuncline(p, npci).
			if err := L.HookDispatch(EventLine, p.LineAt(npci), 0, 0); err != nil {
				return false, err
			}
		}
		L.oldPc = npci // 'pc' of last call to line hook (ldebug.c:962)
	}
	if L.status == StatusYield { // did hook yield? (ldebug.c:966)
		if counthook {
			L.hookCount = 1 // undo decrement to zero (ldebug.c:967-968)
		}
		ci.Status |= CistHookYield                     // mark that it yielded (ldebug.c:969)
		return false, &YieldError{Nresults: ci.Nyield} // luaD_throw(L, LUA_YIELD)
	}
	return true, nil // keep 'trap' on (ldebug.c:972)
}

// LightUserData creates the light-userdata token for an upvalue id —
// debug.upvalueid's return (aux_upvalue's VLCL arm: the official pushes
// the UpVal POINTER as a LUA_TLIGHTUSERDATA; lapi.c:1330-1341). Identity
// contract (official suite closure.lua:253-259): two closures sharing an
// upvalue yield EQUAL tokens, distinct upvalues yield distinct tokens —
// golua54 mirrors it with one cached object per *Upvalue (Upvalue.idObj,
// debuginfo.go), compared by object pointer like every reference kind
// (value.Equal/normalizeKey handle the kind generically).
//
// The object is NEVER chained into the Lua-layer GC and never traced
// (gc.go markObject's early return): the official lightuserdata is a bare
// pointer with no GC header, invisible to the collector — weak-table keys
// clear as they would for a raw pointer, and reclamation rides the Go GC
// through the owning Upvalue.
func (L *State) LightUserData(payload any) value.Value {
	obj := value.NewRefObject(value.KindLightUserdata, payload)
	return value.Ref(obj)
}
