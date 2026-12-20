package vm

import (
	"testing"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// VM-003 vararg opcode tests (docs/TASKS.md VM-003 acceptance: "call
// mechanism tests (multret/tailcall/vararg/upvalue/closure)").
//
// Golden discipline: the streams mirror the official compiler's output —
// verified with luac -l on 2026-12-14 against the 5.4.9 reference
// (/tmp/probe_g2.lua `local a, b = ...`: VARARG 0 3 = A/C fields, C-1
// results; /tmp/probe_d2.lua `return h(...)`: VARARGPREP/GETUPVAL/VARARG/
// forwarding), and every expected observable is derived from the cited
// official source (luaT_adjustvarargs ltm.c:238-255, luaT_getvarargs
// ltm.c:258-271, OP_VARARG lvm.c:1884-1889, OP_VARARGPREP lvm.c:1890-1898,
// frame geometry frame.go).

func TestVarargFixedCount(t *testing.T) {
	// f(...) { local a, b = ...; return a, b } — probe_g2's function shape:
	// VARARGPREP A=0; VARARG A=0 C=3 (two results); RETURN B=3 (n=2),
	// C=1 = numparams+1 restores the original func slot (lvm.c:1739-1740).
	// The third case pins the official's nil-completion (ltm.c:267-268):
	// fewer extra arguments than requested -> the missing results are nil.
	proto := makeProto(0, 4, 1, // numparams=0, is_vararg=1
		bytecode.NewABC(bytecode.OpVarargprep, 0, 0, 0, 0), // nfix=0
		bytecode.NewABC(bytecode.OpVararg, 0, 0, 3, 0),     // a, b = ... (2 out)
		bytecode.NewABC(bytecode.OpReturn, 0, 3, 1, 0),     // return R0, R1
	)
	for _, tc := range []struct {
		name string
		args []int64
		want []value.Value
	}{
		{"three extra, two required", []int64{100, 200, 300},
			[]value.Value{value.Int(100), value.Int(200)}},
		{"one extra, two required (nil-complete)", []int64{100},
			[]value.Value{value.Int(100), value.Nil()}},
		{"no extra (both nil)", nil,
			[]value.Value{value.Nil(), value.Nil()}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			L := runtime.NewState()
			if err := L.Push(runtime.WrapFunction(&runtime.Function{
				Closure: &runtime.Closure{Proto: proto},
			})); err != nil {
				t.Fatal(err)
			}
			idx := L.Top() - 1
			for _, a := range tc.args {
				if err := L.Push(value.Int(a)); err != nil {
					t.Fatal(err)
				}
			}
			ci, err := PrecallLua(L, idx, 2)
			if err != nil {
				t.Fatal(err)
			}
			if err := Execute(L, ci); err != nil {
				t.Fatalf("vararg call: %v", err)
			}
			for j, want := range tc.want {
				got := L.Get(idx + j)
				if !value.Equal(got, want) {
					t.Errorf("result[%d] = %v, want %v", j, got, want)
				}
			}
		})
	}
}

func TestVarargFixedParamsAndRest(t *testing.T) {
	// f(a, b, ...) called with (10, 20, 30, 40): nfix=2 — VARARGPREP A=2
	// copies func + the two fixed params to [top, top+1+nfix) (ltm.c:246-
	// 249), shifts the frame (the extra args end up below the virtual func
	// at [func-nextra, func)), and updates base. The new R0/R1 are the
	// fixed params; VARARG reads the extras; RETURN C=3 = numparams+1
	// restores the original func slot. Result: (10, 20, 30, 40).
	proto := makeProto(2, 4, 1, // numparams=2, is_vararg=1
		bytecode.NewABC(bytecode.OpVarargprep, 2, 0, 0, 0), // nfix=2
		bytecode.NewABC(bytecode.OpVararg, 2, 0, 3, 0),     // v1, v2 = ... (2 out)
		bytecode.NewABC(bytecode.OpReturn, 0, 5, 3, 0),     // return R0..R3, C=3
	)
	L := runtime.NewState()
	if err := L.Push(runtime.WrapFunction(&runtime.Function{
		Closure: &runtime.Closure{Proto: proto},
	})); err != nil {
		t.Fatal(err)
	}
	idx := L.Top() - 1
	for _, a := range []int64{10, 20, 30, 40} {
		if err := L.Push(value.Int(a)); err != nil {
			t.Fatal(err)
		}
	}
	ci, err := PrecallLua(L, idx, 4)
	if err != nil {
		t.Fatal(err)
	}
	if err := Execute(L, ci); err != nil {
		t.Fatalf("vararg call: %v", err)
	}
	for j, want := range []int64{10, 20, 30, 40} {
		wantInt(t, L, idx+j, want)
	}
}

func TestVarargMultretForwarding(t *testing.T) {
	// g(...) { return h(...) } via OP_CALL (probe_d2's g with TAILCALL
	// replaced by CALL — the tail variant is TestTailcallVarargDelta):
	// VARARG A=1 C=0 copies ALL extras and sets top ("next instruction
	// will need top", ltm.c:263-264); CALL B=0 counts the arguments from
	// top (lvm.c:1687); RETURN C=1 restores the func slot. h receives all
	// three arguments and its sum comes back.
	var gotArgs []value.Value
	h := fnValue(func(L *runtime.State) (int, error) {
		gotArgs = append([]value.Value(nil), L.Args()...)
		sum := int64(0)
		for _, a := range gotArgs {
			sum += a.Int()
		}
		L.Push(value.Int(sum))
		return 1, nil
	})
	proto := makeProto(0, 4, 1, // numparams=0, is_vararg=1
		bytecode.NewABC(bytecode.OpVarargprep, 0, 0, 0, 0), // nfix=0
		bytecode.NewABC(bytecode.OpGetupval, 0, 0, 0, 0),   // R0 = h
		bytecode.NewABC(bytecode.OpVararg, 1, 0, 0, 0),     // all extras, set top
		bytecode.NewABC(bytecode.OpCall, 0, 0, 2, 0),       // h(...), 1 result
		bytecode.NewABC(bytecode.OpReturn, 0, 2, 1, 0),     // return R0, C=1
	)
	L := runtime.NewState()
	if err := L.Push(runtime.WrapFunction(&runtime.Function{
		Closure: &runtime.Closure{Proto: proto,
			Upvalues: []*runtime.Upvalue{runtime.NewClosedUpvalue(h)}},
	})); err != nil {
		t.Fatal(err)
	}
	idx := L.Top() - 1
	for _, a := range []int64{1, 2, 3} {
		if err := L.Push(value.Int(a)); err != nil {
			t.Fatal(err)
		}
	}
	ci, err := PrecallLua(L, idx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := Execute(L, ci); err != nil {
		t.Fatalf("vararg forwarding: %v", err)
	}
	if len(gotArgs) != 3 || gotArgs[0].Int() != 1 || gotArgs[2].Int() != 3 {
		t.Errorf("h args = %v, want [1 2 3]", gotArgs)
	}
	wantInt(t, L, idx, 6) // the sum, restored onto the original func slot
	if got := L.FrameCount(); got != 1 {
		t.Errorf("FrameCount = %d, want 1", got)
	}
}

func TestVarargprepWindowViolation(t *testing.T) {
	// VARARGPREP A = numparams must address the frame's fixed params:
	// A=5 in a 2-slot window cannot (the official passes A straight to
	// luaT_adjustvarargs and reads off the frame; golua54 reports).
	proto := makeProto(0, 2, 1,
		bytecode.NewABC(bytecode.OpVarargprep, 5, 0, 0, 0), // A=5 >= fsize=2
		bytecode.NewABC(bytecode.OpReturn0, 0, 1, 0, 0),
	)
	L := runtime.NewState()
	err := runExecErr(t, L, proto, nil, 1)
	wantIllegal(t, err, 0, "OP_VARARGPREP A=5 outside frame window [0,2)")
}

func TestVarargNegativeActualCount(t *testing.T) {
	// Malformed frame geometry: top BELOW the func slot (actual < 0). The
	// official would compute a negative nextra and corrupt memory; golua54
	// reports. The frame is hand-built (PushFrame + Execute) because no
	// legitimate call path produces top < func.
	proto := makeProto(0, 2, 1,
		bytecode.NewABC(bytecode.OpVarargprep, 0, 0, 0, 0),
	)
	L := runtime.NewState()
	if err := L.Push(value.Nil()); err != nil { // keeps top at slot 1
		t.Fatal(err)
	}
	L.Set(2, runtime.WrapFunction(&runtime.Function{ // closure ABOVE top
		Closure: &runtime.Closure{Proto: proto},
	}))
	ci := &runtime.CallInfo{Func: 2, Top: 2 + 1 + 2, Nresults: 1}
	L.PushFrame(ci)
	err := Execute(L, ci)
	wantIllegal(t, err, 0, "negative argument count")
}

func TestVarargWindowGuard(t *testing.T) {
	// Fixed-count VARARG writes C-1 destination registers: the compiler
	// reserves them (adjustlocalvars). A=0, C=4 (three results) in a
	// 2-slot window overruns — hand-built violations are reported instead
	// of corrupting the next frame (the official release build trusts the
	// invariant; lua_assert only).
	proto := makeProto(0, 2, 1, // maxstack=2 -> fsize=2
		bytecode.NewABC(bytecode.OpVarargprep, 0, 0, 0, 0),
		bytecode.NewABC(bytecode.OpVararg, 0, 0, 4, 0), // wanted=3 > window
		bytecode.NewABC(bytecode.OpReturn0, 0, 1, 0, 0),
	)
	L := runtime.NewState()
	if err := L.Push(runtime.WrapFunction(&runtime.Function{
		Closure: &runtime.Closure{Proto: proto},
	})); err != nil {
		t.Fatal(err)
	}
	idx := L.Top() - 1
	for _, a := range []int64{7, 8, 9} { // three extras -> nextra=3
		if err := L.Push(value.Int(a)); err != nil {
			t.Fatal(err)
		}
	}
	ci, err := PrecallLua(L, idx, 1)
	if err != nil {
		t.Fatal(err)
	}
	err = Execute(L, ci)
	wantIllegal(t, err, 1, "vararg destinations exceed frame window [0,2)")
}
