package vm

import (
	"testing"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/runtime"
)

// Regression (2026-12-19): the bare-return form legitimately places A
// OUTSIDE the register window. luaK_ret emits the final return with
// A = freereg (lparser.c:760), and luaK_finish promotes RETURN0/1 to
// OP_RETURN in place (lcode.c:1854-1859) keeping that A — the official
// 5.4.9 reference disassembly of "local x = 1 / local y = 2 / local z = 3"
// (probe 2026-12-19) is exactly:
//
//	main <(string):0,0> (5 instructions)
//		[1]	VARARGPREP	0
//		[1]	LOADI    	0 1
//		[2]	LOADI    	1 2
//		[3]	LOADI    	2 3
//		[3]	RETURN   	3 1 1	; 0 out
//
// — A=3 over a 3-slot window [0,3) — and the reference runs it clean:
// RA(i) is unchecked pointer arithmetic (lvm.c:1725) and its only use,
// "L->top.p = ra + n" (lvm.c:1741), is overwritten by poscall. The window
// check must exempt the zero-result form (B == 1 → n == 0); the
// result-reading forms (n >= 1, or the B == 0 variable form) keep it.

func TestBareReturnAOutsideWindowPromoted(t *testing.T) {
	// The exact official main-chunk shape: vararg function, promoted
	// RETURN (C = numparams+1) with A = freereg = fsize.
	proto := makeProto(0, 3, 1,
		bytecode.NewABC(bytecode.OpVarargprep, 0, 0, 0, 0),
		bytecode.NewAsBx(bytecode.OpLoadi, 0, 1),
		bytecode.NewAsBx(bytecode.OpLoadi, 1, 2),
		bytecode.NewAsBx(bytecode.OpLoadi, 2, 3),
		bytecode.NewABC(bytecode.OpReturn, 3, 1, 1, 0), // A=3 >= fsize=3, B=nret+1
	)
	L := runtime.NewState()
	idx := runExec(t, L, proto, nil, 1)
	wantNilValue(t, L, idx) // zero results nil-pad to nresults
}

func TestBareReturnAOutsideWindowUnpromoted(t *testing.T) {
	// The non-promoted shape (non-vararg, no upvalue close): RETURN0 keeps
	// A = freereg = fsize — the official RETURN0 case never reads A in the
	// hookmask==0 branch (lvm.c:1754-1760).
	proto := makeProto(0, 2, 0,
		bytecode.NewAsBx(bytecode.OpLoadi, 0, 1),
		bytecode.NewAsBx(bytecode.OpLoadi, 1, 2),
		bytecode.NewABC(bytecode.OpReturn0, 2, 1, 0, 0), // A=2 >= fsize=2
	)
	L := runtime.NewState()
	idx := runExec(t, L, proto, nil, 1)
	wantNilValue(t, L, idx)
}

func TestBareReturnAOutsideWindowClose(t *testing.T) {
	// The promoted form with k=1 (needclose): the close pass runs, then the
	// zero-result placement — A = freereg still outside the window.
	proto := makeProto(0, 3, 0,
		bytecode.NewAsBx(bytecode.OpLoadi, 0, 1),
		bytecode.NewAsBx(bytecode.OpLoadi, 1, 2),
		bytecode.NewAsBx(bytecode.OpLoadi, 2, 3),
		bytecode.NewABC(bytecode.OpReturn, 3, 1, 0, 1), // k=1, C=0
	)
	L := runtime.NewState()
	idx := runExec(t, L, proto, nil, 1)
	wantNilValue(t, L, idx)
}

func TestReturnResultFormsKeepWindowCheck(t *testing.T) {
	// The result-reading forms still validate A: n >= 1 reads R[A..A+n-1],
	// and the B == 0 variable form computes top - ra — a hand-built proto
	// with A outside the window is reported, never trusted (the official
	// release would read off the frame; golua54's explicit-check policy).
	for _, tc := range []struct {
		name string
		w    bytecode.Instruction
	}{
		{"fixed one result", bytecode.NewABC(bytecode.OpReturn, 3, 2, 0, 0)},
		{"variable count", bytecode.NewABC(bytecode.OpReturn, 3, 0, 0, 0)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			proto := makeProto(0, 3, 0, tc.w)
			L := runtime.NewState()
			err := runExecErr(t, L, proto, nil, 1)
			wantIllegal(t, err, 0, "register A=3 outside frame window [0,3)")
		})
	}
}
