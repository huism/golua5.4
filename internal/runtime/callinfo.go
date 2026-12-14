package runtime

// CallInfo is a call frame (the official struct CallInfo, lstate.h:177-203).
// Positions are stack indices (relocation-safe by construction). The Lua-
// function and C-continuation fields are filled by later phases and stay
// zero until then; only the fields the Phase 3 call machinery needs are
// described here.
type CallInfo struct {
	Func     int    // stack index of the function value (official ci->func)
	Top      int    // frame top: usable stack limit for this frame (official ci->top)
	Prev     int    // chain index of the caller frame (-1 for the base sentinel)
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
	// Nyield is the official ci->u2.nyield (lstate.h:197-199): the number
	// of results lua_yieldk saved when this frame's function suspended
	// (ldo.c:916), read back by lua_resume's *nresults assignment for a
	// yielded thread (ldo.c:889-890). The official u2 is a UNION — nres
	// (CIST_CLSRET, finishCcall) and funcidx (CIST_YPCALL, finishpcallk)
	// overlay the same field; those siblings arrive with COR-003. Zero
	// except on a frame that yielded.
	Nyield int
	// C-continuation state (Phase 6, official ci->u.c):
	// K/ctx/oldErrfunc for yieldable protected calls (COR-003).
}

// Callstatus bits (official lstate.h:205-217). Only the bits in use are
// defined; later phases add the rest as they become real (no dead
// constants).
const (
	// CistC marks a frame running a C (native) function: isLua(ci) is the
	// official test behind the error-position rule (luaG_runerror,
	// ldebug.c:856) and the call-error name lookup (ldebug.c:674).
	CistC uint16 = 1 << 1
	// CistTail marks a frame whose function was entered by a tail call
	// (official lstate.h:215, set by luaD_pretailcall's VLCL branch,
	// ldo.c:592; VM-003). Consumers: the debug hook's TAILCALL event and
	// traceback's istailcall flag (ldo.c:398, ldebug.c:326/358 — Phase 5/8).
	// CIST_FRESH (lstate.h:212, ccall's luaV_execute marker, ldo.c:662) has
	// no golua54 bit: the official 'ret:' label test (lvm.c:1785) that
	// reads it is mirrored by the Go call stack — every Execute returns at
	// its own frame boundary and the caller resumes.
	CistTail uint16 = 1 << 5
)

// IsLua reports whether the frame runs a Lua function (official isLua,
// lstate.h:236: the CIST_C bit clear).
func (ci *CallInfo) IsLua() bool { return ci.Status&CistC == 0 }

// IsC reports whether the frame runs a native function.
func (ci *CallInfo) IsC() bool { return ci.Status&CistC != 0 }
