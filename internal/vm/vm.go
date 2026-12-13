// Package vm implements the Lua 5.4 register VM (Phase 4, ADR-0001): it
// executes compiled Protos on the runtime.State stack — the register file is
// the contiguous stack window [base, ci.Top) with base = ci.Func+1, frames
// isolated by base offset, no separate register array — dispatched with a Go
// switch (no reflect, no code generation; ADR-0001 Decision).
//
// The skeleton (VM-001) covers the execution loop, Lua frame preparation,
// OP_RETURN frame restoration, and the instruction boundary policy. Opcode
// families land with VM-002 (arithmetic/comparison/jump/table), VM-003
// (calls/upvalues/varargs + the runtime wiring); error decoration with
// VM-004; the end-to-end harness with VM-005.
//
// Official structure mapping (line numbers against the 5.4.9 reference):
//
//	official                        golua54                 notes
//	luaV_execute (lvm.c:1159)       Execute                 dispatch loop
//	luaD_precall LUA_VLCL (ldo.c:623) PrecallLua            frame preparation
//	ccall (ldo.c:654)               PrecallLua + Execute    composition (VM-003 wires it)
//	base = ci->func.p + 1 (lvm.c:1174) base                 register-window base
//	ci->u.l.savedpc                 CallInfo.SavedPc        current instruction index
//	OP_RETURN (lvm.c:1724)          Execute's RETURN case   frame restoration
//	luaD_poscall (ldo.c:511)        runtime.Poscall         results + frame pop
//	checkstackGCp (ldo.c:629)       runtime.CheckStack      frame window reservation
//	L->top.p = ra+n (lvm.c:1741)    runtime.SetTopUnfilled  raw top set (no nil-fill)
//	getcurrentline (ldebug.c:101)   Proto.LineAt(SavedPc)   error decoration (VM-004)
//
// SavedPc policy: golua54 advances ci.SavedPc to the index of the current
// instruction on every fetch. The official savedpc points one past the
// current instruction and decoration subtracts one (getcurrentline =
// luaG_getfuncline(p, pcRel(savedpc)), ldebug.c:101-103 + ldebug.h:14),
// saving it only where errors or hooks can occur (savepc/Protect/savestate,
// lvm.c:1113-1140) — observationally equivalent for decoration, and safer
// in Go: every abort path sees the exact offending instruction.
//
// Boundary policy (VM-001): the fetch pc and register operands are
// validated; violations return *ErrIllegalInstruction (Go-level: never an
// out-of-bounds access, never a panic — the official release build checks
// nothing here, lua_assert only). Opcodes without execution report
// runtime.ErrUnimplemented naming the opcode (CLAUDE.md §6: unimplemented
// features fail loudly). Hooks/trap (the 'ret:' label tail, lvm.c; Phase
// 5/8), __call metamethod dispatch (luaD_tryfuncTM, ldo.c:438; Phase 5),
// and the nCcalls accounting (runtime.Call's job — the official luaV_execute
// never touches it; VM-003 wiring) are outside the loop's scope.
package vm

import (
	"strconv"

	"golua54/internal/bytecode"
	"golua54/internal/runtime"
)

// Execute runs the Lua frame at ci — the official luaV_execute skeleton
// (lvm.c:1159-1183: cl = ci_func(ci); k = cl->p->k; pc = ci->u.l.savedpc;
// base = ci->func.p + 1; fetch/dispatch main loop). ci must be the current
// frame holding a Lua closure with a *bytecode.Proto (the PrecallLua
// contract; ccall only calls luaV_execute for prepared Lua frames,
// ldo.c:666-669); violations panic (ADR-0008 case (a)).
//
// VM-001 dispatch covers OP_RETURN (frame restoration); every other opcode
// reports runtime.ErrUnimplemented by name. Execute returns nil when the
// frame returned (the official 'goto ret'; the trap/hook tail at lvm.c's
// 'ret:' label belongs to Phase 5/8), or the boundary/abortion error.
func Execute(L *runtime.State, ci *runtime.CallInfo) error {
	if L.Ci() != ci {
		panic("vm: Execute requires the current frame")
	}
	proto := frameProto(L, ci.Func)
	base := ci.Func + 1    // register-window base (lvm.c:1174)
	fsize := ci.Top - base // window size: registers are [base, ci.Top)
	code := proto.Code
	pc := ci.SavedPc // official: pc = ci->u.l.savedpc (lvm.c:1173)
	for {
		if pc < 0 || pc >= len(code) {
			return &ErrIllegalInstruction{
				Pc:     pc,
				Reason: "pc outside code range [0," + strconv.Itoa(len(code)) + ")",
			}
		}
		i := code[pc]    // vmfetch (lvm.c:1146-1152): i = *(pc++)
		op := i.Opcode() // GET_OPCODE(i)
		ci.SavedPc = pc  // current instruction: decoration reads LineAt(SavedPc)
		pc++
		switch op { // vmdispatch (ADR-0001: Go switch)
		case bytecode.OpReturn:
			// Official OP_RETURN (lvm.c:1724-1744).
			a := i.A()
			if a >= fsize {
				return &ErrIllegalInstruction{
					Pc: pc - 1,
					Reason: "register A=" + strconv.Itoa(a) +
						" outside frame window [0," + strconv.Itoa(fsize) + ")",
				}
			}
			ra := base + a // RA(i) (lvm.c:1725)
			n := i.B() - 1 // number of results (lvm.c:1726)
			if n < 0 {     // B=0: not fixed — take what is available
				n = L.Top() - ra // (lvm.c:1728-1729)
				if n < 0 {
					// Malformed frame geometry (ra above top): the official
					// release would corrupt the caller area here; golua54
					// reports instead (boundary policy, package doc).
					return &ErrIllegalInstruction{
						Pc:     pc - 1,
						Reason: "negative result count (ra above top)",
					}
				}
			}
			if i.K() != 0 {
				// k=1: open upvalues / to-be-closed variables must be closed
				// (luaF_close, lvm.c:1731-1737). The upvalue/TBC machinery is
				// Phase 5 (VM-003 CLOSE wiring): an explicit boundary, never
				// a silent skip (CLAUDE.md §6).
				return &runtime.ErrUnimplemented{
					What: "RETURN k=1 open-upvalue/to-be-closed close",
				}
			}
			if c := i.C(); c != 0 {
				// Vararg function: restore 'func' over the vararg region so
				// results land on the original function slot (official:
				// ci->func.p -= nextraargs + nparams1, lvm.c:1739-1740;
				// C = numparams+1, layout verified in frame.go).
				ci.Func -= ci.NextraArgs + c
			}
			if err := L.SetTopUnfilled(ra + n); err != nil {
				return err // L->top.p = ra + n, raw set (lvm.c:1741)
			}
			L.Poscall(n) // luaD_poscall: results + frame pop (lvm.c:1742)
			return nil   // frame returned: official 'goto ret' (lvm.c:1744)
		default:
			// VM-002/VM-003 replace these boundaries with execution; until
			// then every non-RETURN opcode fails loudly by name.
			return &runtime.ErrUnimplemented{
				What: "opcode " + op.String() + " execution",
			}
		}
	}
}
