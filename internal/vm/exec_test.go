package vm

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// VM-002 opcode execution tests (docs/TASKS.md VM-002 acceptance: "逐 opcode
// 执行测试 + 错误消息 golden").
//
// Golden discipline: every expectation is derived by hand from the official
// Lua 5.4.9 sources (citation per case) and verified against the reference
// binary where the standard libraries do not intervene. Cases where the
// official binary differs because the standard libraries install metamethods
// the Phase 4 VM does not have (string arithmetic/length — Phase 8) are
// marked PHASE-4 BOUNDARY and pin the official *VM* behavior: the error
// family lvm.c/ltm.c reach when no metamethod exists.
//
// Encoding notes (official lopcodes.h GETARG_* macros):
//   - NewABC takes RAW field values: an sB immediate v is stored as
//     v+OffsetSC (127); an sC immediate likewise (ADDI/SHRI/SHLI and the
//     compare-with-immediate family EQI/LTI/LEI/GTI/GEI share OffsetSC —
//     lopcodes.h:129 GETARG_sB = sC2int(GETARG_B)). The compare family's
//     C field is the RAW isfloat flag for the __lt/__le immediate path
//     (lvm.c:1041-1056 op_orderI), not a biased value.
//   - NewAsBx/NewSJ bias internally (LOADI/LOADF/JMP).
//   - MMBIN/MMBINI/MMBINK (lvm.c:1518-1546): A = left-operand register,
//     B = right operand (register / sB immediate / K index), C = TMS event,
//     k = flip; the RESULT register is the A of the paired arithmetic
//     instruction at cur-1, and the paired instruction's pc advance is
//     skipped on the fast-path failure (the fall-through reaches MMBIN*).
//   - TMS event indices (ltm.h:18-44; bytecode.EventNames mirrors them).
//     The tests use the tms* literals below to pin the official numbering
//     independently of the implementation's own constants.

// TMS event indices (official ltm.h:18-44).
const (
	tmsIndex    = 0
	tmsNewindex = 1
	tmsGC       = 2
	tmsMode     = 3
	tmsLen      = 4
	tmsEq       = 5
	tmsAdd      = 6
	tmsSub      = 7
	tmsMul      = 8
	tmsMod      = 9
	tmsPow      = 10
	tmsDiv      = 11
	tmsIDiv     = 12
	tmsBand     = 13
	tmsBor      = 14
	tmsBxor     = 15
	tmsShl      = 16
	tmsShr      = 17
	tmsUnm      = 18
	tmsBnot     = 19
	tmsLt       = 20
	tmsLe       = 21
	tmsConcat   = 22
	tmsCall     = 23
	tmsClose    = 24
)

// --- fixtures -----------------------------------------------------------------

// encSB biases a signed B-field immediate (compare-with-immediate sB and
// MMBINI immediates; official GETARG_sB shares OffsetSC — lopcodes.h:129).
func encSB(sb int) int { return sb + bytecode.OffsetSC }

// encSC biases a signed C-field immediate (ADDI/SHRI/SHLI sC).
func encSC(sc int) int { return sc + bytecode.OffsetSC }

// execProtoK builds a prototype with a constant pool (K indexed by LOADK/
// LOADKX/EQK/K-form arithmetic/table-field instructions).
func execProtoK(maxStack int, k []value.Value, code ...bytecode.Instruction) *bytecode.Proto {
	p := makeProto(0, maxStack, 0, code...)
	p.K = k
	return p
}

// pushClosureWith pushes a closure carrying the given upvalues (official
// LClosure: proto + upvalue array). VM-003 closures carry open upvalues
// (runtime.State.FindUpvalue, captured from live stack slots) as well as
// closed ones; the to-be-closed (<close>) machinery landed in VM-008
// (runtime tbc list + OP_TBC/OP_CLOSE execution, exec_tbc_test.go).
func pushClosureWith(t *testing.T, L *runtime.State, proto *bytecode.Proto, ups []*runtime.Upvalue) int {
	t.Helper()
	fn := runtime.WrapFunction(&runtime.Function{Closure: &runtime.Closure{Proto: proto, Upvalues: ups}})
	if err := L.Push(fn); err != nil {
		t.Fatalf("push closure: %v", err)
	}
	return L.Top() - 1
}

// runExec executes proto (with upvalues) to completion, returning the
// function slot index where a single result lands after poscall.
func runExec(t *testing.T, L *runtime.State, p *bytecode.Proto, ups []*runtime.Upvalue, nresults int) int {
	t.Helper()
	idx := pushClosureWith(t, L, p, ups)
	ci, err := PrecallLua(L, idx, nresults)
	if err != nil {
		t.Fatalf("PrecallLua: %v", err)
	}
	if err := Execute(L, ci); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	return idx
}

// runExecErr executes proto expecting an error; returns it for inspection.
func runExecErr(t *testing.T, L *runtime.State, p *bytecode.Proto, ups []*runtime.Upvalue, nresults int) error {
	t.Helper()
	idx := pushClosureWith(t, L, p, ups)
	ci, err := PrecallLua(L, idx, nresults)
	if err != nil {
		t.Fatalf("PrecallLua: %v", err)
	}
	err = Execute(L, ci)
	if err == nil {
		t.Fatal("Execute: nil error, want failure")
	}
	return err
}

// --- result/value assertions ----------------------------------------------------

func wantFloat(t *testing.T, L *runtime.State, idx int, want float64) {
	t.Helper()
	v := L.Get(idx)
	if v.Kind() != value.KindFloat || v.Float() != want {
		t.Errorf("stack[%d] = %v (%v), want float %v", idx, v, v.Kind(), want)
	}
}

func wantStr(t *testing.T, L *runtime.State, idx int, want string) {
	t.Helper()
	v := L.Get(idx)
	if !v.IsString() || v.Str() != want {
		t.Errorf("stack[%d] = %v, want string %q", idx, v, want)
	}
}

func wantBoolVal(t *testing.T, L *runtime.State, idx int, want bool) {
	t.Helper()
	v := L.Get(idx)
	if v.Kind() != value.KindBool || v.Bool() != want {
		t.Errorf("stack[%d] = %v (%v), want bool %v", idx, v, v.Kind(), want)
	}
}

func wantNaN(t *testing.T, L *runtime.State, idx int) {
	t.Helper()
	v := L.Get(idx)
	if v.Kind() != value.KindFloat || !math.IsNaN(v.Float()) {
		t.Errorf("stack[%d] = %v (%v), want NaN", idx, v, v.Kind())
	}
}

// wantTable extracts the table at idx (official sethvalue2s targets).
func wantTable(t *testing.T, L *runtime.State, idx int) *table.Table {
	t.Helper()
	v := L.Get(idx)
	tbl, ok := table.AsTable(v)
	if !ok {
		t.Fatalf("stack[%d] = %v (%v), want a table", idx, v, v.Kind())
	}
	return tbl
}

// wantLuaErr checks the Lua-error channel: the *Error value must be the
// exact string message. Test protos carry a genuine empty-string source
// and no lineinfo (makeProto/execProtoK — the zero-value SourceName; the
// compiler never produces a NULL source, only a stripped dump's chunks
// do, and that arm is pinned in the runtime error tests and
// tests/differential): the official luaG_runerror (ldebug.c:848-860)
// decorates every Lua frame unconditionally — no line gate — rendering
// the source through luaO_chunkid (lobject.c:567 string arm — an empty
// source becomes [string ""]) and a missing lineinfo as -1
// (luaG_getfuncline, ldebug.c:86-88), so the goldens carry the
// `[string ""]:-1: ` prefix verbatim (probe dbprobe2 case 1; the bare
// "?" arm — ldebug.c:827-828 — belongs to the NULL source only).
func wantLuaErr(t *testing.T, err error, want string) {
	t.Helper()
	var e *runtime.Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v (%T), want *runtime.Error", err, err)
	}
	if !e.Value.IsString() {
		t.Fatalf("Lua error value = %v (%v), want a string message", e.Value, e.Value.Kind())
	}
	if got := e.Value.Str(); got != want {
		t.Errorf("Lua error = %q, want %q", got, want)
	}
}

// wantUnimpl checks the Phase 4/5 boundary channel (CLAUDE.md §6: explicit
// failure, never a fake success).
func wantUnimpl(t *testing.T, err error, wantSubstr string) {
	t.Helper()
	var u *runtime.ErrUnimplemented
	if !errors.As(err, &u) {
		t.Fatalf("err = %v (%T), want *runtime.ErrUnimplemented", err, err)
	}
	if !strings.Contains(u.What, wantSubstr) {
		t.Errorf("unimplemented = %q, want substring %q", u.What, wantSubstr)
	}
}

// --- object fixtures -------------------------------------------------------------

// fnValue wraps a Go native as a Lua function value (metamethod fixtures).
func fnValue(native func(L *runtime.State) (int, error)) value.Value {
	return runtime.WrapFunction(&runtime.Function{Native: native})
}

// newTable builds an empty table value plus its concrete handle.
func newTable() (value.Value, *table.Table) {
	tbl := table.New()
	return tbl.Wrap(), tbl
}

// setMT attaches a metatable carrying one metamethod value (Phase 4: the VM
// detects metamethods and reports the Phase 5 execution boundary; a
// non-function metamethod follows the official chain — see the table tests).
func setMT(t *testing.T, tbl *table.Table, event string, v value.Value) {
	t.Helper()
	mt := table.New()
	if err := mt.Set(value.Str(event), v); err != nil {
		t.Fatalf("metatable set: %v", err)
	}
	tbl.SetMetatable(mt)
}

// setMTFn attaches a metatable whose metamethod is a Go native pushing one
// result (the Phase 5 callTMres shape; Phase 4 must report the boundary).
func setMTFn(t *testing.T, tbl *table.Table, event string, native func(L *runtime.State) (int, error)) {
	t.Helper()
	setMT(t, tbl, event, fnValue(native))
}

// --- conditional-jump harness -------------------------------------------------------

// condHarness assembles a conditional-jump observation harness for the
// compare/jump tests. Layout, with n = len(setup):
//
//	0..n-1  setup: load the compared operands into registers
//	n       cond  (k=1: jump when the condition holds — docondjump, lvm.c:1107)
//	n+1     JMP sJ=2     taken-path target = (n+1) + 2 + 1 = n+4 (donextjump adds 1)
//	n+2     LOADI mark 0 (skip path: docondjump 'pc++' lands here — cur+2)
//	n+3     RETURN mark  -> result int 0
//	n+4     LOADTRUE mark (taken path)
//	n+5     RETURN mark  -> result bool true
//
// The harness pins the official pc arithmetic: a taken jump skips the JMP
// word AND the marker pair; the fall-through skips only the JMP word.
func condHarness(fsize, mark int, k []value.Value, setup []bytecode.Instruction, cond bytecode.Instruction) *bytecode.Proto {
	code := append([]bytecode.Instruction{}, setup...)
	code = append(code,
		cond,
		bytecode.NewSJ(bytecode.OpJmp, 2),
		bytecode.NewAsBx(bytecode.OpLoadi, mark, 0),
		bytecode.NewABC(bytecode.OpReturn, mark, 2, 0, 0),
		bytecode.NewABC(bytecode.OpLoadtrue, mark, 0, 0, 0),
		bytecode.NewABC(bytecode.OpReturn, mark, 2, 0, 0),
	)
	return execProtoK(fsize, k, code...)
}

// wantCond runs a k=1 condHarness: a taken jump leaves the mark true, the
// fall-through path leaves it 0.
func wantCond(t *testing.T, p *bytecode.Proto, condHolds bool) {
	t.Helper()
	L := runtime.NewState()
	idx := runExec(t, L, p, nil, 1)
	if condHolds {
		wantBoolVal(t, L, idx, true)
	} else {
		wantInt(t, L, idx, 0)
	}
}

// wantCondErr runs a k=1 condHarness expecting the condition evaluation to
// fail (the Protect boundary around equalobj/order metamethod paths).
func wantCondErr(t *testing.T, p *bytecode.Proto) error {
	t.Helper()
	L := runtime.NewState()
	return runExecErr(t, L, p, nil, 1)
}

// preloadHarness is the condHarness tail over preloaded registers R0/R1
// (table-identity and metamethod cases the load instructions cannot express).
func preloadHarness(cond bytecode.Instruction) *bytecode.Proto {
	return execProtoK(4, nil,
		cond,
		bytecode.NewSJ(bytecode.OpJmp, 2),
		bytecode.NewAsBx(bytecode.OpLoadi, 2, 0),
		bytecode.NewABC(bytecode.OpReturn, 2, 2, 0, 0),
		bytecode.NewABC(bytecode.OpLoadtrue, 2, 0, 0, 0),
		bytecode.NewABC(bytecode.OpReturn, 2, 2, 0, 0),
	)
}

// runPreloadCond runs a preloaded R0/R1 condition harness and checks the
// outcome (taken -> mark true; skipped -> 0).
func runPreloadCond(t *testing.T, cond bytecode.Instruction, a, b value.Value, taken bool) {
	t.Helper()
	L := runtime.NewState()
	idx := pushClosureWith(t, L, preloadHarness(cond), nil)
	L.Set(baseOf(idx), a)
	L.Set(baseOf(idx)+1, b)
	ci, err := PrecallLua(L, idx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := Execute(L, ci); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if taken {
		wantBoolVal(t, L, idx, true)
	} else {
		wantInt(t, L, idx, 0)
	}
}

// runPreloadCondErr runs a preloaded R0/R1 condition harness expecting a
// failure.
func runPreloadCondErr(t *testing.T, cond bytecode.Instruction, a, b value.Value) error {
	t.Helper()
	L := runtime.NewState()
	idx := pushClosureWith(t, L, preloadHarness(cond), nil)
	L.Set(baseOf(idx), a)
	L.Set(baseOf(idx)+1, b)
	ci, err := PrecallLua(L, idx, 1)
	if err != nil {
		t.Fatal(err)
	}
	err = Execute(L, ci)
	if err == nil {
		t.Fatal("Execute: nil error, want failure")
	}
	return err
}

// --- load family (official lvm.c:1183-1250) -------------------------------------------

// TestExecLoadOps covers MOVE/LOADI/LOADF/LOADK/LOADKX/LOADFALSE/
// LFALSESKIP/LOADTRUE/LOADNIL. Goldens: lvm.c:1183-1250 (setobjs2s copies
// the value including object identity; LOADI/LOADF take the biased sBx;
// LOADK/LOADKX read the constant pool; LFALSESKIP advances pc past the
// next instruction; LOADNIL nils B+1 slots).
func TestExecLoadOps(t *testing.T) {
	t.Run("MOVE copies value and object identity", func(t *testing.T) {
		// Official: setobj2s(L, RA(i), vRB(i)) (lvm.c:1185-1190) — a value
		// copy; strings and tables keep their object identity.
		str := value.Str("s")
		p := execProtoK(4, []value.Value{str},
			bytecode.NewABx(bytecode.OpLoadk, 1, 0), // R1 := "s"
			bytecode.NewABC(bytecode.OpMove, 0, 1, 0, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		idx := runExec(t, L, p, nil, 1)
		wantStr(t, L, idx, "s")
		// Identity: the source register still holds the same object.
		if L.Get(idx).Object() != L.Get(baseOf(idx)+1).Object() {
			t.Error("MOVE lost object identity")
		}

		// Tables: identity by pointer (preloaded register, as the compiler
		// would have produced it).
		tblVal, tbl := newTable()
		_ = tbl
		p2 := execProtoK(4, nil,
			bytecode.NewABC(bytecode.OpMove, 0, 1, 0, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L2 := runtime.NewState()
		idx2 := pushClosureWith(t, L2, p2, nil)
		L2.Set(baseOf(idx2)+1, tblVal) // R1 := table (pre-set)
		ci, err := PrecallLua(L2, idx2, 1)
		if err != nil {
			t.Fatal(err)
		}
		if err := Execute(L2, ci); err != nil {
			t.Fatal(err)
		}
		got, ok := table.AsTable(L2.Get(idx2))
		if !ok || got != tbl {
			t.Errorf("MOVE table = %v, want the same *table.Table", L2.Get(idx2))
		}
	})

	t.Run("MOVE register window boundaries", func(t *testing.T) {
		// golua54 boundary policy (package doc): register operands are
		// validated; the official release build checks nothing (lua_assert).
		p := execProtoK(4, nil,
			bytecode.NewABC(bytecode.OpMove, 9, 0, 0, 0), // A=9 >= 4
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		err := runExecErr(t, L, p, nil, 1)
		wantIllegal(t, err, 0, "register A=9 outside frame window [0,4)")

		p2 := execProtoK(4, nil,
			bytecode.NewABC(bytecode.OpMove, 0, 5, 0, 0), // B=5 >= 4
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L2 := runtime.NewState()
		err2 := runExecErr(t, L2, p2, nil, 1)
		wantIllegal(t, err2, 0, "register B=5 outside frame window [0,4)")
	})

	t.Run("LOADI sBx range", func(t *testing.T) {
		// Official: setivalue(RA(i), GETARG_sBx(i)) (lvm.c:1196-1200).
		// sBx range [-65535, 65536] (OffsetSBx bias).
		for _, sbx := range []int{0, 1, -1, 65536, -65535} {
			p := execProtoK(2, nil,
				bytecode.NewAsBx(bytecode.OpLoadi, 0, sbx),
				bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
			)
			L := runtime.NewState()
			idx := runExec(t, L, p, nil, 1)
			wantInt(t, L, idx, int64(sbx))
		}
	})

	t.Run("LOADF casts sBx to float", func(t *testing.T) {
		// Official: setfltvalue(RA(i), cast_num(GETARG_sBx(i))) (lvm.c:1202-1206).
		p := execProtoK(2, nil,
			bytecode.NewAsBx(bytecode.OpLoadf, 0, -3),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		idx := runExec(t, L, p, nil, 1)
		wantFloat(t, L, idx, -3.0)
	})

	t.Run("LOADK reads the constant pool", func(t *testing.T) {
		k := []value.Value{value.Int(7), value.Str("s"), value.Float(2.5), value.Nil()}
		p := execProtoK(4, k,
			bytecode.NewABx(bytecode.OpLoadk, 0, 0), // R0 := 7
			bytecode.NewABx(bytecode.OpLoadk, 1, 1), // R1 := "s"
			bytecode.NewABx(bytecode.OpLoadk, 2, 2), // R2 := 2.5
			bytecode.NewABx(bytecode.OpLoadk, 3, 3), // R3 := nil
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		idx := runExec(t, L, p, nil, 1)
		wantInt(t, L, idx, 7)
		base := baseOf(idx)
		wantStr(t, L, base+1, "s")
		wantFloat(t, L, base+2, 2.5)
		wantNilValue(t, L, base+3)

		// Constant index out of range: golua54 boundary (the official
		// would read past the pool — UB).
		p2 := execProtoK(2, k,
			bytecode.NewABx(bytecode.OpLoadk, 0, 9),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L2 := runtime.NewState()
		err := runExecErr(t, L2, p2, nil, 1)
		wantIllegal(t, err, 0, "constant index 9 outside constant pool [0,4)")
	})

	t.Run("LOADKX reads the EXTRAARG constant", func(t *testing.T) {
		// Official (lvm.c:1213-1219): R[A] := K[Ax of the following
		// OP_EXTRAARG]; pc++ consumes it. Bx is 0 (the compiler never uses
		// it here).
		k := []value.Value{value.Int(10), value.Str("a"), value.Int(99)}
		p := execProtoK(2, k,
			bytecode.NewABx(bytecode.OpLoadkx, 0, 0),
			bytecode.NewAx(bytecode.OpExtraarg, 2),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		idx := runExec(t, L, p, nil, 1)
		wantInt(t, L, idx, 99)

		// LOADKX as the last instruction: no EXTRAARG to consume.
		p2 := execProtoK(2, k,
			bytecode.NewABx(bytecode.OpLoadkx, 0, 0),
		)
		L2 := runtime.NewState()
		err := runExecErr(t, L2, p2, nil, 1)
		wantIllegal(t, err, 0, "OP_LOADKX requires the following OP_EXTRAARG")

		// LOADKX followed by a non-EXTRAARG word.
		p3 := execProtoK(2, k,
			bytecode.NewABx(bytecode.OpLoadkx, 0, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L3 := runtime.NewState()
		err3 := runExecErr(t, L3, p3, nil, 1)
		wantIllegal(t, err3, 1, "expected OP_EXTRAARG after OP_LOADKX")

		// EXTRAARG Ax out of the constant pool.
		p4 := execProtoK(2, k,
			bytecode.NewABx(bytecode.OpLoadkx, 0, 0),
			bytecode.NewAx(bytecode.OpExtraarg, 77),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L4 := runtime.NewState()
		err4 := runExecErr(t, L4, p4, nil, 1)
		wantIllegal(t, err4, 1, "constant index 77 outside constant pool [0,3)")
	})

	t.Run("LOADFALSE/LOADTRUE", func(t *testing.T) {
		// Official: setbfvalue/setbtvalue (lvm.c:1222-1232).
		p := execProtoK(3, nil,
			bytecode.NewABC(bytecode.OpLoadfalse, 0, 0, 0, 0),
			bytecode.NewABC(bytecode.OpLoadtrue, 1, 0, 0, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		idx := runExec(t, L, p, nil, 1)
		wantBoolVal(t, L, idx, false)
		wantBoolVal(t, L, baseOf(idx)+1, true)
	})

	t.Run("LFALSESKIP skips the next instruction", func(t *testing.T) {
		// Official (lvm.c:1234-1238): R[A] := false; pc++ — the compiler
		// emits it before the test's fall-through value so a false operand
		// skips loading true.
		p := execProtoK(2, nil,
			bytecode.NewABC(bytecode.OpLfalseSkip, 0, 0, 0, 0),
			bytecode.NewABC(bytecode.OpLoadtrue, 0, 0, 0, 0), // skipped
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		idx := runExec(t, L, p, nil, 1)
		wantBoolVal(t, L, idx, false)
	})

	t.Run("LOADNIL nils B+1 slots", func(t *testing.T) {
		// Official (lvm.c:1240-1246): do { setnilvalue(s2v(ra++)); }
		// while (--b >= 0); — exactly B+1 slots.
		p := execProtoK(5, nil,
			bytecode.NewABC(bytecode.OpLoadtrue, 4, 0, 0, 0), // sentinel: R4 stays true
			bytecode.NewABC(bytecode.OpLoadnil, 0, 2, 0, 0),  // R0..R2 := nil
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		idx := runExec(t, L, p, nil, 1)
		base := baseOf(idx)
		wantNilValue(t, L, base+0)
		wantNilValue(t, L, base+1)
		wantNilValue(t, L, base+2)
		wantBoolVal(t, L, base+4, true) // untouched

		// Window boundary: A+B must stay inside [0,fsize).
		p2 := execProtoK(4, nil,
			bytecode.NewABC(bytecode.OpLoadnil, 2, 3, 0, 0), // A+B=5 >= 4
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L2 := runtime.NewState()
		err := runExecErr(t, L2, p2, nil, 1)
		wantIllegal(t, err, 0, "register A+B=5 outside frame window [0,4)")

		// A itself out of window.
		p3 := execProtoK(4, nil,
			bytecode.NewABC(bytecode.OpLoadnil, 4, 0, 0, 0), // A=4 >= 4
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L3 := runtime.NewState()
		err3 := runExecErr(t, L3, p3, nil, 1)
		wantIllegal(t, err3, 0, "register A=4 outside frame window [0,4)")
	})

	t.Run("load into a register out of window fails loudly", func(t *testing.T) {
		// Destination A validated for the whole load family.
		p := execProtoK(2, []value.Value{value.Int(1)},
			bytecode.NewABx(bytecode.OpLoadk, 5, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		err := runExecErr(t, L, p, nil, 1)
		wantIllegal(t, err, 0, "register A=5 outside frame window [0,2)")
	})
}
