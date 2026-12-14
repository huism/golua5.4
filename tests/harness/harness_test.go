package harness

// VM-009 tests: ErrorNative's error level semantics against the official
// luaB_error (lbaselib.c) + the luaL_optinteger/luaL_checkinteger coercion
// chain (lauxlib.c:436-458) + interror's two failure messages.
//
// Official behavior verified by probe (fixed 5.4.9 binary, /tmp/vm009
// e01-e10, 2026-12-14):
//
//   - level coercion: missing/nil -> 1; integer -> itself; float with an
//     integer representation within int64 -> converted (2.0 -> 2, -2.0 ->
//     -2); numeral strings accepted via luaO_str2num ("2", "  3  ", "0x2",
//     "1e2", "2.0"); a number WITHOUT an integer representation (2.7, inf,
//     nan, "2.7", "1e400" overflow, 2^63) -> Lua error "bad argument #2 to
//     'error' (number has no integer representation)"; a non-number
//     ("abc", true, {}, function) -> "bad argument #2 to 'error' (number
//     expected, got <type>".
//   - the level is read BEFORE the object type check (luaB_error reads
//     luaL_optinteger first), so error({}, "abc") raises the bad-argument
//     error even though the object is not a string.
//   - string object + level > 0 -> luaL_where(level) decoration; level <= 0
//     -> bare object; non-string object -> thrown as-is (no decoration).
//   - error() with no arguments: lua_settop(L, 1) nil-fills slot 1, so the
//     object is nil (probe: pcall(error) -> false, nil) — NOT whatever the
//     stack slot below top happens to hold.
//   - the bad-argument object carries the luaL_error decoration
//     (luaL_where(L, 1) + message); in this unit geometry error is invoked
//     directly with no caller Lua frame, so the decoration is "" and the
//     message is bare (the decorated geometry is pinned by the corpus
//     programs p64-p75 end to end).

import (
	"errors"
	"math"
	"testing"

	"golua54/internal/runtime"
	"golua54/internal/table"
	"golua54/internal/value"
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

func TestErrorNativeBadArgumentLevels(t *testing.T) {
	// The coercion failures: a number without an integer representation,
	// and a non-number. Exact official messages (interror/tag_error via
	// luaL_argerror's "bad argument #%d to '%s' (%s)" format).
	const noIntRepr = "bad argument #2 to 'error' (number has no integer representation)"
	twoPi := value.Float(math.Pi * 2) // 6.283...: no integer representation
	tbl := table.New().Wrap()
	fn := runtime.WrapFunction(&runtime.Function{Native: func(L *runtime.State) (int, error) { return 0, nil }})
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
	// geometry (error invoked directly, no caller Lua frame) every
	// decoration resolves to "" — the object comes back bare — so all of
	// these pin "the coercion accepted the level", while the decorated
	// geometry is pinned by the corpus (p64-p75).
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
		{"str-exp", []value.Value{value.Str("x"), value.Str("1e2")}},
		{"str-float-int-value", []value.Value{value.Str("x"), value.Str("2.0")}},
		{"str-neg", []value.Value{value.Str("x"), value.Str("-1")}},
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
