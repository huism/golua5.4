package vm

import (
	"strings"
	"testing"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// VM-003 for-loop opcode tests (docs/TASKS.md VM-003 acceptance: loop and
// call-mechanism tests; numeric-for and generic-for semantics).
//
// Golden discipline: the instruction streams mirror the official compiler's
// own output — verified with luac -l on 2026-12-14 against the 5.4.9
// reference (probes /tmp/probe_a2.lua numeric-for, /tmp/probe_c2.lua
// generic-for one variable, /tmp/probe_c3.lua generic-for two variables),
// and every expected observable is derived from the cited official source
// (lvm.c forprep 208-260, forlimit 178-205, floatforloop 268-281, FORPREP
// 1811-1817, FORLOOP 1792-1810, TFORPREP 1818-1826, TFORCALL 1827-1843,
// TFORLOOP 1844-1852).

// --- numeric for -------------------------------------------------------------

// numForStream builds the probe_a2 shape: R0=sum, R1=init, R2=limit,
// R3=step, R4=control variable; FORPREP A=1 Bx=2 skips past FORLOOP, the
// body is ADD R0,R0,R4 + the paired MMBIN __add fallback (the fast path
// skips it, lvm.c:913-925), FORLOOP A=1 Bx=3 jumps back. The k constant
// pool feeds the non-integer operand cases.
func numForStream(k []value.Value, init, limit, step bytecode.Instruction) *bytecode.Proto {
	return execProtoK(5, k,
		bytecode.NewAsBx(bytecode.OpLoadi, 0, 0), // R0 = 0 (sum)
		init,                                     // R1 = initial value
		limit,                                    // R2 = limit
		step,                                     // R3 = step
		bytecode.NewABx(bytecode.OpForprep, 1, 2),          // skip -> pc+2+2 = 8 (RETURN)
		bytecode.NewABC(bytecode.OpAdd, 0, 0, 4, 0),        // R0 = R0 + R4 (sum += i)
		bytecode.NewABC(bytecode.OpMmBin, 0, 4, tmsAdd, 0), // __add fallback
		bytecode.NewABx(bytecode.OpForloop, 1, 3),          // jump back -> pc+1-3 = 5
		bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),     // return sum
	)
}

func TestForNumericAscending(t *testing.T) {
	// for i = 1, 3 do s = s + i end  (probe_a2 verbatim shape): i = 1, 2, 3
	// -> s = 6. FORPREP falls through into the body for the first iteration
	// (lvm.c:1815: the skip branch is the ONLY jump), FORLOOP decrements the
	// unsigned count (limit-init)/step = 2 and jumps back twice.
	L := runtime.NewState()
	idx := runExec(t, L, numForStream(nil,
		bytecode.NewAsBx(bytecode.OpLoadi, 1, 1),
		bytecode.NewAsBx(bytecode.OpLoadi, 2, 3),
		bytecode.NewAsBx(bytecode.OpLoadi, 3, 1),
	), nil, 1)
	wantInt(t, L, idx, 6)
}

func TestForNumericSkipAndDirection(t *testing.T) {
	t.Run("empty range skips", func(t *testing.T) {
		// for i = 3, 1 (step 1): forlimit reports skip = init > limit
		// (lvm.c:221-222); FORPREP jumps past the loop, s stays 0.
		L := runtime.NewState()
		idx := runExec(t, L, numForStream(nil,
			bytecode.NewAsBx(bytecode.OpLoadi, 1, 3),
			bytecode.NewAsBx(bytecode.OpLoadi, 2, 1),
			bytecode.NewAsBx(bytecode.OpLoadi, 3, 1),
		), nil, 1)
		wantInt(t, L, idx, 0)
	})

	t.Run("descending", func(t *testing.T) {
		// for i = 3, 1, -1: count = (init-limit)/(|step|-... the official
		// 'step+1 avoids negating mininteger' form (lvm.c:235-237):
		// (3-1)/1 = 2 -> i = 3, 2, 1 -> s = 6.
		L := runtime.NewState()
		idx := runExec(t, L, numForStream(nil,
			bytecode.NewAsBx(bytecode.OpLoadi, 1, 3),
			bytecode.NewAsBx(bytecode.OpLoadi, 2, 1),
			bytecode.NewAsBx(bytecode.OpLoadi, 3, -1),
		), nil, 1)
		wantInt(t, L, idx, 6)
	})

	t.Run("step division", func(t *testing.T) {
		// for i = 1, 10, 3: count = (10-1)/3 = 3 -> i = 1, 4, 7, 10
		// (first iteration from FORPREP, three from FORLOOP) -> s = 22.
		L := runtime.NewState()
		idx := runExec(t, L, numForStream(nil,
			bytecode.NewAsBx(bytecode.OpLoadi, 1, 1),
			bytecode.NewAsBx(bytecode.OpLoadi, 2, 10),
			bytecode.NewAsBx(bytecode.OpLoadi, 3, 3),
		), nil, 1)
		wantInt(t, L, idx, 22)
	})
}

func TestForNumericStepZero(t *testing.T) {
	// lvm.c:216-217 (integer branch) and 246-247 (float branch): "'for'
	// step is zero" — raised before the control variable is seeded.
	for _, tc := range []struct {
		name              string
		k                 []value.Value
		init, limit, step bytecode.Instruction
	}{
		{"integer step", nil,
			bytecode.NewAsBx(bytecode.OpLoadi, 1, 1),
			bytecode.NewAsBx(bytecode.OpLoadi, 2, 3),
			bytecode.NewAsBx(bytecode.OpLoadi, 3, 0)},
		{"float step", []value.Value{value.Float(1), value.Float(3), value.Float(0)},
			bytecode.NewABx(bytecode.OpLoadk, 1, 0),
			bytecode.NewABx(bytecode.OpLoadk, 2, 1),
			bytecode.NewABx(bytecode.OpLoadk, 3, 2)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			L := runtime.NewState()
			err := runExecErr(t, L, numForStream(tc.k, tc.init, tc.limit, tc.step), nil, 1)
			wantLuaErr(t, err, "[string \"\"]:-1: 'for' step is zero")
		})
	}
}

func TestForNumericFloatLoop(t *testing.T) {
	// for i = 0.0, 2.0, 0.5: a float step makes the whole loop float
	// (lvm.c:241-259 — every register normalized to Float). i = 0, 0.5, 1,
	// 1.5, 2 -> s = 5.0. FORLOOP takes the floatforloop path (lvm.c:268-
	// 281): idx += step; continue while idx <= limit.
	k := []value.Value{value.Float(0), value.Float(2), value.Float(0.5)}
	L := runtime.NewState()
	idx := runExec(t, L, numForStream(k,
		bytecode.NewABx(bytecode.OpLoadk, 1, 0),
		bytecode.NewABx(bytecode.OpLoadk, 2, 1),
		bytecode.NewABx(bytecode.OpLoadk, 3, 2),
	), nil, 1)
	wantFloat(t, L, idx, 5.0)
}

func TestForNumericFloatHugeLimit(t *testing.T) {
	// for i = 0.0, 1e300, 1e300: two iterations (i = 0, 1e300) -> s = 1e300.
	// The float domain carries limits no integer can (the integer branch
	// would clip to MaxInt64 and spin ~9e18 times — the official behaves
	// identically; this is the float-loop case the task names).
	k := []value.Value{value.Float(0), value.Float(1e300), value.Float(1e300)}
	L := runtime.NewState()
	idx := runExec(t, L, numForStream(k,
		bytecode.NewABx(bytecode.OpLoadk, 1, 0),
		bytecode.NewABx(bytecode.OpLoadk, 2, 1),
		bytecode.NewABx(bytecode.OpLoadk, 3, 2),
	), nil, 1)
	wantFloat(t, L, idx, 1e300)
}

func TestForNumericStringLimit(t *testing.T) {
	// for i = 1, "3": luaV_tointeger coerces numeric strings first
	// (lvm.c:154-159) — limit "3" becomes 3, three iterations, s = 6.
	k := []value.Value{value.Str("3")}
	L := runtime.NewState()
	idx := runExec(t, L, numForStream(k,
		bytecode.NewAsBx(bytecode.OpLoadi, 1, 1),
		bytecode.NewABx(bytecode.OpLoadk, 2, 0),
		bytecode.NewAsBx(bytecode.OpLoadi, 3, 1),
	), nil, 1)
	wantInt(t, L, idx, 6)
}

func TestForNumericHugeNegativeLimitSkips(t *testing.T) {
	// for i = 1, -1e300, 1: the integer branch's forlimit falls back to the
	// float domain (lvm.c:186-203): a limit below the integer range with a
	// positive step skips the loop ("initial value must be greater than
	// it"). No iteration, no runaway count.
	k := []value.Value{value.Float(-1e300)}
	L := runtime.NewState()
	idx := runExec(t, L, numForStream(k,
		bytecode.NewAsBx(bytecode.OpLoadi, 1, 1),
		bytecode.NewABx(bytecode.OpLoadk, 2, 0),
		bytecode.NewAsBx(bytecode.OpLoadi, 3, 1),
	), nil, 1)
	wantInt(t, L, idx, 0)
}

func TestForNumericBadOperands(t *testing.T) {
	// luaG_forerror (ldebug.c:781-784): "bad 'for' %s (number expected, got
	// %s)". Coercion order: the integer branch coerces the limit only
	// (lvm.c:186); the float branch coerces limit -> step -> initial value
	// (lvm.c:241-249), so the first failing operand names itself.
	boolK := []value.Value{value.Bool(true)}
	cases := []struct {
		name              string
		k                 []value.Value
		init, limit, step bytecode.Instruction
		want              string
	}{
		{"integer-branch limit", boolK,
			bytecode.NewAsBx(bytecode.OpLoadi, 1, 1),
			bytecode.NewABx(bytecode.OpLoadk, 2, 0), // true
			bytecode.NewAsBx(bytecode.OpLoadi, 3, 1),
			"[string \"\"]:-1: bad 'for' limit (number expected, got boolean)"},
		{"float-branch limit", []value.Value{value.Float(1), value.Bool(true), value.Float(1)},
			bytecode.NewABx(bytecode.OpLoadk, 1, 0), // 1.0 (init)
			bytecode.NewABx(bytecode.OpLoadk, 2, 1), // true (limit)
			bytecode.NewABx(bytecode.OpLoadk, 3, 2), // 1.0 (step)
			"[string \"\"]:-1: bad 'for' limit (number expected, got boolean)"},
		{"float-branch step", []value.Value{value.Float(1), value.Float(3), value.Bool(true)},
			bytecode.NewABx(bytecode.OpLoadk, 1, 0), // 1.0 (init)
			bytecode.NewABx(bytecode.OpLoadk, 2, 1), // 3.0 (limit)
			bytecode.NewABx(bytecode.OpLoadk, 3, 2), // true (step)
			"[string \"\"]:-1: bad 'for' step (number expected, got boolean)"},
		{"float-branch initial value", []value.Value{value.Bool(true), value.Float(1), value.Float(1)},
			bytecode.NewABx(bytecode.OpLoadk, 1, 0), // true (init)
			bytecode.NewABx(bytecode.OpLoadk, 2, 1), // 1.0 (limit)
			bytecode.NewABx(bytecode.OpLoadk, 3, 2), // 1.0 (step)
			"[string \"\"]:-1: bad 'for' initial value (number expected, got boolean)"},
		// A non-numeric string exercises the toNumberFloat string branch's
		// FAILURE path (luaV_tonumber_ lvm.c:105-117: l_strton fails -> the
		// tonumber macro fails): the integer branch's limit coercion falls
		// through to the float domain and reports the string itself.
		{"non-numeric string limit", []value.Value{value.Str("abc")},
			bytecode.NewAsBx(bytecode.OpLoadi, 1, 1),
			bytecode.NewABx(bytecode.OpLoadk, 2, 0), // "abc"
			bytecode.NewAsBx(bytecode.OpLoadi, 3, 1),
			"[string \"\"]:-1: bad 'for' limit (number expected, got string)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			L := runtime.NewState()
			err := runExecErr(t, L, numForStream(tc.k, tc.init, tc.limit, tc.step), nil, 1)
			wantLuaErr(t, err, tc.want)
		})
	}
}

func TestForNumericWindowViolation(t *testing.T) {
	// forWindow (A+4 must fit the frame): FORPREP A=1 in a 3-slot frame
	// reads R1..R4 — past the window. The official release build would walk
	// off the frame (lua_assert only); golua54 reports (package doc).
	proto := execProtoK(3, nil,
		bytecode.NewAsBx(bytecode.OpLoadi, 0, 0),  // R0 = 0
		bytecode.NewAsBx(bytecode.OpLoadi, 1, 1),  // R1 = init
		bytecode.NewAsBx(bytecode.OpLoadi, 2, 3),  // R2 = limit
		bytecode.NewABx(bytecode.OpForprep, 1, 2), // pc=3: A+4 = 5 > 3
	)
	L := runtime.NewState()
	err := runExecErr(t, L, proto, nil, 1)
	wantIllegal(t, err, 3, "exceed frame window")
}

func TestForLoopNonNumericStep(t *testing.T) {
	// FORLOOP dispatches on the step register's kind (lvm.c:1793/1806):
	// compiled code always arrives integer-or-float (FORPREP normalizes);
	// a hand-built proto with a boolean step is reported instead of reading
	// garbage like the official release build.
	proto := execProtoK(5, []value.Value{value.Bool(true)},
		bytecode.NewABx(bytecode.OpLoadk, 3, 0),   // R3 = true (step slot)
		bytecode.NewABx(bytecode.OpForloop, 1, 3), // pc=1: A+4 = 5 <= 5, step not a number
	)
	L := runtime.NewState()
	err := runExecErr(t, L, proto, nil, 1)
	wantIllegal(t, err, 1, "OP_FORLOOP step register is not a number")
}

// --- generic for -------------------------------------------------------------

// genForStream builds the probe_c2/c3 shape at A=2 (R2=iterator, R3=state,
// R4=control variable, R5=tbc, R6.. results; the call area R6..R8 above the
// visible registers; sum lives at R1, outside the loop's window). The
// iterator arrives as upvalue 0 (GETUPVAL). TFORPREP Bx=2 lands on
// TFORCALL; TFORLOOP Bx=4 jumps back to the body; the body adds the first
// result (R6, one variable) or the second (R7, two).
func genForStream(k []value.Value, bodyReg int, nresults int) *bytecode.Proto {
	body := bytecode.NewABC(bytecode.OpAdd, 1, 1, bodyReg, 0) // R1 = R1 + R[bodyReg]
	mmbin := bytecode.NewABC(bytecode.OpMmBin, 1, bodyReg, tmsAdd, 0)
	return execProtoK(9, k,
		bytecode.NewABC(bytecode.OpGetupval, 2, 0, 0, 0), // R2 = iterator
		bytecode.NewAsBx(bytecode.OpLoadi, 1, 0),         // R1 = 0 (sum)
		bytecode.NewAsBx(bytecode.OpLoadi, 4, 0),         // R4 = 0 (control variable)
		bytecode.NewABC(bytecode.OpLoadnil, 3, 0, 0, 0),  // R3 = nil (state)
		bytecode.NewABC(bytecode.OpLoadnil, 5, 0, 0, 0),  // R5 = nil (to-be-closed)
		bytecode.NewABx(bytecode.OpTforprep, 2, 2),       // -> TFORCALL (pc+1+2 = 8)
		body,
		mmbin,
		bytecode.NewABC(bytecode.OpTforcall, 2, 0, nresults, 0), // C = visible vars
		bytecode.NewABx(bytecode.OpTforloop, 2, 4),              // -> body (pc+1-4 = 6)
		bytecode.NewABC(bytecode.OpReturn, 1, 2, 0, 0),          // return sum
	)
}

func TestForGenericNativeIterator(t *testing.T) {
	// for v in it, nil, 0 (probe_c2 shape, native iterator): it yields
	// ctrl+1 while ctrl < 3 -> v = 1, 2, 3 -> sum = 6. The first TFORCALL
	// runs before the body (TFORPREP jumps straight to it); TFORLOOP saves
	// the first result into the control variable (lvm.c:1848-1850) and the
	// loop ends when the iterator yields nil.
	it := fnValue(func(L *runtime.State) (int, error) {
		args := L.Args() // [state, control variable]
		ctrl := args[1].Int()
		if ctrl < 3 {
			L.Push(value.Int(ctrl + 1))
			return 1, nil
		}
		return 0, nil // no results -> nil control -> loop ends
	})
	L := runtime.NewState()
	idx := runExec(t, L, genForStream(nil, 6, 1),
		[]*runtime.Upvalue{runtime.NewClosedUpvalue(it)}, 1)
	wantInt(t, L, idx, 6)
}

func TestForGenericZeroResults(t *testing.T) {
	// An iterator that yields nothing on the first call ends the loop
	// before the body ever runs (TFORLOOP sees nil, falls through): sum=0.
	it := fnValue(func(L *runtime.State) (int, error) {
		return 0, nil
	})
	L := runtime.NewState()
	idx := runExec(t, L, genForStream(nil, 6, 1),
		[]*runtime.Upvalue{runtime.NewClosedUpvalue(it)}, 1)
	wantInt(t, L, idx, 0)
}

func TestForGenericTwoVariables(t *testing.T) {
	// probe_c3 shape (k, v): TFORCALL C=2 fills R6 (k) and R7 (v); the
	// body adds R7; TFORLOOP still checks only the FIRST result (R6) for
	// the loop condition (lvm.c:1845). Iterator yields (k+1, (k+1)*10)
	// while k+1 <= 3 -> v = 10, 20, 30 -> sum = 60.
	it := fnValue(func(L *runtime.State) (int, error) {
		args := L.Args()
		k := args[1].Int()
		if k+1 <= 3 {
			L.Push(value.Int(k + 1))        // k
			L.Push(value.Int((k + 1) * 10)) // v
			return 2, nil
		}
		return 0, nil
	})
	L := runtime.NewState()
	idx := runExec(t, L, genForStream(nil, 7, 2),
		[]*runtime.Upvalue{runtime.NewClosedUpvalue(it)}, 1)
	wantInt(t, L, idx, 60)
	// The control variable holds the last k (3); the result slot is nil.
	base := baseOf(idx)
	if got := L.Get(base + 4); got.Int() != 3 {
		t.Errorf("control variable R4 = %v, want 3 (last k)", got)
	}
	if !L.Get(base + 6).IsNil() {
		t.Errorf("result slot R6 = %v, want nil (loop ended)", L.Get(base+6))
	}
}

func TestForGenericLuaIterator(t *testing.T) {
	// The iterator is a Lua closure: TFORCALL goes through runtime.Call ->
	// Precall -> the registered VM seam (wire.go) -> a recursive Execute —
	// the closure+call integration the task names. Iterator body = probe_c2's
	// function verbatim: LTI v,3 / JMP / ADDI v+1 / MMBINI / RETURN1 /
	// RETURN0. v = 1, 2, 3 -> sum = 6.
	inner := makeProto(2, 3, 0,
		bytecode.NewABC(bytecode.OpLti, 1, encSB(3), 0, 0),         // v < 3?
		bytecode.NewSJ(bytecode.OpJmp, 3),                          // -> RETURN0
		bytecode.NewABC(bytecode.OpAddi, 2, 1, encSC(1), 0),        // R2 = v + 1
		bytecode.NewABC(bytecode.OpMmBinI, 1, encSB(1), tmsAdd, 0), // __add
		bytecode.NewABC(bytecode.OpReturn1, 2, 2, 0, 0),            // return R2
		bytecode.NewABC(bytecode.OpReturn0, 0, 1, 0, 0),            // bare return
	)
	it := runtime.WrapFunction(&runtime.Function{
		Closure: &runtime.Closure{Proto: inner},
	})
	L := runtime.NewState()
	idx := runExec(t, L, genForStream(nil, 6, 1),
		[]*runtime.Upvalue{runtime.NewClosedUpvalue(it)}, 1)
	wantInt(t, L, idx, 6)
}

func TestForGenericTbcSlot(t *testing.T) {
	// VM-008 migration of the Phase 4 boundary pin (was
	// TestForGenericTbcBoundary, wantUnimpl "to-be-closed upvalue
	// creation"): OP_TFORPREP creates the to-be-closed upvalue for R[A+3]
	// when it is non-false (lvm.c:1818-1826, luaF_newtbcupval
	// lfunc.c:169-179). At TFORPREP time the fourth value is ALREADY in
	// R[A+3]: the forlist codegen runs the iterator expression with 4
	// results before the prep (official r04 disassembly: "CALL 2 1 5 ; 0 in
	// 4 out" then "TFORPREP 2 3"). false/nil (the normal case — adjust_assign
	// nil-pads the hidden slot whenever the iterator yields fewer than four
	// values) is a no-op (probe t12); a closable registers (probe r04/t09 —
	// closed once at loop exit); anything else raises the non-closable error
	// (probe r05; the compiled-source "(for state)" golden lives in
	// exec_tbc_test.go). The proto jumps TFORPREP straight to RETURN0
	// (Bx=0), so the loop machinery itself is not exercised here —
	// TFORCALL/TFORLOOP have their own tests above.
	tests := []struct {
		name    string
		fourth  value.Value
		closabl bool
		wantErr string // "" = success
		wantReg bool   // a list entry survives the frame
	}{
		{name: "closable registers", closabl: true, wantReg: true},
		{name: "true is non-closable", fourth: value.Bool(true),
			wantErr: "variable '?' got a non-closable value"},
		{name: "nil is skipped", fourth: value.Nil()},
		{name: "false is skipped", fourth: value.Bool(false)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var log []tbcCall
			fourth := tt.fourth
			if tt.closabl {
				fourth = closableVM("x", &log, nil)
			}
			proto := execProtoK(9, []value.Value{fourth},
				bytecode.NewABC(bytecode.OpGetupval, 2, 0, 0, 0), // R2 = iterator
				bytecode.NewAsBx(bytecode.OpLoadi, 1, 0),         // R1 = 0
				bytecode.NewAsBx(bytecode.OpLoadi, 4, 0),         // R4 = 0
				bytecode.NewABC(bytecode.OpLoadnil, 3, 0, 0, 0),  // R3 = nil
				bytecode.NewABx(bytecode.OpLoadk, 5, 0),          // R5 = fourth value (tbc slot)
				bytecode.NewABx(bytecode.OpTforprep, 2, 0),       // pc=5: -> RETURN0
				bytecode.NewABC(bytecode.OpReturn0, 0, 1, 0, 0),
			)
			L := runtime.NewState()
			it := fnValue(func(L *runtime.State) (int, error) { return 0, nil })
			idx := pushClosureWith(t, L, proto, []*runtime.Upvalue{runtime.NewClosedUpvalue(it)})
			ci, err := PrecallLua(L, idx, 1)
			if err != nil {
				t.Fatalf("PrecallLua: %v", err)
			}
			err = Execute(L, ci)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatal("Execute: nil error, want the non-closable failure")
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("error = %q, want substring %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			_, ok := L.TbcHead()
			if ok != tt.wantReg {
				t.Errorf("registered = %v, want %v", ok, tt.wantReg)
			}
			if len(log) != 0 {
				t.Errorf("__close ran %d times, want 0 (RETURN0 does not close)", len(log))
			}
		})
	}
}

func TestForGenericWindowViolation(t *testing.T) {
	// TFORCALL needs R[A]..R[A+6] (forWindow 7: iterator, state, control,
	// tbc + the 3-slot call area). A=2 in a 6-slot frame: TFORPREP (needs
	// 4: 2+4 = 6 <= 6) passes, TFORCALL (2+7 = 9 > 6) reports — the
	// official release build would memcpy past the frame (lua_assert only).
	proto := execProtoK(6, nil,
		bytecode.NewABC(bytecode.OpGetupval, 2, 0, 0, 0), // R2 = iterator
		bytecode.NewAsBx(bytecode.OpLoadi, 1, 0),         // R1 = 0
		bytecode.NewAsBx(bytecode.OpLoadi, 4, 0),         // R4 = 0 (ctrl)
		bytecode.NewABC(bytecode.OpLoadnil, 3, 0, 0, 0),  // R3 = nil
		bytecode.NewABC(bytecode.OpLoadnil, 5, 0, 0, 0),  // R5 = nil (tbc)
		bytecode.NewABx(bytecode.OpTforprep, 2, 1),       // pc=5: -> 7 (TFORCALL)
		bytecode.NewABC(bytecode.OpAdd, 1, 1, 6, 0),      // body (unreachable)
		bytecode.NewABC(bytecode.OpTforcall, 2, 0, 1, 0), // pc=7: 2+7 = 9 > 6
	)
	L := runtime.NewState()
	it := fnValue(func(L *runtime.State) (int, error) { return 0, nil })
	err := runExecErr(t, L, proto, []*runtime.Upvalue{runtime.NewClosedUpvalue(it)}, 1)
	wantIllegal(t, err, 7, "exceed frame window")
}

func TestForGenericCallChainIterator(t *testing.T) {
	// TFORCALL invokes the iterator through runtime.Call (the official
	// Protect(luaD_call), ldo.c:672) — a non-function iterator with __call
	// chains exactly like OP_CALL (tryfuncTM, ldo.c:438): the metamethod
	// receives the iterator value as its FIRST argument, then (state,
	// control). The loop runs two steps (sum 1+2 = 3); the third call
	// yields nothing — the nil control variable ends the loop (lvm.c:1845).
	var gotF, gotState, gotCtrl value.Value
	steps := int64(0)
	itFn := func(L *runtime.State) (int, error) {
		fIdx := L.Ci().Func
		gotF, gotState, gotCtrl = L.Get(fIdx+1), L.Get(fIdx+2), L.Get(fIdx+3)
		if steps < 2 {
			steps++
			L.Push(value.Int(steps))
			return 1, nil
		}
		return 0, nil // no results -> nil control -> loop ends
	}
	tblIt, mtIt := newTable()
	setMTFn(t, mtIt, "__call", itFn)
	L := runtime.NewState()
	idx := runExec(t, L, genForStream(nil, 6, 1),
		[]*runtime.Upvalue{runtime.NewClosedUpvalue(tblIt)}, 1)
	wantInt(t, L, idx, 3) // 1 + 2
	if !value.Equal(gotF, tblIt) || !gotState.IsNil() ||
		!value.Equal(gotCtrl, value.Int(2)) {
		t.Errorf("__call received (%v, %v, %v), want (iterator, nil state, control 2)",
			gotF, gotState, gotCtrl)
	}
}
