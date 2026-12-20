package string

// STD-002 commit B unit tests: stringmetamethods (lstrlib.c:253-343) — the
// arith family, tonum, trymt, getMetaField and createMetatable. Every
// expected value and message below was derived from the official Lua 5.4.9
// FIRST (golden t08 plus the probes recorded in /tmp/std002/GOLDENS.txt,
// captured 2026-12-16 from ~/code/lua-ref), then encoded here; the
// implementation was matched to them, never the reverse.
//
// Bare-state shape: no caller frame, so libError stays bare (the official's
// pcall-direct shapes) and the t08 decorated "t08.lua:N:" prefixes are
// covered by the harness end-to-end run. The VM passes the __unm operand
// TWICE (lvm.c:1560 trybinTM(rb, rb) — probed: select("#", ...) == 2), so
// the arithUnm cases push the operand twice, mirroring the call site.

import (
	"math"
	"testing"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// callArith runs an arith native on a fresh bare state with the given
// arguments (already call-site shaped: __unm receives its operand twice)
// and returns the single result as a value.
func callArith(t *testing.T, fn runtime.NativeFunc, args ...value.Value) value.Value {
	t.Helper()
	out := callBase(t, fn, args...)
	if len(out) != 1 {
		t.Fatalf("nresults = %d, want 1", len(out))
	}
	return out[0]
}

// wantNum asserts the result is the expected number (int/float kind and
// value), reporting the actual kind on mismatch.
func wantNum(t *testing.T, got value.Value, wantKind value.Kind, want float64, label string) {
	t.Helper()
	if got.Kind() != wantKind {
		t.Fatalf("%s: result kind = %s, want %v", label, got.TypeName(), wantKind)
	}
	var f float64
	if wantKind == value.KindInt {
		f = float64(got.Int())
	} else {
		f = got.Float()
	}
	if f != want {
		t.Errorf("%s: result = %v, want %v", label, got, want)
	}
}

// ---- arith_add (golden t08 lines 4-5, probes) ----

func TestArithAdd(t *testing.T) {
	cases := []struct {
		a, b     value.Value
		wantKind value.Kind
		want     float64
		label    string
	}{
		{value.Str("10"), value.Int(5), value.KindInt, 15, `"10" + 5`},           // t08:4
		{value.Str("10"), value.Str("2.5"), value.KindFloat, 12.5, `"10"+"2.5"`}, // t08:5
		{value.Int(5), value.Str("10"), value.KindInt, 15, `5 + "10"`},           // probe
		{value.Float(1.5), value.Int(1), value.KindFloat, 2.5, `1.5 + 1`},
		{value.Str(" 10 "), value.Int(0), value.KindInt, 10, `" 10 " + 0`}, // probe
		{value.Str("0x10"), value.Int(0), value.KindInt, 16, `"0x10" + 0`}, // probe
		{value.Str("10\n"), value.Int(0), value.KindInt, 10, `"10\n" + 0`}, // probe
	}
	for _, c := range cases {
		got := callArith(t, arithAdd, c.a, c.b)
		wantNum(t, got, c.wantKind, c.want, c.label)
	}
}

func TestArithAddFailures(t *testing.T) {
	// trymt messages: the operand type ORDER is preserved (probes:
	// ("s")+1 vs 1+("s"); KI-020 records both official shapes).
	cases := []struct {
		a, b  value.Value
		want  string
		label string
	}{
		{value.Str("abc"), value.Int(1), "attempt to add a 'string' with a 'number'", `"abc"+1`},         // t08:15
		{value.Str("abc"), value.Float(1.5), "attempt to add a 'string' with a 'number'", `"abc"+1.5`},   // t08:16
		{value.Str("abc"), value.Str("def"), "attempt to add a 'string' with a 'string'", `"abc"+"def"`}, // t08:17
		{value.Int(1), value.Str("abc"), "attempt to add a 'number' with a 'string'", `1+"abc"`},         // t08:18
		{value.Bool(true), value.Str("1"), "attempt to add a 'boolean' with a 'string'", `true+"1"`},     // probe
		{value.Str("inf"), value.Int(0), "attempt to add a 'string' with a 'number'", `"inf"+0`},         // probe: Str2Num rejects inf/nan
		{value.Str("nan"), value.Int(0), "attempt to add a 'string' with a 'number'", `"nan"+0`},         // probe
		{value.Str("10abc"), value.Int(0), "attempt to add a 'string' with a 'number'", `"10abc"+0`},     // partial consumption fails
	}
	for _, c := range cases {
		if got := callBaseErr(t, arithAdd, c.a, c.b); got != c.want {
			t.Errorf("%s: error = %q, want %q", c.label, got, c.want)
		}
	}
	// tonum does NOT coerce via __tostring (probe: ("1") + table-with-
	// __tostring-"5" -> "attempt to add a 'string' with a 'table'"; the
	// official lua_tolstring converts only numbers — cvt2str, lapi.c).
	tbl := mkTableStr(t) // empty table (no __add either)
	if got := callBaseErr(t, arithAdd, value.Str("1"), tbl); got != "attempt to add a 'string' with a 'table'" {
		t.Errorf(`"1" + {} : error = %q`, got)
	}
}

// ---- arith_sub / arith_mul / arith_mod (golden t08 lines 4, 19-20, probes) ----

func TestArithSubMulMod(t *testing.T) {
	wantNum(t, callArith(t, arithSub, value.Str("10"), value.Int(3)),
		value.KindInt, 7, `"10" - 3`)
	wantNum(t, callArith(t, arithMul, value.Str("2.5"), value.Int(4)),
		value.KindFloat, 10.0, `"2.5" * 4`) // t08:4 — float promotion
	wantNum(t, callArith(t, arithMul, value.Str("0x10"), value.Int(2)),
		value.KindInt, 32, `"0x10" * 2`) // probe
	wantNum(t, callArith(t, arithMod, value.Str("9"), value.Int(4)),
		value.KindInt, 1, `"9" % 4`) // t08:4
	if got := callBaseErr(t, arithSub, value.Str("abc"), value.Int(2)); got != "attempt to sub a 'string' with a 'number'" {
		t.Errorf(`"abc" - 2: error = %q`, got) // t08:19
	}
	if got := callBaseErr(t, arithMul, value.Str("abc"), value.Str("abc")); got != "attempt to mul a 'string' with a 'string'" {
		t.Errorf(`"abc" * "abc": error = %q`, got) // t08:20
	}
	// Zero divisor: luaV_mod raises through luaG_runerror — BARE from this
	// C frame (probe: ("9") % 0 -> "attempt to perform 'n%0'").
	if got := callBaseErr(t, arithMod, value.Str("9"), value.Int(0)); got != "attempt to perform 'n%0'" {
		t.Errorf(`"9" %% 0: error = %q`, got)
	}
	// Float path: fmod with a zero divisor is NaN, no error (probe:
	// ("9e0") % 0 -> -nan).
	got := callArith(t, arithMod, value.Str("9e0"), value.Int(0))
	if got.Kind() != value.KindFloat || !math.IsNaN(got.Float()) {
		t.Errorf(`"9e0" %% 0 = %v, want NaN float`, got)
	}
	if got := callBaseErr(t, arithMod, value.Str("abc"), value.Str("def")); got != "attempt to mod a 'string' with a 'string'" {
		t.Errorf(`"abc" %% "def": error = %q`, got) // probe
	}
}

// ---- arith_pow / arith_div / arith_idiv (golden t08 lines 4-5, 30, probes) ----

func TestArithPowDivIDiv(t *testing.T) {
	wantNum(t, callArith(t, arithPow, value.Str("3"), value.Int(2)),
		value.KindFloat, 9.0, `"3" ^ 2`) // t08:5 — pow is always float
	wantNum(t, callArith(t, arithDiv, value.Str("100"), value.Int(4)),
		value.KindFloat, 25.0, `"100" / 4`) // t08:5 — div is always float
	wantNum(t, callArith(t, arithIdiv, value.Str("1e2"), value.Int(3)),
		value.KindFloat, 33.0, `"1e2" // 3`) // t08:4 — float idiv floors
	if got := callBaseErr(t, arithPow, value.Str("abc"), value.Int(2)); got != "attempt to pow a 'string' with a 'number'" {
		t.Errorf(`"abc" ^ 2: error = %q`, got) // probe
	}
	if got := callBaseErr(t, arithIdiv, value.Str("abc"), value.Int(2)); got != "attempt to idiv a 'string' with a 'number'" {
		t.Errorf(`"abc" // 2: error = %q`, got) // t08:30
	}
	// Zero divisors (probes): integer path raises BARE from the C frame;
	// float path yields inf with no error.
	if got := callBaseErr(t, arithIdiv, value.Str("9"), value.Int(0)); got != "attempt to divide by zero" {
		t.Errorf(`"9" // 0: error = %q`, got)
	}
	got := callArith(t, arithIdiv, value.Str("9e0"), value.Int(0))
	if got.Kind() != value.KindFloat || !math.IsInf(got.Float(), 1) {
		t.Errorf(`"9e0" // 0 = %v, want +inf float`, got)
	}
}

// ---- arith_unm (golden t08 line 5, probes) ----

func TestArithUnm(t *testing.T) {
	// The VM passes the operand twice (lvm.c:1560) — mirror the call site.
	wantNum(t, callArith(t, arithUnm, value.Str("7"), value.Str("7")),
		value.KindInt, -7, `-"7"`) // t08:5
	wantNum(t, callArith(t, arithUnm, value.Str("7.5"), value.Str("7.5")),
		value.KindFloat, -7.5, `-"7.5"`) // probe
	wantNum(t, callArith(t, arithUnm, value.Int(7), value.Int(7)),
		value.KindInt, -7, `-7`) // number arm: tonum pushes copies
	if got := callBaseErr(t, arithUnm, value.Str("abc"), value.Str("abc")); got != "attempt to unm a 'string' with a 'string'" {
		t.Errorf(`-"abc": error = %q`, got) // probe
	}
}

// ---- trymt delegation (probes) ----

func TestTrymtDelegation(t *testing.T) {
	// op2's METATABLE carries __add (the official setmetatable shape):
	// tonum(op2) fails, trymt finds the field, lua_insert reorders and
	// lua_call runs it with (op1, op2) — the official probe: ("5") +
	// setmetatable({}, {__add = function() return 7 end}) == 7, and the
	// metamethod saw the original operands ("5", the table).
	//
	// The argc check is the events.lua:160 shape: the suite's metamethods
	// pass their arguments through ("return (...)") and capture them
	// (cap = {[0] = op, ...}), so a call with the wrong count changes the
	// RESULT, not just an observable side channel. Raw slot reads alone
	// cannot see the count — the operands sit in the slots either way —
	// so the frame's real top (L.Top(), past the arguments) is the
	// argc-bearing signal (CONF-001: trymt called with nargs=0 because
	// top was never extended past base+2).
	var gotArgs []value.Value
	gotArgc := -1
	u := runtime.WrapFunction(&runtime.Function{
		Native: func(L *runtime.State) (int, error) {
			gotArgc = L.Top() - L.Ci().Func - 1
			gotArgs = []value.Value{L.Get(L.Ci().Func + 1), L.Get(L.Ci().Func + 2)}
			return 1, L.Push(value.Int(7))
		},
	})
	mt := table.New()
	if err := mt.Set(value.Str("__add"), u); err != nil {
		t.Fatal(err)
	}
	host := table.New()
	host.SetMetatable(mt)
	got := callArith(t, arithAdd, value.Str("5"), host.Wrap())
	if got.Kind() != value.KindInt || got.Int() != 7 {
		t.Errorf(`"5" + host = %v, want 7`, got)
	}
	if gotArgc != 2 {
		t.Errorf("metamethod argc = %d, want 2 (lua_call(L, 2, 1))", gotArgc)
	}
	if len(gotArgs) != 2 || gotArgs[0].Str() != "5" || gotArgs[1].Kind() != value.KindTable {
		t.Errorf("metamethod args = %v %v, want the original operands", gotArgs[0], gotArgs[1])
	}
	// The events.lua:160 passthrough shape: a metamethod that RETURNS its
	// arguments must hand the first one back as the expression's result
	// ('5' + b == '5') — with a broken argc the passthrough returns nil.
	u2 := runtime.WrapFunction(&runtime.Function{
		Native: func(L *runtime.State) (int, error) {
			return 1, L.Push(L.Get(L.Ci().Func + 1))
		},
	})
	mt2 := table.New()
	if err := mt2.Set(value.Str("__add"), u2); err != nil {
		t.Fatal(err)
	}
	host2 := table.New()
	host2.SetMetatable(mt2)
	got2 := callArith(t, arithAdd, value.Str("5"), host2.Wrap())
	if got2.Kind() != value.KindString || got2.Str() != "5" {
		t.Errorf(`"5" + passthrough-host = %v, want "5" (events.lua:160)`, got2)
	}
	// op2's metatable carries a NON-FUNCTION __add: the official proceeds to
	// lua_call, which fails inside the call machinery ("attempt to call a
	// boolean value" / "...a number value" — probed).
	for _, bad := range []struct {
		v    value.Value
		want string
	}{
		{value.Bool(false), "attempt to call a boolean value"},
		{value.Int(5), "attempt to call a number value"},
	} {
		badMt := table.New()
		if err := badMt.Set(value.Str("__add"), bad.v); err != nil {
			t.Fatal(err)
		}
		badHost := table.New()
		badHost.SetMetatable(badMt)
		if got := callBaseErr(t, arithAdd, value.Str("abc"), badHost.Wrap()); got != bad.want {
			t.Errorf("__add = %v: error = %q, want %q", bad.v, got, bad.want)
		}
	}
}

// ---- createMetatable + the GC markmt arm (STD-002) ----

func TestMetatableSurvivesFullGC(t *testing.T) {
	// The official marks the type-default metatables in the atomic phase
	// (markmt, lgc.c:335-339 at :1541). golua54 mirrors the string slot:
	// after a full collection the metatable must still be BLACK — born
	// white and reachable only through the group slot, an unmarked metatable
	// would be swept (the regression this pins: the markmt arm).
	L := runtime.NewState()
	if _, err := NewLib(L); err != nil {
		t.Fatal(err)
	}
	mt := L.StringMetatable()
	if mt == nil {
		t.Fatal("StringMetatable = nil after NewLib")
	}
	obj := mt.Wrap().Object()
	// The metatable is unlinked until first Lua-visible sighting (design D's
	// lazy net — markObject chains it): the official chains it at
	// lua_setmetatable time, but golua54's only writer before the first
	// collection is the group slot itself.
	if obj.GC.IsLinked() {
		t.Fatalf("fresh metatable already linked — expected the lazy net")
	}
	L.FullGC(false)
	// The markmt arm (atomicPhase, lgc.c:1541) must have chained it: nothing
	// else in this bare state can see the metatable (the group slot is a Go
	// root, invisible to the Lua-layer walker), so an unlinked metatable
	// after the cycle means the arm never ran — and the next sweep would
	// drop it from allgc with the ledger (the official frees it outright).
	// Survivors end the cycle RE-WHITENED (SweepList's maskgcbits recolor),
	// so the liveness signal here is the chain, not the black bit.
	if !obj.GC.IsLinked() {
		t.Fatal("metatable not linked after FullGC — markmt arm did not run")
	}
	// A second cycle keeps it alive and functional (the arm re-marks it
	// every atomic phase; the white gate skips the already-colored object).
	L.FullGC(false)
	if !obj.GC.IsLinked() {
		t.Fatal("metatable lost from allgc across two cycles")
	}
	// Still functional after the cycle.
	if mt.Get(value.Str("__add")).Kind() != value.KindFunction {
		t.Error("mt.__add lost after FullGC")
	}
	if mt.Get(value.Str("__index")).Kind() != value.KindTable {
		t.Error("mt.__index lost after FullGC")
	}
}
