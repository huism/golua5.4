package vm

import (
	"errors"
	"testing"

	"github.com/huism/golua54/internal/compiler"
	"github.com/huism/golua54/internal/lexer"
	"github.com/huism/golua54/internal/parser"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// COR-002 — end-to-end yield/resume tests (task line docs/TASKS.md
// «Phase 6»: "yield value passing (multi-value/nil/args-back — resume args
// become the yield's return values, y01/y04 pin)").
//
// Every program here is compiled with the real compiler (parser -> lexer ->
// compiler.CompileMain, the exec_error_test.go harness shape) and run
// through runtime.Resume with REAL Lua frames — so the re-entry path
// exercises the registered finishOp seam (luaV_finishOp's call-family arm)
// and the unroll loop across real interrupted instructions, not stubs.
//
// Goldens (official 5.4.9, probes /tmp/cor001 y01-y04 + s01, 2026-12-14;
// each also hand-derived from the cited source):
//   - the worker's k==NULL poscall delivers the resume ARGUMENTS as the
//     yield's return values (ldo.c:833-834 — probes y01/y04: `yield(7)`'s
//     value returns from resume#2);
//   - luaB_yield's nresults is the yield call's argument count
//     (lcorolib.c:110-112: lua_yield(L, lua_gettop(L)));
//   - the iterator runs through the yieldable path (OP_TFORCALL ->
//     luaD_call, lvm.c:1838), so a yield inside it suspends the loop and
//     resume#2 continues it (finishOp's OP_TFORCALL arm, lvm.c:877-883).

// resumeEnv builds an _ENV with the yield native — the luaB_yield mirror
// (lcorolib.c:110-112): nresults = the native's argument count (the
// relative lua_gettop), k = NULL.
func resumeEnv(t *testing.T) *table.Table {
	t.Helper()
	env := table.New()
	yield := runtime.WrapFunction(&runtime.Function{
		Native: func(L *runtime.State) (int, error) {
			return 0, L.Yield(L.GetTop())
		},
	})
	if err := env.Set(value.Str("yield"), yield); err != nil {
		t.Fatal(err)
	}
	return env
}

// compileBody compiles src as the coroutine body (main chunk over env) and
// pushes it onto a fresh coroutine — the resume geometry: body function at
// slot 1, arguments above it (the api_checknelems layout, ldo.c:878).
func compileBody(t *testing.T, chunkName, src string, env *table.Table) (*runtime.State, int) {
	t.Helper()
	block, err := parser.Parse(lexer.NewString(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	main, err := compiler.New(chunkName).CompileMain(block)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if len(main.Upvalues) != 1 || !main.Upvalues[0].InStack || main.Upvalues[0].Idx != 0 {
		t.Fatalf("main chunk upvalue set = %v, want the single _ENV (instack, idx 0)", main.Upvalues)
	}
	envUp := runtime.NewClosedUpvalue(env.Wrap())
	fn := runtime.WrapFunction(&runtime.Function{
		Closure: &runtime.Closure{Proto: main, Upvalues: []*runtime.Upvalue{envUp}},
	})
	co := runtime.NewThread(runtime.NewState())
	if err := co.Push(fn); err != nil {
		t.Fatalf("push body: %v", err)
	}
	return co, co.Top() - 1
}

// resumeWith pushes the resume arguments (the auxresume xmove shape,
// lcorolib.c:44) and resumes; a Go-level error fails the test (these
// programs exercise the happy path only).
func resumeWith(t *testing.T, co *runtime.State, args ...value.Value) (runtime.ThreadStatus, int) {
	t.Helper()
	for _, a := range args {
		if err := co.Push(a); err != nil {
			t.Fatalf("push resume arg: %v", err)
		}
	}
	st, n, err := co.Resume(nil, len(args))
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	return st, n
}

func TestVMYieldResumeValuePassing(t *testing.T) {
	// The core value-passing pin (probes y01/y04): resume#2's argument
	// becomes the yield's return value — the worker's poscall with k==NULL
	// moves the arguments onto the yielding call's result site (ldo.c:833-
	// 834), and the body continues from the interrupted OP_CALL.
	co, _ := compileBody(t, "yr1.lua", "local v = yield(7)\nreturn v", resumeEnv(t))
	st, n := resumeWith(t, co)
	if st != runtime.StatusYield || n != 1 {
		t.Fatalf("resume#1 = (%d, %d), want (StatusYield, 1)", st, n)
	}
	// The yielded value sits above the yielding frame — what COR-006's
	// xmove consumes (auxresume, lcorolib.c:32-53).
	if got := co.GetTop(); got != 1 {
		t.Errorf("gettop at suspension = %d, want 1", got)
	}
	if got := co.Get(co.Top() - 1); got.Int() != 7 {
		t.Errorf("yielded value = %v, want 7", got)
	}
	st, n = resumeWith(t, co, value.Int(99))
	if st != runtime.StatusOK || n != 1 {
		t.Fatalf("resume#2 = (%d, %d), want (StatusOK, 1)", st, n)
	}
	if got := co.Get(co.Top() - 1); got.Int() != 99 {
		t.Errorf("result = %v, want 99 (the resume argument)", got)
	}
}

func TestVMYieldResumeMultiValues(t *testing.T) {
	// yield() with no arguments: nresults = 0 (luaB_yield's relative
	// gettop, lcorolib.c:110-112); resume#2 delivers two values to a
	// two-assignment call site (Nresults = C-1 = 2, moveresults'
	// wanted-count adjustment, ldo.c:459-504).
	co, _ := compileBody(t, "yr2.lua", "local a, b = yield()\nreturn a + b", resumeEnv(t))
	st, n := resumeWith(t, co)
	if st != runtime.StatusYield || n != 0 {
		t.Fatalf("resume#1 = (%d, %d), want (StatusYield, 0)", st, n)
	}
	st, n = resumeWith(t, co, value.Int(10), value.Int(32))
	if st != runtime.StatusOK || n != 1 {
		t.Fatalf("resume#2 = (%d, %d), want (StatusOK, 1)", st, n)
	}
	if got := co.Get(co.Top() - 1); got.Int() != 42 {
		t.Errorf("result = %v, want 42", got)
	}
}

func TestVMYieldMultipleResumes(t *testing.T) {
	// A three-step suspension sequence: each resume#2+ poscalls the
	// arguments as the yield's return values, and the body runs on to the
	// next suspension (the y01 shape without the pcall wrapper — COR-003).
	co, _ := compileBody(t, "yr3.lua",
		"local x = yield(1)\nlocal y = yield(x + 1)\nreturn y", resumeEnv(t))
	st, n := resumeWith(t, co)
	if st != runtime.StatusYield || n != 1 {
		t.Fatalf("resume#1 = (%d, %d), want (StatusYield, 1)", st, n)
	}
	if got := co.Get(co.Top() - 1); got.Int() != 1 {
		t.Errorf("yielded value = %v, want 1", got)
	}
	st, n = resumeWith(t, co, value.Int(5))
	if st != runtime.StatusYield || n != 1 {
		t.Fatalf("resume#2 = (%d, %d), want (StatusYield, 1)", st, n)
	}
	if got := co.Get(co.Top() - 1); got.Int() != 6 {
		t.Errorf("yielded value = %v, want 6 (x+1 = 5+1)", got)
	}
	st, n = resumeWith(t, co, value.Int(10))
	if st != runtime.StatusOK || n != 1 {
		t.Fatalf("resume#3 = (%d, %d), want (StatusOK, 1)", st, n)
	}
	if got := co.Get(co.Top() - 1); got.Int() != 10 {
		t.Errorf("result = %v, want 10", got)
	}
}

func TestVMYieldNestedCalls(t *testing.T) {
	// The unroll loop across two Lua frames (ldo.c:762-773): the yield
	// suspends inside helper; resume#2 poscalls the arguments (yield's
	// return value), finishOp+Execute complete helper's interrupted
	// OP_CALL, helper returns, and the body-frame's interrupted OP_CALL
	// completes the same way — the chain runs to completion in one
	// resume. (Non-tail form on purpose: the tail-call frame rewrite is
	// VM-003 territory; KI-015 pins `return f()` as OP_TCALL.)
	co, _ := compileBody(t, "yr4.lua",
		"local helper = function(n)\nreturn yield(n) * 2\nend\nlocal r = helper(21)\nreturn r",
		resumeEnv(t))
	st, n := resumeWith(t, co)
	if st != runtime.StatusYield || n != 1 {
		t.Fatalf("resume#1 = (%d, %d), want (StatusYield, 1)", st, n)
	}
	if got := co.Get(co.Top() - 1); got.Int() != 21 {
		t.Errorf("yielded value = %v, want 21", got)
	}
	st, n = resumeWith(t, co, value.Int(5))
	if st != runtime.StatusOK || n != 1 {
		t.Fatalf("resume#2 = (%d, %d), want (StatusOK, 1)", st, n)
	}
	if got := co.Get(co.Top() - 1); got.Int() != 10 {
		t.Errorf("result = %v, want 10 (5*2)", got)
	}
	if got := co.FrameCount(); got != 1 {
		t.Errorf("frame count = %d, want 1 (unroll completed the chain)", got)
	}
}

func TestVMFinishOpPcBounds(t *testing.T) {
	// golua54 boundary policy (vm.go header): a resume re-entry pc outside
	// the proto's code range is a Go-level structural diagnostic — never an
	// out-of-bounds access, never a Lua error value. The official reads
	// *(savedpc-1) unchecked in release builds; well-formed frames never
	// violate this (a yield interrupts an EXECUTING instruction). A
	// hand-built frame trips it — the check Phase 9's bytecode loader will
	// formalize for untrusted input.
	co, _ := compileBody(t, "yb1.lua", "return 1", resumeEnv(t))
	ci := &runtime.CallInfo{Func: 1, Top: 1 + runtime.MinStack, SavedPc: 999}
	co.PushFrame(ci)
	err := finishOp(co, ci)
	var illegal *ErrIllegalInstruction
	if err == nil || !errors.As(err, &illegal) {
		t.Fatalf("finishOp err = %v (%T), want *ErrIllegalInstruction", err, err)
	}
	if illegal.Pc != 999 {
		t.Errorf("Pc = %d, want 999", illegal.Pc)
	}
}

func TestVMYieldInMetamethodResume(t *testing.T) {
	// The metamethod yield shape with a NATIVE __index (probe y03's GET
	// family, lvm.c:833-840): resume#1 suspends inside the metamethod — the
	// yield travels the TM call chain (callTMres -> runtime.Call, VM-007)
	// like any other native. resume#2 then COMPLETES the interrupted GET:
	// the worker's poscall delivers the resume arguments as the metamethod
	// call's results (a native is not re-invoked — its frame is popped with
	// the arguments moved onto the result site, Nresults=1 from callTMres's
	// L.Call(funcIdx, 1)), and luaV_finishOp's GET-family arm moves that
	// result into base+A(inst). This is the COR-003 completion that replaced
	// the Phase-4 loud ErrUnimplemented boundary. (The Lua-function __index
	// shape — where the metamethod frame RESUMES and computes its own result
	// — is pinned by finishop_test.go's TestVMFinishOpGetFieldYield, probe
	// t09.)
	env := resumeEnv(t)
	mt := table.New()
	idx := runtime.WrapFunction(&runtime.Function{
		Native: func(L *runtime.State) (int, error) {
			return 0, L.Yield(0)
		},
	})
	if err := mt.Set(value.Str("__index"), idx); err != nil {
		t.Fatal(err)
	}
	tbl := table.New()
	tbl.SetMetatable(mt)
	if err := env.Set(value.Str("t"), tbl.Wrap()); err != nil {
		t.Fatal(err)
	}
	co, _ := compileBody(t, "yr6.lua", "local v = t.x\nreturn v", env)
	st, n := resumeWith(t, co)
	if st != runtime.StatusYield || n != 0 {
		t.Fatalf("resume#1 = (%d, %d), want (StatusYield, 0)", st, n)
	}
	// resume#2: poscall pops the native __index frame, delivering "RET" as
	// its result; unroll reaches the body frame whose interrupted instruction
	// is the GET — finishOp's GET-family arm moves "RET" into v.
	st2, n2 := resumeWith(t, co, value.Str("RET"))
	if st2 != runtime.StatusOK || n2 != 1 {
		t.Fatalf("resume#2 = (%d, %d), want (StatusOK, 1)", st2, n2)
	}
	if got := co.Get(co.Top() - 1); got.Str() != "RET" {
		t.Errorf("result = %v, want RET (the resume argument became the __index result)", got)
	}
}

func TestVMYieldInForIterator(t *testing.T) {
	// A yield inside a generic-for iterator (the official calls iterators
	// through luaD_call — the yieldable path, lvm.c:1838): the loop
	// suspends; resume#2's argument becomes the iterator's next return
	// value (finishOp's OP_TFORCALL arm — the official takes NO action for
	// it, lvm.c:877-883, because its savedpc already points past the
	// call), and the loop continues with that value.
	env := resumeEnv(t)
	calls := 0
	gen := runtime.WrapFunction(&runtime.Function{
		Native: func(L *runtime.State) (int, error) {
			calls++
			if calls == 1 {
				return 0, L.Yield(0) // suspend before the first value
			}
			if err := L.Push(value.Nil()); err != nil {
				return 0, err
			}
			return 1, nil // end the loop
		},
	})
	if err := env.Set(value.Str("gen"), gen); err != nil {
		t.Fatal(err)
	}
	co, _ := compileBody(t, "yr5.lua",
		"local s = 0\nfor v in gen do\ns = s + v\nend\nreturn s", env)
	st, n := resumeWith(t, co)
	if st != runtime.StatusYield || n != 0 {
		t.Fatalf("resume#1 = (%d, %d), want (StatusYield, 0)", st, n)
	}
	st, n = resumeWith(t, co, value.Int(41))
	if st != runtime.StatusOK || n != 1 {
		t.Fatalf("resume#2 = (%d, %d), want (StatusOK, 1)", st, n)
	}
	if got := co.Get(co.Top() - 1); got.Int() != 41 {
		t.Errorf("result = %v, want 41 (the resume argument became the iterator's value)", got)
	}
	if calls != 2 {
		t.Errorf("gen calls = %d, want 2 (loop resumed after the yield)", calls)
	}
}
