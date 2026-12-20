package runtime

// STD-007: the argument-error name seam — the official luaL_argerror's
// lua_getinfo(L, "n", &ar) query (lauxlib.c:181): the function name and
// namewhat kind of the RUNNING C function, resolved from the caller frame
// through getfuncname -> funcnamefromcall -> funcnamefromcode -> getobjname
// (ldebug.c:349-355 / 664-678 / 617-660 / 575-611). The vm package
// registers the resolver in its init (wire.go, same pattern as
// SetCallExtraNamer / SetTbcVarNamer); without one (a runtime-only embedder,
// or the runtime package's own tests) ArgName reports ("", "") and the
// stdlib layer falls back to its registered-name channel.
//
// The consumer is the METHOD arm of luaL_argerror (lauxlib.c:181-186): when
// namewhat == "method" the official does not count 'self' (arg--) and an
// adjusted index of 0 becomes the distinct "calling '<name>' on bad self"
// message. The io library's file methods (f:read, f:write, f:seek,
// f:setvbuf) make that arm their primary argument-error surface, so the
// channel lands here rather than as another per-library approximation.

// argNameResolver resolves (name, kind) for the current frame's C function
// call — the official ar.name / ar.namewhat. kind is the namewhat string
// ("method", "field", "global", "local", "upvalue", "constant", "for
// iterator", "metamethod", "hook"); name the resolved name. ("", "") is the
// official NULL arm (no name channel: a C-frame caller chain, a tail call,
// or an unresolvable operand) — callers then apply their own fallback
// (the pushglobalfuncname qualified-name scan or the "?" literal).
var argNameResolver func(L *State, ci *CallInfo) (name, kind string)

// SetArgNameResolver registers the argument-error name resolver (official
// lua_getinfo "n" from a C frame). Called once by the vm package's init;
// tests may override it temporarily (package-internal assignments).
func SetArgNameResolver(fn func(L *State, ci *CallInfo) (string, string)) {
	argNameResolver = fn
}

// getFuncName resolves the (name, kind) of the function that frame ci calls —
// the official getfuncname -> funcnamefromcall -> funcnamefromcode chain
// (ldebug.c:324-329 / 664-678 / 617-660). Two consumers share it:
// luaL_argerror's "n" query (ArgName, lauxlib.c:181) and debug.getinfo's 'n'
// option (GetInfo, ldebug.c:361-367). The frame walk and the CIST_TAIL /
// CIST_HOOKED / CIST_FIN guards live in the registered resolver — the vm
// package implements funcnamefromcode's opcode switch, which needs the
// bytecode knowledge the runtime cannot import (the dependency direction).
// Without a resolver (a runtime-only embedder) this reports the NULL arm
// ("", "").
func (L *State) getFuncName(ci *CallInfo) (name, kind string) {
	if argNameResolver == nil {
		return "", ""
	}
	return argNameResolver(L, ci)
}

// ArgName queries the resolver for the current frame. The method kind drives
// the arg-- adjustment ("do not count 'self'", lauxlib.c:182) and the
// bad-self message; the name fills "bad argument #N to '<name>' (...)"
// verbatim when non-empty.
func (L *State) ArgName() (name, kind string) {
	return L.getFuncName(L.Ci())
}
