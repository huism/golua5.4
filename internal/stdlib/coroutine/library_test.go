package coroutine

// COR-006 unit tests for the library entry points that do not require running
// Lua code: the argument checks (cocreate's checktype, resume/status's getco),
// the thread-value geometry (create pushes, wrap pops), the raw-status/
// yieldable/running queries, insertTop's rotation, and the NewLib surface. The
// resume/wrap EXECUTION semantics — auxresume's result moves, auxwrap's
// error choreography and decoration, the yield crossing — are pinned by the
// golden-driven integration battery in tests/integration (probes p01-p08 +
// msgs, captured from the official 5.4.9 reference first).

import (
	"errors"
	"testing"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// noopFunc is a placeholder body function for the create/wrap geometry tests.
func noopFunc() value.Value {
	return runtime.WrapFunction(&runtime.Function{
		Native: func(L *runtime.State) (int, error) { return 0, nil },
	})
}

func luaErrMsg(t *testing.T, err error) string {
	t.Helper()
	var luaErr *runtime.Error
	if !errors.As(err, &luaErr) {
		t.Fatalf("err = %v (%T), want a Lua-level *Error", err, err)
	}
	return luaErr.Value.Str()
}

func TestCocreateRejectsNonFunction(t *testing.T) {
	// luaL_checktype's failure chain (lauxlib.c): the type name reports
	// through the luaL_argerror message shape (probe msgs: create(42)).
	caller := runtime.NewState()
	if err := caller.Push(value.Int(42)); err != nil {
		t.Fatal(err)
	}
	_, err := CreateNative(caller)
	want := "bad argument #1 to 'coroutine.create' (function expected, got number)"
	if got := luaErrMsg(t, err); got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
}

func TestCocreateRejectsMissing(t *testing.T) {
	// A MISSING argument reads as LUA_TNONE ("no value") — the same
	// index2value/lua_type path getco's missing check uses (probe c10;
	// probe msgs: create() reports "got no value").
	caller := runtime.NewState() // no arguments: gettop == 0
	_, err := CreateNative(caller)
	want := "bad argument #1 to 'coroutine.create' (function expected, got no value)"
	if got := luaErrMsg(t, err); got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
}

func TestWrapRejectsNonFunctionReportsWrapName(t *testing.T) {
	// Probe w6 (official 5.4.9): the official derives the name dynamically
	// (ar.name via lua_getinfo "n"); wrap's internal cocreate call resolves
	// to the REGISTERED entry point — 'coroutine.wrap', not 'coroutine.create'.
	// The parameterized name reproduces the observation exactly.
	caller := runtime.NewState()
	if err := caller.Push(value.Int(42)); err != nil {
		t.Fatal(err)
	}
	_, err := WrapNative(caller)
	want := "bad argument #1 to 'coroutine.wrap' (function expected, got number)"
	if got := luaErrMsg(t, err); got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
}

func TestCreateNativePushesThread(t *testing.T) {
	// luaB_cocreate's geometry (lcorolib.c:95-102): the thread value is the
	// single result; the body function is MOVED onto the new thread's stack
	// (the resume geometry — the body is the one pushed value above the base
	// sentinel, so a fresh coroutine is COS_SUSPENDED, probe p01 st0).
	caller := runtime.NewState()
	fn := noopFunc()
	if err := caller.Push(fn); err != nil {
		t.Fatal(err)
	}
	n, err := CreateNative(caller)
	if err != nil {
		t.Fatalf("CreateNative: %v", err)
	}
	if n != 1 {
		t.Errorf("nres = %d, want 1 (the thread)", n)
	}
	v := caller.Get(caller.Top() - 1)
	co, ok := runtime.AsThread(v)
	if !ok {
		t.Fatalf("top value = %s, want a thread", v.TypeName())
	}
	if co.GetTop() != 1 {
		t.Errorf("co gettop = %d, want 1 (the moved body function)", co.GetTop())
	}
	if !value.Equal(co.Get(1), fn) {
		t.Error("co's stack slot 1 is not the body function value")
	}
	// Thread-value identity: the per-State cache (lua_pushthread's one-object
	// per-lua_State semantics) keeps repeated wraps equal — suite
	// coroutine.lua:788's `coroutine.running() == main` shape.
	if !value.Equal(v, runtime.NewThreadValue(co)) {
		t.Error("thread value identity broken across NewThreadValue calls")
	}
	if got := runtime.CoroutineStatus(caller, co); got != runtime.CosSuspended {
		t.Errorf("CoroutineStatus = %s, want suspended", runtime.CoStateName(got))
	}
}

func TestWrapNativePopsThreadLeavesClosure(t *testing.T) {
	// luaB_cowrap (lcorolib.c:105-109): cocreate leaves the thread on L's
	// top; pushcclosure CONSUMES it as upvalue 1 and pushes the closure —
	// the single result replaces the thread, a NET +1 over the call's entry
	// top (the fn argument stays below it, exactly as at any call: the
	// official xmove copies the fn to the new thread but never removes the
	// argument slot). golua54 captures the thread in the Go closure instead
	// of an upvalue; the stack geometry matches.
	caller := runtime.NewState()
	fn := noopFunc()
	if err := caller.Push(fn); err != nil {
		t.Fatal(err)
	}
	before := caller.Top()
	n, err := WrapNative(caller)
	if err != nil {
		t.Fatalf("WrapNative: %v", err)
	}
	if n != 1 {
		t.Errorf("nres = %d, want 1 (the closure)", n)
	}
	if caller.Top() != before+1 {
		t.Errorf("top = %d, want %d (cocreate's thread +1, pushcclosure's swap nets +1)",
			caller.Top(), before+1)
	}
	v := caller.Get(caller.Top() - 1)
	f, ok := runtime.AsFunction(v)
	if !ok || f.Native == nil {
		t.Errorf("top value = %s, want the wrap closure", v.TypeName())
	}
	// The fn argument still sits below the closure (untouched by wrap).
	if !value.Equal(caller.Get(before-1), fn) {
		t.Error("the fn argument slot was clobbered")
	}
}

func TestResumeNativeTypeCheck(t *testing.T) {
	// getco's luaL_typeerror chain through resume (probe msgs: status(42)
	// shape; resume shares getco).
	caller := runtime.NewState()
	if err := caller.Push(value.Int(42)); err != nil {
		t.Fatal(err)
	}
	_, err := ResumeNative(caller)
	want := "bad argument #1 to 'coroutine.resume' (thread expected, got number)"
	if got := luaErrMsg(t, err); got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
}

func TestStatusNativeFreshSuspended(t *testing.T) {
	// luaB_costatus on a fresh coroutine: auxstatus's "initial state" branch
	// (status OK, no frames, gettop > 0 — lcorolib.c:140-142) -> "suspended"
	// (probe p01 st0; suite coroutine.lua:11's type(main) == "thread").
	caller := runtime.NewState()
	co := runtime.NewThread(caller)
	// cocreate's geometry: coroutine.create PUSHES the body function onto
	// the new thread (lcorolib.c:95-102), so gettop > 0 and auxstatus takes
	// the "initial state" suspended branch. A bare C-API lua_newthread
	// (gettop == 0) would read DEAD instead — the same distinction the
	// official makes for lua_newthread-returned threads.
	if err := co.Push(noopFunc()); err != nil {
		t.Fatal(err)
	}
	if err := caller.Push(runtime.NewThreadValue(co)); err != nil {
		t.Fatal(err)
	}
	n, err := StatusNative(caller)
	if err != nil {
		t.Fatalf("StatusNative: %v", err)
	}
	if n != 1 {
		t.Errorf("nres = %d, want 1", n)
	}
	v := caller.Get(caller.Top() - 1)
	if !v.IsString() || v.Str() != "suspended" {
		t.Errorf("status = %v, want \"suspended\"", v)
	}
}

func TestStatusNativeSelfRunning(t *testing.T) {
	// The self branch (L == co -> COS_RUN, lcorolib.c:128): status(main)
	// from main itself reports "running" (probe p03 co-status).
	caller := runtime.NewState()
	if err := caller.Push(runtime.NewThreadValue(caller)); err != nil {
		t.Fatal(err)
	}
	_, err := StatusNative(caller)
	if err != nil {
		t.Fatalf("StatusNative: %v", err)
	}
	v := caller.Get(caller.Top() - 1)
	if !v.IsString() || v.Str() != "running" {
		t.Errorf("status = %v, want \"running\"", v)
	}
}

func TestYieldableNative(t *testing.T) {
	// lua_isnone(L, 1) ? L : getco(L) (lcorolib.c:157): no argument queries
	// the RUNNING thread — the main thread is non-yieldable (incnny,
	// lstate.c:382), a fresh coroutine is born yieldable (NewThread's
	// noyield-mark clear; probe p04).
	caller := runtime.NewState()
	n, err := YieldableNative(caller)
	if err != nil {
		t.Fatalf("YieldableNative (no arg): %v", err)
	}
	if n != 1 {
		t.Errorf("nres = %d, want 1", n)
	}
	if v := caller.Get(caller.Top() - 1); !v.IsBool() || v.Bool() {
		t.Errorf("isyieldable() = %v, want false (main)", v)
	}

	caller2 := runtime.NewState()
	co := runtime.NewThread(caller2)
	if err := caller2.Push(runtime.NewThreadValue(co)); err != nil {
		t.Fatal(err)
	}
	if _, err := YieldableNative(caller2); err != nil {
		t.Fatalf("YieldableNative (co): %v", err)
	}
	if v := caller2.Get(caller2.Top() - 1); !v.IsBool() || !v.Bool() {
		t.Errorf("isyieldable(co) = %v, want true (fresh coroutine)", v)
	}
}

func TestRunningNativeIdentity(t *testing.T) {
	// luaB_corunning (lcorolib.c:163-167): the thread value + the ismain
	// flag. On the main thread the flag is true, and the thread value is
	// identical to NewThreadValue's cached object (suite coroutine.lua:10
	// and :788; probe p03 ismain/co-type).
	caller := runtime.NewState()
	n, err := RunningNative(caller)
	if err != nil {
		t.Fatalf("RunningNative: %v", err)
	}
	if n != 2 {
		t.Errorf("nres = %d, want 2", n)
	}
	threadVal := caller.Get(caller.Top() - 2)
	ismain := caller.Get(caller.Top() - 1)
	co, ok := runtime.AsThread(threadVal)
	if !ok || co != caller {
		t.Errorf("thread result = %v, want the running state", threadVal)
	}
	if !value.Equal(threadVal, runtime.NewThreadValue(caller)) {
		t.Error("thread value identity broken across RunningNative calls")
	}
	if !ismain.IsBool() || !ismain.Bool() {
		t.Errorf("ismain = %v, want true", ismain)
	}
}

func TestYieldNativeMainRaises(t *testing.T) {
	// The yieldable guard (ldo.c:905-913): the main thread raises the bare
	// "attempt to yield from outside a coroutine" — probe msgs yield-main
	// and suite coroutine.lua:14 (assert(not pcall(coroutine.yield))).
	caller := runtime.NewState()
	if err := caller.Push(value.Int(1)); err != nil {
		t.Fatal(err)
	}
	_, err := YieldNative(caller)
	want := "attempt to yield from outside a coroutine"
	if got := luaErrMsg(t, err); got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
}

// goBoom is the sentinel a Go-level body failure carries — the one Resume
// failure mode with no Lua-stack value (resume.go's documented contract:
// (StatusErrRun, 0, err), NO dead marking).
var goBoom = errors.New("go-level boom")

func TestGoLevelFailureRidesErrorChannel(t *testing.T) {
	// The registered Go-level divergence, pinned end to end (resume.go:268-
	// 275): a body that is a GO native returning a plain Go error makes
	// Resume fail without a Lua-stack value, so auxresume's error branch
	// rides the error channel instead of the xmove (lcorolib.c:50-52 has no
	// counterpart — C has no Go errors), ResumeNative propagates it, and
	// auxwrap returns it WITHOUT raising (the lua_error path never runs).
	failing := runtime.WrapFunction(&runtime.Function{
		Native: func(L *runtime.State) (int, error) { return 0, goBoom },
	})
	// resume shape: create moves the body onto the new thread; the resume
	// call fails at the Go level. The thread must sit in resume's argument
	// slot (getco reads Ci().Func+1 — slot 1 on a directly-invoked frame).
	caller := runtime.NewState()
	if err := caller.Push(failing); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateNative(caller); err != nil {
		t.Fatalf("CreateNative: %v", err)
	}
	caller.Set(1, caller.Get(2)) // cocreate's thread -> resume's argument 1
	if err := caller.SetTop(2); err != nil {
		t.Fatal(err)
	} // pop the leftover: resume(co) with no extra arguments
	_, err := ResumeNative(caller)
	if err == nil {
		t.Fatal("ResumeNative: want the Go-level failure")
	}
	var luaErr *runtime.Error
	if errors.As(err, &luaErr) {
		t.Errorf("err = %v, want a Go-level error (not *Error)", err)
	}
	if !errors.Is(err, goBoom) {
		t.Errorf("err = %v, want the goBoom sentinel", err)
	}
	// wrap shape: the captured-thread closure fails the same way — no raise.
	caller2 := runtime.NewState()
	if err := caller2.Push(failing); err != nil {
		t.Fatal(err)
	}
	if _, err := WrapNative(caller2); err != nil {
		t.Fatalf("WrapNative: %v", err)
	}
	closure, ok := runtime.AsFunction(caller2.Get(caller2.Top() - 1))
	if !ok || closure.Native == nil {
		t.Fatal("wrap result is not a native closure")
	}
	caller3 := runtime.NewState()
	_, err = closure.Native(caller3)
	if err == nil {
		t.Fatal("wrap call: want the Go-level failure")
	}
	if !errors.Is(err, goBoom) {
		t.Errorf("wrap err = %v, want the goBoom sentinel", err)
	}
}

func TestAuxresumeTooManyArguments(t *testing.T) {
	// The budget-defensive mirror of the official "too many arguments to
	// resume" (lcorolib.c:33-36): golua54's CheckStack GROWS on demand and
	// fails only beyond MaxStack (registered divergence, auxresume's doc),
	// so the branch is reachable by calling auxresume directly with an
	// argument count past the budget — the official reaches the same branch
	// when lua_checkstack exhausts. The literal official message rides L's
	// top and the failure is a return, never a raise.
	L := runtime.NewState()
	co := runtime.NewThread(L)
	r, err := auxresume(L, co, runtime.MaxStack+1)
	if err != nil {
		t.Fatalf("auxresume: %v", err)
	}
	if r != -1 {
		t.Errorf("r = %d, want -1 (the error flag)", r)
	}
	v := L.Get(L.Top() - 1)
	if !v.IsString() || v.Str() != "too many arguments to resume" {
		t.Errorf("top = %v, want the official literal message", v)
	}
}

func TestYieldableNativeBadArgument(t *testing.T) {
	// getco's typeerror chain through isyieldable's argument branch
	// (lcorolib.c:157: lua_isnone(L, 1) ? L : getco(L)) — the same message
	// shape as create/status/resume (probe msgs).
	caller := runtime.NewState()
	if err := caller.Push(value.Int(42)); err != nil {
		t.Fatal(err)
	}
	_, err := YieldableNative(caller)
	want := "bad argument #1 to 'coroutine.isyieldable' (thread expected, got number)"
	if got := luaErrMsg(t, err); got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
}

func TestInsertTopRotation(t *testing.T) {
	// lua_insert == lua_rotate(L, idx, 1) (lua.h:401, lapi.c:241-252): the
	// top value moves down to dst, the values above dst shift up one slot.
	L := runtime.NewState()
	for _, s := range []string{"a", "b", "c"} {
		if err := L.Push(value.Str(s)); err != nil {
			t.Fatal(err)
		}
	}
	// [nil@0, a@1, b@2, c@3], top=4; insert at 2 -> [nil@0, a@1, c@2, b@3]
	insertTop(L, 2)
	if L.Top() != 4 {
		t.Errorf("top = %d, want 4 (insert never moves top)", L.Top())
	}
	want := []string{"a", "c", "b"}
	for i, w := range want {
		if got := L.Get(i + 1); !got.IsString() || got.Str() != w {
			t.Errorf("slot %d = %v, want %q", i+1, got, w)
		}
	}
	// coresume's failure shape: [.., msg, false] after insertTop(Top-2).
	L2 := runtime.NewState()
	if err := L2.Push(value.Str("msg")); err != nil {
		t.Fatal(err)
	}
	if err := L2.Push(value.Bool(false)); err != nil {
		t.Fatal(err)
	}
	insertTop(L2, L2.Top()-2)
	// [nil, msg, false] -> insertTop(Top-2) moves false BELOW msg:
	// [nil, false, msg] — coresume's (false, message) return shape.
	if v := L2.Get(L2.Top() - 2); !v.IsBool() || v.Bool() {
		t.Errorf("slot -2 = %v, want false (inserted below the message)", v)
	}
	if v := L2.Get(L2.Top() - 1); !v.IsString() || v.Str() != "msg" {
		t.Errorf("slot -1 = %v, want \"msg\" (the message shifted up)", v)
	}
}

func TestNewLibSurface(t *testing.T) {
	// The luaopen_coroutine table (lcorolib.c:192-209): exactly the eight
	// co_funcs entries, each a native function; the table is a plain table
	// (5.4's luaL_newlib has no metatable shim).
	L := runtime.NewState() // GC-010: the charge channel for the registration keys
	lib, err := NewLib(L)
	if err != nil {
		t.Fatalf("NewLib: %v", err)
	}
	tbl, ok := table.AsTable(lib)
	if !ok {
		t.Fatalf("NewLib returned %s, want a table", lib.TypeName())
	}
	for _, name := range []string{
		"create", "resume", "running", "status", "wrap", "yield",
		"isyieldable", "close",
	} {
		v := tbl.Get(value.Str(name))
		f, ok := runtime.AsFunction(v)
		if !ok || f.Native == nil {
			t.Errorf("coroutine.%s = %v, want a native function", name, v)
		}
	}
	if v := tbl.Get(value.Str("bogus")); !v.IsNil() {
		t.Errorf("coroutine.bogus = %v, want nil (no extra keys)", v)
	}
}
