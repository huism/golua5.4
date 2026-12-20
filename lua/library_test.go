package lua

import (
	"errors"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// The library-surface batteries pin the official luaL_openlibs /
// luaL_requiref caliber (linit.c:83-107, lauxlib.c:996-1013): every open
// goes through the registry _LOADED probe (short-circuit on truthy
// entries), the LOADED[modname] write precedes the global write, and both
// writes take the setfield/setglobal caliber. Official goldens were
// captured with probe api4 (2026-12-19) against the fixed Lua 5.4.9
// reference build.

func TestOpenLibsFull(t *testing.T) {
	s := NewState()
	t.Cleanup(s.Close)
	if err := s.OpenLibs(); err != nil {
		t.Fatalf("OpenLibs: %v", err)
	}
	// The complete official set, each registered as a global.
	for _, name := range allLibNames {
		v, err := s.Gets(name)
		if err != nil {
			t.Fatalf("Gets(%s): %v", name, err)
		}
		if !v.IsTrue() {
			t.Errorf("global %s missing after OpenLibs", name)
		}
	}
	// requiref's LOADED half: package.loaded aliases the registry _LOADED
	// (the shared-table caliber — loadlib.c:747-751 mirrors the same
	// registry key into package.loaded).
	pkgVal, err := s.Gets("package")
	if err != nil {
		t.Fatalf("Gets(package): %v", err)
	}
	pkg, ok := table.AsTable(pkgVal.unwrap())
	if !ok {
		t.Fatal("package global is not a table")
	}
	loaded, ok := table.AsTable(pkg.Get(value.Str("loaded")))
	if !ok {
		t.Fatal("package.loaded is not a table")
	}
	regLoaded, ok := table.AsTable(s.L.Registry().Get(value.Str("_LOADED")))
	if !ok || loaded != regLoaded {
		t.Error("package.loaded is not the registry _LOADED table (the shared-table caliber)")
	}
	// require short-circuits on the mirrored entries (lauxlib.c:1000):
	// the LOADED probe is truthy, so the module table is returned as-is.
	if err := s.DoString(`
		if require("string") ~= string then error("string short-circuit") end
		if require("table") ~= table then error("table short-circuit") end`); err != nil {
		t.Errorf("require short-circuit: %v", err)
	}
	if s.Top() != 0 {
		t.Errorf("stack after OpenLibs = %d, want 0", s.Top())
	}
}

func TestOpenLibsOfficialOrder(t *testing.T) {
	s := newExecState(t)
	// Cross-library surfaces resolve together after the full open (the
	// opener order itself is linit.c's loadedlibs table; stdlib packages
	// resolve cross-library slots at call time).
	if err := s.DoString(`
		assert(_G ~= nil)
		assert(type(package) == "table" and package.loaded ~= nil)
		assert(type(coroutine) == "table")
		assert(type(io) == "table" and type(os) == "table")
		assert(type(utf8) == "table")
		assert(table.concat({"a", "b"}, "-") == "a-b")
		assert(string.format("%d", 7) == "7")
		assert(math.max(1, 2) == 2)
		assert(type(debug) == "table" and type(debug.traceback) == "function")
		assert(getmetatable("") ~= nil)
	`); err != nil {
		t.Fatalf("official-order surfaces: %v", err)
	}
}

func TestOpenLibsSubset(t *testing.T) {
	s := NewState()
	t.Cleanup(s.Close)
	if err := s.OpenLibs("string", "table"); err != nil {
		t.Fatalf("OpenLibs(string, table): %v", err)
	}
	for _, name := range []string{"string", "table"} {
		v, err := s.Gets(name)
		if err != nil {
			t.Fatalf("Gets(%s): %v", name, err)
		}
		if !v.IsTrue() {
			t.Errorf("%s missing after subset open", name)
		}
	}
	for _, name := range []string{"_G", "package", "coroutine", "io", "os", "math", "utf8", "debug"} {
		v, err := s.Gets(name)
		if err != nil {
			t.Fatalf("Gets(%s): %v", name, err)
		}
		if v.IsTrue() {
			t.Errorf("%s opened despite the subset", name)
		}
	}
	// The registry _LOADED exists regardless — requiref's getsubtable runs
	// on every call — and the subset libraries mirrored into it (the same
	// table objects as the globals, not copies).
	loaded, ok := table.AsTable(s.L.Registry().Get(value.Str("_LOADED")))
	if !ok {
		t.Fatal("registry _LOADED missing after subset open")
	}
	for _, name := range []string{"string", "table"} {
		lt, ok1 := table.AsTable(loaded.Get(value.Str(name)))
		gv, err := s.Gets(name)
		if err != nil {
			t.Fatalf("Gets(%s): %v", name, err)
		}
		gt, ok2 := table.AsTable(gv.unwrap())
		if !ok1 || !ok2 || lt != gt {
			t.Errorf("subset library %s not mirrored into _LOADED", name)
		}
	}
	if s.Top() != 0 {
		t.Errorf("stack after subset open = %d, want 0", s.Top())
	}
}

func TestOpenLibsUnknownName(t *testing.T) {
	s := NewState()
	t.Cleanup(s.Close)
	err := s.OpenLibs("string", "nosuch")
	if err == nil {
		t.Fatal("want unknown-library error")
	}
	if !strings.Contains(err.Error(), "unknown library") || !strings.Contains(err.Error(), "string") {
		t.Errorf("error = %v, want the unknown-library wording with the valid list", err)
	}
	// Validation precedes opening: nothing was opened.
	v, gerr := s.Gets("string")
	if gerr != nil {
		t.Fatalf("Gets(string): %v", gerr)
	}
	if v.IsTrue() {
		t.Error("string opened despite the validation failure")
	}
}

func TestOpenLibsTwice(t *testing.T) {
	s := NewState()
	t.Cleanup(s.Close)
	if err := s.OpenLibs(); err != nil {
		t.Fatalf("OpenLibs: %v", err)
	}
	if err := s.DoString(`_G.s1 = string; _G.t1 = table`); err != nil {
		t.Fatalf("identity capture: %v", err)
	}
	if err := s.OpenLibs(); err != nil {
		t.Fatalf("second OpenLibs: %v", err)
	}
	// requiref's short-circuit (lauxlib.c:1000): the LOADED entries are
	// truthy, so the libraries are NOT reopened — the globals are re-set
	// from the same tables and the identity holds.
	if err := s.DoString(`
		if string ~= s1 then error("string reopened") end
		if table ~= t1 then error("table reopened") end`); err != nil {
		t.Errorf("second OpenLibs: %v", err)
	}
}

func TestOpenBaseLibs(t *testing.T) {
	s := NewState()
	t.Cleanup(s.Close)
	if err := s.OpenBaseLibs(); err != nil {
		t.Fatalf("OpenBaseLibs: %v", err)
	}
	for _, name := range []string{"print", "type", "error", "pcall", "xpcall", "select", "rawget", "rawset", "_G", "_VERSION"} {
		v, err := s.Gets(name)
		if err != nil {
			t.Fatalf("Gets(%s): %v", name, err)
		}
		if !v.IsTrue() {
			t.Errorf("base global %s missing", name)
		}
	}
	for _, name := range []string{"string", "table", "math", "io", "os", "package", "coroutine", "utf8", "debug"} {
		v, err := s.Gets(name)
		if err != nil {
			t.Fatalf("Gets(%s): %v", name, err)
		}
		if v.IsTrue() {
			t.Errorf("%s opened by OpenBaseLibs", name)
		}
	}
	// The requiref("_G") LOADED mirror: _LOADED["_G"] is the globals table
	// — the anchor debug.traceback's naming scan resolves through.
	loaded, ok := table.AsTable(s.L.Registry().Get(value.Str("_LOADED")))
	if !ok {
		t.Fatal("registry _LOADED missing")
	}
	lt, ok := table.AsTable(loaded.Get(value.Str("_G")))
	if !ok || lt != s.L.Globals() {
		t.Error(`_LOADED["_G"] is not the globals table`)
	}
	// A script runs on the base surface alone.
	if err := s.DoString(`_G.ok = (type(print) == "function") and (_VERSION ~= nil)`); err != nil {
		t.Fatalf("base script: %v", err)
	}
	v, err := s.Gets("ok")
	if err != nil {
		t.Fatalf("Gets(ok): %v", err)
	}
	if !v.IsTrue() {
		t.Error("base script did not run")
	}
	if s.Top() != 0 {
		t.Errorf("stack after OpenBaseLibs battery = %d, want 0", s.Top())
	}
}

func TestGetsSets(t *testing.T) {
	s := newExecState(t)
	if err := s.Sets("x", Int(5)); err != nil {
		t.Fatalf("Sets(x, 5): %v", err)
	}
	v, err := s.Gets("x")
	if err != nil {
		t.Fatalf("Gets(x): %v", err)
	}
	if v.Int() != 5 {
		t.Errorf("Gets(x) = %v, want 5", v)
	}
	// The round trip preserves the official value types.
	cases := []struct {
		name  string
		val   Value
		check func(Value) bool
	}{
		{"s", Str("str"), func(v Value) bool { return v.Str() == "str" }},
		{"f", Float(2.5), func(v Value) bool { return v.Float() == 2.5 }},
		{"b", Bool(true), func(v Value) bool { return v.IsTrue() }},
		{"n", Nil(), func(v Value) bool { return v.IsNil() }},
		{"t", newTableValue(), func(v Value) bool { return v.IsTable() }},
	}
	for _, c := range cases {
		if err := s.Sets(c.name, c.val); err != nil {
			t.Fatalf("Sets(%s): %v", c.name, err)
		}
		got, err := s.Gets(c.name)
		if err != nil {
			t.Fatalf("Gets(%s): %v", c.name, err)
		}
		if !c.check(got) {
			t.Errorf("round trip %s: got %v, want %v", c.name, got, c.val)
		}
	}
	// A missing global yields nil, never an error (the official auxgetstr
	// miss with no __index handler).
	v, err = s.Gets("definitely-not-there")
	if err != nil {
		t.Fatalf("Gets missing: %v", err)
	}
	if !v.IsNil() {
		t.Errorf("Gets missing = %v, want nil", v)
	}
	if s.Top() != 0 {
		t.Errorf("stack after Gets/Sets battery = %d, want 0", s.Top())
	}
}

// TestGetsSetsMetamethodCaliber pins the official getglobal/setglobal
// caliber against a metamethod-protected _G (official probe api4,
// 2026-12-19): a write on a MISS fires __newindex (auxsetstr ->
// luaV_finishset), a read on a HIT is raw (auxgetstr fastget — __index
// NOT consulted), a read on a MISS fires __index (luaV_finishget), and a
// write on a HIT overwrites raw (luaV_finishfastset — __newindex NOT
// consulted). The official log goldens are exactly two entries —
// "new:probe=9" then "idx:nosuch" — from four host operations.
func TestGetsSetsMetamethodCaliber(t *testing.T) {
	s := newExecState(t)
	if err := s.DoString(`
		log = {}
		setmetatable(_G, {
			__newindex = function(t, k, v)
				table.insert(log, "new:"..k.."="..tostring(v))
				rawset(t, k, v)
			end,
			__index = function(t, k)
				table.insert(log, "idx:"..k)
				return "fallback"
			end})`); err != nil {
		t.Fatalf("protection setup: %v", err)
	}
	// 1. write on a miss: __newindex fires and performs the rawset.
	if err := s.Sets("probe", Int(9)); err != nil {
		t.Fatalf("Sets(probe, 9): %v", err)
	}
	if s.Top() != 0 {
		t.Errorf("stack after Sets miss = %d, want 0", s.Top())
	}
	// 2. read on a hit: the raw value, __index NOT consulted.
	v, err := s.Gets("probe")
	if err != nil {
		t.Fatalf("Gets(probe): %v", err)
	}
	if v.Int() != 9 {
		t.Errorf("Gets(probe) hit = %v (%s), want 9", v, v.TypeName())
	}
	// 3. read on a miss: __index fires and supplies the value.
	v, err = s.Gets("nosuch")
	if err != nil {
		t.Fatalf("Gets(nosuch): %v", err)
	}
	if v.Str() != "fallback" {
		t.Errorf("Gets(nosuch) = %q, want the __index fallback", v.Str())
	}
	if s.Top() != 0 {
		t.Errorf("stack after Gets miss = %d, want 0", s.Top())
	}
	// 4. write on a hit: raw overwrite, __newindex NOT consulted.
	if err := s.Sets("probe", Int(6)); err != nil {
		t.Fatalf("Sets(probe, 6): %v", err)
	}
	v, err = s.Gets("probe")
	if err != nil {
		t.Fatalf("Gets(probe) after overwrite: %v", err)
	}
	if v.Int() != 6 {
		t.Errorf("Gets(probe) overwrite = %v, want 6", v)
	}
	// 5. Register writes the wrapped function through the same caliber —
	// a miss fires __newindex (the entry lands in log[3]; its tostring
	// content is address-dependent, so only the count is checked).
	if err := s.Register("myfn", func(st *State, args ...Value) ([]Value, error) {
		return []Value{Str("ran")}, nil
	}); err != nil {
		t.Fatalf("Register(myfn): %v", err)
	}
	// The regcount read happens before its own assignment entry lands
	// (#log evaluates first): three __newindex/__index writes so far.
	if err := s.DoString(`_G.regcount = #log`); err != nil {
		t.Fatalf("regcount setup: %v", err)
	}
	cnt, err := s.Gets("regcount")
	if err != nil {
		t.Fatalf("Gets(regcount): %v", err)
	}
	if cnt.Int() != 3 {
		t.Errorf("#log = %v, want 3 (write miss, read miss, Register miss)", cnt)
	}
	// The log entries the official probe pins, concatenated
	// deterministically (entries 1 and 2).
	if err := s.DoString(`_G.dump = table.concat({log[1], log[2]}, "|")`); err != nil {
		t.Fatalf("dump setup: %v", err)
	}
	dump, err := s.Gets("dump")
	if err != nil {
		t.Fatalf("Gets(dump): %v", err)
	}
	if want := "new:probe=9|idx:nosuch"; dump.Str() != want {
		t.Errorf("log dump = %q, want %q (official api4 goldens)", dump.Str(), want)
	}
}

// TestGetsSetsRaiseCaliber pins the error channel: when __index or
// __newindex raises, the official longjmps out of lua_getglobal/
// lua_setglobal to the nearest protection boundary — golua54's host
// boundary mirrors that with *Error (ADR-0008: the Go mapping of the
// official longjmp), frame-restored and stack-clean.
func TestGetsSetsRaiseCaliber(t *testing.T) {
	s := newExecState(t)
	if err := s.DoString(`setmetatable(_G, {__index = function() error("raise-boom") end})`); err != nil {
		t.Fatalf("index protection setup: %v", err)
	}
	_, err := s.Gets("anything")
	le := asLuaError(t, err)
	if !strings.Contains(le.Value.Str(), "raise-boom") {
		t.Errorf("error value = %q, want the __index raise", le.Value.Str())
	}
	if s.Top() != 0 {
		t.Errorf("stack after __index raise = %d, want 0 (boundary restore)", s.Top())
	}
	// Replace the protection with a raising __newindex.
	if err := s.DoString(`setmetatable(_G, {__newindex = function() error("nm-boom") end})`); err != nil {
		t.Fatalf("newindex protection setup: %v", err)
	}
	err = s.Sets("x", Int(1))
	le = asLuaError(t, err)
	if !strings.Contains(le.Value.Str(), "nm-boom") {
		t.Errorf("error value = %q, want the __newindex raise", le.Value.Str())
	}
	if s.Top() != 0 {
		t.Errorf("stack after __newindex raise = %d, want 0 (boundary restore)", s.Top())
	}
	// The state is usable afterwards once the protection is lifted.
	if err := s.DoString(`setmetatable(_G, nil)`); err != nil {
		t.Fatalf("protection removal: %v", err)
	}
	if err := s.Sets("y", Int(2)); err != nil {
		t.Fatalf("Sets after raises: %v", err)
	}
	v, err := s.Gets("y")
	if err != nil {
		t.Fatalf("Gets(y): %v", err)
	}
	if v.Int() != 2 {
		t.Errorf("Gets(y) = %v, want 2", v)
	}
}

// TestRegisterNaming pins the registered-function traceback caliber. The
// official naming renders the C-function frame as "[C]: in function
// 'myfunc'" (probe api2). golua54's GoFunc contract carries the Go error
// as the bare error string at the Lua boundary — the custom-raise style,
// consistent with the established golden battery — so the xpcall handler
// receives "boom" undecorated and debug.traceback appends the frames.
func TestRegisterNaming(t *testing.T) {
	s := newExecState(t)
	if err := s.Register("myfunc", func(st *State, args ...Value) ([]Value, error) {
		return nil, errors.New("boom")
	}); err != nil {
		t.Fatalf("Register(myfunc): %v", err)
	}
	if err := s.DoString(`
		local function inner() myfunc() end
		xpcall(inner, function(m)
			_G.out = debug.traceback(m, 1)
		end)`); err != nil {
		t.Fatalf("DoString: %v", err)
	}
	out, err := s.Gets("out")
	if err != nil {
		t.Fatalf("Gets(out): %v", err)
	}
	got := out.Str()
	if !strings.HasPrefix(got, "boom\n") {
		t.Errorf("handler message = %q, want the bare \"boom\" (GoFunc contract)", got)
	}
	if !strings.Contains(got, "[C]: in function 'myfunc'") {
		t.Errorf("traceback = %q, want the \"[C]: in function 'myfunc'\" frame", got)
	}
}

func TestRegisterOverwrite(t *testing.T) {
	s := newExecState(t)
	if err := s.Register("dup", func(st *State, args ...Value) ([]Value, error) {
		return []Value{Str("first")}, nil
	}); err != nil {
		t.Fatalf("Register first: %v", err)
	}
	if err := s.Register("dup", func(st *State, args ...Value) ([]Value, error) {
		return []Value{Str("second")}, nil
	}); err != nil {
		t.Fatalf("Register second: %v", err)
	}
	out, err := s.Call("dup")
	if err != nil {
		t.Fatalf("Call(dup): %v", err)
	}
	if len(out) != 1 || out[0].Str() != "second" {
		t.Errorf("Call(dup) = %v, want the second registration", out)
	}
}
