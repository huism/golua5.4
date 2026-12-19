// This file mirrors the official chunk-loading globals (lbaselib.c: STD-006):
// load / loadfile / dofile and their load_aux return shape. The chunk
// compilation itself lives in internal/loader (the lua_load / luaL_loadbufferx
// / luaL_loadfilex / generic_reader mirrors); this file is the lbaselib.c
// argument-handling layer on top of it.
//
// Error policy: these are base globals, so argument errors follow the base
// policy — the luaL_error channel (argError/typeError -> luaError: the
// Where(1) caller-frame decoration + Raise; the STD-001 closure). The
// loader's own messages (compile errors) carry the compiler's chunk
// decoration baked in and pass through unchanged.

package base

import (
	"golua54/internal/loader"
	"golua54/internal/runtime"
	"golua54/internal/value"
)

// luaTolstring mirrors lua_tolstring (lapi.c:1350-1360) for the load family's
// read-only uses: a string is returned verbatim, a number is coerced through
// value.NumberToString (luaO_tostring), and anything else — including a
// missing or nil argument — reports failure (the official returns NULL). No
// stack-slot write-back: the official lua_tolstring converts the slot in
// place, but every load-family use reads the slot exactly once and never
// re-reads it (the official's write-back is unobservable here).
func luaTolstring(L *runtime.State, arg int) (string, bool) {
	v, ok := stackArg(L, arg)
	if !ok {
		return "", false
	}
	switch {
	case v.IsString():
		return v.Str(), true
	case v.IsNumber():
		return value.NumberToString(v), true
	}
	return "", false
}

// optStringDefault mirrors luaL_optstring (lauxlib.c:451-457) for the load
// family's mode / chunkname / filename arguments: a missing or nil argument
// yields def (the official's luaL_optstring default — NULL for fname/mode);
// a string is returned verbatim; a number is coerced through lua_tolstring.
// For other kinds the official's lua_tolstring returns NULL (the default) —
// golua54 falls back to def instead. The deviation is subsumed: for text
// chunks both modes accept, and for binary chunks golua54's BC-001 boundary
// error dominates whatever mode reaches the loader (no undumper exists to
// distinguish).
func optStringDefault(L *runtime.State, arg int, def string) string {
	s, ok := luaTolstring(L, arg)
	if !ok {
		return def
	}
	return s
}

// envOrDefault mirrors load_aux's envidx resolution (lbaselib.c:323-337):
// the official uses the env argument when present (lua_isnone — ONLY a missing
// argument; a nil argument is "present" and binds nil as the chunk's _ENV) and
// keeps the function's lua_load default binding otherwise (the global table,
// lapi.c:1098-1104: getGtable). golua54's loader binds env eagerly (Load /
// LoadFile / LoadReader take it as a parameter), so the resolution happens
// here: present (including nil) -> that value; missing -> the global table.
func envOrDefault(L *runtime.State, arg int) value.Value {
	if v, ok := stackArg(L, arg); ok {
		return v
	}
	return L.Globals().Wrap()
}

// loadAux mirrors the load_aux return shape (lbaselib.c:323-337): success
// returns just the function (the official binds env as upvalue 1 inside
// load_aux — golua54's loader already bound it, so nothing to do here);
// failure returns the two results (nil, errObj) — the official's
// luaL_pushfail + lua_insert(-2) "fail plus error message" pair.
func loadAux(L *runtime.State, fn, errObj value.Value) (int, error) {
	if !fn.IsNil() {
		return 1, L.Push(fn)
	}
	return 2, L.PushMany([]value.Value{value.Nil(), errObj})
}

// ---- luaB_load (lbaselib.c:386-408) ----

// LoadNative is the luaB_load mirror. Two paths, selected by the official's
// `s != NULL` test on lua_tolstring(arg1):
//
//   - string path (arg1 is a string or number): chunkname = optstring(2, s)
//     (defaulting to the source itself), compiled through the loadbufferx
//     mirror (loader.Load).
//   - reader path (arg1 is anything else): arg1 must be a function
//     (luaL_checktype), chunkname = optstring(2, "=(load)"), and the chunk is
//     drained from the reader through the generic_reader protocol
//     (loader.LoadReader).
//
// mode = optstring(3, "bt") and env = arg4-if-present are read before the
// branch, exactly as the official reads them first.
func LoadNative(L *runtime.State) (int, error) {
	const fname = "load"
	s, isString := luaTolstring(L, 1)
	mode := optStringDefault(L, 3, loader.ModeDefault)
	env := envOrDefault(L, 4)
	var fn, errObj value.Value
	var goErr error
	if isString {
		chunkname := optStringDefault(L, 2, s)
		fn, errObj, goErr = loader.Load(L, s, chunkname, mode, env)
	} else {
		chunkname := optStringDefault(L, 2, "=(load)")
		if err := checkType(L, 1, value.KindFunction, fname); err != nil {
			return 0, err
		}
		readerFn, _ := stackArg(L, 1)
		fn, errObj, goErr = loader.LoadReader(L, readerFn, chunkname, mode, env)
	}
	if goErr != nil {
		return 0, goErr
	}
	return loadAux(L, fn, errObj)
}

// ---- luaB_loadfile (lbaselib.c:410-419) ----

// LoadfileNative is the luaB_loadfile mirror: fname = optstring(1, NULL) —
// a missing, nil, or non-string/number argument takes the official's NULL
// filename path (lauxlib.c:803-806: chunkname "=stdin", the process stdin is
// the stream); a string or number names the file. mode = optstring(2, NULL)
// (ModeNil skips the check — loadfile's default; an explicit "" still fails
// the mode check, matching the official's strchr("", 't') rejection).
// env = arg3-if-present, else the global table.
func LoadfileNative(L *runtime.State) (int, error) {
	fnameStr, isFile := luaTolstring(L, 1)
	mode := optStringDefault(L, 2, loader.ModeNil)
	env := envOrDefault(L, 3)
	var fn, errObj value.Value
	var goErr error
	if isFile {
		// SEC-003: the base FS entries gate at call time (the base
		// constructor has no policy seam) — the per-function trim and
		// the path jail. The stdin arm reads the host-provided stream,
		// not a path (registered exemption).
		if err := L.CheckFunc("_G", "loadfile"); err != nil {
			return 0, err
		}
		if err := L.CheckPath(fnameStr); err != nil {
			return 0, err
		}
		fn, errObj, goErr = loader.LoadFile(L, fnameStr, mode, env)
	} else {
		fn, errObj, goErr = loader.LoadStdin(L, mode, env)
	}
	if goErr != nil {
		return 0, goErr
	}
	return loadAux(L, fn, errObj)
}

// ---- luaB_dofile (lbaselib.c:421-430) ----

// DofileNative is the luaB_dofile mirror: fname = optstring(1, NULL) (the
// same stdin path as loadfile), the official NULL mode (luaL_loadfile =
// luaL_loadfilex(fname, NULL): no mode check), env = the global table
// (luaL_loadfilex binds getGtable — dofile takes no env argument). Two
// divergences from loadfile's shape:
//
//   - a load failure RAISES: the official's lua_error(L) re-raises the message
//     load_aux would have returned (dofile never runs load_aux). golua54
//     mirrors that with L.Raise — the loader's message carries the compiler's
//     own chunk decoration; lua_error adds no luaL_where on this path.
//   - success CALLS the chunk: lua_callk(L, 0, LUA_MULTRET, 0, dofilecont).
//     lua_callk (lapi.c:256-272) takes the yieldable path exactly when
//     k != NULL && yieldable(L) — dofile's k is non-NULL, so the branch is
//     purely on yieldability; golua54 mirrors the same branch (Call when
//     L.Yieldable(), CallNoYield otherwise). The continuation dofilecont
//     (gettop-1 — all results) is equivalent to returning Top-funcIdx results
//     after the call; the yield-across-dofile resumption machinery is the
//     COR-002/003 family (a chunk that yields inside dofile propagates the
//     yield error here rather than re-entering a continuation — registered).
func DofileNative(L *runtime.State) (int, error) {
	fnameStr, isFile := luaTolstring(L, 1)
	mode := loader.ModeNil
	env := L.Globals().Wrap()
	var fn, errObj value.Value
	var goErr error
	if isFile {
		// SEC-003: the base FS entries gate at call time (see
		// LoadfileNative's note) — trim + jail; the stdin arm is exempt.
		if err := L.CheckFunc("_G", "dofile"); err != nil {
			return 0, err
		}
		if err := L.CheckPath(fnameStr); err != nil {
			return 0, err
		}
		fn, errObj, goErr = loader.LoadFile(L, fnameStr, mode, env)
	} else {
		fn, errObj, goErr = loader.LoadStdin(L, mode, env)
	}
	if goErr != nil {
		return 0, goErr
	}
	if fn.IsNil() {
		// The official's lua_error(L) on the load failure message (the error
		// value load_aux never renders for dofile).
		return 0, L.Raise(errObj)
	}
	funcIdx := L.Top()
	if err := L.Push(fn); err != nil {
		return 0, err
	}
	var cerr error
	if L.Yieldable() {
		cerr = L.Call(funcIdx, runtime.MultRet)
	} else {
		cerr = L.CallNoYield(funcIdx, runtime.MultRet)
	}
	if cerr != nil {
		return 0, cerr
	}
	// dofilecont = lua_gettop(L) - 1: the chunk's results sit at
	// funcIdx..top-1 (the slots below funcIdx — dofile's own arguments — are
	// discarded when the frame pops).
	return L.Top() - funcIdx, nil
}
