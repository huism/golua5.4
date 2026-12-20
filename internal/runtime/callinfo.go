package runtime

// CallInfo is a call frame (the official struct CallInfo, lstate.h:177-203).
// Positions are stack indices (relocation-safe by construction). The Lua-
// function and C-continuation fields are filled by later phases and stay
// zero until then; only the fields the Phase 3 call machinery needs are
// described here.
type CallInfo struct {
	Func     int    // stack index of the function value (official ci->func)
	Top      int    // frame top: usable stack limit for this frame (official ci->top)
	Prev     int    // chain index of the caller frame; the base sentinel (frame 0) is the walk terminus (findpcall stops AT it, never reads its Prev)
	Nresults int    // expected number of results (official ci->nresults)
	Status   uint16 // callstatus bits below (official ci->callstatus)

	// SavedPc is the instruction index of the running Lua frame (official
	// ci->u.l.savedpc); the VM (Phase 4) advances it per instruction and
	// error decoration resolves the line through it. Zero for C frames.
	SavedPc int
	// NextraArgs counts the extra vararg slots of a Lua frame (official
	// ci->u.l.nextraargs): set by OP_VARARGPREP (luaT_adjustvarargs,
	// ltm.c:243, VM-003) and read by OP_RETURN's vararg func restore
	// (lvm.c:1739-1740). Zero for fixed-parameter frames.
	NextraArgs int
	// Trap mirrors the official ci->u.l.trap (lstate.h:186, volatile
	// l_signalT): the frame is tracing lines/counts, so the VM's fetch
	// gate runs the hook check (vmfetch, lvm.c:1146-1152). Written by
	// TraceCall/TraceExec (ldebug.c:905/936), SetTraps (lua_sethook,
	// ldebug.c:142) and read by the VM's updatetrap sync points
	// (lvm.c:1083). STD-009.
	Trap bool
	// FTransfer/NTransfer mirror the official ci->u2.transferinfo
	// (lstate.h:199-202, both unsigned short): the call/return hook's
	// transfer description, valid while CIST_TRAN is set. Set by
	// HookDispatch (luaD_hook, ldo.c:367-370) and read by debug.getinfo's
	// 'r' option inside a hook (auxgetinfo, ldebug.c). The official unions
	// these fields over Nyield/Nres/FuncIdx in u2; golua54 keeps them
	// separate (the CallInfo union-overlay policy — observationally
	// equivalent here because the CIST_TRAN gate hides the fields outside
	// a hook, and no yield/CLSRET/YPCALL storage coexists with a live
	// hook dispatch). STD-009.
	FTransfer int
	NTransfer int
	// Nyield is the official ci->u2.nyield (lstate.h:197-199): the number
	// of results lua_yieldk saved when this frame's function suspended
	// (ldo.c:916), read back by lua_resume's *nresults assignment for a
	// yielded thread (ldo.c:889-890). The official u2 is a UNION — nres
	// (CIST_CLSRET, finishCcall) and funcidx (CIST_YPCALL, finishpcallk)
	// overlay the same field. golua54 keeps them as separate fields: the
	// overlay is a C union artifact, and distinct fields are observationally
	// equivalent here (a frame is never both yielded and CLSRET/YPCALL at
	// once) while being safer against aliasing bugs.
	Nyield int
	// FuncIdx is the official ci->u2.funcidx (lstate.h:196): the stack index
	// of a yieldable protected call's function slot (CIST_YPCALL, saved by
	// lua_pcallk path 2, lapi.c:1072), read back by finishpcallk to close the
	// region and place the error object (ldo.c:706-709). Zero except on a
	// YPCALL frame.
	FuncIdx int
	// Nres is the official ci->u2.nres (lstate.h:198): the result count a
	// CIST_CLSRET frame saved for the finishCcall poscall redo (ldo.c:737),
	// and the count OP_RETURN k=1 saves for the RETURN finishOp arm's top
	// reposition (lvm.c:1731/877). Zero except on a CLSRET frame or a
	// yield-interrupted RETURN.
	Nres int
	// RecvErr is the official CIST_RECST storage (lstate.h:200-201,
	// getcistrecst/setcistrecst — a 3-bit error status overlaid in
	// callstatus): the protected error a yieldable call caught, stored by
	// precover (setcistrecst, ldo.c:854) and read by finishpcallk
	// (getcistrecst, ldo.c:702). nil is equivalent to the official recst
	// LUA_OK ("no error in flight"). The official stores the errcode byte;
	// golua54 carries the error value WHOLE (full fidelity — the TYPE is
	// the errcode channel): finishpcallk classifies it with errcodeOf the
	// way the official returns getcistrecst verbatim, and the object
	// carrier Close needs is extracted at the close site. Flattening to
	// the inner *Error here would lose an ErrErrHandling's errcode — the
	// same class as luaD_pcall's verbatim status (ldo.c:988).
	RecvErr error

	// C-continuation state (Phase 6, official ci->u.c, lstate.h:185-203):
	//
	// K/Ctx are ci->u.c.k / ci->u.c.ctx (lstate.h:190-191): the continuation
	// and its context, saved by lua_pcallk path 2 (lapi.c:1069-1070),
	// lua_callk (lapi.c:1015-1016) and lua_yieldk (ldo.c:923-925); run by
	// finishCcall (ldo.c:749) and the resume worker's common shape
	// (ldo.c:829-833). nil = no continuation.
	K   KFunction
	Ctx KContext
	// OldErrfunc is ci->u.c.old_errfunc (lstate.h:192): the errfunc saved by
	// lua_pcallk path 2 (lapi.c:1073) and restored by finishpcallk
	// (ldo.c:715) / the path-2 normal completion (lapi.c:1079).
	OldErrfunc int
}

// Callstatus bits (official lstate.h:205-217). Only the bits in use are
// defined; later phases add the rest as they become real (no dead
// constants).
const (
	// CistC marks a frame running a C (native) function: isLua(ci) is the
	// official test behind the error-position rule (luaG_runerror,
	// ldebug.c:856) and the call-error name lookup (ldebug.c:674).
	CistC uint16 = 1 << 1
	// CistHooked marks a frame running a debug hook (official lstate.h:213,
	// set by HookDispatch for the duration of the hook call, ldo.c:375).
	// Consumers: isLuacode (lstate.h:244: the metamethod-call yieldable arm
	// picks luaD_callnoyield for a hooked frame) and lua_yieldk's hook
	// branch (ldo.c:918-922: a yield inside a hook returns to luaD_hook
	// instead of throwing). The official CIST_OAH (1<<0, the saved
	// allowhook bit) and CIST_FRESH (1<<2, the external luaV_execute frame
	// marker) have no golua54 bits: HookDispatch restores allowhook through
	// a defer on every path (the official's CIST_OAH compensation exists
	// only for its longjmp-skipped restore), and the recursive Go executor
	// mirrors the CIST_FRESH boundary through the Go call stack (the
	// CistTail comment above). STD-009.
	CistHooked uint16 = 1 << 3
	// CistHookYield marks a frame whose last hook call yielded (official
	// lstate.h:216): set by TraceExec's status check (ldebug.c:966-971)
	// after a host hook suspended the thread, cleared by the next TraceExec
	// ("do not call hook again — VM yielded, so it did not move",
	// ldebug.c:946-949) and asserted by the resume worker's hook-yield arm
	// (ldo.c:821-827). Unreachable from Lua hook functions (hookf calls
	// through CallNoYield, so a yield there is the boundary error —
	// probe-verified); the arm exists for host-installed hooks. STD-009.
	CistHookYield uint16 = 1 << 6
	// CistTran marks a frame carrying hook transfer information (official
	// lstate.h:218): set by HookDispatch when ntransfer != 0 (ldo.c:367),
	// cleared with CIST_HOOKED after the call; debug.getinfo's 'r' option
	// reads FTransfer/NTransfer only while it is set (auxgetinfo,
	// ldebug.c:369-374). STD-009.
	CistTran uint16 = 1 << 8
	// CistTail marks a frame whose function was entered by a tail call
	// (official lstate.h:215, set by luaD_pretailcall's VLCL branch,
	// ldo.c:592; VM-003). Consumers: the debug hook's TAILCALL event and
	// traceback's istailcall flag (ldo.c:398, ldebug.c:326/358 — Phase 5/8).
	// CIST_FRESH (lstate.h:212, ccall's luaV_execute marker, ldo.c:662) has
	// no golua54 bit: the official 'ret:' label test (lvm.c:1785) that
	// reads it is mirrored by the Go call stack — every Execute returns at
	// its own frame boundary and the caller resumes.
	CistTail uint16 = 1 << 5
	// CistFin marks a frame running a __gc finalizer (official lstate.h:217,
	// set by GCTM before the protected call, lgc.c:926, cleared after,
	// lgc.c:928). The consumer is funcnamefromcall (ldebug.c:670-672: a CIST_FIN
	// frame is named "__gc" / kind "metamethod" for error decoration and
	// traceback) — that namer arm arrives with the Phase 8/10 traceback
	// machinery; GC-006 lands the bit and GCTM's set/clear so the frame is
	// identifiable. luaD_poscall's assert (ldo.c:517-519: a returning frame must
	// not be FIN) holds because GCTM clears the bit before the call unwinds.
	CistFin uint16 = 1 << 7
	// CistYpcall marks a frame running a yieldable protected call (COR-003):
	// set by lua_pcallk path 2 (lapi.c:1076), the recovery point findpcall
	// walks to (ldo.c:780-787) and precover recovers at (ldo.c:850-858), and
	// the trigger finishCcall uses to run finishpcallk (ldo.c:743-746). The
	// official also reads it in luaD_poscall's assert (ldo.c:517-519: a
	// returning frame must not be YPCALL) — path 2 clears the bit before
	// normal completion (lapi.c:1078), so the assert holds.
	CistYpcall uint16 = 1 << 4
	// CistClsret marks a frame whose results carry the lua_toclose "to-be-
	// closed C-function" encoding (COR-003/Phase 10): set by moveresults
	// (ldo.c:478) and read by finishCcall's poscall redo (ldo.c:736-738).
	// The producer (lua_toclose's nresults encoding, lapi.h:30-38) is the
	// Phase 10 C API; the bit and the finishCcall arm exist now, the marking
	// branch is registered unreachable until then.
	CistClsret uint16 = 1 << 9
	// CistLeq marks a frame executing a '<=' through the '<' metamethod
	// fallback (LUA_COMPAT_LT_LE, luaconf.h:371 — defined in the reference
	// build): set by luaT_callorderTM before the fallback call (ltm.c:210),
	// cleared on success (ltm.c:212), and read by luaV_finishOp's comparison
	// arm to negate a yield-resumed result (lvm.c:845-848). On error the mark
	// stays — "error will remove this ci; no need to clear mark" (ltm.c:216).
	CistLeq uint16 = 1 << 13
)

// IsLua reports whether the frame runs a Lua function (official isLua,
// lstate.h:236: the CIST_C bit clear).
func (ci *CallInfo) IsLua() bool { return ci.Status&CistC == 0 }

// IsC reports whether the frame runs a native function.
func (ci *CallInfo) IsC() bool { return ci.Status&CistC != 0 }

// IsLuacode reports the official isLuacode (lstate.h:244): the frame runs a
// Lua function that is NOT inside a debug hook — the metamethod-call arm
// picks the yieldable luaD_call for it and luaD_callnoyield otherwise
// (ltm.c:110-115). STD-009.
func (ci *CallInfo) IsLuacode() bool {
	return ci.Status&(CistC|CistHooked) == 0
}
