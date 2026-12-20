package lua

import (
	"errors"
	"fmt"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/stdlib/base"
	"github.com/huism/golua54/internal/stdlib/coroutine"
	dbglib "github.com/huism/golua54/internal/stdlib/debug"
	iolib "github.com/huism/golua54/internal/stdlib/io"
	mathlib "github.com/huism/golua54/internal/stdlib/math"
	oslib "github.com/huism/golua54/internal/stdlib/os"
	pkglib "github.com/huism/golua54/internal/stdlib/package"
	strlib "github.com/huism/golua54/internal/stdlib/string"
	tblib "github.com/huism/golua54/internal/stdlib/table"
	utf8lib "github.com/huism/golua54/internal/stdlib/utf8"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// tableAccess runs op with tbl pushed on the stack, restoring the stack
// afterwards — the stack dance every official table accessor performs:
// lua_getglobal/lua_setglobal/lua_register resolve their table via
// getGtable (lapi.c:662-664) and operate through the stack, and
// lua_setfield takes the table at a pseudo-index. The metamethod-aware
// seams (GetIndexed/SetIndexed — official lua_geti/lua_seti, lapi.c:
// 695-709/877-893) take 1-based frame-relative pseudo-indices resolved
// against L.Ci().Func (runtime/tableapi.go's index convention), so the
// pushed table's pseudo-index is oldTop - Func — correct in any frame
// context, the base sentinel (Func 0) or a native frame alike.
//
// op runs inside protectedCall: the metamethods it may dispatch
// (__index/__newindex) can raise, and a raise leaks frames to the
// protection boundary (the precallC contract — the official longjmp
// never pops them either), so Pcall restores the frame state and the
// classification yields the *Error shape (ADR-0008). That is the Go
// mapping of the official's raise escaping the C accessor to the
// nearest protection boundary.
func (s *State) tableAccess(tbl *table.Table, op func(objIdx int) error) error {
	oldTop := s.L.Top()
	funcIdx := s.L.Ci().Func
	if err := s.L.Push(tbl.Wrap()); err != nil {
		return err
	}
	err := s.protectedCall(func() error { return op(oldTop - funcIdx) })
	if popErr := s.L.SetTop(oldTop); err == nil {
		err = popErr
	}
	return err
}

// globalAccess is tableAccess over the globals table — the getGtable
// target of every official global accessor (lapi.c:662-671/847-852).
func (s *State) globalAccess(op func(objIdx int) error) error {
	return s.tableAccess(s.L.Globals(), op)
}

// Gets reads a global — the official lua_getglobal caliber (lapi.c:
// 666-671 → auxgetstr lapi.c:639-653): a raw fastget hit hands the
// value over directly; a miss consults the __index chain
// (luaV_finishget), so a metatable on _G observes reads of missing
// names exactly like a Lua table read. A missing name without __index
// yields nil, never an error.
//
// The error channel belongs to the metamethod-aware form: __index can
// raise, and the official propagates the raise to the nearest protection
// boundary — here *Error (ADR-0008). A closed state answers
// (Nil(), ErrStateClosed) like every mutating operation: with
// __index dispatch a read can run Lua code, so it joins the mutating
// family rather than API-001's infallible raw queries.
func (s *State) Gets(name string) (Value, error) {
	if s.closed {
		return Nil(), ErrStateClosed
	}
	var v value.Value
	err := s.globalAccess(func(objIdx int) error {
		got, err := s.L.GetIndexed(objIdx, value.Str(name))
		v = got
		return err
	})
	if err != nil {
		return Nil(), err
	}
	return Value{v: v}, nil
}

// Sets writes a global — the official lua_setglobal caliber (lapi.c:
// 847-852 → auxsetstr lapi.c:829-844): a raw fastget hit on an existing
// name overwrites directly (luaV_finishfastset — __newindex NOT
// consulted, the same contract as a Lua assignment to an existing key);
// a miss dispatches __newindex (luaV_finishset). An __newindex raise
// surfaces as *Error.
func (s *State) Sets(name string, v Value) error {
	if s.closed {
		return ErrStateClosed
	}
	return s.globalAccess(func(objIdx int) error {
		return s.L.SetIndexed(objIdx, value.Str(name), v.v)
	})
}

// GoFunc is a host function registered as a Lua function by Register (or
// wrapped as a value by NewFunction). It receives the State view of the
// thread it runs on — the owner for a main-thread call, a coroutine view
// inside a coroutine body, so Yield/Resume/IsYieldable act on the running
// thread — and the call's arguments; its results become the Lua call's
// return values (the official LUA_MULTRET caliber collects all of them),
// and its error becomes a Lua error the script can catch:
//
//   - nil error: success, len(results) return values;
//   - the suspension signal Yield returned inside a coroutine
//     (*runtime.YieldError): return it AS-IS — the runtime's yield
//     machinery classifies it at the Resume boundary (swallowing it would
//     turn the suspension into a normal return);
//   - an error chain carrying a runtime Lua error (including the *Error a
//     nested boundary call returned — its Unwrap exposes the object): the
//     Lua error object propagates as-is, so a table error value survives
//     the round trip untouched;
//   - any other error: the Lua error value Str(err.Error()) — the host's
//     failure is catchable from Lua (pcall/xpcall), mirroring the panic
//     path's "internal error:" conversion (ADR-0008 (b)) so one channel
//     serves both.
//
// A Go panic inside the function never crosses the API: the enclosing
// protection boundary recovers it and converts it to a Lua error carrying
// the panic summary (ADR-0008 (b)), with the traceback snapshot captured
// at the unwind point.
type GoFunc func(s *State, args ...Value) ([]Value, error)

// nativeWrap builds the runtime native for a GoFunc — the seam Register
// and NewFunction share: argument extraction from the call frame (the
// frame-relative count, vararg-friendly), the error-channel mapping (the
// GoFunc contract), and the results push. The closure receives the
// runtime thread L it runs on and hands the GoFunc the State view of THAT
// thread (viewOf), so a function invoked inside a coroutine body sees the
// coroutine's own stack.
func (s *State) nativeWrap(fn GoFunc) *runtime.Function {
	return &runtime.Function{Native: func(L *runtime.State) (int, error) {
		funcIdx := L.Ci().Func
		n := L.GetTop() // the frame-relative argument count (state.go GetTop)
		args := make([]Value, n)
		for i := range args {
			args[i] = Value{v: L.Get(funcIdx + 1 + i)}
		}
		out, err := fn(s.viewOf(L), args...)
		if err != nil {
			// The suspension signal must reach the runtime's yield
			// machinery untouched (Resume's yield branch classifies it):
			// pass it through the error channel — the frame leaks exactly
			// like the official longjmp skips its pop.
			var yieldErr *runtime.YieldError
			if errors.As(err, &yieldErr) {
				return 0, err
			}
			// The official lua_error caliber (lapi.c:1239-1251): the raise
			// goes through luaG_errormsg — the errfunc mechanism (the xpcall
			// handler) runs at the raise site and its single result replaces
			// the object (probe mini2 C-m: the handler receives the raised
			// message). Surfacing the error as a Go failure instead would
			// bypass the handler — the official has no such channel, and a
			// nested boundary's object that already passed the handler is
			// not re-processed here (the raise fires exactly once).
			return 0, L.Raise(nativeErrorValue(err))
		}
		for _, r := range out {
			if err := L.Push(r.v); err != nil {
				return 0, err
			}
		}
		return len(out), nil
	}}
}

// Register registers fn as the global Lua function name — the official
// lua_register caliber (lua.h:380: lua_pushcfunction + lua_setglobal). The
// function takes its arguments from the call (vararg-friendly: a Lua
// caller's extra arguments arrive as trailing args) and returns them
// through its results slice.
//
// The name channel: because registration is a setglobal, debug.traceback
// names the function's frames through the package.loaded scan (the
// official pushglobalfuncname, lauxlib.c:79-100 — probe 2026-12-18: a
// registered C function renders "[C]: in function 'myfunc'"), which needs
// the package library open; without it the official's "?" arm renders
// instead (faithful degradation).
func (s *State) Register(name string, fn GoFunc) error {
	if s.closed {
		return ErrStateClosed
	}
	v := runtime.WrapFunction(s.nativeWrap(fn))
	// The official lua_register = lua_pushcfunction + lua_setglobal
	// (lua.h:380) — the setglobal caliber is auxsetstr: metamethod-aware,
	// so a protected _G observes the registration exactly like a Lua
	// assignment to the same name (a miss fires __newindex; an existing
	// name overwrites raw).
	return s.globalAccess(func(objIdx int) error {
		return s.L.SetIndexed(objIdx, value.Str(name), v)
	})
}

// NewFunction wraps fn as a Lua function value — the official
// lua_pushcfunction caliber (lua.h:377-379: pushcclosure(L, fn, 0)): the
// value can be stored in tables or globals, passed to Lua code, and
// called like any closure (Register is exactly this wrap plus the
// setglobal, lua.h:380). The GoFunc contract is identical to the
// registered form — arguments from the call frame, the error channel, the
// suspension pass-through — and the function receives the State view of
// the thread it runs on.
func (s *State) NewFunction(fn GoFunc) (Value, error) {
	if s.closed {
		return Nil(), ErrStateClosed
	}
	return Value{v: runtime.WrapFunction(s.nativeWrap(fn))}, nil
}

// nativeErrorValue maps a registered function's error return onto the
// runtime's Lua-error object (the GoFunc contract): a Lua error object in
// flight (a *runtime.Error, or the *Error a nested boundary returned —
// Unwrap exposes it) propagates as-is so the object survives; anything
// else becomes the string error value err.Error() (the bare custom-raise
// style — the official's two decoration paths, luaL_where's caller-frame
// prefix and luaG_runerror's Lua-frame decoration, have no Go analogue;
// documented in ADR-0006 R2).
func nativeErrorValue(err error) value.Value {
	var re *runtime.Error
	if errors.As(err, &re) && re != nil {
		return re.Value
	}
	return value.Str(err.Error())
}

// libOpener is one entry of the official loadedlibs table (linit.c:42-52):
// the library's official name and its open seam. The canonical order is
// the official's exactly — base(_G), package, coroutine, table, io, os,
// string, math, utf8, debug. golua54's stdlib packages resolve their
// cross-library slots at call time (the string metatable is read when a
// native runs, not when it is registered), so the official order carries
// no dependency hazard (the harness's string-before-table order is a
// documented test-fixture choice, not a requirement).
type libOpener struct {
	name string
	open func(s *State) (value.Value, error)
}

var openers = []libOpener{
	// "_G" selects the base library — the official LUA_GNAME entry
	// (luaopen_base: the base_funcs surface + the _G/_VERSION globals).
	{"_G", func(s *State) (value.Value, error) {
		if err := base.OpenBase(s.L, s.L.Globals()); err != nil {
			return value.Nil(), err
		}
		return s.L.Globals().Wrap(), nil
	}},
	{"package", func(s *State) (value.Value, error) { return pkglib.NewLib(s.L) }},
	{"coroutine", func(s *State) (value.Value, error) { return coroutine.NewLib(s.L) }},
	{"table", func(s *State) (value.Value, error) { return tblib.NewLib(s.L) }},
	{"io", func(s *State) (value.Value, error) { return iolib.NewLib(s.L) }},
	{"os", func(s *State) (value.Value, error) { return oslib.NewLib(s.L) }},
	{"string", func(s *State) (value.Value, error) { return strlib.NewLib(s.L) }},
	{"math", func(s *State) (value.Value, error) { return mathlib.NewLib(s.L) }},
	{"utf8", func(s *State) (value.Value, error) { return utf8lib.NewLib(s.L) }},
	{"debug", func(s *State) (value.Value, error) { return dbglib.NewLib(s.L) }},
}

// OpenLibs opens the standard libraries — the official luaL_openlibs
// caliber (linit.c:38-46: every loadedlibs entry goes through
// luaL_requiref): with no names it opens the complete official set in
// the official order, registering each as a global; with names it opens
// exactly those (the selective form, ADR-0006) — an unknown name is a
// Go-level error listing the valid ones, checked before anything opens.
//
// The per-library sequence is requiref's (lauxlib.c:996-1013): probe
// the registry _LOADED subtable (luaL_getsubtable creates it on every
// call — the package library need not be open), a truthy entry
// short-circuits the open and the existing table is reused (a second
// OpenLibs call re-sets the globals without re-opening), otherwise
// open and mirror LOADED[modname] = module BEFORE the global write.
// Both writes go through lua_setfield/lua_setglobal — the
// metamethod-aware caliber. (The LOADED probe itself is raw: _LOADED
// is the state's internal table; the official's metamethod-awareness
// there only matters for a host that installs __index on
// package.loaded.) The package library, when opened, aliases the same
// registry table into package.loaded (loadlib.c:747-751), so a subset
// open feeds require and debug.traceback's name scan (pushglobalfuncname
// reads the same registry key) exactly like the official.
func (s *State) OpenLibs(names ...string) error {
	if s.closed {
		return ErrStateClosed
	}
	if len(names) > 0 {
		for _, name := range names {
			if !knownLibName(name) {
				return fmt.Errorf("lua: unknown library %q (valid: %s)", name, libNameList())
			}
		}
	}
	loaded := pkglib.LoadedTable(s.L)
	for _, op := range openers {
		if len(names) > 0 && !containsName(names, op.name) {
			continue
		}
		// SEC-003: the capability surface — a disabled library never
		// opens for real. An explicit open request for it is a host
		// error (the host asked by name); a full open installs the stub
		// table (every field access raises the registered message).
		trimmed := s.L.TrimLib(op.name)
		if trimmed && len(names) > 0 {
			return fmt.Errorf("lua: library %q is disabled by the capability policy", op.name)
		}
		if trimmed && op.name == "package" {
			// require is the package library's global-owned surface (the
			// official registers it on _G, loadlib.c:752-754) — the
			// disabled library takes it down with the registered raising
			// stub too, so the trim message fires on require as well as
			// on the package global (trim name stays library-qualified).
			reqStub := runtime.TrimmedFuncValue("package", "require")
			if err := s.globalAccess(func(objIdx int) error {
				return s.L.SetIndexed(objIdx, value.Str("require"), reqStub)
			}); err != nil {
				return fmt.Errorf("lua: set require: %w", err)
			}
		}
		lib := loaded.Get(value.Str(op.name)) // requiref's LOADED probe
		if !lib.IsTrue() {
			var opened value.Value
			if trimmed {
				stub, err := s.disabledLibStub(op.name)
				if err != nil {
					return err
				}
				opened = stub
			} else {
				var err error
				opened, err = op.open(s)
				if err != nil {
					return fmt.Errorf("lua: open %s library: %w", op.name, err)
				}
			}
			lib = opened
			if err := s.tableAccess(loaded, func(objIdx int) error {
				return s.L.SetIndexed(objIdx, value.Str(op.name), lib)
			}); err != nil {
				return fmt.Errorf("lua: loaded %s: %w", op.name, err)
			}
		}
		if err := s.globalAccess(func(objIdx int) error {
			return s.L.SetIndexed(objIdx, value.Str(op.name), lib)
		}); err != nil {
			return fmt.Errorf("lua: set %s library: %w", op.name, err)
		}
	}
	return nil
}

// OpenBaseLibs opens only the base library — the minimal embedder form:
// the official luaopen_base surface (print, type, error, pcall/xpcall,
// select, rawget/rawset, _G, _VERSION — lbaselib.c's base_funcs) without
// the other nine libraries. It is exactly the official requiref("_G")
// sequence (OpenLibs("_G")): the base functions are written into _G,
// LOADED["_G"] mirrors the global table (feeding debug.traceback's name
// scan for base functions — the official golden "[C]: in function
// 'error'"), and the _G global goes through the setglobal caliber.
// Scripts needing string/table/math/etc. must OpenLibs (the selective
// form) for them.
func (s *State) OpenBaseLibs() error {
	return s.OpenLibs("_G")
}

// disabledLibStub builds the stub table for a capability-disabled library
// (SEC-003): an empty table whose METATABLE __index raises the registered
// "capability disabled: <lib>" message — the official dispatch caliber (the
// metamethod lives on the metatable, luaV_finishget's getmeta path). The
// table shape mirrors the official: calling the stub itself stays the
// official's "attempt to call a table value", pairs() sees nothing, and
// every field access raises.
func (s *State) disabledLibStub(name string) (value.Value, error) {
	tbl := table.New()
	mt := table.New()
	if err := mt.Set(value.Str("__index"), runtime.TrimmedLibValue(name)); err != nil {
		return value.Nil(), err
	}
	tbl.SetMetatable(mt)
	return tbl.Wrap(), nil
}

func knownLibName(name string) bool { return containsName(allLibNames, name) }

// trimmableLibName is the DisabledFuncs lib part's valid set (SEC-003):
// the libraries whose functions carry trim enforcement (the constructors
// consult the policy at table build) plus "_G" for the base FS entries
// (loadfile/dofile gate at call time). Core libraries are not trimmable
// and their names are rejected at the option surface rather than
// installing an inert entry.
func trimmableLibName(name string) bool {
	switch name {
	case "io", "os", "debug", "package", "_G":
		return true
	}
	return false
}

func containsName(names []string, name string) bool {
	for _, n := range names {
		if n == name {
			return true
		}
	}
	return false
}

var allLibNames = func() []string {
	names := make([]string, 0, len(openers))
	for _, op := range openers {
		names = append(names, op.name)
	}
	return names
}()

func libNameList() string {
	out := ""
	for i, n := range allLibNames {
		if i > 0 {
			out += ", "
		}
		out += n
	}
	return out
}
