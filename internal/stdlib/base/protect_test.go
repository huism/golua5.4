package base

// STD-001: ErrorNative's level/object semantics (migrated from the harness
// fixture's VM-009 battery — tests/harness/harness_test.go, deleted with the
// fixture move — plus the STD-001 closure additions: the official's (int)
// 32-bit level cast, the __name caliber of the "got X" rendering and the
// hex-string conversion) and the PcallNative/XcallNative argument checks.
//
// Official behavior verified by probe (fixed 5.4.9 binary):
//
//   - VM-009 e01-e11 (2026-12-14): the coercion chain, the read-before-
//     object order, the nil-fill, the decoration rule.
//   - STD-001 (2026-12-18): error("x", 2147483648) / -2147483649 /
//     9223372036854775807 / 4294967296 all accepted — the (int) cast
//     (lbaselib.c:115) maps them to <= 0 or an out-of-range level, so the
//     object comes back bare in every geometry; error("x", "0x10") accepted
//     (the official's strtod hex-float path -> 16); error("x",
//     setmetatable({}, {__name="W"})) -> "number expected, got W" (the
//     luaL_typeerror __name arm, lauxlib.c:197-198); warn's parallel probe
//     pins the same __name caliber for checkstring.
//
// Geometry note (unchanged from the fixture battery): error is invoked
// through a protected call with no caller Lua frame above the native, so
// every decoration resolves to "" and the objects come back bare; the
// decorated geometry is pinned end-to-end by the corpus programs (p64-p75)
// and the live differential.

import (
	"errors"
	"math"
	"testing"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// callError invokes ErrorNative with the given arguments through a real
// protected call (the official channel: a Lua error comes back as a
// *runtime.Error; Go-level errors surface as themselves).
func callError(t *testing.T, args ...value.Value) error {
	t.Helper()
	L := runtime.NewState()
	if err := L.Push(runtime.WrapFunction(&runtime.Function{Native: ErrorNative})); err != nil {
		t.Fatalf("push native: %v", err)
	}
	idx := L.Top() - 1
	for _, a := range args {
		if err := L.Push(a); err != nil {
			t.Fatalf("push arg: %v", err)
		}
	}
	return L.Pcall(func() error { return L.Call(idx, 0) })
}

// thrownObject extracts the Lua error object from a boundary error (t.Fatal
// when err is not a Lua error — Go-level failures are test bugs here).
func thrownObject(t *testing.T, err error) value.Value {
	t.Helper()
	var e *runtime.Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v (%T), want a Lua *runtime.Error", err, err)
	}
	return e.Value
}

// namedTable returns a table whose metatable carries __name = name — the
// luaL_typeerror "__name" arm (lauxlib.c:197-198: the error message names
// the object by its metafield).
func namedTable(name string) value.Value {
	mt := table.New()
	if err := mt.Set(value.Str("__name"), value.Str(name)); err != nil {
		panic(err)
	}
	tbl := table.New()
	tbl.SetMetatable(mt)
	return tbl.Wrap()
}

func TestErrorNativeBadArgumentLevels(t *testing.T) {
	// The coercion failures: a number without an integer representation,
	// and a non-number. Exact official messages (interror/tag_error via
	// luaL_argerror's "bad argument #%d to '%s' (%s)" format).
	const noIntRepr = "bad argument #2 to 'error' (number has no integer representation)"
	twoPi := value.Float(math.Pi * 2) // 6.283...: no integer representation
	tbl := table.New().Wrap()
	fn := runtime.WrapFunction(&runtime.Function{Native: func(L *runtime.State) (int, error) { return 0, nil }})
	// The light-userdata token: debug.upvalueid's return shape (the VLCL
	// arm pushes the UpVal pointer as LUA_TLIGHTUSERDATA). The error
	// channel's spelling is "light userdata" (lauxlib.c:200-201), not the
	// public type() name "userdata".
	lu := runtime.NewState().LightUserData("payload")
	tests := []struct {
		name string
		args []value.Value
		want string
	}{
		{"float-2.7", []value.Value{value.Str("x"), value.Float(2.7)}, noIntRepr},
		{"float-pi2", []value.Value{value.Str("x"), twoPi}, noIntRepr},
		{"float-inf", []value.Value{value.Str("x"), value.Float(math.Inf(1))}, noIntRepr},
		{"float-nan", []value.Value{value.Str("x"), value.Float(math.NaN())}, noIntRepr},
		{"float-2pow63", []value.Value{value.Str("x"), value.Float(math.Pow(2, 63))}, noIntRepr}, // 2^63: no int64 representation
		{"str-2.7", []value.Value{value.Str("x"), value.Str("2.7")}, noIntRepr},
		{"str-1e400", []value.Value{value.Str("x"), value.Str("1e400")}, noIntRepr}, // strtod overflow -> inf
		{"str-2pow63", []value.Value{value.Str("x"), value.Str("9223372036854775808")}, noIntRepr},
		{"str-abc", []value.Value{value.Str("x"), value.Str("abc")},
			"bad argument #2 to 'error' (number expected, got string)"},
		{"bool-true", []value.Value{value.Str("x"), value.Bool(true)},
			"bad argument #2 to 'error' (number expected, got boolean)"},
		{"bool-false", []value.Value{value.Str("x"), value.Bool(false)},
			"bad argument #2 to 'error' (number expected, got boolean)"},
		{"table", []value.Value{value.Str("x"), tbl},
			"bad argument #2 to 'error' (number expected, got table)"},
		{"function", []value.Value{value.Str("x"), fn},
			"bad argument #2 to 'error' (number expected, got function)"},
		{"named-table", []value.Value{value.Str("x"), namedTable("W")},
			"bad argument #2 to 'error' (number expected, got W)"},
		{"lightuserdata", []value.Value{value.Str("x"), lu},
			"bad argument #2 to 'error' (number expected, got light userdata)"},
		// The level is read BEFORE the object type check (luaB_error order):
		// a non-string object with a bad level still raises the bad-argument
		// error, not the raw object.
		{"nonstring-object-bad-level", []value.Value{tbl, value.Str("abc")},
			"bad argument #2 to 'error' (number expected, got string)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := callError(t, tt.args...)
			obj := thrownObject(t, err)
			if !obj.IsString() || obj.Str() != tt.want {
				t.Errorf("object = %v, want %q", obj, tt.want)
			}
		})
	}
}

func TestErrorNativeAcceptedLevels(t *testing.T) {
	// Accepted levels never raise the bad-argument error. In this unit
	// geometry (error invoked through a protected call, no caller Lua frame
	// above the native) every decoration resolves to "" — the object comes
	// back bare — so all of these pin "the coercion accepted the level",
	// while the decorated geometry is pinned by the corpus (p64-p75).
	//
	// The (int) cast cases (the official's 32-bit truncation, lbaselib.c:
	// 115) pin acceptance only here: every cast result is <= 0 or an
	// out-of-range level in this geometry, so bare "x" is the observable.
	// The cast's decoration effect needs a Lua frame at the wrapped level —
	// differential territory (the official probes pinned the same four
	// values bare: 2147483648 -> -2147483648, -2147483649 -> 2147483647,
	// MaxInt64 -> -1, 4294967296 -> 0).
	tests := []struct {
		name string
		args []value.Value
	}{
		{"no-level", []value.Value{value.Str("x")}},
		{"nil-level", []value.Value{value.Str("x"), value.Nil()}},
		{"zero", []value.Value{value.Str("x"), value.Int(0)}},
		{"negative", []value.Value{value.Str("x"), value.Int(-1)}},
		{"beyond-depth", []value.Value{value.Str("x"), value.Int(99)}},
		{"float-int-value", []value.Value{value.Str("x"), value.Float(2.0)}},
		{"float-neg-int-value", []value.Value{value.Str("x"), value.Float(-2.0)}},
		{"float-minint64", []value.Value{value.Str("x"), value.Float(-math.Pow(2, 63))}}, // representable: level <= 0 -> bare
		{"str-int", []value.Value{value.Str("x"), value.Str("2")}},
		{"str-spaced", []value.Value{value.Str("x"), value.Str("  3  ")}},
		{"str-hex", []value.Value{value.Str("x"), value.Str("0x2")}},
		{"str-hex-0x10", []value.Value{value.Str("x"), value.Str("0x10")}}, // the strtod hex path -> 16
		{"str-exp", []value.Value{value.Str("x"), value.Str("1e2")}},
		{"str-float-int-value", []value.Value{value.Str("x"), value.Str("2.0")}},
		{"str-neg", []value.Value{value.Str("x"), value.Str("-1")}},
		{"cast-2pow31", []value.Value{value.Str("x"), value.Int(2147483648)}},      // (int) -> -2147483648 <= 0
		{"cast-neg-2pow31", []value.Value{value.Str("x"), value.Int(-2147483649)}}, // (int) -> 2147483647, where out of range
		{"cast-maxint64", []value.Value{value.Str("x"), value.Int(math.MaxInt64)}}, // (int) -> -1 <= 0
		{"cast-2pow32", []value.Value{value.Str("x"), value.Int(4294967296)}},      // (int) -> 0
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := callError(t, tt.args...)
			obj := thrownObject(t, err)
			if !obj.IsString() || obj.Str() != "x" {
				t.Errorf("object = %v, want bare \"x\" (level accepted)", obj)
			}
		})
	}
}

func TestErrorNativeObjects(t *testing.T) {
	// Non-string objects throw as-is (no decoration, any level); error()
	// with no arguments nil-fills slot 1 (lua_settop) — the object is nil,
	// NOT stale stack content.
	t.Run("no-args-nil-object", func(t *testing.T) {
		// Seed the slot above top with a stale value, then call with zero
		// arguments: the official lua_settop(L, 1) nil-fills, so the stale
		// content must not leak into the error object.
		L := runtime.NewState()
		if err := L.Push(runtime.WrapFunction(&runtime.Function{Native: ErrorNative})); err != nil {
			t.Fatal(err)
		}
		idx := L.Top() - 1
		if err := L.Push(value.Str("stale")); err != nil {
			t.Fatal(err)
		}
		if err := L.SetTopUnfilled(idx + 1); err != nil { // zero args; slot holds "stale"
			t.Fatal(err)
		}
		err := L.Pcall(func() error { return L.Call(idx, 0) })
		obj := thrownObject(t, err)
		if !obj.IsNil() {
			t.Errorf("object = %v, want nil (lua_settop nil-fill; stale slot must not leak)", obj)
		}
	})
	t.Run("table-as-is", func(t *testing.T) {
		tbl := table.New().Wrap()
		want, _ := table.AsTable(tbl)
		err := callError(t, tbl, value.Int(2))
		obj := thrownObject(t, err)
		got, ok := table.AsTable(obj)
		if !ok {
			t.Fatalf("object = %v, want the table", obj)
		}
		if got != want {
			t.Errorf("object identity differs")
		}
	})
	t.Run("bool-as-is", func(t *testing.T) {
		err := callError(t, value.Bool(true))
		obj := thrownObject(t, err)
		if obj.Kind() != value.KindBool || !obj.Bool() {
			t.Errorf("object = %v, want true", obj)
		}
	})
	t.Run("nil-as-is", func(t *testing.T) {
		err := callError(t, value.Nil(), value.Int(2))
		obj := thrownObject(t, err)
		if !obj.IsNil() {
			t.Errorf("object = %v, want nil", obj)
		}
	})
}

// --- pcall/xpcall argument checks (the STD-001 closure additions) -----------
//
// The protected-call geometry itself (the PcallK continuation, the yield
// crossing, the nyci restore) is COR-003 integration territory — these
// tests pin the two argument checks the fixtures lacked and the basic
// result flow.

// callNative invokes fn through a real protected call in the production
// geometry (the native in a call frame, the arguments above it) and returns
// the results plus the boundary error.
func callNative(t *testing.T, fn runtime.NativeFunc, args ...value.Value) ([]value.Value, error) {
	t.Helper()
	L := runtime.NewState()
	if err := L.Push(runtime.WrapFunction(&runtime.Function{Native: fn})); err != nil {
		t.Fatal(err)
	}
	idx := L.Top() - 1
	if err := L.PushMany(args); err != nil {
		t.Fatal(err)
	}
	var results []value.Value
	err := L.Pcall(func() error {
		if cerr := L.Call(idx, runtime.MultRet); cerr != nil {
			return cerr
		}
		// moveResults' MULTRET arm leaves the results at [idx, top).
		n := L.Top() - idx
		results = make([]value.Value, n)
		for i := range results {
			results[i] = L.Get(idx + i)
		}
		return nil
	})
	return results, err
}

// nativeFn wraps a native as a function value (the test fixtures below).
func nativeFn(fn runtime.NativeFunc) value.Value {
	return runtime.WrapFunction(&runtime.Function{Native: fn})
}

func TestPcallNativeChecks(t *testing.T) {
	// The official's first step is luaL_checkany(L, 1) (lbaselib.c:474) —
	// the fixture lacked it (probe: pcall() -> "bad argument #1 to 'pcall'
	// (value expected)").
	err := callErrorVia(t, PcallNative)
	obj := thrownObject(t, err)
	if !obj.IsString() || obj.Str() != "bad argument #1 to 'pcall' (value expected)" {
		t.Errorf("object = %v, want the checkany message", obj)
	}
	// nil IS "any" (luaL_checkany fails only for LUA_TNONE): pcall(nil)
	// runs the protected call on nil — the call error comes back as the
	// captured object, not an argument error.
	results, err := callNative(t, PcallNative, value.Nil())
	if err != nil {
		t.Fatalf("pcall(nil): %v", err)
	}
	if len(results) != 2 || !results[0].IsBool() || results[0].Bool() {
		t.Errorf("pcall(nil) = %v, want [false, <call error>]", results)
	}
	if !results[1].IsString() {
		t.Errorf("pcall(nil) object = %v, want the call-error string", results[1])
	}
}

func TestXcallNativeChecks(t *testing.T) {
	// luaL_checktype(L, 2, LUA_TFUNCTION) (lbaselib.c:490) — the fixture
	// lacked it (probes: xpcall(f, 42) -> "function expected, got number";
	// a missing handler -> "got no value").
	f := nativeFn(func(L *runtime.State) (int, error) { return 0, nil })
	err := callErrorVia(t, XcallNative, f, value.Int(42))
	obj := thrownObject(t, err)
	if !obj.IsString() || obj.Str() != "bad argument #2 to 'xpcall' (function expected, got number)" {
		t.Errorf("object = %v, want the checktype message", obj)
	}
	err = callErrorVia(t, XcallNative, f)
	obj = thrownObject(t, err)
	if !obj.IsString() || obj.Str() != "bad argument #2 to 'xpcall' (function expected, got no value)" {
		t.Errorf("object = %v, want the missing-handler message", obj)
	}
}

// callErrorVia invokes the native through a protected call and returns the
// boundary error (the argument-check cases all raise before any result).
func callErrorVia(t *testing.T, fn runtime.NativeFunc, args ...value.Value) error {
	t.Helper()
	_, err := callNative(t, fn, args...)
	if err == nil {
		t.Fatal("native returned no error, want the argument-check error")
	}
	return err
}

func TestPcallXcallResultFlow(t *testing.T) {
	// The basic result flow through the migrated geometry: ok + results on
	// success, false + the captured object on error, and the xpcall handler
	// replacing the object (applyErrfunc <- luaG_errormsg).
	identity := nativeFn(func(L *runtime.State) (int, error) {
		return 1, L.Push(L.Get(L.Ci().Func + 1))
	})
	raiser := nativeFn(func(L *runtime.State) (int, error) {
		return 0, L.Raise(value.Str("boom"))
	})
	results, err := callNative(t, PcallNative, identity, value.Int(42))
	if err != nil {
		t.Fatalf("pcall(identity, 42): %v", err)
	}
	if len(results) != 2 || !results[0].IsBool() || !results[0].Bool() ||
		!results[1].IsNumber() || results[1].Int() != 42 {
		t.Errorf("pcall(identity, 42) = %v, want [true, 42]", results)
	}
	results, err = callNative(t, PcallNative, raiser)
	if err != nil {
		t.Fatalf("pcall(raiser): %v", err)
	}
	if len(results) != 2 || !results[0].IsBool() || results[0].Bool() ||
		!results[1].IsString() || results[1].Str() != "boom" {
		t.Errorf("pcall(raiser) = %v, want [false, \"boom\"]", results)
	}
	handler := nativeFn(func(L *runtime.State) (int, error) {
		e := L.Get(L.Ci().Func + 1)
		return 1, L.Push(value.Str("handled:" + e.Str()))
	})
	results, err = callNative(t, XcallNative, raiser, handler)
	if err != nil {
		t.Fatalf("xpcall(raiser, handler): %v", err)
	}
	if len(results) != 2 || !results[0].IsBool() || results[0].Bool() ||
		!results[1].IsString() || results[1].Str() != "handled:boom" {
		t.Errorf("xpcall(raiser, handler) = %v, want [false, \"handled:boom\"]", results)
	}
	results, err = callNative(t, XcallNative, identity, handler, value.Int(7))
	if err != nil {
		t.Fatalf("xpcall(identity, handler, 7): %v", err)
	}
	if len(results) != 2 || !results[0].IsBool() || !results[0].Bool() ||
		!results[1].IsNumber() || results[1].Int() != 7 {
		t.Errorf("xpcall(identity, handler, 7) = %v, want [true, 7]", results)
	}
}
