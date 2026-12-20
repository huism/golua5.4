package vm

// STD-007: the argument-error name resolver registered through the runtime
// seam (runtime.SetArgNameResolver, wire.go — the tenth seam). It answers
// the official luaL_argerror's lua_getinfo(L, "n", &ar) query
// (lauxlib.c:181): the function name and namewhat kind of the running C
// function, resolved from the CALLER frame through getfuncname ->
// funcnamefromcall -> funcnamefromcode -> getobjname (ldebug.c:349-355 /
// 664-678 / 617-660 / 575-611).
//
// The stdlib layer consumes it for the method arm of luaL_argerror: the
// arg-- adjustment ("do not count 'self'", lauxlib.c:181-186) and the
// distinct "calling '<name>' on bad self (<msg>)" message when the failing
// argument IS self (lauxlib.c:183-185). The io library's file methods make
// that arm their primary argument-error surface (probe i13: f:read("%d")
// reports #1 where the plain form reports #2).
//
// The ("", "") answer is the official NULL arm (ar.name == NULL): the
// caller chain reaches no Lua frame, the frame is a tail call, or the
// operand resolves to no name. Each stdlib library then applies its own
// fallback — the official's pushglobalfuncname (lauxlib.c:150-167): the
// findfield qualified-name scan of package.loaded (the "io.open" shape) or
// the "?" literal (the file-method shape — the method table is not a field
// of any loaded module, so the scan cannot reach it).
//
// Documented boundaries:
//   - CIST_TAIL (the getfuncname guard, ldebug.c:326): implemented — the VM
//     sets CistTail on tail-entered frames (exec_call.go), so a tail-called
//     function reports no name, matching the official.
//   - CIST_HOOKED / CIST_FIN (funcnamefromcall, ldebug.c:668-673): both
//     status bits are tested on the caller frame. CistHooked is armed by
//     HookDispatch (hook.go) and CistFin by the finalizer engine (gcfin.go),
//     so a function called from inside a hook reports ("?", "hook") and one
//     called from a finalizer reports ("__gc", "metamethod").
//   - currentpc == SavedPc: the official reads savedpc-1 semantics — the
//     documented observationally-equivalent equivalence (objname.go header)
//     applies here as well.

import (
	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/runtime"
)

// argNameResolver implements the runtime seam for an arbitrary frame (ci):
// luaL_argerror consults it for the current C frame (runtime.ArgName), and
// debug.getinfo's 'n' option for any frame GetStack resolves
// (runtime.getFuncName -> GetInfo). The official chain, verbatim:
//
//	getfuncname(L, ci):                 ldebug.c:324-329
//	  if (ci && !(ci->callstatus & CIST_TAIL))
//	    funcnamefromcall(L, ci->previous, name)
//	  else NULL
//	funcnamefromcall:                   ldebug.c:664-678
//	  CIST_HOOKED   -> ("hook", "?")
//	  CIST_FIN      -> ("metamethod", "__gc")
//	  isLua(ci)     -> funcnamefromcode(p, currentpc, name)
//	  else          -> NULL                     (the C-frame caller chain)
//	funcnamefromcode:                   ldebug.c:617-660
//	  OP_CALL/OP_TAILCALL -> getobjname(p, pc, A) — the function operand's
//	                          name: local/upvalue/constant (basicgetobjname)
//	                          or field/global/method via the writer
//	                          instruction (the OP_SELF arm -> "method" +
//	                          the bare method key, ldebug.c:604-607)
//	  OP_TFORCALL   -> ("for iterator", "for iterator")
//	  the metamethod ops -> ("metamethod", tmShortName(event))
//	  default       -> NULL
func argNameResolver(L *runtime.State, ci *runtime.CallInfo) (string, string) {
	// getfuncname (ldebug.c:324-329): a known calling function? The guard is
	// CIST_TAIL on the introspected frame itself — a tail-entered frame has no
	// resolvable name. ci may be a Lua or a C frame (debug.getinfo 'n'
	// introspects arbitrary frames via GetStack; luaL_argerror the current C
	// frame), so there is no isLua(ci) restriction here.
	if ci == nil || ci.Status&runtime.CistTail != 0 {
		return "", "" // no way to find a name (ldebug.c:326-328)
	}
	// ci.Prev is the chain INDEX of the caller frame (the base sentinel —
	// frame 0 — is the walk terminus; a native called straight from it has
	// no Lua caller). Defensive bounds: the chain never reaches outside the
	// frame slice.
	prevIdx := ci.Prev
	if prevIdx < 0 || prevIdx >= L.FrameCount() {
		return "", ""
	}
	prev := L.Frame(prevIdx)
	// funcnamefromcall (ldebug.c:664-678), tested against the caller frame.
	if prev.Status&runtime.CistHooked != 0 { // was it called inside a hook?
		return "?", "hook"
	}
	if prev.Status&runtime.CistFin != 0 { // was it called as a finalizer?
		return "__gc", "metamethod" // report it as such
	}
	if !prev.IsLua() {
		return "", "" // funcnamefromcall's non-Lua arm -> NULL
	}
	f, ok := runtime.AsFunction(L.Get(prev.Func))
	if !ok || f.Closure == nil {
		return "", "" // defensive: a Lua frame always holds a closure
	}
	proto, ok := f.Closure.Proto.(*bytecode.Proto)
	if !ok {
		return "", ""
	}
	pc := prev.SavedPc
	if pc < 0 || pc >= len(proto.Code) {
		return "", ""
	}
	switch proto.Code[pc].Opcode() {
	case bytecode.OpCall, bytecode.OpTailcall:
		// funcnamefromcode OP_CALL/OP_TAILCALL (ldebug.c:619-622): name the
		// function operand (register A) — the same getobjName the call-error
		// namer uses (callerr.go), but here the kind drives the arg-- and
		// the name fills the message's function name.
		kind, name := getObjName(proto, proto.Code, pc, proto.Code[pc].A())
		return name, kind
	case bytecode.OpTforcall:
		return "for iterator", "for iterator" // ldebug.c:628-631
	case bytecode.OpSelf, bytecode.OpGettabup, bytecode.OpGettable,
		bytecode.OpGeti, bytecode.OpGetfield:
		return tmShortName(tmIndex), "metamethod" // ldebug.c:632-636
	case bytecode.OpSettabup, bytecode.OpSettable, bytecode.OpSeti,
		bytecode.OpSetfield:
		return tmShortName(tmNewindex), "metamethod" // ldebug.c:637-639
	case bytecode.OpMmBin, bytecode.OpMmBinI, bytecode.OpMmBinK:
		// ldebug.c:640-643: tm = GETARG_C(i). An out-of-range event is a
		// hand-built shape (the official would index tmname[] out of bounds
		// — UB); report no name (the NULL arm) instead.
		if event := proto.Code[pc].C(); event >= 0 && event < numTMEvents {
			return tmShortName(event), "metamethod"
		}
		return "", ""
	case bytecode.OpUnm:
		return tmShortName(tmUnm), "metamethod" // ldebug.c:644
	case bytecode.OpBnot:
		return tmShortName(tmBnot), "metamethod" // ldebug.c:645
	case bytecode.OpLen:
		return tmShortName(tmLen), "metamethod" // ldebug.c:646
	case bytecode.OpConcat:
		return tmShortName(tmConcat), "metamethod" // ldebug.c:647
	case bytecode.OpEq:
		return tmShortName(tmEq), "metamethod" // ldebug.c:648
	case bytecode.OpLt, bytecode.OpLti, bytecode.OpGti:
		return tmShortName(tmLt), "metamethod" // ldebug.c:650
	case bytecode.OpLe, bytecode.OpLei, bytecode.OpGei:
		return tmShortName(tmLe), "metamethod" // ldebug.c:651
	case bytecode.OpClose, bytecode.OpReturn:
		return tmShortName(tmClose), "metamethod" // ldebug.c:652
	}
	return "", "" // ldebug.c:653-654: no reasonable name
}
