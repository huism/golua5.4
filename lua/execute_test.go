package lua

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// newExecState builds a state with the full official library set (the
// OpenLibs caliber) — the battery fixture for the execution surface. Tests
// that need specific stream channels or a reduced library set build their
// own state.
func newExecState(t *testing.T) *State {
	t.Helper()
	s := NewState()
	t.Cleanup(s.Close)
	if err := s.OpenLibs(); err != nil {
		t.Fatalf("OpenLibs: %v", err)
	}
	return s
}

// asLuaError asserts the boundary error shape: an *Error carrying the
// original Lua object (ADR-0008). Any other error fails the test.
func asLuaError(t *testing.T, err error) *Error {
	t.Helper()
	var le *Error
	if !errors.As(err, &le) {
		t.Fatalf("want *lua.Error, got %T: %v", err, err)
	}
	return le
}

// TestCallResults pins the result-collection caliber: every return value
// is collected (the official LUA_MULTRET result area — probe 2026-12-18:
// "local r1, r2, r3 = f(9)" yields 1 2 3), zero returns yield an empty
// slice, and a successful call leaves the stack exactly as the caller left
// it (the results travel in the slice, not the stack).
func TestCallResults(t *testing.T) {
	s := newExecState(t)
	if err := s.DoString(`
		function multi(a) return a, a + 1, a + 2 end
		function nothing() end
	`); err != nil {
		t.Fatalf("DoString: %v", err)
	}

	out, err := s.Call("multi", Int(10))
	if err != nil {
		t.Fatalf("Call(multi): %v", err)
	}
	if len(out) != 3 || out[0].Int() != 10 || out[1].Int() != 11 || out[2].Int() != 12 {
		t.Errorf("multi results = %v, want [10 11 12]", out)
	}
	if s.Top() != 0 {
		t.Errorf("stack after Call: Top() = %d, want 0 (the call must not leak)", s.Top())
	}

	out, err = s.Call("nothing")
	if err != nil {
		t.Fatalf("Call(nothing): %v", err)
	}
	if len(out) != 0 {
		t.Errorf("zero-result call = %v (len %d), want empty", out, len(out))
	}
	if s.Top() != 0 {
		t.Errorf("stack after zero-result Call: Top() = %d, want 0", s.Top())
	}
}

// TestCallVarargs pins the Lua→Go argument channel: a Lua call's variable
// arguments arrive as the GoFunc's variadic slice in order, with each
// value's official type intact (the C function's stack region, probe
// 2026-12-18: "VARARG top=2" — arguments pass through unchanged).
func TestCallVarargs(t *testing.T) {
	s := newExecState(t)
	var got []string
	err := s.Register("collect", func(st *State, args ...Value) ([]Value, error) {
		for _, a := range args {
			got = append(got, fmt.Sprintf("%s:%s", a.TypeName(), a.Str()))
		}
		return []Value{Int(int64(len(args)))}, nil
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := s.DoString(`_G.n = collect(1, "two", 3.5, true, nil)`); err != nil {
		t.Fatalf("DoString: %v", err)
	}
	n, gerr := s.Gets("n")
	if gerr != nil {
		t.Fatalf("Gets(n): %v", gerr)
	}
	if n.Int() != 5 {
		t.Errorf("argument count = %d, want 5", n.Int())
	}
	want := []string{"number:1", "string:two", "number:3.5", "boolean:", "nil:"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("args = %v, want %v", got, want)
	}
}

// TestCallTableArgumentConversion pins the 表参数转换 caliber: a Lua table
// argument arrives at the Go function as the SAME object (identity
// survives the boundary), and mutations the host drives through nested
// Lua calls are visible to the original table.
func TestCallTableArgumentConversion(t *testing.T) {
	s := newExecState(t)
	if err := s.DoString(`_G.t = {x = 1}`); err != nil {
		t.Fatalf("DoString: %v", err)
	}
	err := s.Register("bump", func(st *State, args ...Value) ([]Value, error) {
		if len(args) != 1 || !args[0].IsTable() {
			return nil, fmt.Errorf("expected one table argument")
		}
		tbl := args[0]
		// Go drives Lua to touch the table through the base library —
		// identity is what makes this the caller's table.
		if _, err := st.Call("rawset", tbl, Str("x"), Int(42)); err != nil {
			return nil, err
		}
		v, err := st.Call("rawget", tbl, Str("x"))
		if err != nil {
			return nil, err
		}
		return v, nil
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	tblVal, gerr := s.Gets("t")
	if gerr != nil {
		t.Fatalf("Gets(t): %v", gerr)
	}
	out, err := s.Call("bump", tblVal)
	if err != nil {
		t.Fatalf("Call(bump): %v", err)
	}
	if len(out) != 1 || out[0].Int() != 42 {
		t.Errorf("bump result = %v, want [42]", out)
	}
	// The ORIGINAL Lua table carries the mutation.
	if err := s.DoString(`if _G.t.x ~= 42 then error("identity lost") end`); err != nil {
		t.Errorf("table identity: %v", err)
	}
}

// TestCallErrorBoundary pins the *Error shape at the boundary: the error
// value carries luaB_error's own raise-time decoration verbatim (probe
// 2026-12-18 — "[string \"...\"]:1: boom", byte-identical to the official
// luaL_dostring caliber), and the Traceback snapshot starts at the error
// frame with the official pushfuncname arm order (global scan first — the
// official golden "[C]: in function 'error'").
func TestCallErrorBoundary(t *testing.T) {
	s := newExecState(t)
	const src = "function f() error('boom') end"
	if err := s.DoString(src); err != nil {
		t.Fatalf("DoString: %v", err)
	}
	out, err := s.Call("f")
	if out != nil {
		t.Errorf("results on error = %v, want nil", out)
	}
	le := asLuaError(t, err)
	wantValue := `[string "` + src + `"]:1: boom`
	if le.Value.Str() != wantValue {
		t.Errorf("error value = %q, want %q (official decoration)", le.Value.Str(), wantValue)
	}
	wantTB := "stack traceback:\n" +
		"\t[C]: in function 'error'\n" +
		"\t[string \"" + src + "\"]:1: in function 'f'"
	if le.Traceback != wantTB {
		t.Errorf("traceback =\n%s\nwant\n%s", le.Traceback, wantTB)
	}
	// The state is usable after the error: the boundary restored it.
	if s.Top() != 0 {
		t.Errorf("stack after error = %d, want 0 (boundary restore)", s.Top())
	}
	if err := s.DoString(`_G.after = "ok"`); err != nil {
		t.Fatalf("state unusable after error: %v", err)
	}
	after, gerr := s.Gets("after")
	if gerr != nil {
		t.Fatalf("Gets(after): %v", gerr)
	}
	if after.Str() != "ok" {
		t.Error("post-error global write did not land")
	}
}

// TestCallErrorBoundaryNested pins the traceback shape when the raise
// happens inside a chunk's own call chain (the DoString caliber): the
// chain renders error frame → local function frame ("in local 'g'" — the
// official getobjname arm for a local operand, golden p3.lua 2026-12-18:
// "(command line):1: in local 'f'") → main chunk. The host boundary has no
// docall frame, so the official's trailing "[C]: in ?" line has no
// counterpart here (documented, ADR-0006 R2).
func TestCallErrorBoundaryNested(t *testing.T) {
	s := newExecState(t)
	const src = "local function g() error('boom') end g()"
	err := s.DoString(src)
	le := asLuaError(t, err)
	wantValue := `[string "` + src + `"]:1: boom`
	if le.Value.Str() != wantValue {
		t.Errorf("error value = %q, want %q", le.Value.Str(), wantValue)
	}
	wantTB := "stack traceback:\n" +
		"\t[C]: in function 'error'\n" +
		"\t[string \"" + src + "\"]:1: in local 'g'\n" +
		"\t[string \"" + src + "\"]:1: in main chunk"
	if le.Traceback != wantTB {
		t.Errorf("traceback =\n%s\nwant\n%s", le.Traceback, wantTB)
	}
}

// TestNestedHostPCallErrfuncCaliber pins the official lua_pcall errfunc
// caliber at the host boundary (lapi.c -> luaD_pcall ldo.c:982/991): the
// host protection region is the ef = 0 form, so a raise inside a nested
// host PCall does NOT fire an enclosing xpcall handler — the nested
// boundary catches the raw object (probe nest 2026-12-19: the official
// stays silent where golua54 previously fired the outer handler and let
// its result replace the caught object).
func TestNestedHostPCallErrfuncCaliber(t *testing.T) {
	s := newExecState(t)
	if err := s.Register("g_raises", func(st *State, args ...Value) ([]Value, error) {
		return nil, errors.New("g-boom")
	}); err != nil {
		t.Fatalf("Register g_raises: %v", err)
	}
	// f_catch nests a host PCall around g_raises and records what it caught.
	if err := s.Register("f_catch", func(st *State, args ...Value) ([]Value, error) {
		gv, _ := st.Gets("g_raises")
		_, err := st.PCall(gv)
		caught := "nil"
		if err != nil {
			caught = err.Error()
		}
		if serr := st.Sets("caught", Str(caught)); serr != nil {
			return nil, serr
		}
		return []Value{Str("fin")}, nil // catch and return normally
	}); err != nil {
		t.Fatalf("Register f_catch: %v", err)
	}
	if err := s.DoString(`
		handlerFired = false
		xpcall(f_catch, function(m)
			handlerFired = true
			return "handled"
		end)
	`); err != nil {
		t.Fatalf("DoString: %v", err)
	}
	// The outer handler stays silent: f_catch caught the error, so nothing
	// propagates out of the xpcall-protected function.
	fired, err := s.Gets("handlerFired")
	if err != nil {
		t.Fatalf("Gets(handlerFired): %v", err)
	}
	if fired.IsTrue() {
		t.Error("outer handler fired for the nested-caught error — want silent (official lua_pcall ef=0)")
	}
	// The nested boundary caught the RAW object, not the handler's result.
	caught, err := s.Gets("caught")
	if err != nil {
		t.Fatalf("Gets(caught): %v", err)
	}
	if caught.Str() != "g-boom" {
		t.Errorf("nested PCall caught %q, want the raw \"g-boom\" (no handler replacement)", caught.Str())
	}
	if s.Top() != 0 {
		t.Errorf("stack after nested battery = %d, want 0", s.Top())
	}
}

// TestCallNonFunctionValues pins the official call-error wordings (probe
// 2026-12-18: pcall("x") → "attempt to call a string value"; the boolean,
// table, and nil arms follow the same luaG_callerror shape).
func TestCallNonFunctionValues(t *testing.T) {
	s := newExecState(t)
	missing, gerr := s.Gets("nosuchfunc")
	if gerr != nil {
		t.Fatalf("Gets(nosuchfunc): %v", gerr)
	}
	cases := []struct {
		name string
		fn   Value
		want string
	}{
		{"string", Str("x"), "attempt to call a string value"},
		{"boolean", Bool(true), "attempt to call a boolean value"},
		{"table", newTableValue(), "attempt to call a table value"},
		{"nil", Nil(), "attempt to call a nil value"},
		{"missing global", missing, "attempt to call a nil value"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := s.PCall(c.fn)
			le := asLuaError(t, err)
			if le.Value.Str() != c.want {
				t.Errorf("error = %q, want %q (official wording)", le.Value.Str(), c.want)
			}
			if s.Top() != 0 {
				t.Errorf("stack after error = %d, want 0", s.Top())
			}
		})
	}
}

// TestPanicBoundary pins the ADR-0008 (b) caliber: a Go panic inside a
// registered native never crosses the API — the boundary converts it to a
// Lua error whose message carries the panic summary ("internal error:
// <summary>", golua54's own diagnostic wording), with the traceback
// snapshot captured during the unwind (the frame chain survives Go
// unwinding — the re-panic hands the value back to protectedRun so the
// conversion stays single-sourced).
func TestPanicBoundary(t *testing.T) {
	s := newExecState(t)
	err := s.Register("panicfn", func(st *State, args ...Value) ([]Value, error) {
		panic("boom-panic")
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	out, err := s.Call("panicfn") // must RETURN, not panic
	if out != nil {
		t.Errorf("results on panic error = %v, want nil", out)
	}
	le := asLuaError(t, err)
	if le.Value.Str() != "internal error: boom-panic" {
		t.Errorf("panic conversion = %q, want %q", le.Value.Str(), "internal error: boom-panic")
	}
	wantTB := "stack traceback:\n\t[C]: in function 'panicfn'"
	if le.Traceback != wantTB {
		t.Errorf("panic traceback =\n%s\nwant\n%s", le.Traceback, wantTB)
	}
	// The state is usable after the panic: the boundary restored it.
	if s.Top() != 0 {
		t.Errorf("stack after panic = %d, want 0", s.Top())
	}
	if err := s.DoString(`_G.alive = true`); err != nil {
		t.Fatalf("state unusable after panic: %v", err)
	}

	// A panic inside a nested call converts at the INNER boundary first —
	// the outer sees the converted Lua error value.
	err = s.Register("outer", func(st *State, args ...Value) ([]Value, error) {
		_, err := st.Call("panicfn")
		return nil, err // relay the nested *Error
	})
	if err != nil {
		t.Fatalf("Register(outer): %v", err)
	}
	_, err = s.Call("outer")
	le = asLuaError(t, err)
	if le.Value.Str() != "internal error: boom-panic" {
		t.Errorf("nested relay = %q, want the inner conversion", le.Value.Str())
	}
}

// TestPCallPanicBoundary pins that the by-value PCall form shares the same
// protection boundary: a panic inside a registered native called via PCall
// is converted at the boundary (never escapes as a Go panic) and the state
// is restored.
func TestPCallPanicBoundary(t *testing.T) {
	s := newExecState(t)
	err := s.Register("panicfn2", func(st *State, args ...Value) ([]Value, error) {
		panic("pcall boom")
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	pf2, gerr := s.Gets("panicfn2")
	if gerr != nil {
		t.Fatalf("Gets(panicfn2): %v", gerr)
	}
	out, perr := s.PCall(pf2)
	if out != nil {
		t.Errorf("results on panic error = %v, want nil", out)
	}
	le := asLuaError(t, perr)
	if le.Value.Str() != "internal error: pcall boom" {
		t.Errorf("panic conversion = %q, want %q", le.Value.Str(), "internal error: pcall boom")
	}
	if !strings.Contains(le.Traceback, "in function 'panicfn2'") {
		t.Errorf("panic traceback = %q, want the registered name arm", le.Traceback)
	}
	if s.Top() != 0 {
		t.Errorf("stack after panic = %d, want 0", s.Top())
	}
}

// newTableValue builds a fresh table Value fixture (the value_test.go
// table.New helper backs it).
func newTableValue() Value {
	return Value{v: value.Ref(value.NewRefObject(value.KindTable, newFixtureTable()))}
}

// TestErrorConversionRules pins the registered-function error contract
// (GoFunc): a Lua error object in flight propagates as-is (a table error
// survives the host round trip), a plain Go error becomes the string error
// value err.Error(), and a wrapped Lua error propagates its object too.
func TestErrorConversionRules(t *testing.T) {
	s := newExecState(t)

	// Rule 1: string error object — the decoration arrives intact.
	if err := s.DoString(`function serr() error('plain boom') end`); err != nil {
		t.Fatalf("DoString: %v", err)
	}
	_, err := s.Call("serr")
	le := asLuaError(t, err)
	if !strings.HasPrefix(le.Value.Str(), `[string "function serr() error('plain boom') end"]:1: plain boom`) {
		t.Errorf("string error = %q", le.Value.Str())
	}

	// Rule 2: table error object preserved across the boundary.
	if err := s.DoString(`function terr() error({code = 9}) end`); err != nil {
		t.Fatalf("DoString: %v", err)
	}
	_, err = s.Call("terr")
	le = asLuaError(t, err)
	if le.Value.Type() != TypeTable {
		t.Fatalf("table error = %v, want TypeTable", le.Value.Type())
	}
	v, err := s.Call("rawget", le.Value, Str("code"))
	if err != nil || len(v) != 1 || v[0].Int() != 9 {
		t.Errorf("error object field read = %v (%v), want [9]", v, err)
	}

	// Rule 3: plain Go error → Str(err.Error()) — catchable from Lua.
	err = s.Register("goerr", func(st *State, args ...Value) ([]Value, error) {
		return nil, errors.New("host failure")
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	_, err = s.Call("goerr")
	le = asLuaError(t, err)
	if le.Value.Str() != "host failure" {
		t.Errorf("plain Go error = %q, want %q", le.Value.Str(), "host failure")
	}

	// Rule 4: a nested boundary's *Error relayed by the registered function
	// propagates its OBJECT (the Unwrap chain exposes the runtime error).
	err = s.Register("relay", func(st *State, args ...Value) ([]Value, error) {
		_, err := st.Call("terr")
		return nil, err
	})
	if err != nil {
		t.Fatalf("Register(relay): %v", err)
	}
	_, err = s.Call("relay")
	le = asLuaError(t, err)
	if le.Value.Type() != TypeTable {
		t.Errorf("relayed object = %v, want TypeTable", le.Value.Type())
	}
	// The relayed traceback names the relay frame (the nested boundary
	// restored its own frames; the outer capture starts at the native).
	if !strings.Contains(le.Traceback, "in function 'relay'") {
		t.Errorf("relay traceback = %q, want the 'relay' name arm", le.Traceback)
	}

	// Rule 5: a wrapped error carrying a Lua object propagates the object.
	err = s.Register("wrapped", func(st *State, args ...Value) ([]Value, error) {
		_, inner := st.Call("terr")
		return nil, fmt.Errorf("context: %w", inner)
	})
	if err != nil {
		t.Fatalf("Register(wrapped): %v", err)
	}
	_, err = s.Call("wrapped")
	le = asLuaError(t, err)
	if le.Value.Type() != TypeTable {
		t.Errorf("wrapped object = %v, want TypeTable", le.Value.Type())
	}
}

// TestErrorRendering pins the host-facing Error() rendering and the
// Unwrap chain: a string object renders verbatim, any other object names
// its type (the safe log rendering — the official CLI's display wording is
// CLI-001's msghandler policy), and errors.As sees through to the runtime
// error.
func TestErrorRendering(t *testing.T) {
	s := newExecState(t)
	if err := s.DoString(`function terr() error({code = 9}) end`); err != nil {
		t.Fatalf("DoString: %v", err)
	}
	_, err := s.Call("terr")
	le := asLuaError(t, err)
	if got := le.Error(); got != "error object of type table" {
		t.Errorf("Error() = %q, want %q", got, "error object of type table")
	}
	var re *runtime.Error
	if !errors.As(err, &re) || re == nil {
		t.Errorf("errors.As(*runtime.Error) = %v, %v — the Unwrap chain must expose it", re, err)
	}

	// A string object renders verbatim.
	if err := s.DoString(`function serr() error('plain boom') end`); err != nil {
		t.Fatalf("DoString: %v", err)
	}
	_, err = s.Call("serr")
	le = asLuaError(t, err)
	if !strings.HasSuffix(le.Error(), "plain boom") {
		t.Errorf("string Error() = %q, want the verbatim rendering", le.Error())
	}

	// A hand-built Error (host code, no inner) still renders and unwraps
	// safely — the typed-nil Unwrap trap must not turn errors.As into a
	// false positive (the regression this pins).
	hand := &Error{Value: Str("hand-built")}
	if hand.Error() != "hand-built" {
		t.Errorf("hand-built Error() = %q", hand.Error())
	}
	var re2 *runtime.Error
	if errors.As(hand, &re2) {
		t.Errorf("errors.As on inner-less *Error = %v (typed-nil false positive)", re2)
	}
}

// TestClosedExecuteMethods pins the post-close contract for the execution
// surface: mutations return ErrStateClosed, queries answer the empty-state
// values (doc.go's lifecycle section).
func TestClosedExecuteMethods(t *testing.T) {
	s := NewState()
	if err := s.OpenLibs(); err != nil {
		t.Fatalf("OpenLibs: %v", err)
	}
	s.Close()

	if _, err := s.Call("print"); !errors.Is(err, ErrStateClosed) {
		t.Errorf("Call after close = %v, want ErrStateClosed", err)
	}
	if _, err := s.PCall(Str("x")); !errors.Is(err, ErrStateClosed) {
		t.Errorf("PCall after close = %v, want ErrStateClosed", err)
	}
	if err := s.DoString(`x = 1`); !errors.Is(err, ErrStateClosed) {
		t.Errorf("DoString after close = %v, want ErrStateClosed", err)
	}
	if err := s.DoFile("whatever.lua"); !errors.Is(err, ErrStateClosed) {
		t.Errorf("DoFile after close = %v, want ErrStateClosed", err)
	}
	if _, err := s.LoadString("x = 1"); !errors.Is(err, ErrStateClosed) {
		t.Errorf("LoadString after close = %v, want ErrStateClosed", err)
	}
	if _, err := s.LoadFile("whatever.lua"); !errors.Is(err, ErrStateClosed) {
		t.Errorf("LoadFile after close = %v, want ErrStateClosed", err)
	}
	if _, err := s.LoadReader(strings.NewReader("x = 1"), "=rd", ModeNil); !errors.Is(err, ErrStateClosed) {
		t.Errorf("LoadReader after close = %v, want ErrStateClosed", err)
	}
	if err := s.Register("f", func(st *State, args ...Value) ([]Value, error) { return nil, nil }); !errors.Is(err, ErrStateClosed) {
		t.Errorf("Register after close = %v, want ErrStateClosed", err)
	}
	if err := s.Sets("x", Int(1)); !errors.Is(err, ErrStateClosed) {
		t.Errorf("Sets after close = %v, want ErrStateClosed", err)
	}
	if err := s.OpenLibs(); !errors.Is(err, ErrStateClosed) {
		t.Errorf("OpenLibs after close = %v, want ErrStateClosed", err)
	}
	if err := s.OpenBaseLibs(); !errors.Is(err, ErrStateClosed) {
		t.Errorf("OpenBaseLibs after close = %v, want ErrStateClosed", err)
	}
	if _, gerr := s.Gets("print"); !errors.Is(gerr, ErrStateClosed) {
		t.Errorf("Gets after close = %v, want ErrStateClosed", gerr)
	}
}

func TestBareReturnRegisterWindowShapes(t *testing.T) {
	// Regression (2026-12-19): the bare return emits A = freereg, which
	// legitimately lands OUTSIDE the register window when the body's last
	// local fills the top slot — the official encoding (luac -l of
	// "local x = 1 / local y = 2 / local z = 3" is "RETURN 3 1 1" over a
	// 3-slot window; reference probe 2026-12-19), which the VM window check
	// exempts for the zero-result form (execReturn). These shapes compile
	// to exactly that encoding; every one must run clean.
	s := newExecState(t)
	for _, src := range []string{
		"local x = 1\nlocal y = 2\nlocal z = 3",
		"local a, b, c = 1, 2, 3",
		"local function f()\n\tlocal a = 1\n\tlocal b = 2\nend\nf()",
		"do local a = 1\nlocal b = 2 end",
		"local function g() local a = 1 return a end\nreturn g()",
		"for i = 1, 3 do local x = i end\nlocal tail = 1",
	} {
		if err := s.DoString(src); err != nil {
			t.Errorf("DoString(%q): %v", src, err)
		}
	}
}
