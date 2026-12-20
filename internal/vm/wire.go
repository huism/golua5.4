package vm

import (
	"github.com/huism/golua54/internal/runtime"
)

// VM wiring (VM-003): the official call machinery is one binary —
// luaD_precall's LUA_VLCL branch (ldo.c:623-636) prepares a Lua frame and
// ccall's tail (ldo.c:661-666) runs it through luaV_execute (lvm.c:1159).
// golua54 splits the same logic across packages (vm -> runtime, so the
// runtime never sees *bytecode.Proto), which turns those two link edges into
// registration seams: runtime declares luaFramePrep/luaExecute (runtime/
// call.go "VM wiring") and the vm package registers its implementations
// here, once, at package init — the database/sql driver-registry pattern
// (write-once; runtime tests register stubs in their own package).
//
// An embedder that links internal/runtime without internal/vm keeps the
// explicit ErrUnimplemented boundary in runtime.Precall/Call: Lua-closure
// calls fail loudly instead of silently doing nothing (CLAUDE.md §6).
func init() {
	runtime.SetLuaFramePrep(func(L *runtime.State, funcIdx, nresults int) (*runtime.CallInfo, error) {
		return PrecallLua(L, funcIdx, nresults)
	})
	runtime.SetLuaExecute(func(L *runtime.State, ci *runtime.CallInfo) error {
		return Execute(L, ci)
	})
	// VM-004: the call-error operand namer (official funcnamefromcall,
	// ldebug.c:664-678) — the third seam; runtime.callError consults it for
	// the " (kind 'name')" suffix (callerr.go).
	runtime.SetCallExtraNamer(callExtraNamer)
	// VM-008: the non-closable variable namer (official checkclosemth ->
	// luaG_findlocal -> luaF_getlocalname, lfunc.c:127-131) — the fourth
	// seam; runtime.checkCloseMth consults it for the
	// "variable '<name>' got a non-closable value" message (objname.go).
	runtime.SetTbcVarNamer(tbcVarName)
	// COR-002: the yield re-entry instruction completion (official
	// luaV_finishOp, lvm.c:822-885) — the fifth seam; runtime.unroll
	// consults it when resuming into a Lua frame (resumeop.go).
	runtime.SetLuaFinishOp(finishOp)
	// STD-003: the C-API table-access seams (official lua_geti/lua_seti/
	// lua_len/lua_compare, lapi.c) — the sixth through ninth seams;
	// runtime.State.GetIndexed/SetIndexed/ObjLen/Compare consult them so
	// the stdlib layer reaches the metamethod machinery (api_table.go).
	// The synthetic frame they run under keeps the official C-caller
	// shapes: bare varinfo (ldebug.c:736) and CallNoYield metamethod
	// calls (lapi.c:1020).
	runtime.SetTableGet(tableGetImpl)
	runtime.SetTableSet(tableSetImpl)
	runtime.SetTableLen(tableLenImpl)
	runtime.SetTableCompare(compareImpl)
	// STD-007: the argument-error name resolver (official luaL_argerror's
	// lua_getinfo "n" query, lauxlib.c:180 — getfuncname/funcnamefromcall/
	// funcnamefromcode/getobjname, ldebug.c) — the tenth seam; stdlib
	// argument checks consult runtime.State.ArgName for the method arg--
	// adjustment and the bad-self message (argname.go).
	runtime.SetArgNameResolver(argNameResolver)
}
