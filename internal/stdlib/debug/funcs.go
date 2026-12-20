package debuglib

// The debug library natives (STD-009) — verbatim mirrors of ldblib.c's db_*
// functions (Lua 5.4.9). Each body follows the official control flow and stack
// geometry; the C-API index mappings (stackArg / SetTop / absolute Get) and the
// "" = NULL name convention are documented in lauxlib.go and
// runtime/debuginfo.go. Argument errors ride the STD-007 A1 name channel: the
// bare field name from the resolver, the qualified "debug.<name>" fallback for
// the NULL arm.

import (
	"bufio"
	"fmt"
	"io"
	"strings"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// --- db_debug: the REPL (ldblib.c:430-443) ----------------------------------

// dbDebug is the interactive REPL. The official loops: write "lua_debug> " to
// stderr, fgets a line, exit on "cont\n" or EOF (fgets == NULL); any other line
// is compiled ("=(debug command)") and pcall'd, errors echoed to stderr.
//
// Registered deviation: golua54's stdlib cannot reach a compile+execute path
// for the live state (the compiler/vm wiring lives in the harness/CLI layer),
// so a command line raises explicitly rather than faking success — there is no
// meaningful multi-line loop when the first command cannot run. The testable
// shape — a clean-EOF stdin — matches the official exit exactly: the prompt is
// written, fgets returns NULL, and the call returns nothing.
func dbDebug(L *runtime.State) (int, error) {
	if _, err := fmt.Fprint(L.Stderr(), "lua_debug> "); err != nil {
		return 0, err
	}
	line, err := bufio.NewReader(L.Stdin()).ReadString('\n')
	if (err == io.EOF && line == "") || line == "cont\n" {
		return 0, nil // the official's fgets == NULL / "cont\n" exits
	}
	// The official luaL_loadbuffer + lua_pcall's the line here.
	return 0, raiseError(L, "interactive command evaluation is not supported")
}

// --- db_getuservalue / db_setuservalue (ldblib.c:65-88) ---------------------

// dbGetUserValue mirrors db_getuservalue: the n-th user-value of a full
// userdata, with a presence flag. A non-userdata first argument pushfails
// (LUA_TNONE -> luaL_pushfail); a present user-value returns (value, true); an
// absent one returns the nil lua_getiuservalue pushed (LUA_TNONE arm, return 1).
func dbGetUserValue(L *runtime.State) (int, error) {
	const fb = "debug.getuservalue"
	n, err := optInteger(L, 2, 1, fb)
	if err != nil {
		return 0, err
	}
	v, ok := stackArg(L, 1)
	if !ok || v.Kind() != value.KindUserdata { // non-userdata -> pushfail
		return 1, pushfail(L)
	}
	uv, has := runtime.GetUserValue(v, n) // lua_getiuservalue (pushes nil when absent)
	if has {
		if err := L.Push(uv); err != nil {
			return 0, err
		}
		return 2, L.Push(value.Bool(true))
	}
	return 1, L.Push(uv) // LUA_TNONE arm: the nil getiuservalue pushed; return 1
}

// dbSetUserValue mirrors db_setuservalue: checktype userdata + checkany value,
// settop(2), then lua_setiuservalue (which pops the value unconditionally). A
// failed set (n out of range) pushfails; the success result is the userdata
// itself (the stack top after the pop), matching the official's `return 1`.
func dbSetUserValue(L *runtime.State) (int, error) {
	const fb = "debug.setuservalue"
	n, err := optInteger(L, 3, 1, fb)
	if err != nil {
		return 0, err
	}
	if err := checkType(L, 1, fb, value.KindUserdata); err != nil {
		return 0, err
	}
	if err := checkAny(L, 2, fb); err != nil {
		return 0, err
	}
	if err := L.SetTop(L.Ci().Func + 1 + 2); err != nil { // lua_settop(L, 2)
		return 0, err
	}
	v, _ := stackArg(L, 1)
	val := L.Get(L.Top() - 1) // the value (arg 2), now on top
	ok := runtime.SetUserValue(v, n, val)
	L.Pop(1) // lua_setiuservalue pops the value unconditionally
	if !ok {
		return 1, pushfail(L)
	}
	return 1, nil // return 1: the userdata (arg 1) is the stack top
}

// --- db_sethook / db_gethook (ldblib.c:365-427) -----------------------------

// dbSetHook mirrors db_sethook: an optional thread, then either "no hook"
// (isnoneornil -> turn off) or (function, smask [, count]). The HOOKKEY registry
// table (weak keys) maps the thread to its Lua hook function; the runtime hook
// installed is the hookSentinel so db_gethook can tell it from an external hook.
func dbSetHook(L *runtime.State) (int, error) {
	const fb = "debug.sethook"
	L1, arg := getthread(L)
	var hook *runtime.Hook
	var mask, count int
	var hookVal value.Value
	if isNoneOrNil(L, arg+1) { // no hook? -> turn off (ldblib.c:369-372)
		if err := L.SetTop(L.Ci().Func + 1 + arg + 1); err != nil {
			return 0, err
		}
		hook = nil
		mask = 0
		count = 0
		hookVal, _ = stackArg(L, arg+1) // nil/none slot
	} else {
		smask, err := checkString(L, arg+2, fb)
		if err != nil {
			return 0, err
		}
		if err := checkType(L, arg+1, fb, value.KindFunction); err != nil {
			return 0, err
		}
		count, err = optInteger(L, arg+3, 0, fb)
		if err != nil {
			return 0, err
		}
		mask = makemask(smask, count)
		hook = hookSentinel
		hookVal, _ = stackArg(L, arg+1)
	}
	tbl, _ := getHookTable(L) // luaL_getsubtable + fresh-table init (ldblib.c:378-385)
	if err := checkstack(L, L1, 1); err != nil {
		return 0, err
	}
	// hooktable[L1] = hook function (the official's pushthread + xmove +
	// pushvalue + rawset); a nil value clears the thread's entry.
	if err := tbl.Set(runtime.NewThreadValue(L1), hookVal); err != nil {
		return 0, err
	}
	L1.SetHook(hook, mask, count)
	return 0, nil
}

// dbGetHook mirrors db_gethook (ldblib.c:404-427): (nil) when no hook, else
// (hookFn | "external hook", mask, count). The library-hook arm reads the
// thread's Lua hook function from the HOOKKEY table; the external arm is any
// other *runtime.Hook (a host-installed hook).
func dbGetHook(L *runtime.State) (int, error) {
	L1, _ := getthread(L)
	mask := L1.GetHookMask()
	hook := L1.GetHook()
	if hook == nil { // no hook?
		return 1, pushfail(L)
	}
	if hook != hookSentinel { // external hook?
		if err := L.Push(L.NewString("external hook")); err != nil {
			return 0, err
		}
	} else { // hook table must exist (sethook created it)
		if tbl, ok := table.AsTable(L.Registry().Get(L.NewString(hookKey))); ok {
			if err := L.Push(tbl.Get(runtime.NewThreadValue(L1))); err != nil {
				return 0, err
			}
		} else if err := L.Push(value.Nil()); err != nil {
			return 0, err
		}
	}
	if err := L.Push(L.NewString(unmakemask(mask))); err != nil { // 2nd result = mask
		return 0, err
	}
	if err := L.Push(value.Int(int64(L1.GetHookCount()))); err != nil { // 3rd = count
		return 0, err
	}
	return 3, nil
}

// --- db_getinfo (ldblib.c:147-201) ------------------------------------------

// dbGetInfo mirrors db_getinfo: collect the requested debug fields into a new
// table. An optional thread leads; the options string defaults to "flnSrtu" and
// may not start with '>'. A function argument gets '>' prepended and moved to
// L1's stack; otherwise a stack level resolves the frame. lua_getinfo fills ar
// and (for 'f'/'L') pushes the function / activelines table, which
// treatstackoption folds into the result table ('L' before 'f', matching the
// push order).
func dbGetInfo(L *runtime.State) (int, error) {
	const fb = "debug.getinfo"
	L1, arg := getthread(L)
	options, err := optString(L, arg+2, "flnSrtu", fb)
	if err != nil {
		return 0, err
	}
	if err := checkstack(L, L1, 3); err != nil {
		return 0, err
	}
	if len(options) > 0 && options[0] == '>' { // luaL_argcheck options[0] != '>'
		return 0, argError(L, arg+2, fb, "invalid option '>'")
	}
	var ar runtime.Debug
	if isFunction(L, arg+1) { // info about a function?
		options = ">" + options // add '>' to 'options'
		fnVal, _ := stackArg(L, arg+1)
		if err := L.Push(fnVal); err != nil { // move function to L1's stack
			return 0, err
		}
		if L != L1 {
			if err := L1.XMove(L, 1); err != nil {
				return 0, err
			}
		}
	} else { // stack level
		level, err := checkInteger(L, arg+1, fb)
		if err != nil {
			return 0, err
		}
		ci, ok := L1.GetStack(level)
		if !ok {
			return 1, pushfail(L) // level out of range
		}
		ar.I_ci = ci
	}
	status, err := L1.GetInfo(options, &ar)
	if err != nil {
		return 0, err
	}
	if !status {
		return 0, argError(L, arg+2, fb, "invalid option")
	}
	result := table.New() // table to collect results
	if err := L.Push(result.Wrap()); err != nil {
		return 0, err
	}
	if strings.ContainsRune(options, 'S') {
		if err := L.Push(L.NewString(ar.Source)); err != nil {
			return 0, err
		}
		if err := setField(L, -2, "source"); err != nil {
			return 0, err
		}
		if err := settabss(L, "short_src", ar.ShortSrc); err != nil {
			return 0, err
		}
		if err := settabsi(L, "linedefined", ar.LineDefined); err != nil {
			return 0, err
		}
		if err := settabsi(L, "lastlinedefined", ar.LastLineDefined); err != nil {
			return 0, err
		}
		if err := settabss(L, "what", ar.What); err != nil {
			return 0, err
		}
	}
	if strings.ContainsRune(options, 'l') {
		if err := settabsi(L, "currentline", ar.Currentline); err != nil {
			return 0, err
		}
	}
	if strings.ContainsRune(options, 'u') {
		if err := settabsi(L, "nups", ar.NUps); err != nil {
			return 0, err
		}
		if err := settabsi(L, "nparams", ar.NParams); err != nil {
			return 0, err
		}
		if err := settabsb(L, "isvararg", ar.IsVararg); err != nil {
			return 0, err
		}
	}
	if strings.ContainsRune(options, 'n') {
		// name: the official's ar.name is NULL when absent -> pushstring(nil);
		// namewhat is "" in that case (auxgetinfo ldebug.c:363-365).
		nameVal := value.Nil()
		if ar.Name != "" {
			nameVal = L.NewString(ar.Name)
		}
		if err := L.Push(nameVal); err != nil {
			return 0, err
		}
		if err := setField(L, -2, "name"); err != nil {
			return 0, err
		}
		if err := settabss(L, "namewhat", ar.NameWhat); err != nil {
			return 0, err
		}
	}
	if strings.ContainsRune(options, 'r') {
		if err := settabsi(L, "ftransfer", ar.FTransfer); err != nil {
			return 0, err
		}
		if err := settabsi(L, "ntransfer", ar.NTransfer); err != nil {
			return 0, err
		}
	}
	if strings.ContainsRune(options, 't') {
		if err := settabsb(L, "istailcall", ar.IsTailCall); err != nil {
			return 0, err
		}
	}
	if strings.ContainsRune(options, 'L') {
		if err := treatstackoption(L, L1, "activelines"); err != nil {
			return 0, err
		}
	}
	if strings.ContainsRune(options, 'f') {
		if err := treatstackoption(L, L1, "func"); err != nil {
			return 0, err
		}
	}
	return 1, nil // return table
}

// --- db_getlocal / db_setlocal (ldblib.c:203-249) ---------------------------

// dbGetLocal mirrors db_getlocal: the nvar argument is read first (both forms);
// a function argument queries its parameters at pc 0 (name only, no value), a
// stack level reads the frame's active local (value + name, re-ordered).
func dbGetLocal(L *runtime.State) (int, error) {
	const fb = "debug.getlocal"
	L1, arg := getthread(L)
	nvar, err := checkInteger(L, arg+2, fb) // local-variable index (read first)
	if err != nil {
		return 0, err
	}
	if isFunction(L, arg+1) { // function argument?
		fnVal, _ := stackArg(L, arg+1)
		if err := L.Push(fnVal); err != nil {
			return 0, err
		}
		name, err := L.GetLocal(nil, nvar) // ar == nil: the function on top
		if err != nil {
			return 0, err
		}
		if name == "" { // lua_pushstring(L, NULL) -> nil
			return 1, L.Push(value.Nil())
		}
		return 1, L.Push(L.NewString(name)) // return only name (no value)
	}
	// stack-level argument
	level, err := checkInteger(L, arg+1, fb)
	if err != nil {
		return 0, err
	}
	ci, ok := L1.GetStack(level)
	if !ok { // out of range?
		return 0, argError(L, arg+1, fb, "level out of range")
	}
	if err := checkstack(L, L1, 1); err != nil {
		return 0, err
	}
	ar := &runtime.Debug{I_ci: ci}
	name, err := L1.GetLocal(ar, nvar) // pushes the local's value onto L1
	if err != nil {
		return 0, err
	}
	if name == "" { // no name (nor value)
		return 1, pushfail(L)
	}
	if L != L1 {
		if err := L.XMove(L1, 1); err != nil { // move local value
			return 0, err
		}
	}
	if err := L.Push(L.NewString(name)); err != nil {
		return 0, err
	}
	L.Rotate(-2, 1) // re-order: [value, name] -> [name, value]
	return 2, nil
}

// dbSetLocal mirrors db_setlocal (ldblib.c:228-249): resolve the level, check
// the value argument, settop so it is on top, xmove it to L1, then lua_setlocal
// (which pops the value on success). A NULL name pops the residue and pushes
// nil; the result is always the (local) name or nil.
func dbSetLocal(L *runtime.State) (int, error) {
	const fb = "debug.setlocal"
	L1, arg := getthread(L)
	level, err := checkInteger(L, arg+1, fb)
	if err != nil {
		return 0, err
	}
	nvar, err := checkInteger(L, arg+2, fb)
	if err != nil {
		return 0, err
	}
	ci, ok := L1.GetStack(level)
	if !ok { // out of range?
		return 0, argError(L, arg+1, fb, "level out of range")
	}
	if err := checkAny(L, arg+3, fb); err != nil {
		return 0, err
	}
	if err := L.SetTop(L.Ci().Func + 1 + arg + 3); err != nil { // lua_settop(L, arg+3)
		return 0, err
	}
	if err := checkstack(L, L1, 1); err != nil {
		return 0, err
	}
	if L != L1 {
		if err := L1.XMove(L, 1); err != nil { // move the value to L1
			return 0, err
		}
	}
	ar := &runtime.Debug{I_ci: ci}
	name, err := L1.SetLocal(ar, nvar)
	if err != nil {
		return 0, err
	}
	if name == "" {
		L1.Pop(1) // pop value (if not popped by lua_setlocal)
		return 1, L.Push(value.Nil())
	}
	return 1, L.Push(L.NewString(name))
}

// --- db_getregistry (ldblib.c:444-447) --------------------------------------

// dbGetRegistry mirrors db_getregistry: the registry table (lua_pushvalue of
// LUA_REGISTRYINDEX).
func dbGetRegistry(L *runtime.State) (int, error) {
	return 1, L.Push(L.Registry().Wrap())
}

// --- db_getmetatable / db_setmetatable (ldblib.c:56-63, 46-54) --------------

// dbGetMetaTable mirrors db_getmetatable: the RAW metatable (no __metatable
// protection layer — that is luaB_getmetatable's concern, lbaselib.c:126-135).
// lua_getmetatable dispatches by type: tables/userdata carry per-object
// metatables, strings read the per-type default slot; everything else reports
// nil.
func dbGetMetaTable(L *runtime.State) (int, error) {
	const fb = "debug.getmetatable"
	if err := checkAny(L, 1, fb); err != nil {
		return 0, err
	}
	v, _ := stackArg(L, 1)
	var mt *table.Table
	switch v.Kind() {
	case value.KindTable:
		if t, ok := table.AsTable(v); ok {
			mt = t.Metatable()
		}
	case value.KindUserdata:
		mt = runtime.UserdataMetatable(v)
	case value.KindString:
		mt = L.StringMetatable() // the G(L)->mt[LUA_TSTRING] default arm
	}
	if mt == nil { // no metatable
		return 1, L.Push(value.Nil())
	}
	return 1, L.Push(mt.Wrap())
}

// dbSetMetaTable mirrors db_setmetatable (ldblib.c:46-54): arg 2 must be nil or
// a table (luaL_argexpected, the TNONE arm reading "no value"), then
// lua_setmetatable dispatches on arg 1's type. Unlike the base library's
// setmetatable there is no table-only check and no __metatable protection.
//
// Registered deviation: the official's default arm stores the metatable in the
// per-type slot G(L)->mt[ttype]; golua54 models no per-type default metatable
// outside the string slot, so a non-table/userdata/string object raises
// explicitly rather than silently dropping the assignment.
func dbSetMetaTable(L *runtime.State) (int, error) {
	const fb = "debug.setmetatable"
	// luaL_argexpected(t == LUA_TNIL || t == LUA_TTABLE, 2, "nil or table"):
	// a missing arg (LUA_TNONE) and any non-nil non-table both fail; typeError
	// renders the missing arm "no value" and the present arm's type name.
	mtv, okMt := stackArg(L, 2)
	if !okMt {
		return 0, typeError(L, 2, fb, "nil or table")
	}
	if !mtv.IsNil() {
		if _, isTable := table.AsTable(mtv); !isTable {
			return 0, typeError(L, 2, fb, "nil or table")
		}
	}
	if err := L.SetTop(L.Ci().Func + 1 + 2); err != nil { // lua_settop(L, 2)
		return 0, err
	}
	obj, _ := stackArg(L, 1)
	switch obj.Kind() {
	case value.KindTable:
		tbl, _ := table.AsTable(obj)
		if mtv.IsNil() {
			tbl.SetMetatable(nil) // removal
		} else {
			mt, _ := table.AsTable(mtv)
			tbl.SetMetatable(mt)
			L.ObjBarrier(obj, mtv)    // luaC_objbarrier (lapi.c:944)
			L.CheckFinalizer(obj, mt) // luaC_checkfinalizer (lapi.c:947)
		}
	case value.KindUserdata:
		L.SetUserdataMetatable(obj, mtv) // barrier + finalizer ride inside
	case value.KindString:
		if mtv.IsNil() {
			L.SetStringMetatable(nil)
		} else {
			mt, _ := table.AsTable(mtv)
			L.SetStringMetatable(mt)
		}
	default:
		// G(L)->mt[ttype(obj)] = mt — golua54 has no per-type default slot here.
		return 0, raiseError(L, "cannot set a metatable for this type")
	}
	return 1, L.Push(obj) // return 1: the 1st argument
}

// --- upvalue get/set (ldblib.c:251-283) -------------------------------------

// auxUpvalue mirrors auxupvalue (ldblib.c:257-268): get (true) reads upvalue n
// of the closure and returns (name, value); set (false) pops the value on top
// and writes it, returning the name. A NULL name returns no results (the
// residue stays for the call machinery to discard). The closure is argument 1,
// the upvalue index argument 2.
func auxUpvalue(L *runtime.State, get bool) (int, error) {
	fb := "debug.setupvalue"
	if get {
		fb = "debug.getupvalue"
	}
	n, err := checkInteger(L, 2, fb) // upvalue index
	if err != nil {
		return 0, err
	}
	if err := checkType(L, 1, fb, value.KindFunction); err != nil { // closure
		return 0, err
	}
	funcIdx := L.Ci().Func + 1
	var name string
	var found bool
	if get {
		name, found, err = L.GetUpvalue(funcIdx, n) // pushes the upvalue's value
	} else {
		name, found, err = L.SetUpvalue(funcIdx, n) // pops the value on success
	}
	if err != nil {
		return 0, err
	}
	if !found { // aux_upvalue NULL (lapi.c) — zero results, NOT the "" VCCL name
		return 0, nil
	}
	if err := L.Push(L.NewString(name)); err != nil {
		return 0, err
	}
	if get {
		L.Insert(-2) // lua_insert(L, -2): [value, name] -> [name, value]
		return 2, nil
	}
	return 1, nil // lua_insert(L, -1) is a no-op
}

// dbGetUpvalue mirrors db_getupvalue: auxupvalue(L, 1).
func dbGetUpvalue(L *runtime.State) (int, error) {
	return auxUpvalue(L, true)
}

// dbSetUpvalue mirrors db_setupvalue (ldblib.c:276-279): checkany the value
// argument (3), then auxupvalue(L, 0).
func dbSetUpvalue(L *runtime.State) (int, error) {
	const fb = "debug.setupvalue"
	if err := checkAny(L, 3, fb); err != nil {
		return 0, err
	}
	return auxUpvalue(L, false)
}

// --- db_upvalueid / db_upvaluejoin (ldblib.c:285-320) -----------------------

// checkUpval mirrors checkupval (ldblib.c:291-301): read the upvalue index
// (argnup), checktype the closure (argf), then lua_upvalueid. The returned ok
// is the official's `id != NULL`; checkIndex mirrors the pnup arm's
// luaL_argcheck "invalid upvalue index" (only db_upvaluejoin passes it).
func checkUpval(L *runtime.State, argf, argnup int, fb string, checkIndex bool) (int, value.Value, bool, error) {
	n, err := checkInteger(L, argnup, fb) // upvalue index
	if err != nil {
		return 0, value.Nil(), false, err
	}
	if err := checkType(L, argf, fb, value.KindFunction); err != nil { // closure
		return 0, value.Nil(), false, err
	}
	id, ok := L.UpvalueID(L.Ci().Func+argf, n)
	if checkIndex && !ok {
		return 0, value.Nil(), false, argError(L, argnup, fb, "invalid upvalue index")
	}
	return n, id, ok, nil
}

// dbUpvalueID mirrors db_upvalueid (ldblib.c:303-310): the upvalue's identity
// token (lightuserdata), or nil when the upvalue does not exist.
func dbUpvalueID(L *runtime.State) (int, error) {
	const fb = "debug.upvalueid"
	_, id, ok, err := checkUpval(L, 1, 2, fb, false)
	if err != nil {
		return 0, err
	}
	if ok { // id != NULL
		return 1, L.Push(id)
	}
	return 1, pushfail(L)
}

// dbUpvalueJoin mirrors db_upvaluejoin (ldblib.c:312-319): both closures must
// be Lua functions ("Lua function expected") with existing upvalues, then
// lua_upvaluejoin fuses f1's upvalue n1 onto f3's upvalue n2.
func dbUpvalueJoin(L *runtime.State) (int, error) {
	const fb = "debug.upvaluejoin"
	n1, _, ok1, err := checkUpval(L, 1, 2, fb, true)
	if err != nil {
		return 0, err
	}
	_ = ok1 // the argcheck already ran inside checkUpval
	n2, _, ok2, err := checkUpval(L, 3, 4, fb, true)
	if err != nil {
		return 0, err
	}
	_ = ok2
	if isCFunc(L, 1) { // luaL_argcheck !lua_iscfunction(L, 1)
		return 0, argError(L, 1, fb, "Lua function expected")
	}
	if isCFunc(L, 3) {
		return 0, argError(L, 3, fb, "Lua function expected")
	}
	if err := L.UpvalueJoin(L.Ci().Func+1, n1, L.Ci().Func+3, n2); err != nil {
		return 0, err
	}
	return 0, nil
}

// isCFunc reports whether argument arg is a C function (lua_iscfunction): a
// runtime.Function whose Native field is set (golua54 natives have no Lua
// closure). A non-function reads false, matching lua_iscfunction.
func isCFunc(L *runtime.State, arg int) bool {
	v, ok := stackArg(L, arg)
	if !ok {
		return false
	}
	f, isFunc := runtime.AsFunction(v)
	return isFunc && f != nil && f.Native != nil
}

// --- db_traceback (ldblib.c:429-441 is db_debug; traceback is :415-428) -----

// dbTraceback mirrors db_traceback: an optional thread, then a message. A
// string/number message rides luaL_traceback (lua_tostring coerces numbers);
// a non-string non-nil message is returned untouched; nil/absent gives a NULL
// msg (no prefix). The default level is 1 for the current thread, 0 for
// another thread's.
func dbTraceback(L *runtime.State) (int, error) {
	const fb = "debug.traceback"
	L1, arg := getthread(L)
	v, ok := stackArg(L, arg+1)
	var msg string
	hasMsg := false
	if ok && !v.IsNil() {
		switch v.Kind() {
		case value.KindString:
			msg = v.Str()
			hasMsg = true
		case value.KindInt, value.KindFloat:
			msg = value.NumberToString(v) // lua_tostring coerces numbers
			hasMsg = true
		default:
			return 1, L.Push(v) // non-string 'msg': return it untouched
		}
	}
	// absent or nil msg -> NULL (no prefix); the official's else arm.
	def := 1
	if L != L1 {
		def = 0
	}
	level, err := optInteger(L, arg+2, def, fb)
	if err != nil {
		return 0, err
	}
	if err := buildTraceback(L, L1, msg, hasMsg, level); err != nil {
		return 0, err
	}
	return 1, nil
}

// --- db_setcstacklimit (ldblib.c:450-455) -----------------------------------

// dbSetCStackLimit mirrors db_setcstacklimit: check the integer argument, then
// report the current C-call budget. The official's lua_setcstacklimit is a
// no-op returning LUAI_MAXCCALLS (lstate.c:99-103 — there is no growable C
// stack to resize); golua54's nested C-call cap is the compile-time MaxCCalls,
// so the setter reports it unchanged.
func dbSetCStackLimit(L *runtime.State) (int, error) {
	const fb = "debug.setcstacklimit"
	if _, err := checkInteger(L, 1, fb); err != nil { // the limit is unused
		return 0, err
	}
	return 1, L.Push(value.Int(int64(runtime.MaxCCalls)))
}
