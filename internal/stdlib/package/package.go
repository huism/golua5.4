// Package pkglib mirrors the official package library (loadlib.c): the
// require global, the package table (loadlib/searchpath/preload/cpath/path/
// searchers/loaded/config) and the searcher chain. It is the STD-006 consumer
// of the chunk-loading mechanism (internal/loader).
//
// The C-extension boundary (KI-001 / ADR-0010) is honored throughout: golua54
// is pure Go (CGO_ENABLED=0) and loads no native shared objects, so every path
// that the official routes through dlopen/LoadLibrary — package.loadlib and the
// C searchers (searcher_C, searcher_Croot) when a candidate file is found —
// reports the explicit registered boundary message and never fakes success or
// simulates a handle (CLAUDE.md §1/§6). The Lua searcher (searcher_Lua) and
// the preload searcher are fully functional.
//
// Upvalue note: the official gives every searcher and require the package table
// as C-closure upvalue 1 (loadlib.c:714/753) and reads package.path/cpath/
// searchers through it (findfile/findloader). golua54 captures the package
// table in the native's Go closure instead — observationally identical (the
// searchers read the same live table fields; probe p16's custom searcher and
// p02's preload both flow through it), and the math library's RanState capture
// is the precedent.
//
// funcname note: the official derives argument-error names through
// funcnamefromcode + pushglobalfuncname (ldebug.c). require is a GLOBAL, so
// pushglobalfuncname finds it by identity and the name is always "require"
// (even through a local alias — probe p24). loadlib/searchpath are package
// FIELDS: pushglobalfuncname fails, and the official falls back to the bare
// registered name when a Lua caller frame is present ("loadlib", probe p24
// case 1) or "package.<name>" when the caller is C/absent ("package.loadlib",
// probe p24 cases 2-3). golua54 mirrors that with pkgFuncName; the full
// funcnamefromcode machinery is Phase 10.
package pkglib

import (
	"fmt"
	"os"
	"strings"

	"github.com/huism/golua54/internal/loader"
	"github.com/huism/golua54/internal/platform"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// Official constants (luaconf.h / loadlib.c / lauxlib.h / lualib.h).
// The platform-dependent path constants (LUA_DIRSEP / LUA_PATH_DEFAULT /
// LUA_CPATH_DEFAULT — the official splits them on _WIN32) live in
// internal/platform (lua_paths_windows.go / lua_paths_other.go, ADR-0009
// discipline; KI-054) — aliased here so the library body keeps the
// official-name localities and a branch-free common path.
const (
	pathSep  = ";" // LUA_PATH_SEP
	pathMark = "?" // LUA_PATH_MARK
	execDir  = "!" // LUA_EXEC_DIR
	igMark   = "-" // LUA_IGMARK

	dirSep       = platform.LuaDirSep       // LUA_DIRSEP (platform/lua_paths_*.go)
	pathDefault  = platform.LuaPathDefault  // LUA_PATH_DEFAULT
	cpathDefault = platform.LuaCpathDefault // LUA_CPATH_DEFAULT

	pathVar  = "LUA_PATH"  // LUA_PATH_VAR (loadlib.c:264)
	cpathVar = "LUA_CPATH" // LUA_CPATH_VAR (loadlib.c:268)
	verSuff  = "_5_4"      // LUA_VERSUFFIX (lualib.h:15)

	loadedKey  = "_LOADED"  // LUA_LOADED_TABLE (lauxlib.h:31)
	preloadKey = "_PRELOAD" // LUA_PRELOAD_TABLE (lauxlib.h:35)
	clibsKey   = "_CLIBS"   // CLIBS (loadlib.c:53)

	// cBoundaryMsg is the KI-001 / ADR-0010 registered boundary message: the
	// official would dlopen/LoadLibrary here; golua54 reports this instead of
	// faking success (docs/compatibility/package.md).
	cBoundaryMsg = "C extension loading is not supported in pure-Go golua54"
)

// NewLib is the luaopen_package mirror (loadlib.c:735-757): build the package
// table (loadlib, searchpath, the searcher chain, path/cpath via setpath,
// config, loaded/preload from the registry), create the registry _CLIBS table,
// and register require on the global table (the official luaL_setfuncs on
// lua_pushglobaltable). It returns the package table; the caller (the harness /
// Phase 8 stdlib loader) binds it to the global name "package".
//
// L must already have its registry built (runtime.NewState does) and its global
// table installed (the harness adopts registry[LUA_RIDX_GLOBALS] as the program
// _ENV) — require is registered on that global table, exactly as the official
// registers it on the global table reached through the registry.
//
// The return is the wrapped package-table value (the same shape every other
// stdlib NewLib uses — coroutine/string/table/math/utf8), so the caller binds
// it directly with env.Set.
func NewLib(L *runtime.State) (value.Value, error) {
	// createclibstable (loadlib.c:726-732): the registry _CLIBS table. golua54
	// loads no C libraries (KI-001), so it stays empty and the official's __gc
	// finalizer (gctm -> lsys_unloadlib) has nothing to unload; the table is
	// created for structural fidelity (something reading registry._CLIBS sees a
	// table, not nil).
	getSubtable(L, clibsKey)

	pkg := table.New()

	// pk_funcs (loadlib.c:682-692) registration order: loadlib, searchpath
	// (the two real functions); preload/cpath/path/searchers/loaded are the
	// official's NULL placeholders, filled below.
	setFuncTrimmed(pkg, L, "loadlib", makeLoadlib())
	setFuncTrimmed(pkg, L, "searchpath", makeSearchpath())

	// createsearcherstable (loadlib.c:701-719): the four predefined searchers
	// in order (preload, Lua, C, Croot), each capturing the package table.
	createSearcherTable(L, pkg)

	// setpath (loadlib.c:740-741 + the setprogdir call at the setpath tail):
	// package.path / package.cpath from the versioned-then-unversioned
	// environment variable, else the default, with the ";;"
	// default-insertion rule; the resolved value passes through
	// platform.ExpandExecDir (the official's per-branch LUA_EXEC_DIR
	// expansion — loadlib.c setprogdir) before storing.
	if err := setPath(L, pkg, "path", pathVar, pathDefault); err != nil {
		return value.Nil(), err
	}
	if err := setPath(L, pkg, "cpath", cpathVar, cpathDefault); err != nil {
		return value.Nil(), err
	}

	// config (loadlib.c:743-745): LUA_DIRSEP "\n" LUA_PATH_SEP "\n"
	// LUA_PATH_MARK "\n" LUA_EXEC_DIR "\n" LUA_IGMARK "\n" — LUA_DIRSEP is
	// the platform-dependent constant (lua_paths_windows.go / lua_paths_other.go).
	config := dirSep + "\n" + pathSep + "\n" + pathMark + "\n" + execDir + "\n" + igMark + "\n"
	if err := pkg.Set(L.NewString("config"), L.NewString(config)); err != nil {
		return value.Nil(), err
	}

	// loaded / preload (loadlib.c:747-751): the registry _LOADED / _PRELOAD
	// subtables, exposed as package fields.
	if err := pkg.Set(L.NewString("loaded"), getSubtable(L, loadedKey).Wrap()); err != nil {
		return value.Nil(), err
	}
	if err := pkg.Set(L.NewString("preload"), getSubtable(L, preloadKey).Wrap()); err != nil {
		return value.Nil(), err
	}

	// require (loadlib.c:752-754): registered on the GLOBAL table with the
	// package table as its (Go-captured) upvalue.
	globals := L.Globals()
	if globals == nil {
		return value.Nil(), fmt.Errorf("package: no global table installed (call runtime.State.SetGlobals or use NewState's registry slot)")
	}
	requireVal := runtime.WrapFunction(&runtime.Function{Native: makeRequire(pkg)})
	if L.TrimFunc("package", "require") {
		requireVal = runtime.TrimmedFuncValue("package", "require")
	}
	if err := globals.Set(L.NewString("require"), requireVal); err != nil {
		return value.Nil(), err
	}
	return pkg.Wrap(), nil
}

// ---- ll_require (loadlib.c:648-675) ----

// makeRequire builds the require native. The official's stack dance (LOADED at
// index 2, lua_rotate/lua_copy) resolves to a simple sequence in golua54, which
// holds the loader and loader data in Go variables:
//
//   - LOADED[name] truthy -> return it (already loaded);
//   - findloader -> (loader, loaderData);
//   - result = loader(name, loaderData);
//   - LOADED[name] = result if result is non-nil;
//   - if LOADED[name] is still nil -> LOADED[name] = true and the returned
//     module value becomes true (the official's lua_getfield + lua_copy resolve
//     to: the returned value is LOADED[name] after the default-true fill — so a
//     loader that returns nil but set package.loaded[name]=V yields V, probe
//     p03's false/true shapes);
//   - return (moduleValue, loaderData).
func makeRequire(pkg *table.Table) runtime.NativeFunc {
	return func(L *runtime.State) (int, error) {
		// luaL_checkstring(L, 1): require is a GLOBAL, so the error name is the
		// literal "require" (pushglobalfuncname finds it by identity).
		name, err := checkString(L, 1, "require")
		if err != nil {
			return 0, err
		}
		nameKey := L.NewString(name)
		loaded := getSubtable(L, loadedKey)
		// LOADED[name]: truthy -> already loaded, return it.
		if lv := loaded.Get(nameKey); lv.IsTrue() {
			return 1, L.Push(lv)
		}
		// findloader(L, name) -> loader function + loader data.
		loaderFn, loaderData, err := findLoader(L, pkg, name)
		if err != nil {
			return 0, err
		}
		// lua_call(L, 2, 1): run loader(name, loaderData). The official lua_call
		// (lapi.c:1020) is luaD_callnoyield, so the loader runs non-yieldable
		// (TD-002/ADR-0005: native->Lua callbacks default to CallNoYield; a yield
		// inside a module loader raises the official boundary error).
		funcIdx := L.Top()
		if err := L.Push(loaderFn); err != nil {
			return 0, err
		}
		if err := L.Push(nameKey); err != nil { // name is 1st argument
			return 0, err
		}
		if err := L.Push(loaderData); err != nil { // loader data is 2nd argument
			return 0, err
		}
		if err := L.CallNoYield(funcIdx, 1); err != nil {
			return 0, err // a loader Lua error propagates (no protection here)
		}
		result := L.Get(funcIdx)
		if err := L.SetTop(funcIdx); err != nil { // pop the result while deciding
			return 0, err
		}
		// LOADED[name] = result when the loader returned a non-nil value.
		if !result.IsNil() {
			if err := loaded.Set(nameKey, result); err != nil {
				return 0, err
			}
		}
		// The returned module value is LOADED[name] after the default-true fill
		// (the official's lua_getfield(L,2,name) + lua_copy(-1,-2) + setfield).
		final := loaded.Get(nameKey)
		if final.IsNil() {
			final = value.Bool(true)
			if err := loaded.Set(nameKey, final); err != nil {
				return 0, err
			}
		}
		// lua_rotate(L, -2, 1); return 2: (module result, loader data).
		return 2, L.PushMany([]value.Value{final, loaderData})
	}
}

// findLoader mirrors findloader (loadlib.c:615-645): walk package.searchers in
// order, calling each with the module name (2 results). A function first result
// is the loader (returned with its loader data); a string first result is an
// error message appended to the accumulated "\n\t"-prefixed buffer; anything
// else contributes nothing. Exhausting the searchers raises the official
// "module '<name>' not found:<messages>" (the trailing "\n\t" of the last
// iteration is removed by luaL_buffsub before the message is built).
func findLoader(L *runtime.State, pkg *table.Table, name string) (value.Value, value.Value, error) {
	searchersV := pkg.Get(L.NewString("searchers"))
	searchers, ok := table.AsTable(searchersV)
	if !ok {
		return value.Nil(), value.Nil(), libError(L, "'package.searchers' must be a table")
	}
	var msg strings.Builder
	nameKey := L.NewString(name)
	for i := 1; ; i++ {
		msg.WriteString("\n\t")
		sv := searchers.Get(value.Int(int64(i))) // lua_rawgeti(L, 3, i)
		if sv.IsNil() {
			// No more searchers: drop the trailing "\n\t" and raise.
			m := msg.String()
			m = m[:len(m)-2] // luaL_buffsub(&msg, 2)
			return value.Nil(), value.Nil(), libError(L, "module '%s' not found:%s", name, m)
		}
		// lua_call(L, 1, 2): run the searcher; moveResults nil-pads to 2. The
		// official lua_call is luaD_callnoyield, so the searcher runs
		// non-yieldable (TD-002/ADR-0005: a yield inside a searcher raises the
		// official boundary error).
		funcIdx := L.Top()
		if err := L.Push(sv); err != nil {
			return value.Nil(), value.Nil(), err
		}
		if err := L.Push(nameKey); err != nil {
			return value.Nil(), value.Nil(), err
		}
		if err := L.CallNoYield(funcIdx, 2); err != nil {
			return value.Nil(), value.Nil(), err // a searcher Lua error propagates
		}
		r0 := L.Get(funcIdx)     // loader function or error message
		r1 := L.Get(funcIdx + 1) // loader data (or nil)
		if r0.Kind() == value.KindFunction {
			// Module loader found. The official leaves [loader, loaderdata] on
			// the stack for ll_require to rotate (loadlib.c:632); golua54 passes
			// them as Go values, so pop both results here to keep the stack
			// balanced — ll_require pushes them back as the loader call's
			// arguments.
			if err := L.SetTop(funcIdx); err != nil {
				return value.Nil(), value.Nil(), err
			}
			return r0, r1, nil
		}
		if err := L.SetTop(funcIdx); err != nil { // pop both results
			return value.Nil(), value.Nil(), err
		}
		if r0.IsString() {
			msg.WriteString(r0.Str()) // luaL_addvalue(&msg)
		} else if r0.IsNumber() {
			// lua_isstring accepts numbers via cvt2str (lapi.c:316-319):
			// the official converts the number in place and appends its
			// string form (loadlib.c:636-638, luaL_addvalue ->
			// lua_tolstring). Review C1, 2026-12-20.
			msg.WriteString(value.NumberToString(r0))
		} else {
			// No error message: drop the "\n\t" this iteration added.
			m := msg.String()
			msg.Reset()
			msg.WriteString(m[:len(m)-2])
		}
	}
}

// ---- searchers (loadlib.c:536-612) ----

// createSearcherTable mirrors createsearcherstable (loadlib.c:701-719): a table
// of the four predefined searchers in the official order (preload, Lua, C,
// Croot). Each is a native closure capturing the package table (the official's
// C-closure upvalue 1). The State parameter is the GC-010 charge channel for
// the "searchers" field key (the official lua_setfield bills on intern miss).
func createSearcherTable(L *runtime.State, pkg *table.Table) {
	searchers := table.New()
	fns := []runtime.NativeFunc{
		makeSearcherPreload(),
		makeSearcherLua(pkg),
		makeSearcherC(pkg),
		makeSearcherCroot(pkg),
	}
	for i, fn := range fns {
		setFuncRaw(searchers, int64(i+1), runtime.WrapFunction(&runtime.Function{Native: fn}))
	}
	_ = pkg.Set(L.NewString("searchers"), searchers.Wrap())
}

// makeSearcherPreload mirrors searcher_preload (loadlib.c:601-612): the
// registry _PRELOAD[name] entry is the loader; its loader data is the literal
// ":preload:". A missing entry yields the "no field package.preload['<name>']"
// message (one result). It reads the registry subtable directly and never
// touches the package table — the official gives it the package upvalue for
// closure-shape uniformity (loadlib.c:714) but does not read it, so golua54
// does not capture it.
func makeSearcherPreload() runtime.NativeFunc {
	return func(L *runtime.State) (int, error) {
		name, err := checkString(L, 1, "?") // unnamed C function convention
		if err != nil {
			return 0, err
		}
		loaderFn := getSubtable(L, preloadKey).Get(L.NewString(name))
		if loaderFn.IsNil() {
			return 1, L.Push(L.NewString(fmt.Sprintf("no field package.preload['%s']", name)))
		}
		return 2, L.PushMany([]value.Value{loaderFn, L.NewString(":preload:")})
	}
}

// makeSearcherLua mirrors searcher_Lua (loadlib.c:536-542): find the module
// file on package.path (submodule '.' -> LUA_LSUBSEP), load it with the chunk
// loader, and return (chunk, filename). A file that is not found yields the
// searchpath "no file ..." message; a file that fails to load raises checkload's
// "error loading module ..." error.
func makeSearcherLua(pkg *table.Table) runtime.NativeFunc {
	return func(L *runtime.State) (int, error) {
		name, err := checkString(L, 1, "?")
		if err != nil {
			return 0, err
		}
		pathStr, ok := tolstring(pkg.Get(L.NewString("path")))
		if !ok {
			// findfile's non-string arm (loadlib.c:519-520).
			return 0, libError(L, "'package.%s' must be a string", "path")
		}
		filename, notFound := searchpath(name, pathStr, ".", dirSep)
		if filename == "" {
			return 1, L.Push(L.NewString(notFound)) // module not found in this path
		}
		// SEC-003 path jail: require's resolved module file must sit
		// inside a root (the module resolution surface itself is
		// governed by the package-library trims — registered).
		if err := L.CheckPath(filename); err != nil {
			return 0, err
		}
		// luaL_loadfile(L, filename): the chunk loader binds the global env.
		fn, errObj, lerr := loader.LoadFile(L, filename, loader.ModeNil, L.Globals().Wrap())
		if lerr != nil {
			return 0, lerr
		}
		if fn.IsNil() {
			// checkload's failure arm (loadlib.c:531-532): luaL_error with the
			// load error message (lua_tostring of the error object on top).
			return 0, libError(L, "error loading module '%s' from file '%s':\n\t%s",
				name, filename, errString(errObj))
		}
		return 2, L.PushMany([]value.Value{fn, L.NewString(filename)})
	}
}

// makeSearcherC mirrors searcher_C (loadlib.c:571-576) up to the KI-001
// boundary: find the module file on package.cpath; a file that is not found
// yields the searchpath message, but a file that IS found routes the official
// through loadfunc -> lookforfunc -> lsys_load (dlopen), which golua54 cannot
// perform. It reports the boundary through checkload's error shape rather than
// faking a handle.
func makeSearcherC(pkg *table.Table) runtime.NativeFunc {
	return func(L *runtime.State) (int, error) {
		name, err := checkString(L, 1, "?")
		if err != nil {
			return 0, err
		}
		cpathStr, ok := tolstring(pkg.Get(L.NewString("cpath")))
		if !ok {
			return 0, libError(L, "'package.%s' must be a string", "cpath")
		}
		filename, notFound := searchpath(name, cpathStr, ".", dirSep)
		if filename == "" {
			return 1, L.Push(L.NewString(notFound)) // not found in this path
		}
		// KI-001 boundary: the file exists but C loading is not supported.
		return 0, libError(L, "error loading module '%s' from file '%s':\n\t%s",
			name, filename, cBoundaryMsg)
	}
}

// makeSearcherCroot mirrors searcher_Croot (loadlib.c:579-598): a module name
// with no '.' is a root (zero results — findloader contributes no message); a
// dotted name searches the root part (before the first '.') on package.cpath.
// A root that is not found yields the searchpath message; a root that IS found
// hits the KI-001 boundary (the official would loadfunc the C library).
func makeSearcherCroot(pkg *table.Table) runtime.NativeFunc {
	return func(L *runtime.State) (int, error) {
		name, err := checkString(L, 1, "?")
		if err != nil {
			return 0, err
		}
		root, _, hasDot := strings.Cut(name, ".")
		if !hasDot {
			return 0, nil // is root: no loader, no message
		}
		cpathStr, ok := tolstring(pkg.Get(L.NewString("cpath")))
		if !ok {
			return 0, libError(L, "'package.%s' must be a string", "cpath")
		}
		filename, notFound := searchpath(root, cpathStr, ".", dirSep)
		if filename == "" {
			return 1, L.Push(L.NewString(notFound)) // root not found
		}
		// KI-001 boundary: the root file exists but C loading is not supported.
		// (The official distinguishes ERRFUNC -> "no module ... in file ..." from
		// a real load error; both are unreachable without a C loader.)
		return 0, libError(L, "error loading module '%s' from file '%s':\n\t%s",
			name, filename, cBoundaryMsg)
	}
}

// ---- ll_loadlib / ll_searchpath (loadlib.c:402-510) ----

// makeLoadlib mirrors ll_loadlib (loadlib.c:402-414). The official
// lookforfunc -> lsys_load (dlopen/LoadLibrary) cannot run in pure Go (KI-001 /
// ADR-0010): every call reports the boundary. The argument checks still run
// first (a non-string path/init is the official type error), and the failure
// shape is the official's three results: fail (nil), message, where ("absent"
// — the no-DL fallback's LIB_FAIL, loadlib.c:225, CONF-001 caliber fix
// 2026-12-19; golua54 never reaches the "init" arm).
func makeLoadlib() runtime.NativeFunc {
	return func(L *runtime.State) (int, error) {
		fname := pkgFuncName(L, "loadlib")
		if _, err := checkString(L, 1, fname); err != nil {
			return 0, err
		}
		if _, err := checkString(L, 2, fname); err != nil {
			return 0, err
		}
		// KI-001 boundary: lookforfunc -> lsys_load would dlopen here.
		// Caliber (CONF-001, 2026-12-19): golua54 mirrors the official NO-DL
		// fallback branch (loadlib.c:218-232) — LIB_FAIL "absent" (line 225),
		// lsys_load stub pushing DLMSG — with the registered boundary message
		// in place of DLMSG. The DL-enabled arm's token "open" (loadlib.c:55)
		// describes a failed dlopen attempt; golua54 never attempts (loading
		// is categorically disabled), and the official suite's own loadlib
		// probe (attrib.lua:269-272) defines "absent" as the canonical
		// loadlib-unavailable signal. The ll_loadlib three-result shape
		// (loadlib.c:402-410) is unchanged.
		return 3, L.PushMany([]value.Value{
			value.Nil(),               // luaL_pushfail
			L.NewString(cBoundaryMsg), // the registered boundary message (DLMSG's stand-in)
			L.NewString("absent"),     // LIB_FAIL (loadlib.c:225): the no-DL fallback arm
		})
	}
}

// makeSearchpath mirrors ll_searchpath (loadlib.c:499-510): search path for
// name with the optional separator and directory separator; a hit returns the
// filename, a miss returns (nil, "no file ..." message). Checks run
// sequentially (Go left-to-right); the official's single-expression checks
// evaluate right-to-left under gcc x86-64, so a zero-argument call reports
// #2 officially vs #1 here (KI-052).
func makeSearchpath() runtime.NativeFunc {
	return func(L *runtime.State) (int, error) {
		fname := pkgFuncName(L, "searchpath")
		name, err := checkString(L, 1, fname)
		if err != nil {
			return 0, err
		}
		path, err := checkString(L, 2, fname)
		if err != nil {
			return 0, err
		}
		sep, err := optString(L, 3, ".", fname) // luaL_optstring(L, 3, ".")
		if err != nil {
			return 0, err
		}
		dsep, err := optString(L, 4, dirSep, fname) // luaL_optstring(L, 4, LUA_DIRSEP)
		if err != nil {
			return 0, err
		}
		filename, notFound := searchpath(name, path, sep, dsep)
		if filename != "" {
			return 1, L.Push(L.NewString(filename))
		}
		return 2, L.PushMany([]value.Value{value.Nil(), L.NewString(notFound)})
	}
}

// ---- setpath / noenv / registry helpers (loadlib.c:276-347) ----

// setPath mirrors setpath (loadlib.c:288-318): resolve package[fieldname] from
// the versioned environment variable (LUA_PATH_5_4), then the unversioned one
// (LUA_PATH), else the default; the registry "LUA_NOENV" boolean suppresses the
// environment entirely. A ";;" in the chosen path splices the default in at
// that point (the official's luaL_Buffer prefix/default/suffix construction).
// The resolved value then passes through platform.ExpandExecDir — the
// official's setprogdir call at the setpath tail (the Windows arm expands
// LUA_EXEC_DIR with the executable's directory; the other branches are the
// no-op stub) — before lua_setfield stores it.
func setPath(L *runtime.State, pkg *table.Table, fieldname, envname, dft string) error {
	nver := envname + verSuff
	path, found := os.LookupEnv(nver) // try the versioned name first
	if !found {
		path, found = os.LookupEnv(envname) // then the unversioned name
	}
	var result string
	switch {
	case !found || noenv(L):
		result = dft
	default:
		if idx := strings.Index(path, pathSep+pathSep); idx < 0 {
			result = path // nothing to change
		} else {
			// ";;": insert the default path in its place.
			var b strings.Builder
			if idx > 0 { // a prefix before ";;"?
				b.WriteString(path[:idx])
				b.WriteString(pathSep)
			}
			b.WriteString(dft)
			if idx < len(path)-2 { // a suffix after ";;"?
				b.WriteString(pathSep)
				b.WriteString(path[idx+2:])
			}
			result = b.String()
		}
	}
	// setprogdir (loadlib.c setpath tail → platform.ExpandExecDir): the
	// official expands LUA_EXEC_DIR in the resolved value before storing —
	// environment-supplied values too, not just the defaults.
	result, err := platform.ExpandExecDir(result)
	if err != nil {
		return err
	}
	_ = pkg.Set(L.NewString(fieldname), L.NewString(result))
	return nil
}

// noenv mirrors noenv (loadlib.c:276-282): the registry "LUA_NOENV" boolean.
func noenv(L *runtime.State) bool {
	reg := L.Registry()
	if reg == nil {
		return false
	}
	return reg.Get(L.NewString("LUA_NOENV")).IsTrue()
}

// getSubtable mirrors luaL_getsubtable (lauxlib.c): registry[key], creating and
// storing a fresh table when the slot is absent or not a table.
func getSubtable(L *runtime.State, key string) *table.Table {
	reg := L.Registry()
	if t, ok := table.AsTable(reg.Get(L.NewString(key))); ok {
		return t // table already there (luaL_getsubtable's first arm)
	}
	t := table.New()
	_ = reg.Set(L.NewString(key), t.Wrap())
	return t
}

// LoadedTable returns the registry _LOADED subtable, creating it when
// absent — the luaL_getsubtable acquisition luaL_requiref performs on
// every call (lauxlib.c:998), including when the package library itself
// is not open. The public OpenLibs (API-002) mirrors its LOADED half
// through this seam: a subset open feeds debug.traceback's name scan
// (pushglobalfuncname reads the same registry key, lauxlib.c:79-98),
// and a later package-library open aliases the same table into
// package.loaded (loadlib.c:747-751) — the official shares one _LOADED
// between requiref and luaopen_package, so require short-circuits on
// libraries an earlier subset open already loaded.
func LoadedTable(L *runtime.State) *table.Table { return getSubtable(L, loadedKey) }

// ---- searchpath core (loadlib.c:425-496) ----

// searchpath mirrors searchpath (loadlib.c:472-496): replace the submodule
// separator in name when present, splice name into every '?' mark of path, then
// walk the ';' separated candidates (getnextfilename — golua54's strings.Split
// produces the same entries, empty ones included) and return the first that is
// readable. A miss returns the pusherrornotfound message (loadlib.c:462-469).
//
// The return pair is (filename, notFoundMessage); filename == "" means not
// found. Unlike the official (which pushes the resolved path then the message
// onto the stack), golua54 returns the strings directly — the intermediate path
// is never stack-visible.
func searchpath(name, path, sep, dirsep string) (string, string) {
	// "separator is non-empty and appears in name?" -> replace it by dirsep.
	if len(sep) > 0 && strings.Contains(name, sep) {
		name = strings.ReplaceAll(name, sep, dirsep)
	}
	// addgsub(path, LUA_PATH_MARK, name): splice name into every '?' mark.
	pathname := strings.ReplaceAll(path, pathMark, name)
	for candidate := range strings.SplitSeq(pathname, pathSep) {
		if readable(candidate) {
			return candidate, ""
		}
	}
	return "", pushErrorNotFound(pathname)
}

// pushErrorNotFound mirrors pusherrornotfound (loadlib.c:462-469):
// "no file '" + gsub(path, ";", "'\n\tno file '") + "'".
func pushErrorNotFound(pathname string) string {
	return "no file '" + strings.ReplaceAll(pathname, pathSep, "'\n\tno file '") + "'"
}

// readable mirrors readable (loadlib.c:425-430): the file opens for reading.
// (The official fopen(dir, "r") succeeds on Linux for a directory; os.Open
// matches, so a directory candidate is "readable" here exactly as there.)
func readable(filename string) bool {
	f, err := os.Open(filename)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

// ---- lauxlib.c mirrors (error construction + argument checks) ----

// libError mirrors luaL_error (lauxlib.c:235-243): the luaL_where(L, 1)
// "src:line: " prefix from the immediate caller frame plus the message, raised
// as the Lua error value (lua_error -> luaG_errormsg, lapi.c:1248). A C or
// absent caller frame yields the bare message.
func libError(L *runtime.State, format string, args ...any) error {
	msg := fmt.Sprintf(format, args...)
	return L.Raise(L.NewString(L.Where(1) + msg))
}

// pkgFuncName is the NULL-arm name fallback for a package FIELD function
// (loadlib/searchpath — argError consults the STD-007 resolver first): the
// bare registered name when a present-but-unnamed Lua caller frame remains
// (the funcnamefromcode chain failed — the KI-028(6) residual topology), else
// "package." prefixed (the pushglobalfuncname-scan shape the official
// produces for single-registration fields; probe p24). require is a global
// and uses the literal "require" instead (pushglobalfuncname finds it).
func pkgFuncName(L *runtime.State, registered string) string {
	if L.Where(1) != "" {
		return registered
	}
	return "package." + registered
}

// argError mirrors luaL_argerror (lauxlib.c:176-191) with the full name
// channel: the STD-007 seam (L.ArgName) for the method arm (arg-- /
// "on bad self"); the NULL arm uses fname verbatim (the caller resolves
// it: literal for require, pkgFuncName for the package fields).
func argError(L *runtime.State, arg int, fname, extra string) error {
	name, kind := L.ArgName()
	if kind == "method" {
		arg-- // "do not count 'self'" (lauxlib.c:182)
		if arg == 0 {
			return libError(L, "calling '%s' on bad self (%s)", name, extra)
		}
	}
	if name == "" {
		name = fname
	}
	return libError(L, "bad argument #%d to '%s' (%s)", arg, name, extra)
}

// typeError mirrors luaL_typeerror (lauxlib.c:194-205): the "%s expected, got
// %s" body inside the argerror shape; a missing argument reads "no value".
func typeError(L *runtime.State, arg int, fname, want, got string) error {
	return argError(L, arg, fname, want+" expected, got "+got)
}

// stackArg reads argument #arg (1-based, frame-relative), reporting whether it
// exists (a missing argument is the official LUA_TNONE, rendered "no value").
func stackArg(L *runtime.State, arg int) (value.Value, bool) {
	if arg > L.GetTop() {
		return value.Nil(), false
	}
	return L.Get(L.Ci().Func + arg), true
}

// checkString mirrors luaL_checkstring (lauxlib.c:405-408 -> lua_tolstring +
// tag_error LUA_TSTRING): strings pass; numbers convert through
// value.NumberToString and replace the stack slot (the official lua_tolstring
// pollutes the number into a string — ported for fidelity); anything else is
// "string expected, got X".
func checkString(L *runtime.State, arg int, fname string) (string, error) {
	v, ok := stackArg(L, arg)
	if !ok {
		return "", typeError(L, arg, fname, "string", "no value")
	}
	switch v.Kind() {
	case value.KindString:
		return v.Str(), nil
	case value.KindInt, value.KindFloat:
		s := value.NumberToString(v)
		L.Set(L.Ci().Func+arg, L.NewString(s)) // lua_tolstring slot replacement
		return s, nil
	default:
		// The official tag_error -> luaL_typeerror channel is __name-aware
		// (lauxlib.c:194-205; CONF-001/B2).
		return "", typeError(L, arg, fname, "string", runtime.TypeArgName(L, v))
	}
}

// optString mirrors luaL_optlstring (lauxlib.c:412-420): a missing or nil
// argument takes the default; otherwise checkString.
func optString(L *runtime.State, arg int, def, fname string) (string, error) {
	v, ok := stackArg(L, arg)
	if !ok || v.IsNil() {
		return def, nil
	}
	return checkString(L, arg, fname)
}

// tolstring mirrors lua_tolstring's string/number conversion (luaO_tostring,
// lobject.c): strings verbatim, numbers via value.NumberToString, anything
// else ok=false. The official lua_tostring returns NULL for non-string/number
// (findfile turns that into "'package.%s' must be a string"); unlike the
// checkString path it does NOT write the conversion back (findfile reads a
// stack copy, leaving the table field untouched).
func tolstring(v value.Value) (string, bool) {
	switch v.Kind() {
	case value.KindString:
		return v.Str(), true
	case value.KindInt, value.KindFloat:
		return value.NumberToString(v), true
	}
	return "", false
}

// errString renders a load error object for checkload's message (the official
// lua_tostring of the error object on top): strings verbatim, numbers via
// NumberToString, anything else empty (lua_tostring returns NULL).
func errString(v value.Value) string {
	switch v.Kind() {
	case value.KindString:
		return v.Str()
	case value.KindInt, value.KindFloat:
		return value.NumberToString(v)
	}
	return ""
}

// ---- table helpers ----

// setFunc registers a native function under a string key. Dead code: zero
// callers (setFuncTrimmed is the live seam) — the key never materializes at
// runtime, so it stays unbilled (GC-010 audit note; wire L.NewString if
// resurrected).
func setFunc(t *table.Table, name string, fn runtime.NativeFunc) {
	_ = t.Set(value.Str(name), runtime.WrapFunction(&runtime.Function{Native: fn}))
}

// setFuncTrimmed is setFunc with the SEC-003 surface trim: a trimmed
// name installs the raising stub instead of the real native (the
// package-library functions: loadlib/searchpath/require — require itself
// is registered on the global table by the official caliber, loadlib.c:
// 752-754, but its trim name stays library-qualified).
func setFuncTrimmed(t *table.Table, L *runtime.State, name string, fn runtime.NativeFunc) {
	v := runtime.WrapFunction(&runtime.Function{Native: fn})
	if L.TrimFunc("package", name) {
		v = runtime.TrimmedFuncValue("package", name)
	}
	_ = t.Set(L.NewString(name), v)
}

// setFuncRaw registers a native function under an integer key (the searcher
// array slots).
func setFuncRaw(t *table.Table, idx int64, fn value.Value) {
	_ = t.Set(value.Int(idx), fn)
}
