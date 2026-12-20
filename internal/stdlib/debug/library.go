// Package debuglib is the debug library — a pure-Go mirror of the official
// ldblib.c (Lua 5.4.9, STD-009): the debug table (debug/getuservalue/gethook/
// getinfo/getlocal/getregistry/getmetatable/getupvalue/upvaluejoin/upvalueid/
// setuservalue/sethook/setlocal/setmetatable/setupvalue/traceback/
// setcstacklimit in the dblib[] order).
//
// The library is the Lua-facing surface of the debug API: it sits on the
// runtime introspection primitives (runtime.GetStack/GetLocal/SetLocal/
// GetUpvalue/SetUpvalue/UpvalueID/UpvalueJoin/GetInfo — debuginfo.go) and the
// hook machinery (runtime.SetHook/GetHook*/HookDispatch — hook.go), mirroring
// how ldblib.c sits on ldebug.c/lapi.c. The stack geometry of db_getinfo/
// db_getlocal/db_setlocal (the treatstackoption rotation, the '>' function
// argument) follows ldblib.c verbatim; the offset mapping and the "" = NULL
// convention are documented in runtime/debuginfo.go.
//
// Registered deviations (docs/KNOWN_ISSUES.md family):
//
//   - C-closure upvalues (KI-030): golua54 natives capture state through Go
//     closures and carry no upvalue array, so debug.getupvalue/getinfo 'u'
//     report nups = 0 and every upvalue index NULL for C functions (the
//     official's VCCL closures expose math.random's RanState capture).
//   - debug (the REPL): writes the "lua_debug> " prompt and reads one line from
//     the state's input stream; a clean-EOF stdin is a no-op (the official's
//     fgets == NULL exit). A command line raises explicitly — golua54's stdlib
//     has no compile+execute path for the live state, so evaluation is refused
//     rather than faked (see funcs.go dbDebug).
//   - debug.setcstacklimit: golua54's C-call budget is the compile-time
//     MaxCCalls; the setter reports the current limit rather than resizing a
//     growable C stack (there is none). See funcs.go.
//   - debug.traceback's C-frame naming rides pushglobalfuncname, which scans
//     package.loaded; the harness mirrors luaL_openlibs and populates
//     package.loaded (luaL_requiref, linit.c:41-57), so the std libs are named
//     ("in function '<name>'"). A function genuinely absent from LOADED renders
//     "in ?" — the same fallback the official takes when the scan misses.
//   - debug.setmetatable's default arm: the official stores the metatable in the
//     per-type slot G(L)->mt[ttype] for any non-table/userdata object; golua54
//     models no per-type default metatable outside the string slot, so setting
//     one for a number/bool/function/thread raises explicitly (funcs.go).
//
// The name channel for argument errors rides the STD-007 A1 seam
// (runtime.State.ArgName): a normal Lua call site resolves the debug functions
// to their bare field name; the NULL arm takes the qualified "debug.<name>"
// fallback. See lauxlib.go.
package debuglib

import (
	"strings"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// hookKey is the registry slot holding the hook table (ldblib.c:27 HOOKKEY).
// The table maps thread -> current Lua hook function; it is a weak-key table
// (metatable.__mode = "k", metatable = itself) so a finished coroutine's entry
// clears with the thread.
const hookKey = "_HOOKKEY"

// regEntry is a luaL_Reg slot: the registration name + the native.
type regEntry struct {
	name string
	fn   runtime.NativeFunc
}

// dbgReg mirrors dblib[] (ldblib.c:457-476) — registration order matters (the
// official luaL_newlib inserts in this order; the field set is fidelity-
// relevant even though pairs() iteration walks the hash layout).
var dbgReg = []regEntry{
	{"debug", dbDebug},
	{"getuservalue", dbGetUserValue},
	{"gethook", dbGetHook},
	{"getinfo", dbGetInfo},
	{"getlocal", dbGetLocal},
	{"getregistry", dbGetRegistry},
	{"getmetatable", dbGetMetaTable},
	{"getupvalue", dbGetUpvalue},
	{"upvaluejoin", dbUpvalueJoin},
	{"upvalueid", dbUpvalueID},
	{"setuservalue", dbSetUserValue},
	{"sethook", dbSetHook},
	{"setlocal", dbSetLocal},
	{"setmetatable", dbSetMetaTable},
	{"setupvalue", dbSetUpvalue},
	{"traceback", dbTraceback},
	{"setcstacklimit", dbSetCStackLimit},
}

// NewLib is luaopen_debug (ldblib.c:479-482): the debug table (dblib[] order).
// The host registers the table on the global table (the official luaL_openlibs
// / the harness NewEnv). There is no metatable family or per-library registry
// slot beyond the HOOKKEY hook table db_sethook creates lazily.
func NewLib(L *runtime.State) (value.Value, error) {
	tbl := table.New()
	for _, r := range dbgReg {
		// SEC-003 surface trim (the debug library table — see the io
		// constructor's note).
		v := runtime.WrapFunction(&runtime.Function{Native: r.fn})
		if L.TrimFunc("debug", r.name) {
			v = runtime.TrimmedFuncValue("debug", r.name)
		}
		if err := tbl.Set(L.NewString(r.name), v); err != nil {
			return value.Nil(), err
		}
	}
	return tbl.Wrap(), nil
}

// --- shared helpers (ldblib.c:35-140) ---------------------------------------

// checkstack mirrors checkstack (ldblib.c:35-38): when L1 != L (a different
// thread), L1's stack space is unguaranteed, so every push into it must be
// checked; a failure raises "stack overflow" on L. For L1 == L there is nothing
// to check (the local stack grows on demand).
func checkstack(L *runtime.State, L1 *runtime.State, n int) error {
	if L != L1 {
		if err := L1.CheckStack(n); err != nil {
			return raiseError(L, "stack overflow")
		}
	}
	return nil
}

// getthread mirrors getthread (ldblib.c:94-103): an optional thread as the
// function's first argument. arg is 1 when a thread is present (callers skip it
// to reach their other arguments), 0 otherwise; the returned state is L1 (the
// thread to operate on) or L (operate on the current thread).
func getthread(L *runtime.State) (L1 *runtime.State, arg int) {
	if v, ok := stackArg(L, 1); ok {
		if s, isThread := runtime.AsThread(v); isThread {
			return s, 1
		}
	}
	return L, 0 // function will operate over current thread
}

// hookNames is the event-name vocabulary hookf pushes (ldblib.c:324-325),
// indexed by the runtime Event* constants.
var hookNames = [5]string{"call", "return", "line", "count", "tail call"}

// hookf is the library's hook-function sentinel (ldblib.c:323-336). It is
// installed as the runtime Hook when debug.sethook arms a Lua hook; when the
// VM fires the event, hookf looks up the thread's Lua hook function in the
// HOOKKEY registry table and calls it with (event name, line). The pointer
// identity of the sentinel is what debug.gethook tests to tell a library hook
// from a host-installed "external hook" (ldblib.c:405).
//
// The official calls the hook function through lua_call (ldblib.c:334); the
// golua54 channel is CallNoYield (a yield inside a Lua hook function surfaces
// as the C-call boundary error — runtime/hook.go). The lua_assert(lua_getinfo
// (L, "lS", ar)) (ldblib.c:333) has no observable counterpart (the line/source
// are already resolved by the dispatch).
func hookf(L *runtime.State, ar *runtime.Debug) error {
	// lua_getfield(REGISTRY, HOOKKEY) + lua_pushthread + lua_rawget, done
	// directly on the Go table: table.Get is the raw path (luaH_get, no
	// metamethods), and the hook table carries no __index anyway. A missing
	// entry yields nil — the official's rawget != LUA_TFUNCTION "no hook" arm.
	tbl, ok := table.AsTable(L.Registry().Get(L.NewString(hookKey)))
	if !ok {
		return nil // no hook table -> no hook function
	}
	hookFnVal := tbl.Get(runtime.NewThreadValue(L))
	hookFn, isFunc := runtime.AsFunction(hookFnVal)
	if !isFunc || hookFn == nil {
		return nil // no hook function registered for this thread
	}
	// lua_pushstring(L, hooknames[ar->event])
	if ar.Event < 0 || ar.Event >= len(hookNames) {
		return raiseError(L, "invalid hook event")
	}
	// The official lua_call(L, 2, 0) (ldblib.c:334) is callnoyield: a yield
	// inside the Lua hook function surfaces as the C-call boundary error.
	if err := L.Push(hookFnVal); err != nil {
		return err
	}
	if err := L.Push(L.NewString(hookNames[ar.Event])); err != nil {
		return err
	}
	// ar->currentline >= 0 ? pushinteger : pushnil
	if ar.Currentline >= 0 {
		if err := L.Push(value.Int(int64(ar.Currentline))); err != nil {
			return err
		}
	} else if err := L.Push(value.Nil()); err != nil {
		return err
	}
	return L.CallNoYield(L.Top()-3, 0)
}

// hookSentinel is the runtime Hook db_sethook installs for a Lua hook function
// (the official `func = hookf`, ldblib.c:375). Its pointer identity is the
// discriminator db_gethook uses to tell a library hook from a host-installed
// "external hook" (ldblib.c:405 `hook != hookf`): a hook installed through the
// embedder's own runtime.SetHook is a different *runtime.Hook and reports
// "external hook".
var hookSentinel = &runtime.Hook{Fn: hookf}

// makemask mirrors makemask (ldblib.c:342-349): a string mask ('c'/'r'/'l')
// plus a positive count into the runtime Mask* bit set.
func makemask(smask string, count int) int {
	mask := 0
	if strings.ContainsRune(smask, 'c') {
		mask |= runtime.MaskCall
	}
	if strings.ContainsRune(smask, 'r') {
		mask |= runtime.MaskReturn
	}
	if strings.ContainsRune(smask, 'l') {
		mask |= runtime.MaskLine
	}
	if count > 0 {
		mask |= runtime.MaskCount
	}
	return mask
}

// unmakemask mirrors unmakemask (ldblib.c:355-362): the active bit mask back
// into a string mask. The official appends only 'c'/'r'/'l' — the COUNT bit has
// no character (it is carried by the separate count result), so it is omitted
// here too.
func unmakemask(mask int) string {
	var b strings.Builder
	if mask&runtime.MaskCall != 0 {
		b.WriteByte('c')
	}
	if mask&runtime.MaskReturn != 0 {
		b.WriteByte('r')
	}
	if mask&runtime.MaskLine != 0 {
		b.WriteByte('l')
	}
	return b.String()
}

// settabss / settabsi / settabsb mirror the three lua_setfield variations
// db_getinfo uses to fill the result table (ldblib.c:111-124): the key is
// always a string, the value a string / int / bool. The table is at stack top;
// each helper pushes the value and setfields it into the table (popping both).
func settabss(L *runtime.State, k, v string) error {
	if err := L.Push(L.NewString(v)); err != nil {
		return err
	}
	return setField(L, -2, k)
}

func settabsi(L *runtime.State, k string, v int) error {
	if err := L.Push(value.Int(int64(v))); err != nil {
		return err
	}
	return setField(L, -2, k)
}

func settabsb(L *runtime.State, k string, v bool) error {
	if err := L.Push(value.Bool(v)); err != nil {
		return err
	}
	return setField(L, -2, k)
}

// setField is the lua_setfield(L, idx, k) mirror: the value on top is popped
// and stored as table[k], the table sitting at stack index idx. The index is
// converted with the official index2stack caliber (lapi.c:93-107) BEFORE the
// pop — negative counts from the top (top + idx), positive addresses the
// frame's function slot plus idx (ci.Func + idx, lapi.c:95-98) — so idx = -2
// addresses the table directly below the value being stored. (Reading the
// table after the pop would shift every negative index by one.)
func setField(L *runtime.State, idx int, k string) error {
	v := L.Get(L.Top() - 1) // the value being stored (on top)
	var abs int
	if idx < 0 {
		abs = L.Top() + idx // index2stack negative arm (table below the value)
	} else {
		abs = L.Ci().Func + idx // index2stack positive arm (lapi.c:95-98)
	}
	L.Pop(1) // pop the value (the official lua_setfield's L->top.p--)
	tblRaw := L.Get(abs)
	tbl, ok := table.AsTable(tblRaw)
	if !ok {
		return raiseError(L, "attempt to index a non-table value")
	}
	return tbl.Set(L.NewString(k), v)
}

// treatstackoption mirrors treatstackoption (ldblib.c:134-140): db_getinfo's
// lua_getinfo may push the function ('f') and/or the line table ('L'); this
// moves one such object on top of the result table so setfield can store it.
// For L1 == L it rotates the object and table (exchange); for L1 != L it xmoves
// the object from L1 to L. The caller has already arranged [object, table] on
// L's stack (the object below the table).
func treatstackoption(L *runtime.State, L1 *runtime.State, fname string) error {
	if L == L1 {
		L.Rotate(-2, 1) // exchange object and table -> [table, object]
	} else {
		// The object was pushed onto L1 by lua_getinfo; move it to L. (The
		// result table is already on L.) After the move L holds [table, object].
		if err := L.XMove(L1, 1); err != nil {
			return err
		}
	}
	return setField(L, -2, fname) // object on top, table at -2
}

// getHookTable mirrors db_sethook's luaL_getsubtable(REGISTRY, HOOKKEY) +
// fresh-table initialization (ldblib.c:379-385): the registry hook table,
// created with __mode = "k" and metatable = itself when absent. The boolean is
// the official's "just created" flag (true = freshly initialized).
func getHookTable(L *runtime.State) (tbl *table.Table, created bool) {
	reg := L.Registry()
	if t, ok := table.AsTable(reg.Get(L.NewString(hookKey))); ok {
		return t, false // table already there
	}
	t := table.New()
	t.SetMetatable(t) // metatable(hooktable) = hooktable
	_ = t.Set(L.NewString("__mode"), L.NewString("k"))
	_ = reg.Set(L.NewString(hookKey), t.Wrap())
	return t, true
}
