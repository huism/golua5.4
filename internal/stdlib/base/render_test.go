package base

// STD-001: ToStringNative / PrintNative / WarnNative and the to_string core
// (the luaL_tolstring mirror, lauxlib.c:911-945).
//
// Official behavior verified by probe (fixed 5.4.9 binary, 2026-12-18):
//
//   - tostring() missing -> "bad argument #1 to 'tostring' (value expected)"
//     (luaL_checkany, lbaselib.c:504).
//   - __tostring arms: the metafield is CALLED whatever it holds (probe:
//     __tostring = 42 -> "attempt to call a number value", bare in a C-call
//     context); a number result converts ("42" — lua_isstring passes numbers,
//     the final lua_tolstring formats); a boolean result ->
//     "'__tostring' must return a string" (lauxlib.c:914-915).
//   - __metatable protection does NOT shield __tostring (lua_getmetatable is
//     RAW, lapi.c:775-800): a __metatable-"locked" value still renders
//     through __tostring.
//   - the string metatable is type-global: debug.setmetatable("",
//     {__tostring=f}) makes print(tostring("hi")) apply f twice ("S:S:hi"
//     shape) — print renders EVERY argument through luaL_tolstring, strings
//     included (lbaselib.c:24-37).
//   - print streams: print("a", raising-__tostring, "b") leaves "a" on
//     stdout WITHOUT its tab (the official renders first, then tabs, then
//     writes — the raise happens at arg 2's tolstring before its tab).
//   - reference-kind default arm: "%s: 0x..." with the __name STRING
//     metafield first, the standard typename else (light userdata renders
//     "userdata" — the public name, lauxlib.c:936-941). The ABSOLUTE pointer
//     is not comparable across implementations (cg06 count caliber) — the
//     tests pin the shape only.
//   - warn: checkstring accepts numbers (lua_tolstring coercion — warn(1)
//     passes) and refuses everything else with the typeArgName caliber
//     (warn(true) -> "got boolean", warn() -> "got no value", warn
//     (__name "W") -> "got W"); the checks run BEFORE the composition
//     (warn("a", true) writes NOTHING — lbaselib.c:41-43); the default
//     channel is silent (warnfoff); "@on" switches the protocol and
//     warn("a","b") composes one line "Lua warning: ab" (the tocont
//     chunking, lbaselib.c:51-53).

import (
	"bytes"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// ptrShape matches the official default-arm rendering "%s: 0x..." (the
// absolute pointer value is machine-specific — cg06 count caliber).
var ptrShape = regexp.MustCompile(`^[^:]+: 0x[0-9a-f]+$`)

// callToString invokes ToStringNative in the bare-state geometry (the
// arguments sit at 1..k over the base sentinel, Func = 0 — the callBase
// convention) and returns the single result or the error.
func callToString(t *testing.T, args ...value.Value) (value.Value, error) {
	t.Helper()
	L := runtime.NewState()
	if err := L.PushMany(args); err != nil {
		t.Fatal(err)
	}
	n, err := ToStringNative(L)
	if err != nil {
		return value.Nil(), err
	}
	if n != 1 {
		t.Fatalf("nresults = %d, want 1", n)
	}
	return L.Get(L.Top() - 1), nil
}

func TestToStringNativeScalars(t *testing.T) {
	tests := []struct {
		name string
		arg  value.Value
		want string
	}{
		{"nil", value.Nil(), "nil"},
		{"true", value.Bool(true), "true"},
		{"false", value.Bool(false), "false"},
		{"int", value.Int(42), "42"},
		{"float", value.Float(1.5), "1.5"},
		{"float-int-value", value.Float(2.0), "2.0"}, // integral floats keep the ".0" (probe: tostring(2.0) -> "2.0")
		{"string", value.Str("hi"), "hi"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := callToString(t, tt.arg)
			if err != nil {
				t.Fatalf("tostring(%s): %v", tt.name, err)
			}
			if !got.IsString() || got.Str() != tt.want {
				t.Errorf("tostring(%s) = %v, want %q", tt.name, got, tt.want)
			}
		})
	}
	t.Run("missing-arg", func(t *testing.T) {
		// luaL_checkany (lbaselib.c:504): "value expected" — NOT the
		// fixture's corpus-constraint refusal.
		_, err := callToString(t)
		var e *runtime.Error
		if !asRuntimeError(err, &e) || !e.Value.IsString() ||
			e.Value.Str() != "bad argument #1 to 'tostring' (value expected)" {
			t.Errorf("err = %v, want the checkany message", err)
		}
	})
}

func TestToStringMetamethod(t *testing.T) {
	withMeta := func(t *testing.T, v value.Value, event string, mm value.Value) value.Value {
		t.Helper()
		mt := table.New()
		if err := mt.Set(value.Str(event), mm); err != nil {
			t.Fatal(err)
		}
		tbl, ok := table.AsTable(v)
		if !ok {
			t.Fatal("want a table")
		}
		tbl.SetMetatable(mt)
		return v
	}
	retStr := nativeFn(func(L *runtime.State) (int, error) {
		return 1, L.Push(value.Str("X"))
	})
	retNum := nativeFn(func(L *runtime.State) (int, error) {
		return 1, L.Push(value.Int(42))
	})
	retBool := nativeFn(func(L *runtime.State) (int, error) {
		return 1, L.Push(value.Bool(true))
	})
	tbl := func() value.Value { return table.New().Wrap() }

	t.Run("string-result", func(t *testing.T) {
		got, err := callToString(t, withMeta(t, tbl(), "__tostring", retStr))
		if err != nil || !got.IsString() || got.Str() != "X" {
			t.Errorf("tostring = (%v, %v), want \"X\"", got, err)
		}
	})
	t.Run("number-result-converts", func(t *testing.T) {
		// lua_isstring passes numbers; the final lua_tolstring converts
		// (probe: __tostring -> 42 yields "42").
		got, err := callToString(t, withMeta(t, tbl(), "__tostring", retNum))
		if err != nil || !got.IsString() || got.Str() != "42" {
			t.Errorf("tostring = (%v, %v), want \"42\"", got, err)
		}
	})
	t.Run("bool-result-refused", func(t *testing.T) {
		_, err := callToString(t, withMeta(t, tbl(), "__tostring", retBool))
		var e *runtime.Error
		if !asRuntimeError(err, &e) || !e.Value.IsString() ||
			e.Value.Str() != "'__tostring' must return a string" {
			t.Errorf("err = %v, want the invalid-result message", err)
		}
	})
	t.Run("non-function-metafield-called", func(t *testing.T) {
		// luaL_callmeta calls whatever the field holds — no function check
		// (probe: __tostring = 42 -> "attempt to call a number value").
		_, err := callToString(t, withMeta(t, tbl(), "__tostring", value.Int(42)))
		var e *runtime.Error
		if !asRuntimeError(err, &e) || !e.Value.IsString() ||
			e.Value.Str() != "attempt to call a number value" {
			t.Errorf("err = %v, want the call error", err)
		}
	})
	t.Run("metatable-protection-does-not-shield", func(t *testing.T) {
		// lua_getmetatable is RAW: __metatable = "locked" hides the
		// metatable from getmetatable but NOT from luaL_callmeta (probe:
		// tostring still renders "X").
		v := tbl()
		mt := table.New()
		if err := mt.Set(value.Str("__tostring"), retStr); err != nil {
			t.Fatal(err)
		}
		if err := mt.Set(value.Str("__metatable"), value.Str("locked")); err != nil {
			t.Fatal(err)
		}
		tblObj, _ := table.AsTable(v)
		tblObj.SetMetatable(mt)
		got, err := callToString(t, v)
		if err != nil || !got.IsString() || got.Str() != "X" {
			t.Errorf("tostring = (%v, %v), want \"X\" (raw resolution)", got, err)
		}
	})
}

func TestToStringReferenceKinds(t *testing.T) {
	// The default arm: "%s: %p" with the __name STRING metafield first, the
	// standard typename else. The absolute pointer is machine-specific —
	// the shape is pinned, not the value (cg06 count caliber).
	t.Run("table", func(t *testing.T) {
		got, err := callToString(t, table.New().Wrap())
		if err != nil || !got.IsString() || !ptrShape.MatchString(got.Str()) ||
			!strings.HasPrefix(got.Str(), "table: ") {
			t.Errorf("tostring(table) = %v, want \"table: 0x...\"", got)
		}
	})
	t.Run("named-table", func(t *testing.T) {
		got, err := callToString(t, namedTable("W"))
		if err != nil || !got.IsString() || !strings.HasPrefix(got.Str(), "W: ") ||
			!ptrShape.MatchString(got.Str()) {
			t.Errorf("tostring(named table) = %v, want \"W: 0x...\"", got)
		}
	})
	t.Run("function", func(t *testing.T) {
		got, err := callToString(t, nativeFn(func(L *runtime.State) (int, error) { return 0, nil }))
		if err != nil || !got.IsString() || !strings.HasPrefix(got.Str(), "function: ") ||
			!ptrShape.MatchString(got.Str()) {
			t.Errorf("tostring(function) = %v, want \"function: 0x...\"", got)
		}
	})
	t.Run("lightuserdata", func(t *testing.T) {
		// The public name is "userdata" for both userdata tags (the error
		// channel's "light userdata" spelling is luaL_typeerror's, not
		// luaL_typename's).
		lu := runtime.NewState().LightUserData("payload")
		got, err := callToString(t, lu)
		if err != nil || !got.IsString() || !strings.HasPrefix(got.Str(), "userdata: ") ||
			!ptrShape.MatchString(got.Str()) {
			t.Errorf("tostring(light userdata) = %v, want \"userdata: 0x...\"", got)
		}
	})
	t.Run("thread", func(t *testing.T) {
		th := runtime.NewThreadValue(runtime.NewState())
		got, err := callToString(t, th)
		if err != nil || !got.IsString() || !strings.HasPrefix(got.Str(), "thread: ") ||
			!ptrShape.MatchString(got.Str()) {
			t.Errorf("tostring(thread) = %v, want \"thread: 0x...\"", got)
		}
	})
}

func TestToStringStringMetatable(t *testing.T) {
	// The string metatable is type-global (G(L)->mt[LUA_TSTRING]): its
	// __tostring applies to EVERY string rendering (probe:
	// debug.setmetatable("", {__tostring=f}); print(tostring("hi")) ->
	// "S:S:hi" — print applies luaL_tolstring to every argument, strings
	// included).
	var out bytes.Buffer
	L := runtime.NewState()
	L.SetStreams(nil, &out, nil)
	mt := table.New()
	argSeen := nativeFn(func(L *runtime.State) (int, error) {
		v := L.Get(L.Ci().Func + 1) // the 'self' argument
		return 1, L.Push(value.Str("S:" + v.Str()))
	})
	if err := mt.Set(value.Str("__tostring"), argSeen); err != nil {
		t.Fatal(err)
	}
	L.SetStringMetatable(mt)
	if err := L.PushMany([]value.Value{value.Str("hi")}); err != nil {
		t.Fatal(err)
	}
	if _, err := ToStringNative(L); err != nil {
		t.Fatal(err)
	}
	if got := L.Get(L.Top() - 1); !got.IsString() || got.Str() != "S:hi" {
		t.Errorf("tostring(\"hi\") = %v, want \"S:hi\" (the string metatable applies)", got)
	}
	// The probe's exact shape: print(tostring("hi")) -> "S:S:hi" — print
	// renders EVERY argument through luaL_tolstring, and the tostring
	// result (a string) takes the type-global string metatable again.
	inner := L.Get(L.Top() - 1) // the tostring result, "S:hi"
	if err := L.SetTopUnfilled(1); err != nil {
		t.Fatal(err)
	}
	if err := L.Push(inner); err != nil {
		t.Fatal(err)
	}
	if _, err := PrintNative(L); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "S:S:hi\n" {
		t.Errorf("print(tostring(\"hi\")) stdout = %q, want \"S:S:hi\\n\"", got)
	}
}

// printCall invokes PrintNative in the bare-state geometry with stdout
// routed to a buffer; returns the buffer content and the error.
func printCall(t *testing.T, args ...value.Value) (string, error) {
	t.Helper()
	var out bytes.Buffer
	L := runtime.NewState()
	L.SetStreams(nil, &out, nil)
	if err := L.PushMany(args); err != nil {
		t.Fatal(err)
	}
	if _, err := PrintNative(L); err != nil {
		return out.String(), err
	}
	return out.String(), nil
}

func TestPrintNative(t *testing.T) {
	t.Run("scalars", func(t *testing.T) {
		got, err := printCall(t,
			value.Int(1), value.Str("a"), value.Bool(true), value.Nil(), value.Float(1.5))
		if err != nil {
			t.Fatalf("print: %v", err)
		}
		if want := "1\ta\ttrue\tnil\t1.5\n"; got != want {
			t.Errorf("stdout = %q, want %q", got, want)
		}
	})
	t.Run("no-args", func(t *testing.T) {
		// The official's loop runs zero times; lua_writeline still fires.
		got, err := printCall(t)
		if err != nil {
			t.Fatalf("print: %v", err)
		}
		if got != "\n" {
			t.Errorf("stdout = %q, want \"\\n\"", got)
		}
	})
	t.Run("streaming-raise-mid-args", func(t *testing.T) {
		// Probe: print("a", raising-__tostring, "b") leaves "a" on stdout
		// WITHOUT its tab — the official renders each argument BEFORE
		// writing its tab (lbaselib.c:28-33), so the raise at arg 2's
		// tolstring interrupts after "a".
		mt := table.New()
		if err := mt.Set(value.Str("__tostring"), nativeFn(func(L *runtime.State) (int, error) {
			return 0, L.Raise(value.Str("nope"))
		})); err != nil {
			t.Fatal(err)
		}
		tbl := table.New()
		tbl.SetMetatable(mt)
		got, err := printCall(t, value.Str("a"), tbl.Wrap(), value.Str("b"))
		var e *runtime.Error
		if !asRuntimeError(err, &e) {
			t.Fatalf("err = %v (%T), want the metamethod's Lua error", err, err)
		}
		if got != "a" {
			t.Errorf("stdout = %q, want \"a\" (streaming, no tab for arg 2)", got)
		}
	})
	t.Run("metamethod-rendering", func(t *testing.T) {
		mt := table.New()
		if err := mt.Set(value.Str("__tostring"), nativeFn(func(L *runtime.State) (int, error) {
			return 1, L.Push(value.Str("T"))
		})); err != nil {
			t.Fatal(err)
		}
		tbl := table.New()
		tbl.SetMetatable(mt)
		got, err := printCall(t, tbl.Wrap(), value.Int(2))
		if err != nil {
			t.Fatalf("print: %v", err)
		}
		if want := "T\t2\n"; got != want {
			t.Errorf("stdout = %q, want %q", got, want)
		}
	})
}

// warnCall invokes WarnNative in the bare-state geometry with stderr routed
// to a buffer; returns the stderr content and the error.
func warnCall(t *testing.T, args ...value.Value) (string, error) {
	t.Helper()
	var errOut bytes.Buffer
	L := runtime.NewState()
	L.SetStreams(nil, nil, &errOut)
	if err := L.PushMany(args); err != nil {
		t.Fatal(err)
	}
	if _, err := WarnNative(L); err != nil {
		return errOut.String(), err
	}
	return errOut.String(), nil
}

func TestWarnNativeChecks(t *testing.T) {
	tests := []struct {
		name string
		args []value.Value
		want string // the expected error message ("" = no error)
	}{
		{"missing", nil, "bad argument #1 to 'warn' (string expected, got no value)"},
		{"boolean", []value.Value{value.Bool(true)},
			"bad argument #1 to 'warn' (string expected, got boolean)"},
		{"table", []value.Value{table.New().Wrap()},
			"bad argument #1 to 'warn' (string expected, got table)"},
		{"named-table", []value.Value{namedTable("W")},
			"bad argument #1 to 'warn' (string expected, got W)"},
		{"second-arg-boolean", []value.Value{value.Str("a"), value.Bool(true)},
			"bad argument #2 to 'warn' (string expected, got boolean)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stderr, err := warnCall(t, tt.args...)
			var e *runtime.Error
			if !asRuntimeError(err, &e) || !e.Value.IsString() || e.Value.Str() != tt.want {
				t.Errorf("err = %v, want %q", err, tt.want)
			}
			// The official's order is deliberate: the checks run BEFORE the
			// composition, so a mid-argument error writes NOTHING
			// (lbaselib.c:41-43 "leaving it unfinished").
			if stderr != "" {
				t.Errorf("stderr = %q, want empty (check-first caliber)", stderr)
			}
		})
	}
}

func TestWarnNativeChannel(t *testing.T) {
	t.Run("default-silent", func(t *testing.T) {
		// The warnfoff default (lauxlib.c:1121-1128 "default is warnings
		// off"): a non-control message is dropped; numbers coerce silently.
		stderr, err := warnCall(t, value.Str("hello"))
		if err != nil {
			t.Fatalf("warn(\"hello\"): %v", err)
		}
		if stderr != "" {
			t.Errorf("stderr = %q, want empty (warnfoff default)", stderr)
		}
		stderr, err = warnCall(t, value.Int(1))
		if err != nil || stderr != "" {
			t.Errorf("warn(1) = (%q, %v), want silent pass", stderr, err)
		}
	})
	t.Run("on-protocol", func(t *testing.T) {
		// The two calls share one State (the warnf handler is group-level):
		// warn("@on") switches the protocol, then warn("hello") prints
		// "Lua warning: hello" (probe: the official's @on + warn sequence).
		var errOut bytes.Buffer
		L := runtime.NewState()
		L.SetStreams(nil, nil, &errOut)
		warnOnce := func(args ...value.Value) {
			t.Helper()
			if err := L.PushMany(args); err != nil {
				t.Fatal(err)
			}
			if _, err := WarnNative(L); err != nil {
				t.Fatalf("warn: %v", err)
			}
			if err := L.SetTopUnfilled(1); err != nil {
				t.Fatal(err)
			}
		}
		warnOnce(value.Str("@on"))
		warnOnce(value.Str("hello"))
		if got := errOut.String(); got != "Lua warning: hello\n" {
			t.Errorf("stderr = %q, want \"Lua warning: hello\\n\"", got)
		}
	})
	t.Run("composition-one-line", func(t *testing.T) {
		// warn("a","b") after @on composes ONE line (the tocont chunking,
		// lbaselib.c:51-53 — probe: "Lua warning: ab").
		var errOut bytes.Buffer
		L := runtime.NewState()
		L.SetStreams(nil, nil, &errOut)
		if err := L.PushMany([]value.Value{value.Str("@on")}); err != nil {
			t.Fatal(err)
		}
		if _, err := WarnNative(L); err != nil {
			t.Fatal(err)
		}
		if err := L.SetTopUnfilled(1); err != nil {
			t.Fatal(err)
		}
		if err := L.PushMany([]value.Value{value.Str("a"), value.Str("b")}); err != nil {
			t.Fatal(err)
		}
		if _, err := WarnNative(L); err != nil {
			t.Fatal(err)
		}
		if got := errOut.String(); got != "Lua warning: ab\n" {
			t.Errorf("stderr = %q, want \"Lua warning: ab\\n\"", got)
		}
	})
	t.Run("number-part-converts", func(t *testing.T) {
		// The composition phase renders through lua_tostring AFTER the
		// checkstring accepted the argument (lbaselib.c:52-53): a number
		// part formats through the tostringbuff caliber. (@on goes in a
		// SEPARATE call — inside a multi-argument warn its part carries
		// tocont=1, and checkcontrol skips control messages for
		// continuations: lauxlib.c:1079-1080.)
		var errOut bytes.Buffer
		L := runtime.NewState()
		L.SetStreams(nil, nil, &errOut)
		warnOnce := func(args ...value.Value) {
			t.Helper()
			if err := L.PushMany(args); err != nil {
				t.Fatal(err)
			}
			if _, err := WarnNative(L); err != nil {
				t.Fatalf("warn: %v", err)
			}
			if err := L.SetTopUnfilled(1); err != nil {
				t.Fatal(err)
			}
		}
		warnOnce(value.Str("@on"))
		warnOnce(value.Float(1.5))
		if got := errOut.String(); got != "Lua warning: 1.5\n" {
			t.Errorf("stderr = %q, want \"Lua warning: 1.5\\n\"", got)
		}
	})
}

// asRuntimeError is errors.As for the Lua error channel (the natives return
// *runtime.Error directly — the raise channel carries no Go wrapper).
func asRuntimeError(err error, target **runtime.Error) bool {
	return errors.As(err, target)
}
