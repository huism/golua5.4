package vm

import (
	"errors"
	"testing"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/compiler"
	"github.com/huism/golua54/internal/lexer"
	"github.com/huism/golua54/internal/parser"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// VM-004 error-unwinding and decoration tests (task line docs/TASKS.md
// VM-004, acceptance "错误装饰 golden（真实行号）；差分：错误消息全语料").
//
// Real Lua frames: every program here is compiled with the real compiler
// (parser -> lexer -> compiler.CompileMain) and run end-to-end through
// PrecallLua + Execute, so decoration operates on frames the VM actually
// pushed (SavedPc stamped per instruction, vm.go:89; Proto.LineInfo /
// SourceName from the compiler) — not the synthetic fixtures
// internal/runtime/error_test.go keeps as unit fixtures (kept there per the
// task line: "合成帧保留为单元测试夹具").
//
// Goldens (official Lua 5.4.9, probes 2026-12-14, /tmp/vm004 p50/p52
// batches; each also hand-derived from the cited official source):
//   - Decoration rule (luaG_runerror, ldebug.c:848-860): the "src:line: "
//     prefix attaches when the frame where the error is raised isLua and
//     the current instruction resolves to a line; the line is that of the
//     faulting instruction.
//   - callerror suffix (luaG_callerror, ldebug.c:772-778 +
//     funcnamefromcall 664-678 + funcnamefromcode 617-660): OP_CALL /
//     OP_TAILCALL name the function operand via getobjname — probe-verified
//     forms "(local 'f')", "(upvalue 'f')", "(field 'nofunc')",
//     "(global 'nosuchglobal')"; OP_TFORCALL names
//     "(for iterator 'for iterator')" (ldebug.c:628-630).
//   - Error-object boundary (luaD_seterrorobj, ldo.c:91-109): a non-string
//     object passes through unchanged (p52k: 42/nil/true; table identity is
//     pinned at unit level — official print renders addresses and is not
//     comparable).
//   - errfunc (luaG_errormsg, ldebug.c:835-846): the handler receives the
//     object already decorated at the raise site; its single result
//     replaces the object (p52i). A failing handler bottoms out at
//     "error in error handling" (p52j; luaD_errerr ldo.c:200-204 +
//     checkCStack window lstate.c:170-175).
//   - Stack overflow (ldo.c:289-294): "stack overflow" is decorated with
//     the innermost frame's line (p50d: "p50d.lua:2: stack overflow").
//   - Boundary restoration (luaD_pcall, ldo.c:976-995): frames/top/nCcalls
//     restored; open upvalues at or above the saved top are closed
//     (luaD_closeprotected, ldo.c:988).
//
// Corpus constraint: no string arithmetic (the official string-metatable
// arithmetic path is a Phase 8 boundary — KI-020); arithmetic errors blame
// nil/table operands instead (probe p50m/p52a shapes).

// --- compiled-source harness -----------------------------------------------------

// compileChunk compiles src as the main chunk named chunkName, builds the
// closure over env (an empty table when nil) and pushes it; returns the
// state, the function slot index and the main proto. The main chunk must
// carry exactly one upvalue — the _ENV (instack, idx 0) — matching the
// compiler's fixed layout (compiler.go main chunk setup).
func compileChunk(t *testing.T, chunkName, src string, env *table.Table) (*runtime.State, int, *bytecode.Proto) {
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
	if env == nil {
		env = table.New()
	}
	envUp := runtime.NewClosedUpvalue(env.Wrap())
	fn := runtime.WrapFunction(&runtime.Function{
		Closure: &runtime.Closure{Proto: main, Upvalues: []*runtime.Upvalue{envUp}},
	})
	L := runtime.NewState()
	if err := L.Push(fn); err != nil {
		t.Fatalf("push closure: %v", err)
	}
	return L, L.Top() - 1, main
}

// runChunk executes a pushed main chunk (nresults=1) inside a protection
// boundary and returns the boundary error, if any. On success the chunk
// result (when it returns one) sits at slot idx.
func runChunk(L *runtime.State, idx int) error {
	return L.Pcall(func() error {
		ci, err := PrecallLua(L, idx, 1)
		if err != nil {
			return err
		}
		return Execute(L, ci)
	})
}

// runCompiled is compileChunk + runChunk in one step.
func runCompiled(t *testing.T, chunkName, src string, env *table.Table) (*runtime.State, int, error) {
	t.Helper()
	L, idx, _ := compileChunk(t, chunkName, src, env)
	return L, idx, runChunk(L, idx)
}

// --- decoration lines (real frames) -------------------------------------------------

func TestExecErrorDecorationLines(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want string
	}{
		{
			"arith-nil-local blamed first operand",
			"local t = nil\nlocal z = t + 1\n",
			"deco.lua:2: attempt to perform arithmetic on a nil value (local 't')",
		},
		{
			"index-nil-local",
			"local t = nil\nlocal z = t.x\n",
			"deco.lua:2: attempt to index a nil value (local 't')",
		},
		{
			"set-index-nil-local",
			"local t = nil\nt.x = 1\n",
			"deco.lua:2: attempt to index a nil value (local 't')",
		},
		{
			"call-local-number",
			"local f = 1\nf()\n",
			"deco.lua:2: attempt to call a number value (local 'f')",
		},
		{
			"call-upvalue-number (return f() compiles to OP_TAILCALL)",
			"local f = 1\nlocal function h() return f() end\nh()\n",
			"deco.lua:2: attempt to call a number value (upvalue 'f')",
		},
		{
			"call-field-nil",
			"local t = {}\nt.nofunc()\n",
			"deco.lua:2: attempt to call a nil value (field 'nofunc')",
		},
		{
			"call-global-nil",
			"nosuchglobal()\n",
			"deco.lua:1: attempt to call a nil value (global 'nosuchglobal')",
		},
		{
			"call-for-iterator-number",
			"for k in 5 do end\n",
			"deco.lua:1: attempt to call a number value (for iterator 'for iterator')",
		},
		{
			"for-limit-not-number",
			"for i = 1, \"x\" do end\n",
			"deco.lua:1: bad 'for' limit (number expected, got string)",
		},
		{
			"for-step-zero",
			"for i = 1, 10, 0 do end\n",
			"deco.lua:1: 'for' step is zero",
		},
		{
			"compare-number-string (luaG_ordererror, ldebug.c:812-820)",
			"return 1 < \"x\"\n",
			"deco.lua:1: attempt to compare number with string",
		},
		{
			"concat-table (luaG_concaterror, ldebug.c:787-790)",
			"return 1 .. {}\n",
			"deco.lua:1: attempt to concatenate a table value",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := runCompiled(t, "@deco.lua", tt.src, nil)
			wantLuaErr(t, err, tt.want)
		})
	}
}

// TestExecErrorDecorationCalleeFrame pins that the decoration line comes
// from the frame where the error is raised, not from any caller: the
// callee's own OP_RETURN-adjacent instruction carries the line (p52b/p52d
// shapes), and an error in a deeper frame decorates with the deeper frame's
// source line even when pcall wraps it.
func TestExecErrorDecorationCalleeFrame(t *testing.T) {
	t.Run("callee frame line", func(t *testing.T) {
		// The arithmetic fault is in g at line 3; f/main chunk never raise,
		// so their lines must not appear (p52n shape: Where level 1 from a
		// nested native resolves the innermost frame).
		src := "local function g()\n  local t = nil\n  return t + 1\nend\nlocal function f() return g() end\nf()\n"
		_, _, err := runCompiled(t, "@deco.lua", src, nil)
		wantLuaErr(t, err, "deco.lua:3: attempt to perform arithmetic on a nil value (local 't')")
	})
	t.Run("tail-call frame reuse decorates with reused frame line (p52m)", func(t *testing.T) {
		// Official OP_TAILCALL reuses the caller frame (ldo.c
		// luaD_pretailcall): the faulting frame IS the reused frame, whose
		// SavedPc is the TAILCALL/arith instruction of the CURRENT
		// invocation — the decoration reports that frame's current line,
		// not the original call site's.
		src := "local function f(n)\n  if n == 0 then\n    local z = nil\n    return z + 1\n  end\n  return f(n - 1)\nend\nf(3)\n"
		_, _, err := runCompiled(t, "@deco.lua", src, nil)
		wantLuaErr(t, err, "deco.lua:4: attempt to perform arithmetic on a nil value (local 'z')")
	})
}

// TestExecStackOverflowDecoration pins the official "stack overflow" shape
// (ldo.c:289-294: growstack's overflow branch runs luaG_runerror, so the
// message carries the innermost frame's decoration — p50d "p50d.lua:2:
// stack overflow"). The self-recursive closure construction mirrors
// TestCallStackOverflow: each level consumes one register slot against a
// 990000-slot frame budget, so the budget runs out at ~10K levels. The
// raise happens in PrecallLua's CheckStack before any frame push, so the
// erroring frame is the caller — its SavedPc is the recursive OP_CALL.
func TestExecStackOverflowDecoration(t *testing.T) {
	L := runtime.NewState()
	if err := L.Push(value.Nil()); err != nil {
		t.Fatal(err)
	}
	idx := L.Top() - 1
	uv := L.FindUpvalue(idx)
	proto := makeProto(0, 990000, 0,
		bytecode.NewABC(bytecode.OpGetupval, 0, 0, 0, 0), // pc0: R0 = self
		bytecode.NewABC(bytecode.OpCall, 0, 1, 1, 0),     // pc1: self()
		bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),   // pc2: unreachable
	)
	// Real line info: Linedefined=1 with deltas [0, 6] makes pc1 resolve to
	// line 7 (LineAt accumulates LineInfo[0..pc] from the baseline —
	// proto.go mirrors luaG_getfuncline, ldebug.c:86-98).
	proto.SourceName = "@deco.lua"
	proto.Linedefined = 1
	proto.LineInfo = []int8{0, 6}
	L.Set(idx, runtime.WrapFunction(&runtime.Function{
		Closure: &runtime.Closure{Proto: proto, Upvalues: []*runtime.Upvalue{uv}},
	}))
	err := L.Pcall(func() error {
		ci, err := PrecallLua(L, idx, 0)
		if err != nil {
			return err
		}
		return Execute(L, ci)
	})
	wantLuaErr(t, err, "deco.lua:7: stack overflow")
	if got := L.FrameCount(); got != 1 {
		t.Errorf("FrameCount = %d, want 1 (boundary restored)", got)
	}
}

// --- protected-call boundary --------------------------------------------------------

// TestExecProtectedCallCrossingFrames pins the pcall-style protection
// boundary over real frames: a native raise (L.Raise — the raw lua_error
// channel, error.go: bare, no isLua decoration) crosses two Lua frames and
// a C frame; the boundary restores frames/top/nCcalls (luaD_pcall,
// ldo.c:976-995) and the message stays bare.
func TestExecProtectedCallCrossingFrames(t *testing.T) {
	env := table.New()
	if err := env.Set(value.Str("boom"), fnValue(func(L *runtime.State) (int, error) {
		return 0, L.Raise(value.Str("boom"))
	})); err != nil {
		t.Fatal(err)
	}
	src := "local function g() boom() end\nlocal function f() return g() end\nf()\n"
	L, idx, _ := compileChunk(t, "@pcall.lua", src, env)
	err := runChunk(L, idx)
	wantLuaErr(t, err, "boom")
	if got := L.FrameCount(); got != 1 {
		t.Errorf("FrameCount = %d, want 1 (boundary restored)", got)
	}
	if got := L.Top(); got != idx+1 {
		t.Errorf("Top = %d, want %d (savedTop restored)", got, idx+1)
	}
	if got := L.NCCalls(); got != 0 {
		t.Errorf("NCCalls = %d, want 0 (boundary restored)", got)
	}
	if got := L.Ci().IsC(); !got {
		t.Errorf("Ci is Lua, want the base C sentinel frame")
	}
}

// TestExecProtectedCallObjectIdentity pins that a non-string error object
// passes through the boundary unchanged (luaD_seterrorobj, ldo.c:91-109 —
// golua54 carries the object on the *runtime.Error; pcall.go documents the
// mapping; p52k: pcall(error, 42) -> false 42).
func TestExecProtectedCallObjectIdentity(t *testing.T) {
	obj := value.Ref(value.NewRefObject(value.KindTable, nil))
	env := table.New()
	if err := env.Set(value.Str("raiseobj"), fnValue(func(L *runtime.State) (int, error) {
		return 0, L.Raise(obj)
	})); err != nil {
		t.Fatal(err)
	}
	L, idx, _ := compileChunk(t, "@obj.lua", "raiseobj()\n", env)
	err := runChunk(L, idx)
	var e *runtime.Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v (%T), want *runtime.Error", err, err)
	}
	if !value.Equal(e.Value, obj) {
		t.Errorf("error object = %v, want the raised table (identity)", e.Value)
	}
}

// TestExecProtectedCallClosesOpenUpvalues pins the boundary's upvalue
// close (luaD_closeprotected, ldo.c:988 -> luaF_close chain; pcall.go doc):
// a closure stored in a global before the error keeps its captured value
// instead of observing a dead register slot.
func TestExecProtectedCallClosesOpenUpvalues(t *testing.T) {
	env := table.New()
	if err := env.Set(value.Str("boom"), fnValue(func(L *runtime.State) (int, error) {
		return 0, L.Raise(value.Str("boom"))
	})); err != nil {
		t.Fatal(err)
	}
	src := "local function f()\n  local x = 42\n  h = function() return x end\n  boom()\nend\nf()\n"
	L, idx, _ := compileChunk(t, "@close.lua", src, env)
	err := runChunk(L, idx)
	wantLuaErr(t, err, "boom")
	if got := L.OpenUpvalues(); got != 0 {
		t.Errorf("OpenUpvalues = %d, want 0 (boundary closed the captured upvalue)", got)
	}
	// The stored closure still works: h() returns the captured 42.
	hv := env.Get(value.Str("h"))
	if hv.Kind() != value.KindFunction {
		t.Fatalf("stored h = %v (%v), want a function", hv, hv.Kind())
	}
	if err := L.Push(hv); err != nil {
		t.Fatal(err)
	}
	hIdx := L.Top() - 1
	if err := L.Call(hIdx, 1); err != nil {
		t.Fatalf("call stored closure: %v", err)
	}
	if got := L.Get(hIdx); !value.Equal(got, value.Int(42)) {
		t.Errorf("h() = %v, want 42 (captured value preserved)", got)
	}
}

// --- errfunc over real frames ---------------------------------------------------------

// TestExecErrfuncRealFrame pins the errfunc channel (luaG_errormsg,
// ldebug.c:835-846) over real frames: a VM-raised error is decorated at
// the raise site, then the handler receives the DECORATED object and its
// single result replaces the object (p52i shape). A failing handler
// bottoms out at "error in error handling" (p52j shape; the errfunc stays
// set while the handler runs, so the recursion is bounded by the nCcalls
// window — lstate.c:170-175: "C stack overflow" at 200, "error in error
// handling" at >= 220).
func TestExecErrfuncRealFrame(t *testing.T) {
	src := "local t = nil\nlocal z = t + 1\n"
	decorated := "deco.lua:2: attempt to perform arithmetic on a nil value (local 't')"

	t.Run("handler receives the decorated object and replaces it", func(t *testing.T) {
		L, idx, _ := compileChunk(t, "@deco.lua", src, nil)
		var got value.Value
		handler := fnValue(func(L *runtime.State) (int, error) {
			got = L.Get(L.Ci().Func + 1)
			if err := L.Push(value.Str("H:" + got.Str())); err != nil {
				return 0, err
			}
			return 1, nil
		})
		if err := L.Push(handler); err != nil {
			t.Fatal(err)
		}
		hIdx := L.Top() - 1
		saved := L.ErrfuncSlot()
		L.SetErrfunc(hIdx)
		runErr := runChunk(L, idx)
		L.SetErrfunc(saved)
		// The handler receives the DECORATED object (decoration happens at
		// the raise site, before the errfunc channel) and its single result
		// replaces the object (p52i shape).
		if !value.Equal(got, value.Str(decorated)) {
			t.Errorf("handler received %v, want the decorated object %q", got, decorated)
		}
		wantLuaErr(t, runErr, "H:"+decorated)
	})
	t.Run("failing handler ends in error-in-error-handling", func(t *testing.T) {
		L, idx, _ := compileChunk(t, "@deco.lua", src, nil)
		handler := fnValue(func(L *runtime.State) (int, error) {
			return 0, L.Raise(value.Str("h"))
		})
		if err := L.Push(handler); err != nil {
			t.Fatal(err)
		}
		hIdx := L.Top() - 1
		saved := L.ErrfuncSlot()
		L.SetErrfunc(hIdx)
		runErr := runChunk(L, idx)
		L.SetErrfunc(saved)
		wantLuaErr(t, runErr, "error in error handling")
		if got := L.FrameCount(); got != 1 {
			t.Errorf("FrameCount = %d, want 1 (boundary restored)", got)
		}
		if got := L.NCCalls(); got != 0 {
			t.Errorf("NCCalls = %d, want 0 (boundary restored)", got)
		}
	})
}

// --- Where over real frames -----------------------------------------------------------

// TestExecWhereRealFrame pins luaL_where over a real frame (lauxlib.c
// :217-226 on lua_getstack, ldebug.c:163-176): a native at level 1
// resolves the CALLING Lua frame's current instruction line — the chunk
// calls where1() at line 1, so the result is "deco.lua:1: ".
func TestExecWhereRealFrame(t *testing.T) {
	env := table.New()
	if err := env.Set(value.Str("where1"), fnValue(func(L *runtime.State) (int, error) {
		if err := L.Push(value.Str(L.Where(1))); err != nil {
			return 0, err
		}
		return 1, nil
	})); err != nil {
		t.Fatal(err)
	}
	src := "local r = where1()\nreturn r\n"
	L, idx, _ := compileChunk(t, "@deco.lua", src, env)
	if err := runChunk(L, idx); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := L.Get(idx).Str(); got != "deco.lua:1: " {
		t.Errorf("Where(1) = %q, want %q", got, "deco.lua:1: ")
	}
}
