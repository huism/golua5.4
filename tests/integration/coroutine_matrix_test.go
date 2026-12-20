package integration

// COR-007 battery (task line docs/TASKS.md COR-007): the nesting/switching/
// combination matrix, the TD-002 native-reentrance verification and the
// official-suite differential classification.
//
// Scope split (no double maintenance): the sixteen end-to-end matrix programs
// live in the shared corpus (tests/harness corpus.go p77-p92; official goldens
// captured from the 5.4.9 reference on 2026-12-15, bare p-name invocation) and
// are gated by tests/integration/e2e_test.go (fixed goldens) plus
// tests/differential/vm_prog_diff_test.go (live official comparison). They
// cover ADR-0005 Validation items 1-4: state transitions observed from every
// position (p91), nested resume chains with upward value/error flow (p77) and
// the C-call budget (p78), multi-switch ping-pong (p79), yield value forms
// (p80), yield through multiple pcall layers (p81), the isyieldable position
// matrix (p82), the per-metamethod yield permission record (p92 — every
// attempted TM is yieldable in 5.4), the local-declaration-initializer
// scoping rule (p83), the resume/close failure message matrices
// (p84/p86/p90), wrap call sequences (p85) and the vararg/tailcall/
// generic-for interactions (p87-p89).
//
// This file adds what the corpus cannot carry:
//
//   - TestVarargOutsideVarargFunction (n10b): the compile-time rejection of
//     '...' outside a vararg function — harness.Run returns parse/compile
//     failures as PLAIN errors (a different channel from the corpus's
//     runtime-error programs).
//   - TestTD002NativeReentersLuaInCoroutineContext: TD-002 (ADR-0005,
//     KNOWN_ISSUES) — a Go native called from a coroutine body re-enters Lua
//     through CallNoYield (the official lua_call: lapi.c:1020 ->
//     luaD_callnoyield, ldo.c:680-682). The re-entered code runs in the
//     COROUTINE's context (coroutine.running() reports co), the region is
//     non-yieldable (a yield raises the official ldo.c:910 boundary error,
//     recoverable through the body's own pcall), and the failed re-entry
//     leaves the body yieldable again (the nyci count restores at the
//     protection boundary, ldo.c:145). The ADR's other TD-002 boundary —
//     "Go functions must not carry Lua stack references across coroutines"
//     — is API-layer validation, registered for Phase 10 (no public API
//     surface exists yet to validate against).
//   - The n09 dead-marking decoration regression is pinned at the runtime
//     layer (internal/runtime/resume_test.go
//     TestDeadMarkingRaiseSiteCopySurvivesXmove) and end-to-end by corpus
//     p86-close-status.
//
// Official-suite differential status (COR-007): the upstream coroutine.lua
// suite runs standalone clean on the official 5.4.9 binary (exit 0 — its
// C-API sections are guarded by "testC not active"). Running it against
// golua54 stays BLOCKED on Phase 8/10 dependencies: require'debug' at its
// line 6, the T framework (all.lua), string.*/table.*/math.* — registered in
// TASKS COR-007 with the dependency inventory. The all.lua full-framework
// baseline additionally needs the official C test libraries (main.lua:67
// requires 'lib2-v2', absent from the reference build).

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/compiler"
	"github.com/huism/golua54/internal/lexer"
	"github.com/huism/golua54/internal/parser"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/stdlib/base"
	"github.com/huism/golua54/internal/stdlib/coroutine"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
	"github.com/huism/golua54/tests/harness"
)

func TestVarargOutsideVarargFunction(t *testing.T) {
	// n10b: '...' is not an upvalue — a nested closure rejects it at compile
	// time. Official stderr (5.4.9, probe n10b): "n10b-vararg-nested.lua:5:
	// cannot use '...' outside a vararg function near '...'". harness.Run
	// returns parse/compile failures as plain errors (the harness contract,
	// harness.go Run doc) — the decorated message must match the official's.
	src := `local function outer(...)
  local function inner()
    return ...
  end
  return inner()
end
print(outer(1))
`
	var out bytes.Buffer
	err := harness.Run("n10b-vararg-nested.lua", src, &out)
	if err == nil {
		t.Fatal("harness.Run succeeded, want the compile-time rejection")
	}
	if harness.IsLuaError(err) {
		t.Fatalf("err = %v (%T), want a plain compile error", err, err)
	}
	// The line number follows THIS src (the official probe file carried four
	// comment lines above it, putting the rejection at line 5 there — the
	// message itself is identical).
	want := "3: cannot use '...' outside a vararg function near '...'"
	if got := err.Error(); !strings.Contains(got, want) {
		t.Errorf("error = %q, want it to contain %q", got, want)
	}
	if out.Len() != 0 {
		t.Errorf("stdout = %q, want empty (the compile fails before execution)", out.String())
	}
}

// TestTD002NativeReentersLuaInCoroutineContext pins the TD-002 semantics
// (ADR-0005 Decision, "Native (Go) 函数边界"): a Go native called from a
// coroutine body re-enters the run loop IN THE COROUTINE'S CONTEXT through
// CallNoYield — the official lua_call path. Three observable contracts:
//
//  1. Context identity: code re-entered through the native sees the
//     coroutine (coroutine.running() == co, ismain false), not the main
//     thread — the frames live on co's stack.
//  2. Non-yieldable region: the re-entered code reports isyieldable false
//     (the nyci half of nCCalls, lstate.h:104-114), and a yield inside it
//     raises "attempt to yield across a C-call boundary" (ldo.c:910) —
//     recoverable through a pcall INSIDE the body (the protection boundary
//     restores the leaked nyci count, ldo.c:145).
//  3. The body stays yieldable after the failed re-entry: a direct yield in
//     the body still suspends (resume #2 delivers its argument), proving the
//     accounting restored exactly.
func TestTD002NativeReentersLuaInCoroutineContext(t *testing.T) {
	var out bytes.Buffer
	env := table.New()
	set := func(name string, f runtime.NativeFunc) {
		if err := env.Set(value.Str(name), runtime.WrapFunction(&runtime.Function{Native: f})); err != nil {
			t.Fatal(err)
		}
	}
	// reenter(fn, ...): calls fn with the remaining arguments through
	// CallNoYield (luaD_callnoyield, ldo.c:680-682 — the official lua_call,
	// lapi.c:1020). fn sits in the native's first argument slot
	// (Ci().Func+1, the index2stack convention the harness natives use).
	// CallNoYield(funcIdx, MultRet) leaves the results at [fnIdx, top)
	// (moveResults' MULTRET arm, ldo.c:459-504); the native returns their
	// count (the RunningNative push convention — results are the top values).
	set("reenter", func(L *runtime.State) (int, error) {
		fnIdx := L.Ci().Func + 1
		v := L.Get(fnIdx)
		if _, ok := runtime.AsFunction(v); !ok {
			return 0, fmt.Errorf("td002 reenter: arg 1 is %s, want function", v.TypeName())
		}
		if err := L.CallNoYield(fnIdx, runtime.MultRet); err != nil {
			return 0, err // the boundary error propagates to the body's pcall
		}
		return L.Top() - fnIdx, nil
	})
	// STD-001 closure: print/pcall are the REAL base-library mirrors now
	// (the harness fixtures are gone). base.PrintNative writes through
	// L.Stdout() — routed to this test's buffer below, before the thread is
	// born (a coroutine inherits the creator's streams at creation, so the
	// body's print lands in &out).
	set("print", base.PrintNative)
	// The body's recovery boundary: the base pcall (the official
	// luaB_pcall path — its protection restores the leaked nyci count at
	// the boundary, ldo.c:145, which is what makes contract #3 hold).
	set("pcall", base.PcallNative)
	// GC-010: the State exists before the library opens — coroutine.NewLib
	// charges its registration keys through L.NewString.
	parent := runtime.NewState()
	lib, err := coroutine.NewLib(parent)
	if err != nil {
		t.Fatal(err)
	}
	if err := env.Set(value.Str("coroutine"), lib); err != nil {
		t.Fatal(err)
	}

	// The body chunk (the harness NewCoroutine contract: src IS the coroutine
	// body). The thread identity rides the env as "coval" — the per-State
	// thread-object cache (lua_pushthread's one-object-per-lua_State,
	// lapi.c:624-630), so `w == coval` is reference equality against the
	// very thread the body runs on. The body: the re-entrant queries, the
	// yield attempt inside re-entry, and a direct body yield to prove the
	// accounting restored.
	bodySrc := `
local isCo, ismain, yld = reenter(function()
  local w, m = coroutine.running()
  return (w == coval), m, coroutine.isyieldable()
end)
print("running-is-co:", isCo)
print("ismain:", ismain)
print("yieldable-inside:", yld)
local ok, err = pcall(function()
  reenter(function()
    coroutine.yield("nope")
    return "never"
  end)
end)
print("yield-in-reenter:", ok, err)
local v = coroutine.yield("body-still-yieldable")
print("body-resumed-with:", v)
return "td002-done"
`
	block, err := parser.Parse(lexer.NewString(bodySrc))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	main, err := compiler.New("@td002.lua").CompileMain(block)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if len(main.Upvalues) != 1 || !main.Upvalues[0].InStack || main.Upvalues[0].Idx != 0 {
		t.Fatalf("main chunk upvalues = %v, want the single _ENV (instack, idx 0)", main.Upvalues)
	}
	envUp := runtime.NewClosedUpvalue(env.Wrap())
	fn := runtime.WrapFunction(&runtime.Function{
		Closure: &runtime.Closure{Proto: main, Upvalues: []*runtime.Upvalue{envUp}},
	})
	// STD-001: route the state's stdout to the test buffer BEFORE the thread
	// is born — NewThread inherits the creator's stream slots (state.go's
	// newState parent branch), so the body's base-print lands in &out.
	parent.SetStreams(nil, &out, nil)
	co := runtime.NewThread(parent)
	if err := env.Set(value.Str("coval"), runtime.NewThreadValue(co)); err != nil {
		t.Fatal(err)
	}
	if err := co.Push(fn); err != nil {
		t.Fatal(err)
	}

	// Resume #1: the body runs, re-enters through the native, suspends at
	// the direct body yield.
	st, n, err := co.Resume(parent, 0)
	if st != runtime.StatusYield || n != 1 || err != nil {
		t.Fatalf("resume#1 = (%d, %d, %v), want (StatusYield, 1, nil)", st, n, err)
	}
	if got, want := co.Get(co.Top()-1).Str(), "body-still-yieldable"; got != want {
		t.Errorf("yield#1 value = %q, want %q", got, want)
	}

	// Resume #2: the yield returns the resume argument; the body completes.
	if err := co.Push(value.Str("direct-arg")); err != nil {
		t.Fatal(err)
	}
	st, n, err = co.Resume(parent, 1)
	if st != runtime.StatusOK || n != 1 || err != nil {
		t.Fatalf("resume#2 = (%d, %d, %v), want (StatusOK, 1, nil)", st, n, err)
	}
	if got, want := co.Get(co.Top()-1).Str(), "td002-done"; got != want {
		t.Errorf("body result = %q, want %q", got, want)
	}
	// The body ran to completion: no frames remain. (The library-level
	// post-completion "dead" is p91's job: it needs the library wrapper's
	// result move off co's stack — library.go:66-68, mirroring the official
	// auxresume's lua_xmove(co, L, nres), lcorolib.c:43. A direct Resume
	// leaves the result on co's stack — the official lua_resume C API
	// geometry — so CoroutineStatus maps that state through the official
	// auxstatus branch OK+no-frames+gettop>0, lcorolib.c:139-141.)
	if co.HasFrames() {
		t.Errorf("co still has an active frame after completion, want none (body completed)")
	}

	wantOut := "running-is-co:\ttrue\n" +
		"ismain:\tfalse\n" +
		"yieldable-inside:\tfalse\n" +
		"yield-in-reenter:\tfalse\tattempt to yield across a C-call boundary\n" +
		"body-resumed-with:\tdirect-arg\n"
	if got := out.String(); got != wantOut {
		t.Errorf("stdout = %q, want %q", got, wantOut)
	}
}
