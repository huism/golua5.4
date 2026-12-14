package vm

import (
	"strconv"

	"golua54/internal/bytecode"
	"golua54/internal/runtime"
)

// COR-002 — the yield re-entry instruction completion (official
// luaV_finishOp, lvm.c:822-885): the unroll loop's per-frame step
// (ldo.c:768-770 — finishOp + execute for each remaining Lua frame).
// Registered as runtime's luaFinishOp seam (wire.go); runtime.unroll
// consults it when resuming into a Lua frame.
//
// The official reads the interrupted instruction at savedpc-1 (its savedpc
// points one past the current instruction); golua54's SavedPc policy stores
// the CURRENT instruction index (vm.go header), so the instruction sits at
// ci.SavedPc directly.
//
// COR-002 scope — the call-family no-op arms. OP_CALL / OP_TFORCALL are the
// only interrupted instructions reachable today: a yield comes from a
// native called through them (the resume worker's body call, ldo.c:815-816;
// the VM's own OP_CALL site via Precall, and OP_TFORCALL's iterator call —
// the official luaD_call, the YIELDABLE path, lvm.c:1838, mirrored by
// exec_for.go's runtime.Call). The official takes NO action for them
// (lvm.c:877-883 default: assert + break) because its savedpc already
// points past the call; golua54 needs the explicit +1. The results were
// placed by the worker's poscall (moveresults, ldo.c:459-504), so execution
// simply continues at the next instruction.
//
// Every other arm of the official luaV_finishOp — MMBIN awaiting a
// metamethod result, the GET family awaiting finishget/finishset (the
// metamethod yield shapes, probe y03: a yield inside __index), CONCAT
// re-joining, CLOSE re-execution, RETURN repositioning, TAILCALL — belongs
// to COR-003 (the C-continuation machinery). They report the unimplemented
// boundary loudly (CLAUDE.md §6) instead of guessing a completion.
func finishOp(L *runtime.State, ci *runtime.CallInfo) error {
	proto := frameProto(L, ci.Func)
	pc := ci.SavedPc
	if pc < 0 || pc >= len(proto.Code) {
		// golua54 boundary policy (vm.go header): structural violations
		// are Go-level diagnostics, never out-of-bounds accesses, never
		// Lua error values. The official reads *(savedpc-1) unchecked in
		// release builds; well-formed frames never violate this (a yield
		// interrupts an EXECUTING instruction).
		return &ErrIllegalInstruction{
			Pc: pc,
			Reason: "resume re-entry pc outside code range [0," +
				strconv.Itoa(len(proto.Code)) + ")",
		}
	}
	switch proto.Code[pc].Opcode() {
	case bytecode.OpCall, bytecode.OpTforcall:
		// The no-op arm (lvm.c:877-883): advance past the interrupted
		// call — poscall already placed its results.
		ci.SavedPc = pc + 1
		return nil
	default:
		return &runtime.ErrUnimplemented{
			What: "luaV_finishOp arm for interrupted instruction (COR-003: " +
				"metamethod/GET/CONCAT/CLOSE/RETURN/TAILCALL forms)",
		}
	}
}
