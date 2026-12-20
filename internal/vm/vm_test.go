package vm

import (
	"errors"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// VM-001 skeleton tests: frame layout, RETURN frame restoration, and
// instruction boundary checks (docs/TASKS.md VM-001 acceptance: "vm_test.go:
// 帧布局、RETURN、边界检查；经 native 测试函数观测").
//
// Golden discipline: every expected value below was derived by hand from the
// official Lua 5.4.9 sources (citations per case) and the documented stack
// arithmetic of runtime.State (base sentinel at index 0, top = first free
// slot), then verified against the actual output. The official release build
// performs no operand checks (lua_assert only), so the boundary expectations
// pin golua54's own documented policy: explicit "illegal instruction"-class
// Go errors, never out-of-bounds access, never a panic (CLAUDE.md §6:
// unimplemented features fail loudly; ADR-0008: internal-invariant panics
// are converted at protection boundaries).
//
// Hand-built protos isolate the skeleton from the compiler (opcode execution
// tests arrive with VM-002/VM-003; the end-to-end harness with VM-005).
// The native-observation test (TestExecuteFromNative) drives the official
// ccall composition (precall -> execute -> poscall) from a native function's
// frame and observes the Lua frame's result through the runtime state.

// --- fixtures ---------------------------------------------------------------

// makeProto builds a hand-crafted prototype (official Prototype, lobject.h:
// 550-573). Only the fields the VM-001 skeleton reads are set: NumParams
// (nil-padding count), MaxStacksize (frame size), IsVararg (layout doc),
// Code (dispatch). LineInfo stays empty: LineAt reports -1 (no decoration).
func makeProto(numParams, maxStack, isVararg int, code ...bytecode.Instruction) *bytecode.Proto {
	return &bytecode.Proto{
		NumParams:    numParams,
		IsVararg:     isVararg,
		MaxStacksize: maxStack,
		Code:         code,
	}
}

// pushClosure pushes a Lua closure wrapping proto (official LClosure value,
// lobject.h) and returns its stack index.
func pushClosure(t *testing.T, L *runtime.State, proto *bytecode.Proto) int {
	t.Helper()
	fn := runtime.WrapFunction(&runtime.Function{Closure: &runtime.Closure{Proto: proto}})
	if err := L.Push(fn); err != nil {
		t.Fatalf("push closure: %v", err)
	}
	return L.Top() - 1
}

// fakeProto is a test ProtoInfo that is not a *bytecode.Proto (the contract
// violation fixture for Execute/PrecallLua; mirrors the runtime test fixture).
type fakeProto struct {
	src  string
	line int
}

func (p *fakeProto) Source() string    { return p.src }
func (p *fakeProto) SourceNil() bool   { return false }
func (p *fakeProto) LineAt(pc int) int { return p.line }

// STD-009 ProtoInfo extensions: the contract-violation fixtures never arm
// hooks, so the introspection answers are inert defaults.
func (p *fakeProto) SizeCode() int                   { return 1 }
func (p *fakeProto) ParamCount() int                 { return 0 }
func (p *fakeProto) HasVararg() bool                 { return false }
func (p *fakeProto) NumUpvalues() int                { return 0 }
func (p *fakeProto) UpvalueName(n int) string        { return "" }
func (p *fakeProto) FirstLineDefined() int           { return 0 }
func (p *fakeProto) LastLineDefined() int            { return 0 }
func (p *fakeProto) LocalVars() []runtime.LocVarInfo { return nil }

// assertPanic verifies f panics (ADR-0008 case (a): programming errors).
func assertPanic(t *testing.T, what string, f func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Errorf("%s: want panic, got none", what)
		}
	}()
	f()
}

func wantInt(t *testing.T, L *runtime.State, idx int, want int64) {
	t.Helper()
	v := L.Get(idx)
	if v.Kind() != value.KindInt || v.Int() != want {
		t.Errorf("stack[%d] = %v (%v), want int %d", idx, v, v.Kind(), want)
	}
}

func wantNilValue(t *testing.T, L *runtime.State, idx int) {
	t.Helper()
	if v := L.Get(idx); !v.IsNil() {
		t.Errorf("stack[%d] = %v (%v), want nil", idx, v, v.Kind())
	}
}

func wantIllegal(t *testing.T, err error, wantPc int, reasonSubstr string) {
	t.Helper()
	var ill *ErrIllegalInstruction
	if !errors.As(err, &ill) {
		t.Fatalf("err = %v (%T), want *ErrIllegalInstruction", err, err)
	}
	if ill.Pc != wantPc {
		t.Errorf("illegal pc = %d, want %d", ill.Pc, wantPc)
	}
	if !strings.Contains(ill.Reason, reasonSubstr) {
		t.Errorf("illegal reason = %q, want substring %q", ill.Reason, reasonSubstr)
	}
	var luaErr *runtime.Error
	if errors.As(err, &luaErr) {
		t.Error("illegal instruction must be a Go-level error, not a Lua error value")
	}
}

// --- frame layout: PrecallLua (official luaD_precall LUA_VLCL branch,
// ldo.c:624-637: narg = top - func - 1; checkstackGCp(fsize); prepCallInfo
// (ldo.c:528) with top = func+1+fsize, mask 0 (isLua); savedpc = p->code;
// nil-pad missing fixed params; extra (vararg) args stay above them.)

func TestPrecallLuaFrameLayout(t *testing.T) {
	t.Run("nil-pads missing fixed params", func(t *testing.T) {
		// numparams=2, fsize=4, zero actual args: padding raises top to
		// func+1+2; the frame window [func+1, func+5) is recorded in ci.Top.
		L := runtime.NewState() // sentinel: stack[0]=nil, top=1, frames=[base], ci=0
		proto := makeProto(2, 4, 0, bytecode.NewABC(bytecode.OpReturn, 0, 1, 0, 0))
		idx := pushClosure(t, L, proto) // idx=1, top=2
		ci, err := PrecallLua(L, idx, 1)
		if err != nil {
			t.Fatalf("PrecallLua: %v", err)
		}
		// Frame identity and chain (prepCallInfo + PushFrame).
		if ci.Func != idx {
			t.Errorf("ci.Func = %d, want %d", ci.Func, idx)
		}
		if want := idx + 1 + 4; ci.Top != want {
			t.Errorf("ci.Top = %d, want %d (func+1+maxstacksize)", ci.Top, want)
		}
		if ci.Nresults != 1 {
			t.Errorf("ci.Nresults = %d, want 1", ci.Nresults)
		}
		if ci.SavedPc != 0 {
			t.Errorf("ci.SavedPc = %d, want 0 (savedpc = p->code start)", ci.SavedPc)
		}
		if !ci.IsLua() || ci.IsC() {
			t.Error("prepared frame must be a Lua frame (official mask 0)")
		}
		if ci.Prev != 0 {
			t.Errorf("ci.Prev = %d, want 0 (base sentinel)", ci.Prev)
		}
		if L.Ci() != ci {
			t.Error("L.Ci() must be the prepared frame")
		}
		if L.FrameCount() != 2 {
			t.Errorf("FrameCount = %d, want 2", L.FrameCount())
		}
		// Nil-padding: both missing params are nil, top = func+1+2.
		if got := L.Top(); got != idx+1+2 {
			t.Errorf("top = %d, want %d", got, idx+3)
		}
		wantNilValue(t, L, idx+1)
		wantNilValue(t, L, idx+2)
		// Frame isolation: the caller's region below func is untouched.
		wantNilValue(t, L, 0) // sentinel func slot
	})

	t.Run("keeps actual args; vararg extras stay above fixed params", func(t *testing.T) {
		// Vararg layout contract (verified against ldo.c:624-637 + ltm.c:
		// 238-255): precall does NOT move or record extra args; they sit at
		// [func+1+nfix, top) until OP_VARARGPREP runs luaT_adjustvarargs
		// (VM-003). NextraArgs stays 0 through precall.
		L := runtime.NewState()
		proto := makeProto(1, 3, 1, bytecode.NewABC(bytecode.OpReturn, 0, 1, 0, 0))
		idx := pushClosure(t, L, proto) // idx=1, top=2
		for _, v := range []int64{10, 20, 30} {
			if err := L.Push(value.Int(v)); err != nil {
				t.Fatal(err)
			}
		} // narg=3, top=5
		ci, err := PrecallLua(L, idx, runtime.MultRet)
		if err != nil {
			t.Fatalf("PrecallLua: %v", err)
		}
		if got := L.Top(); got != 5 {
			t.Errorf("top = %d, want 5 (no padding: narg >= nfixparams)", got)
		}
		wantInt(t, L, idx+1, 10) // fixed param
		wantInt(t, L, idx+2, 20) // extra arg 1
		wantInt(t, L, idx+3, 30) // extra arg 2
		if ci.NextraArgs != 0 {
			t.Errorf("NextraArgs = %d, want 0 (adjustvarargs runs at VARARGPREP, VM-003)", ci.NextraArgs)
		}
		if ci.Nresults != runtime.MultRet {
			t.Errorf("ci.Nresults = %d, want MultRet", ci.Nresults)
		}
		if want := idx + 1 + 3; ci.Top != want {
			t.Errorf("ci.Top = %d, want %d", ci.Top, want)
		}
	})

	t.Run("nresults zero is recorded", func(t *testing.T) {
		L := runtime.NewState()
		proto := makeProto(0, 1, 0)
		idx := pushClosure(t, L, proto)
		ci, err := PrecallLua(L, idx, 0)
		if err != nil {
			t.Fatalf("PrecallLua: %v", err)
		}
		if ci.Nresults != 0 {
			t.Errorf("ci.Nresults = %d, want 0", ci.Nresults)
		}
	})

	t.Run("stack overflow boundary", func(t *testing.T) {
		// Official checkstackGCp(L, fsize, func) (ldo.c:629) -> growStack
		// beyond MaxStack moves to ErrorStackSize and raises "stack
		// overflow" (state.go growStack; bare message: the current frame is
		// the C base sentinel, ldebug.c:856 isLua rule). No frame leaks.
		L := runtime.NewState()
		proto := makeProto(0, runtime.MaxStack+1, 0)
		idx := pushClosure(t, L, proto)
		var ci *runtime.CallInfo
		err := L.Pcall(func() error {
			var e error
			ci, e = PrecallLua(L, idx, 0)
			return e
		})
		var luaErr *runtime.Error
		if !errors.As(err, &luaErr) {
			t.Fatalf("err = %v (%T), want *runtime.Error (stack overflow)", err, err)
		}
		if got := luaErr.Error(); got != "stack overflow" {
			t.Errorf("message = %q, want %q", got, "stack overflow")
		}
		if ci != nil {
			t.Errorf("frame leaked on error: %v", ci)
		}
		if L.FrameCount() != 1 {
			t.Errorf("FrameCount = %d, want 1 (no frame pushed)", L.FrameCount())
		}
	})

	t.Run("contract violations panic at the boundary", func(t *testing.T) {
		// PrecallLua's contract: funcIdx holds a Lua closure with a
		// *bytecode.Proto (official LClosure always carries ->p; the switch
		// in luaD_precall dispatched before the LUA_VLCL case). Violations
		// are programming errors (ADR-0008 case (a)): panic, converted to a
		// Lua error at the protection boundary — never a silent wrong frame.
		cases := []struct {
			name string
			fn   func(t *testing.T, L *runtime.State) int
		}{
			{"non-function value", func(t *testing.T, L *runtime.State) int {
				if err := L.Push(value.Int(1)); err != nil {
					t.Fatal(err)
				}
				return L.Top() - 1
			}},
			{"function without closure payload", func(t *testing.T, L *runtime.State) int {
				if err := L.Push(runtime.WrapFunction(&runtime.Function{})); err != nil {
					t.Fatal(err)
				}
				return L.Top() - 1
			}},
			{"proto is not *bytecode.Proto", func(t *testing.T, L *runtime.State) int {
				fn := runtime.WrapFunction(&runtime.Function{
					Closure: &runtime.Closure{Proto: &fakeProto{src: "=x", line: 1}},
				})
				if err := L.Push(fn); err != nil {
					t.Fatal(err)
				}
				return L.Top() - 1
			}},
		}
		for _, cs := range cases {
			t.Run(cs.name, func(t *testing.T) {
				L := runtime.NewState()
				idx := cs.fn(t, L)
				err := L.Pcall(func() error {
					_, e := PrecallLua(L, idx, 0)
					return e
				})
				var luaErr *runtime.Error
				if !errors.As(err, &luaErr) {
					t.Fatalf("err = %v (%T), want boundary-converted *runtime.Error", err, err)
				}
				if !strings.Contains(luaErr.Error(), "internal error") {
					t.Errorf("message = %q, want it to contain %q", luaErr.Error(), "internal error")
				}
			})
		}
	})
}

// --- RETURN family frame restoration (official OP_RETURN/RETURN0/RETURN1,
// lvm.c:1724-1791: ra = RA(i); n = B-1 (B=0 -> top-ra); savepc; k=1 closes
// open upvalues (Phase 5); C!=0 -> func -= nextraargs+C (vararg restore);
// top = ra+n (RAW set — results live above top; no nil-fill); luaD_poscall.
// RETURN0/RETURN1 route through the same poscall shape: their official
// inlined fast paths (lvm.c:1746-1783) are exactly moveresults
// (ldo.c:459-504) — see the execReturn doc for the equivalence argument.)

func TestExecuteReturn(t *testing.T) {
	t.Run("no results (B=1): poscall nils the slot for a 1-result caller", func(t *testing.T) {
		// moveresults wanted=1, nres=0 (ldo.c:459-504): set nil at res,
		// top = res+1. The frame pops back to the caller.
		L := runtime.NewState()
		proto := makeProto(0, 1, 0, bytecode.NewABC(bytecode.OpReturn, 0, 1, 0, 0))
		idx := pushClosure(t, L, proto)
		ci, err := PrecallLua(L, idx, 1)
		if err != nil {
			t.Fatal(err)
		}
		if err := Execute(L, ci); err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if L.FrameCount() != 1 || !L.Ci().IsC() {
			t.Errorf("frames = %d, ci.IsC = %v; want the frame popped back to the sentinel",
				L.FrameCount(), L.Ci().IsC())
		}
		wantNilValue(t, L, idx) // func slot nilled (no result produced)
		if got := L.Top(); got != idx+1 {
			t.Errorf("top = %d, want %d", got, idx+1)
		}
	})

	t.Run("one result (B=2) lands on the function slot", func(t *testing.T) {
		// R0 = 42 is written before Execute (simulating a preceding
		// computation; LOADI execution arrives with VM-002). RETURN A=0
		// B=2 C=0: n=1; top = ra+1 RAW (slot keeps 42 — SetTop's nil-fill
		// would erase it); poscall moves it to the func slot.
		L := runtime.NewState()
		proto := makeProto(0, 2, 0, bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		idx := pushClosure(t, L, proto) // idx=1, top=2, base=2
		L.Set(baseOf(idx), value.Int(42))
		ci, err := PrecallLua(L, idx, 1)
		if err != nil {
			t.Fatal(err)
		}
		if err := Execute(L, ci); err != nil {
			t.Fatalf("Execute: %v", err)
		}
		wantInt(t, L, idx, 42)
		if got := L.Top(); got != idx+1 {
			t.Errorf("top = %d, want %d", got, idx+1)
		}
		if L.FrameCount() != 1 {
			t.Errorf("FrameCount = %d, want 1", L.FrameCount())
		}
	})

	t.Run("B=0 takes all available results", func(t *testing.T) {
		// B=0 -> n = top - ra (lvm.c:1730-1731). Fixture: top raised to
		// ra+2 with values at R0/R1; nresults=MultRet keeps both.
		L := runtime.NewState()
		proto := makeProto(0, 3, 0, bytecode.NewABC(bytecode.OpReturn, 0, 0, 0, 0))
		idx := pushClosure(t, L, proto) // idx=1, top=2
		if err := L.SetTop(idx + 3); err != nil {
			t.Fatal(err)
		} // top=4 (nil-filled), then values:
		L.Set(baseOf(idx), value.Int(7))
		L.Set(baseOf(idx)+1, value.Int(8))
		ci, err := PrecallLua(L, idx, runtime.MultRet)
		if err != nil {
			t.Fatal(err)
		}
		if err := Execute(L, ci); err != nil {
			t.Fatalf("Execute: %v", err)
		}
		wantInt(t, L, idx, 7)
		wantInt(t, L, idx+1, 8)
		if got := L.Top(); got != idx+2 {
			t.Errorf("top = %d, want %d", got, idx+2)
		}
		if L.FrameCount() != 1 {
			t.Errorf("FrameCount = %d, want 1", L.FrameCount())
		}
	})

	t.Run("nresults=0 discards results", func(t *testing.T) {
		// moveresults wanted=0 (command-style call): top = res, values
		// discarded (ldo.c:470-472).
		L := runtime.NewState()
		proto := makeProto(0, 2, 0, bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		idx := pushClosure(t, L, proto)
		L.Set(baseOf(idx), value.Int(42))
		ci, err := PrecallLua(L, idx, 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := Execute(L, ci); err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if got := L.Top(); got != idx {
			t.Errorf("top = %d, want %d (results discarded)", got, idx)
		}
		if L.FrameCount() != 1 {
			t.Errorf("FrameCount = %d, want 1", L.FrameCount())
		}
	})

	t.Run("short results are nil-padded to nresults", func(t *testing.T) {
		// moveresults generic case (ldo.c:487-501): nres=1 < wanted=2 ->
		// copy the one result, nil-pad the second, top = res+wanted.
		L := runtime.NewState()
		proto := makeProto(0, 2, 0, bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		idx := pushClosure(t, L, proto)
		L.Set(baseOf(idx), value.Int(42))
		ci, err := PrecallLua(L, idx, 2)
		if err != nil {
			t.Fatal(err)
		}
		if err := Execute(L, ci); err != nil {
			t.Fatalf("Execute: %v", err)
		}
		wantInt(t, L, idx, 42)
		wantNilValue(t, L, idx+1)
		if got := L.Top(); got != idx+2 {
			t.Errorf("top = %d, want %d", got, idx+2)
		}
	})

	t.Run("k=1 closes open upvalues at or above base", func(t *testing.T) {
		// Official k=1 (lvm.c:1731-1737, VM-003): save nres for yield
		// (Phase 6 — not replicated), lift top to ci->top (no observable
		// effect yet: no __close methods exist in Phase 4), then
		// luaF_close(L, base, CLOSEKTOP, 1) — without to-be-closed
		// variables that is exactly luaF_closeupval: open upvalues at or
		// above base move their slot value into the UpVal and leave the
		// open list (runtime.CloseUpvalues, lfunc.c:193-207).
		L := runtime.NewState()
		proto := makeProto(0, 1, 0, bytecode.NewABC(bytecode.OpReturn, 0, 1, 0, 1))
		idx := pushClosure(t, L, proto)
		base := baseOf(idx)
		L.Set(base, value.Int(42))
		uv := L.FindUpvalue(base) // open upvalue capturing R[0]
		ci, err := PrecallLua(L, idx, 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := Execute(L, ci); err != nil {
			t.Fatalf("Execute: %v", err) // k=1 is implemented (VM-003)
		}
		if got := L.OpenUpvalues(); got != 0 {
			t.Errorf("OpenUpvalues = %d, want 0 (k=1 closed the upvalue)", got)
		}
		if uv.Value.Int() != 42 {
			t.Errorf("closed upvalue Value = %v, want 42 (moved out of the slot)", uv.Value)
		}
		if got := L.Get(base); got.Int() != 42 {
			t.Errorf("slot = %v, want 42 (close does not erase the slot)", got)
		}
		// The frame returned normally: poscall with 0 results (B=1 -> n=0).
		if got := L.Top(); got != idx {
			t.Errorf("top = %d, want %d", got, idx)
		}
		if got := L.FrameCount(); got != 1 {
			t.Errorf("FrameCount = %d, want 1", got)
		}
	})

	t.Run("vararg C!=0 restores func over the vararg region", func(t *testing.T) {
		// Full vararg geometry, derived from the official sources:
		//   call f(100, 200, 300), f = function f(a, ...) return a end
		//   (numparams=1, is_vararg, C = numparams+1 = 2 on every RETURN).
		// precall (ldo.c:623-636): func@idx, args at idx+1..idx+3, top=idx+4,
		// ci.Top = idx+1+fsize (extras legitimately sit above ci.Top until
		// adjustvarargs — the official assert only checks stack_last).
		// OP_VARARGPREP -> luaT_adjustvarargs (ltm.c:238-255, lvm.c:1890):
		//   actual=3, nextra=2; copies func + the 1 fixed param to
		//   [old top, old top+1+nfix) = the new func slot and new R[0];
		//   nils the originals (C-GC bookkeeping only — Go GC traces the
		//   whole stack slice, so the fixture skips the nil-ing);
		//   ci.Func += actual+1; ci.Top += actual+1; nextraargs = nextra.
		// RETURN C=2 (lvm.c:1739-1740): ci.Func -= nextraargs+C = 4 ->
		// restored to the ORIGINAL func slot; poscall lands the result there.
		L := runtime.NewState()
		// NewABC(op, a, b, c, k): RETURN A=0 B=2 C=2(=numparams+1) k=0.
		proto := makeProto(1, 2, 1, bytecode.NewABC(bytecode.OpReturn, 0, 2, 2, 0))
		idx := pushClosure(t, L, proto) // idx=1, top=2
		for _, v := range []int64{100, 200, 300} {
			if err := L.Push(value.Int(v)); err != nil {
				t.Fatal(err)
			}
		} // narg=3, top=5
		ci, err := PrecallLua(L, idx, 1)
		if err != nil {
			t.Fatal(err)
		}
		// Fixture: apply luaT_adjustvarargs' stack geometry (as executed by
		// OP_VARARGPREP — VM-003 implements the instruction itself).
		actual := L.Top() - idx - 1 // 3
		newFunc := idx + actual + 1 // 5
		fnVal := L.Get(idx)
		L.Set(newFunc, fnVal)          // func copy -> new func slot
		L.Set(newFunc+1, L.Get(idx+1)) // param copy -> new base+0 (R0 = 100)
		ci.Func = newFunc
		ci.Top += actual + 1
		ci.NextraArgs = actual - proto.NumParams // 2
		if err := L.SetTopUnfilled(newFunc + proto.NumParams + 1); err != nil {
			t.Fatal(err)
		} // official top.p advanced by the 1+nfix copies

		if err := Execute(L, ci); err != nil {
			t.Fatalf("Execute: %v", err)
		}
		// The result (R0 = 100) landed on the ORIGINAL func slot.
		wantInt(t, L, idx, 100)
		if got := L.Top(); got != idx+1 {
			t.Errorf("top = %d, want %d", got, idx+1)
		}
		if L.FrameCount() != 1 {
			t.Errorf("FrameCount = %d, want 1", L.FrameCount())
		}
		// The vararg region below the restored func slot is untouched.
		wantInt(t, L, idx+2, 200)
		wantInt(t, L, idx+3, 300)
	})

	t.Run("RETURN0: bare return nil-fills the requested results", func(t *testing.T) {
		// Official OP_RETURN0 fast path (lvm.c:1746-1762; no return hook
		// exists yet, so the hookmask branch is unreachable): pop the
		// frame, top = base-1 = ci->func, then nil-fill ci->nresults
		// slots. Encoding follows luaK_ret (lcode.c:208-216): B = nret+1
		// = 1, A is padding (the official reads A only on the hookmask
		// path). moveResults reproduces every wanted branch: 0 -> top =
		// func; 1 -> one nil; 2 -> two nils; MultRet -> the official
		// 'nres > 0' loop never runs (LUA_MULTRET is negative), top =
		// func. Nothing is written when nresults = 0: the function value
		// itself survives at the func slot.
		for _, tc := range []struct {
			name     string
			nresults int
			wantTop  int
		}{
			{"nresults=0 discards (top=func)", 0, 0},
			{"nresults=1 nils the slot", 1, 1},
			{"nresults=2 nil-fills both", 2, 2},
			{"MultRet takes nothing", runtime.MultRet, 0},
		} {
			t.Run(tc.name, func(t *testing.T) {
				L := runtime.NewState()
				proto := makeProto(0, 1, 0, bytecode.NewABC(bytecode.OpReturn0, 0, 1, 0, 0))
				idx := pushClosure(t, L, proto)
				ci, err := PrecallLua(L, idx, tc.nresults)
				if err != nil {
					t.Fatal(err)
				}
				if err := Execute(L, ci); err != nil {
					t.Fatalf("Execute: %v", err)
				}
				if got := L.Top(); got != idx+tc.wantTop {
					t.Errorf("top = %d, want %d", got, idx+tc.wantTop)
				}
				if L.FrameCount() != 1 {
					t.Errorf("FrameCount = %d, want 1", L.FrameCount())
				}
				for i := 0; i < tc.wantTop; i++ {
					wantNilValue(t, L, idx+i)
				}
				if tc.wantTop == 0 {
					if _, ok := runtime.AsFunction(L.Get(idx)); !ok {
						t.Errorf("stack[%d] = %v, want the untouched closure", idx, L.Get(idx))
					}
				}
			})
		}
	})

	t.Run("RETURN1: single result moves to the func slot", func(t *testing.T) {
		// Official OP_RETURN1 fast path (lvm.c:1763-1783): nres =
		// ci->nresults; pop the frame; nres == 0 -> top = base-1 (discard,
		// nothing written); else setobjs2s(base-1, ra) + top = base +
		// nil-pad up to nres. Encoding follows luaK_ret: B = nret+1 = 2,
		// A = the value register. MultRet: the official 'nres > 1' pad
		// loop never runs -> the single result at top = func+1.
		for _, tc := range []struct {
			name     string
			nresults int
			wantTop  int
			wantNils int // nil-padded slots after the result
			discard  bool
		}{
			{"nresults=0 discards R[A]", 0, 0, 0, true},
			{"nresults=1 lands on the func slot", 1, 1, 0, false},
			{"nresults=3 nil-pads after the result", 3, 3, 2, false},
			{"MultRet keeps the single result", runtime.MultRet, 1, 0, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				L := runtime.NewState()
				proto := makeProto(0, 2, 0, bytecode.NewABC(bytecode.OpReturn1, 0, 2, 0, 0))
				idx := pushClosure(t, L, proto) // idx=1, top=2, base=2
				L.Set(baseOf(idx), value.Int(42))
				ci, err := PrecallLua(L, idx, tc.nresults)
				if err != nil {
					t.Fatal(err)
				}
				if err := Execute(L, ci); err != nil {
					t.Fatalf("Execute: %v", err)
				}
				if got := L.Top(); got != idx+tc.wantTop {
					t.Errorf("top = %d, want %d", got, idx+tc.wantTop)
				}
				if L.FrameCount() != 1 {
					t.Errorf("FrameCount = %d, want 1", L.FrameCount())
				}
				if tc.discard {
					if _, ok := runtime.AsFunction(L.Get(idx)); !ok {
						t.Errorf("stack[%d] = %v, want the untouched closure", idx, L.Get(idx))
					}
					return
				}
				wantInt(t, L, idx, 42)
				for i := 1; i <= tc.wantNils; i++ {
					wantNilValue(t, L, idx+i)
				}
			})
		}
	})

	t.Run("malformed opcode code word reports the boundary", func(t *testing.T) {
		// VM-001 executed RETURN only; every other opcode failed loudly
		// (CLAUDE.md §6), naming the opcode. VM-002..VM-008 implemented the
		// remaining families — including OP_TBC (VM-008) — completing the
		// official enum, so the default branch now only sees a MALFORMED
		// code word: a value outside [0, NumOpcodes). The fixture uses the
		// 7-bit maximum (encodable in the instruction's opcode field, out
		// of enum range); the classification follows the package boundary
		// policy — structural violations are *ErrIllegalInstruction, and
		// OpCode.String() panics out of range, so the message is numeric.
		L := runtime.NewState()
		proto := makeProto(0, 1, 0, bytecode.NewABC(bytecode.OpCode(127), 0, 0, 0, 0))
		idx := pushClosure(t, L, proto)
		ci, err := PrecallLua(L, idx, 0)
		if err != nil {
			t.Fatal(err)
		}
		err = Execute(L, ci)
		wantIllegal(t, err, 0, "outside the official enum")
	})
}

// baseOf is the register-window base of a frame whose function slot is at
// funcIdx (official base = ci->func.p + 1, lvm.c:1174).
func baseOf(funcIdx int) int { return funcIdx + 1 }

// --- instruction boundary checks (golua54 policy: pc range and register
// operands are validated; violations produce *ErrIllegalInstruction — a
// Go-level error, never an out-of-bounds access, never a panic. The official
// release build has no such checks (lua_assert only), and no official
// message exists to mirror; Phase 9's bytecode loader will formalize this
// class for untrusted input.)

func TestExecuteBoundaries(t *testing.T) {
	retOne := bytecode.NewABC(bytecode.OpReturn, 0, 1, 0, 0)

	t.Run("empty code: initial pc out of range", func(t *testing.T) {
		L := runtime.NewState()
		proto := makeProto(0, 1, 0) // no instructions at all
		idx := pushClosure(t, L, proto)
		ci, err := PrecallLua(L, idx, 0)
		if err != nil {
			t.Fatal(err)
		}
		err = L.Pcall(func() error { return Execute(L, ci) })
		wantIllegal(t, err, 0, "pc outside code range")
	})

	t.Run("SavedPc out of range", func(t *testing.T) {
		for _, bad := range []int{9, -1} {
			L := runtime.NewState()
			proto := makeProto(0, 1, 0, retOne)
			idx := pushClosure(t, L, proto)
			ci, err := PrecallLua(L, idx, 0)
			if err != nil {
				t.Fatal(err)
			}
			ci.SavedPc = bad // fixture: corrupted frame state
			err = Execute(L, ci)
			wantIllegal(t, err, bad, "pc outside code range")
		}
	})

	t.Run("register A outside the frame window", func(t *testing.T) {
		// fsize=2: valid register indices are [0,2); A=5 violates the
		// window (official RA(i) = base + GETARG_A(i), lvm.c:1174 — the
		// release build trusts the compiler; golua54 validates).
		L := runtime.NewState()
		proto := makeProto(0, 2, 0, bytecode.NewABC(bytecode.OpReturn, 5, 1, 0, 0))
		idx := pushClosure(t, L, proto)
		ci, err := PrecallLua(L, idx, 0)
		if err != nil {
			t.Fatal(err)
		}
		err = Execute(L, ci)
		wantIllegal(t, err, 0, "A=5")
	})

	t.Run("B=0 with ra above top: negative result count", func(t *testing.T) {
		// n = top - ra (lvm.c:1731) would go negative — malformed frame
		// geometry; the official release would misbehave, golua54 reports.
		L := runtime.NewState()
		proto := makeProto(0, 2, 0, bytecode.NewABC(bytecode.OpReturn, 1, 0, 0, 0))
		idx := pushClosure(t, L, proto) // no args: top = base, A=1 -> ra = base+1 > top
		ci, err := PrecallLua(L, idx, 0)
		if err != nil {
			t.Fatal(err)
		}
		err = Execute(L, ci)
		wantIllegal(t, err, 0, "negative")
	})

	t.Run("no panic escapes a protection boundary", func(t *testing.T) {
		// Every malformed input above must surface as a Go-level error
		// through Pcall — a panic would be converted to "internal error:"
		// (pcall.go protectedRun), which this asserts against.
		malformed := []*bytecode.Proto{
			makeProto(0, 1, 0), // empty code
			makeProto(0, 2, 0, bytecode.NewABC(bytecode.OpReturn, 5, 1, 0, 0)),   // A out of range
			makeProto(0, 2, 0, bytecode.NewABC(bytecode.OpReturn, 1, 0, 0, 0)),   // n < 0
			makeProto(0, 1, 0, bytecode.NewABC(bytecode.OpGetupval, 1, 0, 0, 0)), // register A=1 outside the 1-slot window
		}
		for i, proto := range malformed {
			L := runtime.NewState()
			// The whole call (push, precall, execute) runs inside the
			// boundary, as the official does: luaD_pcall restores ci and
			// closes the stack back to old_top on error (ldo.c:976-995),
			// unwinding everything the failed call pushed.
			err := L.Pcall(func() error {
				fn := runtime.WrapFunction(&runtime.Function{Closure: &runtime.Closure{Proto: proto}})
				if err := L.Push(fn); err != nil {
					return err
				}
				ci, e := PrecallLua(L, L.Top()-1, 0)
				if e != nil {
					return e
				}
				return Execute(L, ci)
			})
			var ill *ErrIllegalInstruction
			var unimpl *runtime.ErrUnimplemented
			var luaErr *runtime.Error
			switch {
			case errors.As(err, &ill):
				// expected: boundary-checked error
			case errors.As(err, &unimpl):
				// expected: explicit opcode boundary
			default:
				t.Errorf("case %d: err = %v (%T), want *ErrIllegalInstruction or *ErrUnimplemented", i, err, err)
			}
			if errors.As(err, &luaErr) {
				t.Errorf("case %d: panic leaked as Lua error: %v", i, luaErr)
			}
			// The boundary unwound the failed call completely.
			if L.FrameCount() != 1 {
				t.Errorf("case %d: FrameCount = %d, want 1 (boundary unwound)", i, L.FrameCount())
			}
			if got := L.Top(); got != 1 {
				t.Errorf("case %d: top = %d, want 1 (boundary restored old_top)", i, got)
			}
		}
	})
}

// TestErrIllegalInstructionMessage pins the golua54 diagnostic format: no
// official message exists to mirror (the release build checks nothing —
// lua_assert only), so errors.go documents the policy and this pins the
// rendering (Pc + Reason).
func TestErrIllegalInstructionMessage(t *testing.T) {
	e := &ErrIllegalInstruction{Pc: 3, Reason: "register A=5 outside frame window [0,2)"}
	want := "vm: illegal instruction at pc 3: register A=5 outside frame window [0,2)"
	if got := e.Error(); got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}

// --- entry invariants (ADR-0008 case (a): programming errors panic and are
// converted at protection boundaries; official luaV_execute assumes ci is
// the current Lua frame — ccall only calls it for prepared Lua closures,
// ldo.c:661-664.)

func TestExecuteEntryInvariants(t *testing.T) {
	t.Run("frame is not current", func(t *testing.T) {
		L := runtime.NewState()
		proto := makeProto(0, 1, 0, bytecode.NewABC(bytecode.OpReturn, 0, 1, 0, 0))
		idx := pushClosure(t, L, proto)
		ci, err := PrecallLua(L, idx, 0)
		if err != nil {
			t.Fatal(err)
		}
		L.PopFrameTo(0) // pop it: no longer the current frame
		assertPanic(t, "Execute on a non-current frame", func() { Execute(L, ci) })
	})

	t.Run("frame holds no Lua closure", func(t *testing.T) {
		L := runtime.NewState()
		if err := L.Push(value.Int(7)); err != nil {
			t.Fatal(err)
		}
		numIdx := L.Top() - 1
		ci := &runtime.CallInfo{Func: numIdx}
		L.PushFrame(ci)
		assertPanic(t, "Execute on a non-closure frame", func() { Execute(L, ci) })
	})

	t.Run("proto is not *bytecode.Proto", func(t *testing.T) {
		L := runtime.NewState()
		fn := runtime.WrapFunction(&runtime.Function{
			Closure: &runtime.Closure{Proto: &fakeProto{src: "=x", line: 1}},
		})
		if err := L.Push(fn); err != nil {
			t.Fatal(err)
		}
		idx := L.Top() - 1
		ci := &runtime.CallInfo{Func: idx, Top: idx + 2, SavedPc: 0}
		L.PushFrame(ci)
		assertPanic(t, "Execute with a non-bytecode proto", func() { Execute(L, ci) })
	})
}

// --- native observation (VM-001 acceptance: "经 native 测试函数观测"): a
// native function drives the official ccall composition — PrecallLua +
// Execute + poscall (ldo.c:654-666) — from inside its own frame, and the
// Lua frame's result is observed through the runtime state. This is the
// composition VM-003's runtime wiring will formalize.

func TestExecuteFromNative(t *testing.T) {
	L := runtime.NewState()
	// function f(a) return a end  ->  RETURN A=0 B=2 C=0, numparams=1.
	proto := makeProto(1, 2, 0, bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
	fnVal := runtime.WrapFunction(&runtime.Function{Closure: &runtime.Closure{Proto: proto}})

	var nativeRan bool
	native := runtime.WrapFunction(&runtime.Function{Native: func(L *runtime.State) (int, error) {
		// Build the Lua frame inside the native frame (the official C
		// context: function value + arguments pushed above, precall on top).
		fnIdx := L.Top()
		if err := L.Push(fnVal); err != nil {
			return 0, err
		}
		if err := L.Push(value.Int(42)); err != nil {
			return 0, err
		}
		ci, err := PrecallLua(L, fnIdx, 1)
		if err != nil {
			return 0, err
		}
		if err := Execute(L, ci); err != nil {
			return 0, err
		}
		// Observe: the Lua frame is gone (poscall popped it: sentinel +
		// native frame remain) and its single result landed on the frame's
		// function slot; the native frame is current again.
		if L.FrameCount() != 2 {
			return 0, &runtime.Error{Value: value.Str("Lua frame not popped")}
		}
		got := L.Get(fnIdx)
		if got.Kind() != value.KindInt || got.Int() != 42 {
			return 0, &runtime.Error{Value: value.Str("native observed a wrong result")}
		}
		if !L.Ci().IsC() {
			return 0, &runtime.Error{Value: value.Str("native frame is not current after the Lua call")}
		}
		nativeRan = true
		return 1, nil // poscall moves the observed result to this frame's slot
	}})
	if err := L.Push(native); err != nil {
		t.Fatal(err)
	}
	nativeIdx := L.Top() - 1
	if err := L.Call(nativeIdx, 1); err != nil {
		t.Fatalf("Call(native): %v", err)
	}
	if !nativeRan {
		t.Fatal("native function did not run")
	}
	// The Lua result propagated out through the native frame's own result.
	wantInt(t, L, nativeIdx, 42)
	if got := L.Top(); got != nativeIdx+1 {
		t.Errorf("top = %d, want %d", got, nativeIdx+1)
	}
	if L.FrameCount() != 1 {
		t.Errorf("FrameCount = %d, want 1", L.FrameCount())
	}
	if got := L.NCCalls(); got != 0 {
		t.Errorf("nCcalls = %d, want 0 (VM execution must not touch the C-call budget)", got)
	}
}
