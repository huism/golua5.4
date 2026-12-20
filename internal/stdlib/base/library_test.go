package base

// STD-001 unit tests for the base library surface — the bare-state pattern of
// the collectgarbage tests (NewState + PushMany + direct native call; the
// frame geometry Ci().Func+arg matches the VM call site). Every expected
// value and message below was derived from the official Lua 5.4.9 FIRST
// (probes b01-b09, 2026-12-15, captured from ~/code/lua-ref), then encoded
// here; the implementation was matched to them, never the reverse. The
// end-to-end batteries run through the harness in tests/integration.

import (
	"errors"
	"math"
	"testing"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
	// ipairsaux reads through runtime.GetIndexed, whose metamethod-aware
	// implementation the vm package registers at init (wire.go STD-003
	// seams) — the blank import wires the hook for the bare-state tests.
	_ "github.com/huism/golua54/internal/vm"
)

// callBase runs the native on a fresh bare state with the given arguments and
// returns the n results it pushed (the top n stack values). It fails the test
// if the native returns a Go/Lua error — use callBaseErr for those.
func callBase(t *testing.T, fn runtime.NativeFunc, args ...value.Value) []value.Value {
	t.Helper()
	L := runtime.NewState()
	if err := L.PushMany(args); err != nil {
		t.Fatal(err)
	}
	n, err := fn(L)
	if err != nil {
		t.Fatalf("native: %v", err)
	}
	if n < 0 || n > L.GetTop() {
		t.Fatalf("nresults = %d, top = %d", n, L.GetTop())
	}
	start := L.Top() - n
	out := make([]value.Value, n)
	for i := range out {
		out[i] = L.Get(start + i)
	}
	return out
}

// callBaseErr runs the native and returns the Lua error message. C-frame
// errors arrive bare (the p39/p41b convention): the official's raise-time
// decoration — luaL_error -> luaL_where(L, 1) (lauxlib.c:235-243) — yields ""
// for a C caller frame (no line), so the message carries no "src:line:" prefix.
// The CLI msghandler (lua.c:135-147) only APPENDS the stack traceback to
// uncaught output; it never adds the position prefix (the "src:line:" on a
// Lua-frame error is luaL_where at the raise site, not the msghandler).
func callBaseErr(t *testing.T, fn runtime.NativeFunc, args ...value.Value) string {
	t.Helper()
	L := runtime.NewState()
	if err := L.PushMany(args); err != nil {
		t.Fatal(err)
	}
	_, err := fn(L)
	if err == nil {
		t.Fatal("want a Lua error")
	}
	var luaErr *runtime.Error
	if !errors.As(err, &luaErr) {
		t.Fatalf("err = %v (%T), want *runtime.Error", err, err)
	}
	return luaErr.Value.Str()
}

// mkTable builds a table with the given key/value pairs (insertion order).
func mkTable(t *testing.T, kvs ...value.Value) *table.Table {
	t.Helper()
	tbl := table.New()
	for i := 0; i+1 < len(kvs); i += 2 {
		if err := tbl.Set(kvs[i], kvs[i+1]); err != nil {
			t.Fatal(err)
		}
	}
	return tbl
}

// ---- luaB_type ----

func TestTypeNative(t *testing.T) {
	// probe b01 golden line 1, verbatim.
	tbl := table.New()
	cases := []struct {
		in   value.Value
		want string
	}{
		{value.Nil(), "nil"},
		{value.Bool(true), "boolean"},
		{value.Bool(false), "boolean"},
		{value.Int(1), "number"},
		{value.Float(1.5), "number"},
		{value.Str("s"), "string"},
		{tbl.Wrap(), "table"},
		{runtime.WrapFunction(&runtime.Function{Native: TypeNative}), "function"},
	}
	for _, c := range cases {
		got := callBase(t, TypeNative, c.in)
		if len(got) != 1 || got[0].Kind() != value.KindString || got[0].Str() != c.want {
			t.Errorf("type(%v) = %v, want %q", c.in.TypeName(), got, c.want)
		}
	}
	// probe b01 line 2: a missing argument is "value expected" (luaL_checkany).
	msg := callBaseErr(t, TypeNative)
	if msg != "bad argument #1 to 'type' (value expected)" {
		t.Errorf("type() message = %q", msg)
	}
	// nil is "any" — type(nil) is fine, but a bare type() is not (covered above).
}

// ---- luaB_tonumber ----

func TestNumberNativeStandard(t *testing.T) {
	// probe b02 golden line 1 + line 2, verbatim.
	num := []struct {
		in   value.Value
		want value.Value
	}{
		{value.Int(10), value.Int(10)},
		{value.Str("10"), value.Int(10)},
		{value.Str("10.5"), value.Float(10.5)},
		{value.Str("0x1F"), value.Int(31)},
		{value.Str("1e2"), value.Float(100)},
		{value.Str(" 42 "), value.Int(42)}, // l_str2int skips surrounding spaces
	}
	for _, c := range num {
		got := callBase(t, NumberNative, c.in)
		if len(got) != 1 || !value.Equal(got[0], c.want) {
			t.Errorf("tonumber(%v) = %v (%s), want %v", c.in, got[0], got[0].TypeName(), c.want)
		}
	}
	// pushfail nils (conversion failed; NOT errors).
	for _, in := range []value.Value{
		value.Str("123abc"), value.Str("abc"), value.Str(""),
		value.Bool(true), table.New().Wrap(), value.Nil(),
	} {
		got := callBase(t, NumberNative, in)
		if len(got) != 1 || !got[0].IsNil() {
			t.Errorf("tonumber(%v) = %v, want nil (pushfail)", in, got)
		}
	}
	// probe b02 line 3: a missing argument is "value expected".
	msg := callBaseErr(t, NumberNative)
	if msg != "bad argument #1 to 'tonumber' (value expected)" {
		t.Errorf("tonumber() message = %q", msg)
	}
}

func TestNumberNativeBase(t *testing.T) {
	// probe b03/b03b goldens, verbatim.
	ok := []struct {
		s    string
		base int64
		want int64
	}{
		{"1z", 36, 71}, {"777", 8, 511}, {"111", 2, 7}, {"FF", 16, 255},
		{"  -1f  ", 16, -31}, // spaces around an optional sign; two's complement
	}
	for _, c := range ok {
		got := callBase(t, NumberNative, value.Str(c.s), value.Int(c.base))
		if len(got) != 1 || got[0].Kind() != value.KindInt || got[0].Int() != c.want {
			t.Errorf("tonumber(%q, %d) = %v, want %d", c.s, c.base, got, c.want)
		}
	}
	// pushfail nils (invalid digit for the base / not an integer).
	for _, c := range []struct {
		s    string
		base int64
	}{
		{"9", 2},     // digit >= base
		{"10.5", 10}, // not a whole-string integer
	} {
		got := callBase(t, NumberNative, value.Str(c.s), value.Int(c.base))
		if len(got) != 1 || !got[0].IsNil() {
			t.Errorf("tonumber(%q, %d) = %v, want nil", c.s, c.base, got)
		}
	}
	// error vocabulary (probe b03b).
	errCases := []struct {
		args []value.Value
		want string
	}{
		{[]value.Value{value.Int(10), value.Int(10)},
			"bad argument #1 to 'tonumber' (string expected, got number)"},
		{[]value.Value{value.Str("10"), value.Int(1)},
			"bad argument #2 to 'tonumber' (base out of range)"},
		{[]value.Value{value.Str("10"), value.Int(37)},
			"bad argument #2 to 'tonumber' (base out of range)"},
		{[]value.Value{value.Bool(true), value.Int(10)},
			"bad argument #1 to 'tonumber' (string expected, got boolean)"},
	}
	for _, c := range errCases {
		if got := callBaseErr(t, NumberNative, c.args...); got != c.want {
			t.Errorf("%v: message = %q, want %q", c.args, got, c.want)
		}
	}
}

func TestNumberNativeNilBaseArg(t *testing.T) {
	// lua_isnoneornil(L, 2): an explicit nil arg 2 selects the STANDARD branch,
	// and tonumber(10, nil) -> 10 (the arg-1 number is returned; the nil is
	// dropped by lua_settop(L, 1)). This pins the SetTop(funcIdx+2) geometry.
	got := callBase(t, NumberNative, value.Int(10), value.Nil())
	if len(got) != 1 || got[0].Kind() != value.KindInt || got[0].Int() != 10 {
		t.Errorf("tonumber(10, nil) = %v (%s), want integer 10", got[0], got[0].TypeName())
	}
	// Discriminating case: "1z" under the STANDARD branch is not a decimal/hex
	// number -> nil (base 36 would give 71), proving arg2=nil took the standard
	// arm (lua_stringtonumber, lbaselib.c:88-90).
	got = callBase(t, NumberNative, value.Str("1z"), value.Nil())
	if len(got) != 1 || !got[0].IsNil() {
		t.Errorf(`tonumber("1z", nil) = %v, want nil (standard branch)`, got)
	}
}

func TestBStr2Int(t *testing.T) {
	// direct mirror test of b_str2int (lbaselib.c:60-78).
	cases := []struct {
		s    string
		base int
		want int64
		ok   bool
	}{
		{"777", 8, 511, true},
		{"  42  ", 10, 42, true},
		{"-ff", 16, -255, true},
		{"+1z", 36, 71, true},
		{"9", 2, 0, false},       // digit >= base
		{"12a", 10, 0, false},    // 'a' invalid in base 10
		{"123abc", 10, 0, false}, // trailing text
		{"", 10, 0, false},       // empty
		{"-", 10, 0, false},      // sign only
		{"  ", 10, 0, false},     // spaces only
	}
	for _, c := range cases {
		n, ok := bStr2Int(c.s, c.base)
		if ok != c.ok || (c.ok && n != c.want) {
			t.Errorf("bStr2Int(%q, %d) = (%d, %v), want (%d, %v)",
				c.s, c.base, n, ok, c.want, c.ok)
		}
	}
}

// ---- luaB_select ----

func TestSelectNative(t *testing.T) {
	// probe b04/b04b goldens, verbatim. The trailing values are already on the
	// stack as arguments, so the returned count selects them.
	a, b, c := value.Str("a"), value.Str("b"), value.Str("c")
	hash := callBase(t, SelectNative, value.Str("#"), value.Int(1), value.Int(2), value.Int(3))
	if len(hash) != 1 || hash[0].Kind() != value.KindInt || hash[0].Int() != 3 {
		t.Errorf(`select("#",1,2,3) = %v, want 3`, hash)
	}
	zero := callBase(t, SelectNative, value.Str("#"))
	if len(zero) != 1 || zero[0].Int() != 0 {
		t.Errorf(`select("#") = %v, want 0`, zero)
	}
	two := callBase(t, SelectNative, value.Int(2), a, b, c)
	if len(two) != 2 || !value.Equal(two[0], b) || !value.Equal(two[1], c) {
		t.Errorf("select(2,a,b,c) = %v, want b c", two)
	}
	neg := callBase(t, SelectNative, value.Int(-1), a, b, c)
	if len(neg) != 1 || !value.Equal(neg[0], c) {
		t.Errorf("select(-1,a,b,c) = %v, want c", neg)
	}
	clamp := callBase(t, SelectNative, value.Int(5), a, b)
	if len(clamp) != 0 {
		t.Errorf("select(5,a,b) = %v, want 0 results (clamped)", clamp)
	}
	// error vocabulary (probe b04 line 5, b04b).
	errCases := []struct {
		args []value.Value
		want string
	}{
		{[]value.Value{value.Int(0), a},
			"bad argument #1 to 'select' (index out of range)"},
		{[]value.Value{value.Int(0)},
			"bad argument #1 to 'select' (index out of range)"},
		{[]value.Value{value.Str("x"), a},
			"bad argument #1 to 'select' (number expected, got string)"},
		{[]value.Value{value.Float(1.5), a, b},
			"bad argument #1 to 'select' (number has no integer representation)"},
	}
	for _, cs := range errCases {
		if got := callBaseErr(t, SelectNative, cs.args...); got != cs.want {
			t.Errorf("%v: message = %q, want %q", cs.args, got, cs.want)
		}
	}
}

// ---- luaB_assert ----

func TestAssertNative(t *testing.T) {
	// probe b05 goldens, verbatim.
	x, y := value.Str("x"), value.Str("y")
	got := callBase(t, AssertNative, value.Int(1), x, y)
	if len(got) != 3 || got[0].Int() != 1 || !value.Equal(got[1], x) || !value.Equal(got[2], y) {
		t.Errorf("assert(1,x,y) = %v, want 1 x y (all arguments)", got)
	}
	got = callBase(t, AssertNative, value.Bool(true))
	if len(got) != 1 || !got[0].IsBool() || !got[0].Bool() {
		t.Errorf("assert(true) = %v, want true", got)
	}
	// failure paths raise (probe b05 lines 3-6). The caught object is bare in
	// the pcall geometry; here (a bare C frame) Where(1) is the base sentinel
	// -> "" -> the message is bare too.
	if msg := callBaseErr(t, AssertNative, value.Bool(false)); msg != "assertion failed!" {
		t.Errorf("assert(false) = %q, want %q", msg, "assertion failed!")
	}
	if msg := callBaseErr(t, AssertNative, value.Bool(false), value.Str("custom")); msg != "custom" {
		t.Errorf(`assert(false,"custom") = %q, want "custom"`, msg)
	}
	if msg := callBaseErr(t, AssertNative, value.Nil(), value.Str("m2"), value.Str("m3")); msg != "m2" {
		t.Errorf(`assert(nil,"m2","m3") = %q, want "m2"`, msg)
	}
	if msg := callBaseErr(t, AssertNative); msg != "bad argument #1 to 'assert' (value expected)" {
		t.Errorf("assert() = %q", msg)
	}
}

// ---- luaB_getmetatable / luaB_setmetatable ----

func TestGetmetatableNative(t *testing.T) {
	mt := table.New()
	tbl := table.New()
	tbl.SetMetatable(mt)
	got := callBase(t, GetmetatableNative, tbl.Wrap())
	if len(got) != 1 || !value.Equal(got[0], mt.Wrap()) {
		t.Errorf("getmetatable(t) = %v, want the metatable", got)
	}
	// no metatable -> nil; non-table -> nil (the string metatable is STD-002).
	if got := callBase(t, GetmetatableNative, table.New().Wrap()); len(got) != 1 || !got[0].IsNil() {
		t.Errorf("getmetatable({}) = %v, want nil", got)
	}
	if got := callBase(t, GetmetatableNative, value.Int(42)); len(got) != 1 || !got[0].IsNil() {
		t.Errorf("getmetatable(42) = %v, want nil", got)
	}
	// __metatable protection: getmetatable returns the protection value.
	prot := table.New()
	if err := prot.Set(value.Str("__metatable"), value.Str("locked")); err != nil {
		t.Fatal(err)
	}
	pt := table.New()
	pt.SetMetatable(prot)
	got = callBase(t, GetmetatableNative, pt.Wrap())
	if len(got) != 1 || got[0].Kind() != value.KindString || got[0].Str() != "locked" {
		t.Errorf("getmetatable(protected) = %v, want \"locked\"", got)
	}
	// a missing argument is "value expected".
	if msg := callBaseErr(t, GetmetatableNative); msg != "bad argument #1 to 'getmetatable' (value expected)" {
		t.Errorf("getmetatable() = %q", msg)
	}
}

// TestGetmetatableNativeUserdata pins the STD-007 A1 userdata arm (the
// official Udata.metatable read, lapi.c:903-928): the io library's file
// handles surface their metatable through getmetatable, and the
// __metatable-protection layer applies to userdata exactly as it does to
// tables (the official luaL_getmetafield path is type-agnostic).
func TestGetmetatableNativeUserdata(t *testing.T) {
	L := runtime.NewState()
	mt := table.New()
	ud := L.NewUserdata(0)
	// no metatable yet -> nil (lua_getmetatable -> NULL).
	if got := callBase(t, GetmetatableNative, ud); len(got) != 1 || !got[0].IsNil() {
		t.Errorf("getmetatable(fresh userdata) = %v, want nil", got)
	}
	L.SetUserdataMetatable(ud, mt.Wrap())
	if got := callBase(t, GetmetatableNative, ud); len(got) != 1 || !value.Equal(got[0], mt.Wrap()) {
		t.Errorf("getmetatable(userdata) = %v, want the metatable", got)
	}
	// __metatable protection.
	prot := table.New()
	if err := prot.Set(value.Str("__metatable"), value.Str("locked")); err != nil {
		t.Fatal(err)
	}
	ud2 := L.NewUserdata(0)
	L.SetUserdataMetatable(ud2, prot.Wrap())
	if got := callBase(t, GetmetatableNative, ud2); len(got) != 1 ||
		got[0].Kind() != value.KindString || got[0].Str() != "locked" {
		t.Errorf("getmetatable(protected userdata) = %v, want \"locked\"", got)
	}
}

func TestSetmetatableNative(t *testing.T) {
	mt := table.New()
	tbl := table.New()
	// install returns the table itself (probe b07 line 8: setmetatable(q,nil)==q).
	got := callBase(t, SetmetatableNative, tbl.Wrap(), mt.Wrap())
	if len(got) != 1 || !value.Equal(got[0], tbl.Wrap()) {
		t.Errorf("setmetatable(t, mt) = %v, want the table", got)
	}
	if got := callBase(t, GetmetatableNative, tbl.Wrap()); len(got) != 1 || !value.Equal(got[0], mt.Wrap()) {
		t.Errorf("after install, getmetatable(t) = %v, want mt", got)
	}
	// removal with an explicit nil.
	got = callBase(t, SetmetatableNative, tbl.Wrap(), value.Nil())
	if len(got) != 1 || !value.Equal(got[0], tbl.Wrap()) {
		t.Errorf("setmetatable(t, nil) = %v, want the table", got)
	}
	if g := callBase(t, GetmetatableNative, tbl.Wrap()); len(g) != 1 || !g[0].IsNil() {
		t.Errorf("after removal, getmetatable(t) = %v, want nil", g)
	}
	// error vocabulary (probe b07 lines 5-8), verbatim.
	errCases := []struct {
		args []value.Value
		want string
	}{
		{[]value.Value{value.Int(42), table.New().Wrap()},
			"bad argument #1 to 'setmetatable' (table expected, got number)"},
		{[]value.Value{table.New().Wrap(), value.Int(42)},
			"bad argument #2 to 'setmetatable' (nil or table expected, got number)"},
		{[]value.Value{table.New().Wrap()},
			"bad argument #2 to 'setmetatable' (nil or table expected, got no value)"},
	}
	for _, c := range errCases {
		if got := callBaseErr(t, SetmetatableNative, c.args...); got != c.want {
			t.Errorf("%v: message = %q, want %q", c.args, got, c.want)
		}
	}
	// __metatable protection cannot be changed (probe b07 line 5).
	prot := table.New()
	if err := prot.Set(value.Str("__metatable"), value.Str("locked")); err != nil {
		t.Fatal(err)
	}
	pt := table.New()
	pt.SetMetatable(prot)
	if msg := callBaseErr(t, SetmetatableNative, pt.Wrap(), table.New().Wrap()); msg != "cannot change a protected metatable" {
		t.Errorf("setmetatable(protected) = %q", msg)
	}
}

// ---- luaB_rawequal/rawlen/rawget/rawset ----

func TestRawequalNative(t *testing.T) {
	// probe b06 line 1, verbatim.
	tbl := table.New()
	cases := []struct {
		a, b value.Value
		want bool
	}{
		{value.Int(1), value.Int(1), true},
		{value.Int(1), value.Float(1.0), true}, // numbers compare by value
		{value.Str("s"), value.Str("s"), true},
		{tbl.Wrap(), tbl.Wrap(), true},                  // same object
		{table.New().Wrap(), table.New().Wrap(), false}, // distinct objects
		{value.Int(1), value.Int(2), false},
	}
	for _, c := range cases {
		got := callBase(t, RawequalNative, c.a, c.b)
		if len(got) != 1 || got[0].Kind() != value.KindBool || got[0].Bool() != c.want {
			t.Errorf("rawequal(%v, %v) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
	if msg := callBaseErr(t, RawequalNative); msg != "bad argument #1 to 'rawequal' (value expected)" {
		t.Errorf("rawequal() = %q", msg)
	}
	if msg := callBaseErr(t, RawequalNative, value.Int(1)); msg != "bad argument #2 to 'rawequal' (value expected)" {
		t.Errorf("rawequal(1) = %q", msg)
	}
}

func TestRawlenNative(t *testing.T) {
	// probe b06 line 2: rawlen(t)=2, rawlen("hello")=5, rawlen("")=0.
	tbl := mkTable(t, value.Int(1), value.Str("a"), value.Int(2), value.Str("b"), value.Str("k"), value.Str("v"))
	got := callBase(t, RawlenNative, tbl.Wrap())
	if len(got) != 1 || got[0].Int() != 2 {
		t.Errorf("rawlen(t) = %v, want 2", got)
	}
	if got := callBase(t, RawlenNative, value.Str("hello")); len(got) != 1 || got[0].Int() != 5 {
		t.Errorf(`rawlen("hello") = %v, want 5`, got)
	}
	if got := callBase(t, RawlenNative, value.Str("")); len(got) != 1 || got[0].Int() != 0 {
		t.Errorf(`rawlen("") = %v, want 0`, got)
	}
	// probe b06 line 5: a number is "table or string expected".
	if msg := callBaseErr(t, RawlenNative, value.Int(42)); msg != "bad argument #1 to 'rawlen' (table or string expected, got number)" {
		t.Errorf("rawlen(42) = %q", msg)
	}
	if msg := callBaseErr(t, RawlenNative); msg != "bad argument #1 to 'rawlen' (table or string expected, got no value)" {
		t.Errorf("rawlen() = %q", msg)
	}
}

func TestRawgetRawsetNative(t *testing.T) {
	// probe b06 lines 3-5.
	tbl := mkTable(t, value.Int(1), value.Str("a"), value.Str("k"), value.Str("v"))
	if got := callBase(t, RawgetNative, tbl.Wrap(), value.Int(1)); len(got) != 1 || got[0].Str() != "a" {
		t.Errorf("rawget(t,1) = %v, want a", got)
	}
	if got := callBase(t, RawgetNative, tbl.Wrap(), value.Str("k")); len(got) != 1 || got[0].Str() != "v" {
		t.Errorf(`rawget(t,"k") = %v, want v`, got)
	}
	if got := callBase(t, RawgetNative, tbl.Wrap(), value.Int(99)); len(got) != 1 || !got[0].IsNil() {
		t.Errorf("rawget(t,99) = %v, want nil", got)
	}
	// rawset stores and returns the table.
	got := callBase(t, RawsetNative, tbl.Wrap(), value.Int(3), value.Str("c"))
	if len(got) != 1 || !value.Equal(got[0], tbl.Wrap()) {
		t.Errorf("rawset(t,3,c) = %v, want the table", got)
	}
	if got := callBase(t, RawgetNative, tbl.Wrap(), value.Int(3)); len(got) != 1 || got[0].Str() != "c" {
		t.Errorf("after rawset, rawget(t,3) = %v, want c", got)
	}
	// error vocabulary (probe b06 lines 5-6): the non-table arm, the missing
	// argument (LUA_TNONE -> "got no value"), and the checkany arms (a missing
	// key/value -> "value expected"; nil as a value passes — only absence fails).
	if msg := callBaseErr(t, RawsetNative, value.Int(42), value.Int(1), value.Int(2)); msg != "bad argument #1 to 'rawset' (table expected, got number)" {
		t.Errorf("rawset(42,1,2) = %q", msg)
	}
	if msg := callBaseErr(t, RawsetNative); msg != "bad argument #1 to 'rawset' (table expected, got no value)" {
		t.Errorf("rawset() = %q", msg)
	}
	if msg := callBaseErr(t, RawsetNative, table.New().Wrap()); msg != "bad argument #2 to 'rawset' (value expected)" {
		t.Errorf("rawset({}) = %q", msg)
	}
	if msg := callBaseErr(t, RawsetNative, table.New().Wrap(), value.Int(1)); msg != "bad argument #3 to 'rawset' (value expected)" {
		t.Errorf("rawset({},1) = %q", msg)
	}
	if msg := callBaseErr(t, RawgetNative, value.Int(42), value.Int(1)); msg != "bad argument #1 to 'rawget' (table expected, got number)" {
		t.Errorf("rawget(42,1) = %q", msg)
	}
	if msg := callBaseErr(t, RawgetNative); msg != "bad argument #1 to 'rawget' (table expected, got no value)" {
		t.Errorf("rawget() = %q", msg)
	}
	if msg := callBaseErr(t, RawgetNative, table.New().Wrap()); msg != "bad argument #2 to 'rawget' (value expected)" {
		t.Errorf("rawget({}) = %q", msg)
	}
}

// TestRawsetNativeKeyErrors is the STD-001 fidelity regression: a nil/NaN key
// must raise the official message as a LUA error (lua_rawset -> luaH_newkey ->
// luaG_runerror), so a protected caller catches it. Before the fix rawset
// returned the bare *table.Error, which escaped pcall's asLuaError as a Go
// error (the official catches it — divergence). callBaseErr matching
// *runtime.Error is exactly the property pcall keys off. rawset is a C frame,
// so the message stays bare (no "src:line:").
func TestRawsetNativeKeyErrors(t *testing.T) {
	tbl := table.New()
	if msg := callBaseErr(t, RawsetNative, tbl.Wrap(), value.Nil(), value.Int(1)); msg != "table index is nil" {
		t.Errorf("rawset({}, nil, 1) = %q, want \"table index is nil\"", msg)
	}
	if msg := callBaseErr(t, RawsetNative, tbl.Wrap(), value.Float(math.NaN()), value.Int(1)); msg != "table index is NaN" {
		t.Errorf("rawset({}, nan, 1) = %q, want \"table index is NaN\"", msg)
	}
	// A nil VALUE is fine (checkany passes; only the key errors).
	got := callBase(t, RawsetNative, tbl.Wrap(), value.Int(1), value.Nil())
	if len(got) != 1 || !value.Equal(got[0], tbl.Wrap()) {
		t.Errorf("rawset({}, 1, nil) = %v, want the table", got)
	}
}

// ---- luaB_next / luaB_pairs ----

func TestNextNative(t *testing.T) {
	// probe b08 goldens. t = {10, 20, 30} (array part).
	tbl := mkTable(t, value.Int(1), value.Int(10), value.Int(2), value.Int(20), value.Int(3), value.Int(30))
	first := callBase(t, NextNative, tbl.Wrap())
	if len(first) != 2 || first[0].Int() != 1 || first[1].Int() != 10 {
		t.Errorf("next(t) = %v, want 1 10 (first pair)", first)
	}
	resume := callBase(t, NextNative, tbl.Wrap(), value.Int(1))
	if len(resume) != 2 || resume[0].Int() != 2 || resume[1].Int() != 20 {
		t.Errorf("next(t,1) = %v, want 2 20", resume)
	}
	end := callBase(t, NextNative, tbl.Wrap(), value.Int(3))
	if len(end) != 1 || !end[0].IsNil() {
		t.Errorf("next(t,3) = %v, want a single nil (exhausted)", end)
	}
	if got := callBase(t, NextNative, table.New().Wrap()); len(got) != 1 || !got[0].IsNil() {
		t.Errorf("next({}) = %v, want nil", got)
	}
	// probe b08 line 5: a non-table is "table expected".
	if msg := callBaseErr(t, NextNative, value.Int(42)); msg != "bad argument #1 to 'next' (table expected, got number)" {
		t.Errorf("next(42) = %q", msg)
	}
	// probe b08 line 6: an absent key raises a LUA error (pcall catches it).
	if msg := callBaseErr(t, NextNative, table.New().Wrap(), value.Str("nokey")); msg != "invalid key to 'next'" {
		t.Errorf(`next({}, "nokey") = %q, want "invalid key to 'next'"`, msg)
	}
}

func TestPairsNativeDefault(t *testing.T) {
	// probe b08 line 7: pairs over a table without __pairs yields
	// (next, table, nil). The __pairs-metamethod path (L.Call) is covered by
	// TestPairsNativeMetamethod below and end-to-end in tests/integration s04.
	tbl := mkTable(t, value.Int(1), value.Int(7), value.Int(2), value.Int(8))
	got := callBase(t, PairsNative, tbl.Wrap())
	if len(got) != 3 {
		t.Fatalf("pairs(t) = %d results, want 3", len(got))
	}
	if got[0].Kind() != value.KindFunction {
		t.Errorf("pairs(t)[0] = %s, want a function (next)", got[0].TypeName())
	}
	if !value.Equal(got[1], tbl.Wrap()) {
		t.Errorf("pairs(t)[1] = %v, want the table", got[1])
	}
	if !got[2].IsNil() {
		t.Errorf("pairs(t)[2] = %v, want nil", got[2])
	}
	if msg := callBaseErr(t, PairsNative); msg != "bad argument #1 to 'pairs' (value expected)" {
		t.Errorf("pairs() = %q", msg)
	}
}

// TestPairsNativeMetamethod covers the __pairs branch (lbaselib.c:288-294):
// pairs calls the metamethod with the table as its single argument (lua_callk
// -> L.Call, nargs = top-funcIdx-1) and returns its 3 results verbatim. The
// bare state reaches the L.Call path (the vm blank import wires the executor);
// the full frame geometry + the generic-for driving the returned iterator are
// covered end-to-end in tests/integration s04.
func TestPairsNativeMetamethod(t *testing.T) {
	tbl := table.New()
	if err := tbl.Set(value.Int(1), value.Int(7)); err != nil {
		t.Fatal(err)
	}
	mt := table.New()
	calls := 0
	pm := runtime.WrapFunction(&runtime.Function{Native: func(L *runtime.State) (int, error) {
		calls++
		// The metamethod receives the table as its single argument; return an
		// iterator triple (next, self, nil) — the official __pairs contract.
		self := L.Get(L.Ci().Func + 1)
		iter := runtime.WrapFunction(&runtime.Function{Native: NextNative})
		return 3, L.PushMany([]value.Value{iter, self, value.Nil()})
	}})
	if err := mt.Set(value.Str("__pairs"), pm); err != nil {
		t.Fatal(err)
	}
	tbl.SetMetatable(mt)

	got := callBase(t, PairsNative, tbl.Wrap())
	if calls != 1 {
		t.Errorf("__pairs called %d times, want 1", calls)
	}
	if len(got) != 3 {
		t.Fatalf("pairs(t) = %d results, want 3", len(got))
	}
	if got[0].Kind() != value.KindFunction {
		t.Errorf("pairs(t)[0] = %s, want a function (the metamethod's iterator)", got[0].TypeName())
	}
	if !value.Equal(got[1], tbl.Wrap()) {
		t.Errorf("pairs(t)[1] = %v, want the table (self)", got[1])
	}
	if !got[2].IsNil() {
		t.Errorf("pairs(t)[2] = %v, want nil", got[2])
	}
}

// TestPairsNativeMetamethodError: a raising __pairs propagates through pairs
// unprotected (the official lua_callk carries no protection — probe:
// pcall(pairs, t) catches the metamethod's error). The bare-state metamethod is
// a native, so L.Raise stays bare; the "src:line:" decoration on a Lua __pairs
// is error()'s own luaL_where (covered in protect_test.go), not pairs'.
func TestPairsNativeMetamethodError(t *testing.T) {
	tbl := table.New()
	mt := table.New()
	pm := runtime.WrapFunction(&runtime.Function{Native: func(L *runtime.State) (int, error) {
		return 0, L.Raise(value.Str("pm boom"))
	}})
	if err := mt.Set(value.Str("__pairs"), pm); err != nil {
		t.Fatal(err)
	}
	tbl.SetMetatable(mt)
	if msg := callBaseErr(t, PairsNative, tbl.Wrap()); msg != "pm boom" {
		t.Errorf("pairs(t) with a raising __pairs = %q, want \"pm boom\"", msg)
	}
}

// ---- luaB_ipairs / ipairsaux (lbaselib.c:302-320) ----

func TestIpairsNativeShape(t *testing.T) {
	// probe p2: ipairs(t) yields exactly three values (ipairsaux, t, 0) —
	// the iteration function, the state, and the initial control value as an
	// INTEGER 0 (not nil). ipairs(nil) passes checkany (nil is a value).
	tbl := mkTable(t, value.Int(1), value.Int(10))
	got := callBase(t, IpairsNative, tbl.Wrap())
	if len(got) != 3 {
		t.Fatalf("ipairs(t) = %d results, want 3", len(got))
	}
	if got[0].Kind() != value.KindFunction {
		t.Errorf("ipairs(t)[0] = %s, want a function (ipairsaux)", got[0].TypeName())
	}
	if !value.Equal(got[1], tbl.Wrap()) {
		t.Errorf("ipairs(t)[1] = %v, want the table", got[1])
	}
	if got[2].Kind() != value.KindInt || got[2].Int() != 0 {
		t.Errorf("ipairs(t)[2] = %v (%s), want integer 0", got[2], got[2].TypeName())
	}
	// probe p2: ipairs(nil) -> (function, nil, 0).
	got = callBase(t, IpairsNative, value.Nil())
	if len(got) != 3 || got[0].Kind() != value.KindFunction ||
		!got[1].IsNil() || got[2].Kind() != value.KindInt || got[2].Int() != 0 {
		t.Errorf("ipairs(nil) = %v, want (function, nil, 0)", got)
	}
	// probe p2: ipairs() missing argument -> checkany "value expected".
	if msg := callBaseErr(t, IpairsNative); msg != "bad argument #1 to 'ipairs' (value expected)" {
		t.Errorf("ipairs() = %q", msg)
	}
}

func TestIpairsAuxIteration(t *testing.T) {
	// probe p1/p2: over {10,20,30} the iterator yields (1,10) (2,20) (3,30)
	// and then a SINGLE nil — the generic for stops on a nil first result.
	tbl := mkTable(t, value.Int(1), value.Int(10), value.Int(2), value.Int(20), value.Int(3), value.Int(30))
	tw := tbl.Wrap()
	cases := []struct {
		name string
		ctrl value.Value
		want []value.Value
	}{
		{"ctrl 0", value.Int(0), []value.Value{value.Int(1), value.Int(10)}},
		{"ctrl 1", value.Int(1), []value.Value{value.Int(2), value.Int(20)}},
		{"ctrl 2", value.Int(2), []value.Value{value.Int(3), value.Int(30)}},
		{"ctrl 3 exhausted", value.Int(3), []value.Value{value.Nil()}},
		// probe p10: ctrl -1 -> i = 0 -> t[0] is nil (arrays are 1-based).
		{"ctrl -1", value.Int(-1), []value.Value{value.Nil()}},
		// probe p9: checkinteger coerces the string control ("2" -> 2).
		{`ctrl "2"`, value.Str("2"), []value.Value{value.Int(3), value.Int(30)}},
		// probe p2: maxinteger wraps to mininteger (luaL_intop unsigned
		// addition, lauxlib.h:158-161 — NO overflow error); t[mininteger]
		// is nil, so one nil result.
		{"ctrl maxinteger wrap", value.Int(math.MaxInt64), []value.Value{value.Nil()}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := callBase(t, IpairsAuxNative, tw, c.ctrl)
			if len(got) != len(c.want) {
				t.Fatalf("ipairsaux(t, %v) = %d results %v, want %d %v",
					c.ctrl, len(got), got, len(c.want), c.want)
			}
			for i := range got {
				if !value.Equal(got[i], c.want[i]) {
					t.Errorf("ipairsaux(t, %v)[%d] = %v, want %v", c.ctrl, i, got[i], c.want[i])
				}
			}
		})
	}
	// probe p12: string keys are NOT integer keys — {["1"]="x"} iterates
	// zero entries (lua_geti looks up the RAW integer key; the table layer
	// keeps int and string keys distinct, ADR-0003).
	strKey := mkTable(t, value.Str("1"), value.Str("x"))
	got := callBase(t, IpairsAuxNative, strKey.Wrap(), value.Int(0))
	if len(got) != 1 || !got[0].IsNil() {
		t.Errorf(`ipairsaux({["1"]="x"}, 0) = %v, want a single nil`, got)
	}
	// probe p2: an empty table exhausts immediately.
	got = callBase(t, IpairsAuxNative, table.New().Wrap(), value.Int(0))
	if len(got) != 1 || !got[0].IsNil() {
		t.Errorf("ipairsaux({}, 0) = %v, want a single nil", got)
	}
}

func TestIpairsAuxIndexMetamethod(t *testing.T) {
	// probe p3: __index as a TABLE — ipairs walks the chain (lua_geti ->
	// luaV_finishget), so iteration covers entries reachable only through
	// the metamethod.
	idx := mkTable(t, value.Int(1), value.Str("a"), value.Int(2), value.Str("b"), value.Int(3), value.Str("c"))
	mt := table.New()
	if err := mt.Set(value.Str("__index"), idx.Wrap()); err != nil {
		t.Fatal(err)
	}
	t3 := table.New()
	callBase(t, SetmetatableNative, t3.Wrap(), mt.Wrap())
	for i, want := range []string{"a", "b", "c"} {
		got := callBase(t, IpairsAuxNative, t3.Wrap(), value.Int(int64(i)))
		if len(got) != 2 || got[0].Kind() != value.KindInt || got[0].Int() != int64(i)+1 ||
			!value.Equal(got[1], value.Str(want)) {
			t.Errorf("ipairsaux(t3, %d) = %v, want (%d, %q)", i, got, i+1, want)
		}
	}
	// exhaustion past the chain: idx has no [4] -> one nil.
	got := callBase(t, IpairsAuxNative, t3.Wrap(), value.Int(3))
	if len(got) != 1 || !got[0].IsNil() {
		t.Errorf("ipairsaux(t3, 3) = %v, want a single nil", got)
	}
	// The FUNCTION __index arm calls a Lua closure — it needs a real call
	// frame (the bare state cannot L.Call; the __pairs note above) and is
	// covered end to end in tests/integration (std001 s06).
}

func TestIpairsAuxErrors(t *testing.T) {
	// probe p2: a non-indexable state raises the official typeerror through
	// the same finishGet path the VM opcodes take — ipairs(42) itself
	// succeeds, the FIRST iterator call raises.
	tbl := mkTable(t, value.Int(1), value.Int(10))
	if msg := callBaseErr(t, IpairsAuxNative, value.Int(42), value.Int(0)); msg != "attempt to index a number value" {
		t.Errorf("ipairsaux(42, 0) = %q", msg)
	}
	if msg := callBaseErr(t, IpairsAuxNative, value.Nil(), value.Int(0)); msg != "attempt to index a nil value" {
		t.Errorf("ipairsaux(nil, 0) = %q", msg)
	}
	// probe p2: the control-value check carries the official '?' name —
	// ipairsaux is an unnamed C function, so luaL_argerror's
	// pushglobalfuncname scan fails (lauxlib.c:186-190).
	cases := []struct {
		name string
		arg  value.Value
		msg  string
	}{
		{"float control", value.Float(1.5),
			"bad argument #2 to '?' (number has no integer representation)"},
		{"string control", value.Str("x"),
			"bad argument #2 to '?' (number expected, got string)"},
		{"boolean control", value.Bool(true),
			"bad argument #2 to '?' (number expected, got boolean)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if msg := callBaseErr(t, IpairsAuxNative, tbl.Wrap(), c.arg); msg != c.msg {
				t.Errorf("ipairsaux(t, %v) = %q, want %q", c.arg, msg, c.msg)
			}
		})
	}
	// a missing control argument reads "no value" (LUA_TNONE).
	if msg := callBaseErr(t, IpairsAuxNative, tbl.Wrap()); msg != "bad argument #2 to '?' (number expected, got no value)" {
		t.Errorf("ipairsaux(t) = %q", msg)
	}
}

// ---- luaopen_base ----

func TestOpenBase(t *testing.T) {
	L := runtime.NewState() // GC-010: the charge channel for the registration keys
	env := table.New()
	if err := OpenBase(L, env); err != nil {
		t.Fatal(err)
	}
	// The COMPLETE base_funcs surface (lbaselib.c:506-530, official order):
	// every entry registered, in order, as a function. The STD-001 closure
	// (2026-12-18) landed the last six (error/pcall/print/warn/tostring/
	// xpcall); the loaders landed with STD-006.
	wantNames := []string{
		"assert", "collectgarbage", "dofile", "error", "getmetatable", "ipairs",
		"loadfile", "load", "next", "pairs", "pcall", "print", "warn",
		"rawequal", "rawlen", "rawget", "rawset", "select", "setmetatable",
		"tonumber", "tostring", "type", "xpcall",
	}
	if len(openBaseRegs) != len(wantNames) {
		t.Fatalf("openBaseRegs = %d entries, want %d (base_funcs[])", len(openBaseRegs), len(wantNames))
	}
	for i, name := range wantNames {
		if openBaseRegs[i].name != name {
			t.Errorf("openBaseRegs[%d] = %q, want %q (official order)", i, openBaseRegs[i].name, name)
		}
		v := env.Get(value.Str(name))
		if v.Kind() != value.KindFunction {
			t.Errorf("%s = %s, want a function", name, v.TypeName())
		}
	}
	// _G is the global table itself; _VERSION is the official literal.
	g := env.Get(value.Str("_G"))
	if !value.Equal(g, env.Wrap()) {
		t.Errorf("_G = %v, want the global table", g)
	}
	ver := env.Get(value.Str("_VERSION"))
	if ver.Kind() != value.KindString || ver.Str() != "Lua 5.4" {
		t.Errorf("_VERSION = %v, want \"Lua 5.4\"", ver)
	}
}

func TestNumberNativeStringBase(t *testing.T) {
	// The base argument goes through luaL_checkinteger's STRING coercion
	// (l_strton -> luaO_str2num): a numeric-string base converts, covering the
	// string arms of checkInteger and the integral/non-integral float arms of
	// the shared toIntegerReason. probe (official, 2026-12-15):
	// tonumber("101","2")=5, ("ff","16")=255, ("101","2.0")=5.
	ok := []struct {
		s, base string
		want    int64
	}{
		{"101", "2", 5},
		{"ff", "16", 255},
		{"101", "2.0", 5},
	}
	for _, c := range ok {
		got := callBase(t, NumberNative, value.Str(c.s), value.Str(c.base))
		if len(got) != 1 || got[0].Kind() != value.KindInt || got[0].Int() != c.want {
			t.Errorf("tonumber(%q, %q) = %v, want %d", c.s, c.base, got, c.want)
		}
	}
	// error vocabulary for a non-convertible / non-integral / non-number base.
	errCases := []struct {
		base value.Value
		want string
	}{
		{value.Str("x"), "bad argument #2 to 'tonumber' (number expected, got string)"},
		{value.Str("2.5"), "bad argument #2 to 'tonumber' (number has no integer representation)"},
		{value.Bool(true), "bad argument #2 to 'tonumber' (number expected, got boolean)"},
	}
	for _, c := range errCases {
		if got := callBaseErr(t, NumberNative, value.Str("101"), c.base); got != c.want {
			t.Errorf("tonumber(\"101\", %v): message = %q, want %q", c.base, got, c.want)
		}
	}
}

func TestWantName(t *testing.T) {
	// The official lua_typename strings for "X expected" messages: the scalar
	// kinds map explicitly, the reference kinds fall through to value.TypeName.
	cases := []struct {
		k    value.Kind
		want string
	}{
		{value.KindString, "string"},
		{value.KindInt, "number"},
		{value.KindFloat, "number"},
		{value.KindBool, "boolean"},
		{value.KindNil, "nil"},
		{value.KindTable, "table"},
		{value.KindFunction, "function"},
	}
	for _, c := range cases {
		if got := wantName(c.k); got != c.want {
			t.Errorf("wantName(%v) = %q, want %q", c.k, got, c.want)
		}
	}
}
