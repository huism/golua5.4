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
	// ci->u.l.nextraargs; Phase 5).
	NextraArgs int
	// C-continuation state (Phase 6, official ci->u.c):
	// K/ctx/oldErrfunc for yieldable protected calls.
}

// Callstatus bits (official lstate.h:205-217). Only the bits Phase 3 uses
// are defined; later phases add the rest as they become real (no dead
// constants).
const (
	// cistC marks a frame running a C (native) function: isLua(ci) is the
	// official test behind the error-position rule (luaG_runerror,
	// ldebug.c:856) and the call-error name lookup (ldebug.c:674).
	cistC uint16 = 1 << 1
)

// IsLua reports whether the frame runs a Lua function (official isLua,
// lstate.h:236: the CIST_C bit clear).
func (ci *CallInfo) IsLua() bool { return ci.Status&cistC == 0 }

// IsC reports whether the frame runs a native function.
func (ci *CallInfo) IsC() bool { return ci.Status&cistC != 0 }
