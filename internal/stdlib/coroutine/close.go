// Package coroutine mirrors the official coroutine library (lcorolib.c).
//
// COR-005 landed coroutine.close (luaB_close, lcorolib.c:170-189) and its
// dependencies — getco's argument check (lcorolib.c:20-24) and the cross-
// thread value move (runtime.XMove, lua_xmove lapi.c:128-139). COR-006
// (library.go) lands the rest of the mirror — create/resume/wrap/yield/
// status/running/isyieldable, the auxresume/auxwrap error branches, and the
// luaopen_coroutine registration surface (NewLib, lcorolib.c:206-209) —
// verifying lcorolib.c function by function against probe goldens captured
// from the official 5.4.9 reference.
package coroutine

import (
	"errors"
	"fmt"

	"golua54/internal/runtime"
	"golua54/internal/value"
)

// CloseNative mirrors luaB_close (lcorolib.c:170-189): coroutine.close(co).
//
//	local status = auxstatus(L, co)      -- lcorolib.c:172
//	switch status:
//	  COS_DEAD, COS_YIELD:               -- lcorolib.c:174-186
//	    status = lua_closethread(co, L)
//	    if status == LUA_OK: push true; return 1
//	    else: push false; lua_xmove(co, L, 1); return 2   -- the message
//	  default (COS_NORM, COS_RUN):       -- lcorolib.c:187-188
//	    luaL_error(L, "cannot close a %s coroutine", statname[status])
//
// DEAD and SUSPENDED are the closable states. A FRESH coroutine (never
// resumed) is COS_YIELD via auxstatus's "initial state" branch (status OK,
// no frames, gettop > 0 — lcorolib.c:140-142), so it is closable (probe c03:
// true). A coroutine that died from an error carries its original status
// (ERRRUN/ERRERR) into the close pass, so close returns false + the ORIGINAL
// message and the __close methods see it as their err argument (probe p4b).
// COS_RUN (closing the running thread) and COS_NORM (running, observed from
// elsewhere) are errors. The message is raised from a C frame, so it is bare
// (no chunk:line decoration; probe c04).
func CloseNative(L *runtime.State) (int, error) {
	co, err := getco(L, "coroutine.close")
	if err != nil {
		return 0, err
	}
	status := runtime.CoroutineStatus(L, co)
	switch status {
	case runtime.CosDead, runtime.CosSuspended:
		st, cerr := co.CloseThread(L)
		var luaErr *runtime.Error
		if cerr != nil && !errors.As(cerr, &luaErr) {
			// A Go-level close failure has no official counterpart (C has no
			// Go errors — registered): ride the error channel to the host.
			return 0, cerr
		}
		if st == runtime.StatusOK {
			if err := L.Push(value.Bool(true)); err != nil {
				return 0, err
			}
			return 1, nil
		}
		if err := L.Push(value.Bool(false)); err != nil {
			return 0, err
		}
		// lua_xmove(co, L, 1) (lcorolib.c:184): move the error message from
		// co's top — ResetThread's error branch placed it at stack[1].
		if err := L.XMove(co, 1); err != nil {
			return 0, err
		}
		return 2, nil
	default:
		// normal or running coroutine (lcorolib.c:187-188).
		return 0, L.RaiseRunError(
			"cannot close a " + runtime.CoStateName(status) + " coroutine")
	}
}

// getco mirrors getco (lcorolib.c:20-24) and its luaL_argexpected message
// chain: lua_tothread(L, 1) (lapi.c:462-465) -> non-thread ->
// luaL_typeerror -> "bad argument #1 to '<fn>' (thread expected, got <type>)"
// (lauxlib.c:194-205, via luaL_argerror). A MISSING argument reads as
// LUA_TNONE — "no value": index2value returns nilvalue for a slot at/above
// top and lua_type maps an invalid slot to LUA_TNONE (probe c10).
//
// Registered divergence: the official derives <fn> dynamically (ar.name via
// lua_getinfo "n"; a local alias reports the alias, or "?" when the function
// is not found in the global table). golua54 parameterizes the name, so the
// message carries the function's canonical library name regardless of the
// binding it was called through.
func getco(L *runtime.State, name string) (*runtime.State, error) {
	if L.GetTop() < 1 {
		return nil, L.RaiseRunError(fmt.Sprintf(
			"bad argument #1 to '%s' (thread expected, got no value)", name))
	}
	v := L.Get(L.Ci().Func + 1) // argument 1, frame-relative (index2stack)
	co, ok := runtime.AsThread(v)
	if !ok {
		return nil, L.RaiseRunError(fmt.Sprintf(
			"bad argument #1 to '%s' (thread expected, got %s)", name, v.TypeName()))
	}
	return co, nil
}
