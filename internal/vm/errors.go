package vm

import "strconv"

// ErrIllegalInstruction reports a structural violation of the bytecode being
// executed: a program counter outside the prototype's code range or a
// register operand outside the frame's register window.
//
// Well-formed compiler output never produces this — the compiler guarantees
// the invariants by construction — so the error fires for hand-built or
// corrupted protos. It is the boundary Phase 9's bytecode loader will
// formalize for untrusted input.
//
// golua54 policy (docs/TASKS.md VM-001): every instruction access is
// bound-checked — no out-of-bounds access, no panic. The official release
// build has no equivalent checks (lua_assert is compiled out; the fetch and
// dispatch of lvm.c trust the compiler), and no official error message
// exists to mirror, so this is a golua54 diagnostic: a Go-level error (like
// runtime.ErrUnimplemented), NOT a Lua error value — it must never surface
// to Lua code as if it were official behavior (ADR-0008 taxonomy).
type ErrIllegalInstruction struct {
	// Pc is the index of the offending instruction (the pc whose fetch or
	// operand resolution was rejected).
	Pc int
	// Reason describes the violated invariant (register/window details).
	Reason string
}

func (e *ErrIllegalInstruction) Error() string {
	return "vm: illegal instruction at pc " + strconv.Itoa(e.Pc) + ": " + e.Reason
}
