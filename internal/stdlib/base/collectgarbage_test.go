package base

// GC-003 unit tests for the collectgarbage library surface — the bare-state
// pattern of the coroutine library tests (NewState + Push + direct native
// call; the frame geometry Ci().Func+arg matches the VM call site). The
// official-output batteries (the cg01-cg09 goldens) run end-to-end through
// the harness in tests/integration; these tests pin the library-level
// result shapes, the message vocabulary and the pushfail arms a script
// cannot reach until GC-006/007.

import (
	"errors"
	"testing"

	"github.com/huism/golua54/internal/gc"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// callGC runs the native on a fresh bare state with the given arguments
// and returns the pushed result (the official's `return 1` shape).
func callGC(t *testing.T, args ...value.Value) value.Value {
	t.Helper()
	L := runtime.NewState()
	if err := L.PushMany(args); err != nil {
		t.Fatal(err)
	}
	n, err := CollectgarbageNative(L)
	if err != nil {
		t.Fatalf("native: %v", err)
	}
	if n != 1 {
		t.Fatalf("nresults = %d, want 1", n)
	}
	return L.Get(L.Top() - 1)
}

// callGCErr runs the native and returns the Lua error message. C-frame
// errors arrive bare (the p39/p41b convention — the official's "file:line: "
// decoration on uncaught output comes from the CLI msghandler, lua.c:135).
func callGCErr(t *testing.T, args ...value.Value) string {
	t.Helper()
	L := runtime.NewState()
	if err := L.PushMany(args); err != nil {
		t.Fatal(err)
	}
	_, err := CollectgarbageNative(L)
	if err == nil {
		t.Fatal("want a Lua error")
	}
	var luaErr *runtime.Error
	if !errors.As(err, &luaErr) {
		t.Fatalf("err = %v (%T), want *runtime.Error", err, err)
	}
	return luaErr.Value.Str()
}

// callGCOps runs the native for each option on a shared state (the
// argument area resets to the frame base between calls) and returns the
// pushed result per call.
type stateRunner struct {
	L    *runtime.State
	base int
}

func newStateRunner() *stateRunner {
	L := runtime.NewState()
	return &stateRunner{L: L, base: L.Ci().Func + 1}
}

func (r *stateRunner) call(t *testing.T, args ...value.Value) value.Value {
	t.Helper()
	if err := r.L.SetTop(r.base); err != nil {
		t.Fatal(err)
	}
	if err := r.L.PushMany(args); err != nil {
		t.Fatal(err)
	}
	n, err := CollectgarbageNative(r.L)
	if err != nil {
		t.Fatalf("native %v: %v", args, err)
	}
	if n != 1 {
		t.Fatalf("native %v: nresults = %d, want 1", args, n)
	}
	return r.L.Get(r.L.Top() - 1)
}

func TestCollectgarbageDefaultOption(t *testing.T) {
	// No argument: luaL_checkoption's def "collect" (lbaselib.c:204) ->
	// the default arm -> integer 0 (cg01 golden line 1).
	got := callGC(t)
	if got.Kind() != value.KindInt || got.Int() != 0 {
		t.Errorf("default option = %v (%s), want integer 0", got, got.TypeName())
	}
}

func TestCollectgarbageControlOptions(t *testing.T) {
	// stop/restart/collect -> integer 0 (cg01); isrunning -> boolean
	// (cg02: a fresh state runs — the construction-time stop is cleared).
	for _, op := range []string{"stop", "restart", "collect"} {
		got := callGC(t, value.Str(op))
		if got.Kind() != value.KindInt || got.Int() != 0 {
			t.Errorf("%s = %v (%s), want integer 0", op, got, got.TypeName())
		}
	}
	if got := callGC(t, value.Str("isrunning")); got.Kind() != value.KindBool || !got.Bool() {
		t.Errorf("isrunning = %v, want boolean true", got)
	}
}

func TestCollectgarbageCountShape(t *testing.T) {
	// count -> the KB float k + b/1024 (lbaselib.c:216). The absolute
	// value is the structural-estimate caliber (TD-005(7)) — pin the
	// shape and the split arithmetic against the ledger.
	r := newStateRunner()
	got := r.call(t, value.Str("count"))
	if got.Kind() != value.KindFloat {
		t.Fatalf("count = %v (%s), want a float number", got, got.TypeName())
	}
	total := r.L.GCGroup().Ledger.Total()
	want := float64(int32(total>>10)) + float64(int32(total&0x3ff))/1024.0
	if got.Float() != want {
		t.Errorf("count = %v, want %v", got.Float(), want)
	}
}

func TestCollectgarbageStepBoolean(t *testing.T) {
	// step -> boolean (lbaselib.c:219-221); the truth value is the
	// cycle-end signal (heap-caliber — the integration battery pins the
	// cg04 goldens; the runtime unit tests pin the mechanism).
	got := callGC(t, value.Str("step"), value.Int(0))
	if got.Kind() != value.KindBool {
		t.Errorf("step = %v (%s), want boolean", got, got.TypeName())
	}
}

func TestCollectgarbageSetPauseChoreography(t *testing.T) {
	// The cg03 golden sequence — one shared state (the parameters persist
	// across calls), the argument area reset between calls. Pure
	// arithmetic: the truncation goldens (5000 -> 904, 4294967596 -> 300)
	// transfer exactly.
	r := newStateRunner()
	seq := []struct {
		args []value.Value
		want int64
	}{
		{[]value.Value{value.Str("setpause")}, 200},
		{[]value.Value{value.Str("setpause"), value.Int(300)}, 0},
		{[]value.Value{value.Str("setpause")}, 300},
		{[]value.Value{value.Str("setstepmul")}, 100},
		{[]value.Value{value.Str("setstepmul"), value.Int(400)}, 0},
		{[]value.Value{value.Str("setpause"), value.Int(5000)}, 0},
		{[]value.Value{value.Str("setpause")}, 904},
		{[]value.Value{value.Str("setpause"), value.Int(4294967596)}, 0},
		{[]value.Value{value.Str("setpause")}, 300},
	}
	for i, s := range seq {
		got := r.call(t, s.args...)
		if got.Kind() != value.KindInt || got.Int() != s.want {
			t.Errorf("step %d: %v = %v (%s), want integer %d", i, s.args, got, got.TypeName(), s.want)
		}
	}
}

func TestCollectgarbageModeNames(t *testing.T) {
	// cg05 shape: incremental reports the PRE-switch mode name —
	// "incremental" in golua54's embedded-default context (the official
	// CLI's generational startup, lua.c:645-646, is a Phase 10
	// registration; cg05b pinned the CLI-side alternation for it).
	got := callGC(t, value.Str("incremental"))
	if got.Kind() != value.KindString || got.Str() != "incremental" {
		t.Errorf("incremental = %v, want string \"incremental\"", got)
	}
}

func TestCollectgarbageIncParams(t *testing.T) {
	// cg05's second half: GCINC(300, 400, 20) then setpause/setstepmul
	// read back 300/400 — the parameters land through the runtime mirror.
	r := newStateRunner()
	mode := r.call(t, value.Str("incremental"), value.Int(300), value.Int(400), value.Int(20))
	if mode.Kind() != value.KindString || mode.Str() != "incremental" {
		t.Fatalf("mode = %v, want \"incremental\"", mode)
	}
	if p := r.call(t, value.Str("setpause")); p.Int() != 300 {
		t.Errorf("setpause after GCINC(300,...) = %v, want 300", p)
	}
	if m := r.call(t, value.Str("setstepmul")); m.Int() != 400 {
		t.Errorf("setstepmul after GCINC(...,400,...) = %v, want 400", m)
	}
}

func TestCollectgarbageGenerational(t *testing.T) {
	// GC-004 live (was the registered boundary error): the switch reports
	// the PRE-switch mode name — a fresh state is incremental, so
	// collectgarbage("generational") returns "incremental" and lands the
	// kind (probe gn03 pins the script-visible alternation). The argument
	// errors still precede the switch — the official reads minormul/
	// majormul first (lbaselib.c:238-243).
	r := newStateRunner()
	got := r.call(t, value.Str("generational"))
	if got.Kind() != value.KindString || got.Str() != "incremental" {
		t.Errorf("generational from incremental = %v (%s), want string \"incremental\"",
			got, got.TypeName())
	}
	if r.L.GCGroup().GcKind != gc.KGCGen {
		t.Errorf("kind = %d after the switch, want KGCGen", r.L.GCGroup().GcKind)
	}
	// The parameter calibers through the library chain (gn03's 30/150):
	// minormul RAW 30, majormul ÷4 -> 37 stored -> 148 read back. The
	// second switch's return is the pre-switch name "generational" now.
	got = r.call(t, value.Str("generational"), value.Int(30), value.Int(150))
	if got.Kind() != value.KindString || got.Str() != "generational" {
		t.Errorf("generational from generational = %v, want \"generational\"", got)
	}
	g := r.L.GCGroup()
	if g.GenMinorMul != 30 || g.GetMajorMul() != 148 {
		t.Errorf("gen params = (%d, %d), want (30, 148)", g.GenMinorMul, g.GetMajorMul())
	}
	// The argument errors precede the switch (unchanged from the boundary
	// era — the opt chain runs before the runtime call).
	argErr := callGCErr(t, value.Str("generational"), value.Float(2.5))
	wantArg := "bad argument #2 to 'collectgarbage' (number has no integer representation)"
	if argErr != wantArg {
		t.Errorf("arg-before-switch message = %q, want %q", argErr, wantArg)
	}
}

func TestCollectgarbageInvalidOption(t *testing.T) {
	// The message vocabulary (cg07 family, official 5.4.9 verbatim — the
	// caught object is BARE, probe cg09).
	cases := []struct {
		args []value.Value
		want string
	}{
		{[]value.Value{value.Str("countb")},
			"bad argument #1 to 'collectgarbage' (invalid option 'countb')"},
		{[]value.Value{value.Str("COUNT")},
			"bad argument #1 to 'collectgarbage' (invalid option 'COUNT')"},
		{[]value.Value{value.Str("")},
			"bad argument #1 to 'collectgarbage' (invalid option '')"},
		{[]value.Value{value.Int(42)}, // optstring coerces numbers BEFORE the scan
			"bad argument #1 to 'collectgarbage' (invalid option '42')"},
		{[]value.Value{value.Float(1.5)},
			"bad argument #1 to 'collectgarbage' (invalid option '1.5')"},
		{[]value.Value{value.Bool(true)},
			"bad argument #1 to 'collectgarbage' (string expected, got boolean)"},
	}
	for _, c := range cases {
		if got := callGCErr(t, c.args...); got != c.want {
			t.Errorf("%v: message = %q, want %q", c.args, got, c.want)
		}
	}
}

func TestCollectgarbageOptIntegerVocabulary(t *testing.T) {
	// The intererror arms (lauxlib.c:437-442) + the string coercion
	// (cg07c/f/g/i/l goldens) + the argument-index plumbing (#2 for step,
	// #3 for incremental's stepmul).
	cases := []struct {
		args []value.Value
		want string
	}{
		{[]value.Value{value.Str("step"), value.Float(2.5)},
			"bad argument #2 to 'collectgarbage' (number has no integer representation)"},
		{[]value.Value{value.Str("step"), value.Str("10.5")},
			"bad argument #2 to 'collectgarbage' (number has no integer representation)"},
		{[]value.Value{value.Str("step"), value.Bool(true)},
			"bad argument #2 to 'collectgarbage' (number expected, got boolean)"},
		{[]value.Value{value.Str("step"), value.Str("abc")},
			"bad argument #2 to 'collectgarbage' (number expected, got string)"},
		{[]value.Value{value.Str("setpause"), value.Float(2.7)},
			"bad argument #2 to 'collectgarbage' (number has no integer representation)"},
		// The GCINC/GCGEN argument arms — the official reads pause/
		// stepmul/stepsize and minormul/majormul in order (lbaselib.c:
		// 239-248), so each argument index reports its own number.
		{[]value.Value{value.Str("incremental"), value.Str("x")},
			"bad argument #2 to 'collectgarbage' (number expected, got string)"},
		{[]value.Value{value.Str("incremental"), value.Int(1), value.Str("y")},
			"bad argument #3 to 'collectgarbage' (number expected, got string)"},
		{[]value.Value{value.Str("incremental"), value.Int(1), value.Int(2), value.Str("z")},
			"bad argument #4 to 'collectgarbage' (number expected, got string)"},
		{[]value.Value{value.Str("generational"), value.Int(1), value.Str("y")},
			"bad argument #3 to 'collectgarbage' (number expected, got string)"},
	}
	for _, c := range cases {
		if got := callGCErr(t, c.args...); got != c.want {
			t.Errorf("%v: message = %q, want %q", c.args, got, c.want)
		}
	}
	// The coercion successes: numeric strings and integral floats convert
	// (cg07d/h: step("100") runs; cg07j: step("1e2") -> 100; cg07k:
	// step(300.0) runs).
	for _, arg := range []value.Value{
		value.Str("100"), value.Str("1e2"), value.Float(300.0), value.Int(7),
	} {
		got := callGC(t, value.Str("step"), arg)
		if got.Kind() != value.KindBool {
			t.Errorf("step(%v) = %v, want boolean", arg, got)
		}
	}
}

func TestCollectgarbageNilArguments(t *testing.T) {
	// The lua_isnoneornil arms of the opt chain (lauxlib.c's luaL_opt/
	// luaL_optlstring): nil counts as absent — the official probe
	// (2026-12-15): collectgarbage(nil) -> 0 (the "collect" default),
	// collectgarbage("step", nil) -> a basic step, collectgarbage(
	// "setpause", nil) -> 200 (sets 0, returns the fresh previous value).
	if got := callGC(t, value.Nil()); got.Kind() != value.KindInt || got.Int() != 0 {
		t.Errorf("collectgarbage(nil) = %v (%s), want integer 0", got, got.TypeName())
	}
	r := newStateRunner()
	if got := r.call(t, value.Str("step"), value.Nil()); got.Kind() != value.KindBool {
		t.Errorf("step(nil) = %v (%s), want boolean (the basic step)", got, got.TypeName())
	}
	if got := r.call(t, value.Str("setpause"), value.Nil()); got.Kind() != value.KindInt || got.Int() != 200 {
		t.Errorf("setpause(nil) = %v (%s), want integer 200", got, got.TypeName())
	}
}

func TestCollectgarbageGenerationalModeName(t *testing.T) {
	// pushmode's mapping formula (lbaselib.c:184-192): any oldmode other
	// than LUA_GCINC renders "generational". GC-004: script-reachable now
	// (switch to generational, then incremental reports "generational") —
	// pinned both synthetically and through the real switch below.
	r := newStateRunner()
	r.L.GCGroup().GcKind = gc.KGCGen
	got := r.call(t, value.Str("incremental"))
	if got.Kind() != value.KindString || got.Str() != "generational" {
		t.Errorf("incremental with KGCGen kind = %v (%s), want \"generational\"",
			got, got.TypeName())
	}
	// The real chain: switch to generational, then incremental must report
	// "generational" (the pre-switch name) and land KGCInc.
	r2 := newStateRunner()
	r2.call(t, value.Str("generational"))
	got = r2.call(t, value.Str("incremental"))
	if got.Kind() != value.KindString || got.Str() != "generational" {
		t.Errorf("incremental after the real switch = %v, want \"generational\"", got)
	}
	if r2.L.GCGroup().GcKind != gc.KGCInc {
		t.Errorf("kind = %d, want KGCInc", r2.L.GCGroup().GcKind)
	}
}

func TestCollectgarbageInternalStopNil(t *testing.T) {
	// The GCSTPGC gate's library mapping: every option's -1 becomes the
	// luaL_pushfail nil (the checkvalres arms) — including pushmode's -1
	// arm (incremental/generational -> nil, NOT the boundary error: the
	// gate precedes the GCGen case, lapi.c:1140). Unreachable from scripts
	// until GC-006/007 — set the flag directly (the same shape as the
	// runtime gate test).
	r := newStateRunner()
	r.L.GCGroup().GcStp = gc.GcStpGc // the gate flag itself: gcstp & GCSTPGC
	for _, op := range []string{
		"stop", "restart", "collect", "count", "step",
		"setpause", "setstepmul", "isrunning", "generational", "incremental",
	} {
		got := r.call(t, value.Str(op))
		if !got.IsNil() {
			t.Errorf("%s = %v (%s), want nil (pushfail)", op, got, got.TypeName())
		}
	}
	// The flag survives: the gated calls had no side effects.
	if r.L.GCGroup().GcStp != gc.GcStpGc {
		t.Errorf("gcstp changed by the gated calls")
	}
}
