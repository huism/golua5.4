package coroutine

// COR-006 lands the rest of the lcorolib.c mirror on top of COR-005's
// close/getco: auxresume (lcorolib.c:32-53), luaB_coresume (56-70),
// luaB_auxwrap (73-92), luaB_cocreate (95-102), luaB_cowrap (105-109),
// luaB_yield (112-114), luaB_costatus (149-153), luaB_yieldable (156-160),
// luaB_corunning (163-167), and the luaopen_coroutine registration surface
// (NewLib, 206-209). The file follows the official function order.

import (
	"errors"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// auxresume mirrors the static auxresume helper (lcorolib.c:32-53), shared
// by resume (luaB_coresume) and wrap (luaB_auxwrap): move the arguments
// onto co, run ONE resume, and move the results — or the error message —
// back onto L. Returns r >= 0 = the number of results now on L's top, or
// r = -1 = failure with the failure message on L's top (or a Go-level error
// on the channel).
//
//	if (l_unlikely(!lua_checkstack(co, narg))) {
//	  lua_pushliteral(L, "too many arguments to resume");
//	  return -1;  /* error flag */
//	}
//	lua_xmove(L, co, narg);
//	status = lua_resume(co, L, narg, &nres);
//	if (l_likely(status == LUA_OK || status == LUA_YIELD)) {
//	  if (l_unlikely(!lua_checkstack(L, nres + 1))) {
//	    lua_pop(co, nres);  /* remove results anyway */
//	    lua_pushliteral(L, "too many results to resume");
//	    return -1;  /* error flag */
//	  }
//	  lua_xmove(co, L, nres);  /* move yielded values */
//	  return nres;
//	}
//	else {
//	  lua_xmove(co, L, 1);  /* move error message */
//	  return -1;  /* error flag */
//	}
//
// Registered divergences:
//
//   - golua54's CheckStack GROWS on demand (state.go) and fails only beyond
//     the MaxStack budget, while the official lua_checkstack fails on
//     reserved-margin exhaustion — both "too many" branches are
//     budget-defensive on either side and near-unreachable in practice.
//   - A Go-level Resume failure carries no Lua-stack value (Resume's
//     documented divergence, resume.go): it rides the error channel instead
//     of the error xmove, so r == -1 pairs with rerr != nil only for the
//     two literal messages and stack-move failures.
func auxresume(L *runtime.State, co *runtime.State, narg int) (int, error) {
	if err := co.CheckStack(narg); err != nil {
		if perr := L.Push(L.NewString("too many arguments to resume")); perr != nil {
			return -1, perr
		}
		return -1, nil
	}
	if err := co.XMove(L, narg); err != nil { // lua_xmove(L, co, narg)
		return -1, err
	}
	status, nres, rerr := co.Resume(L, narg)
	if status == runtime.StatusOK || status == runtime.StatusYield {
		if err := L.CheckStack(nres + 1); err != nil {
			if perr := co.SetTop(co.Top() - nres); perr != nil { // lua_pop(co, nres)
				return -1, perr
			}
			if perr := L.Push(L.NewString("too many results to resume")); perr != nil {
				return -1, perr
			}
			return -1, nil
		}
		if err := L.XMove(co, nres); err != nil {
			return -1, err
		}
		return nres, nil
	}
	// Error branch (lcorolib.c:50-52): lua_xmove(co, L, 1) moves the error
	// value — the dead marking's object (Resume pushed it on co's stack) or
	// the precheck message (resumeError's push, ldo.c:795-802).
	var luaErr *runtime.Error
	if rerr != nil && !errors.As(rerr, &luaErr) {
		// Go-level failure: no Lua-stack value (Resume's registered
		// divergence — a diagnostic must not kill the thread) — ride the
		// error channel instead of the xmove.
		return -1, rerr
	}
	if err := L.XMove(co, 1); err != nil { // the error message
		return -1, err
	}
	return -1, nil
}

// ResumeNative mirrors luaB_coresume (lcorolib.c:56-70):
// coroutine.resume(co, ...).
//
//	co = getco(L);
//	r = auxresume(L, co, lua_gettop(L) - 1);
//	if (l_unlikely(r < 0)) {
//	  lua_pushboolean(L, 0);
//	  lua_insert(L, -2);
//	  return 2;  /* return false + error message */
//	}
//	else {
//	  lua_pushboolean(L, 1);
//	  lua_insert(L, -(r + 1));
//	  return r + 1;  /* return true + 'resume' returns */
//	}
//
// A resume FAILURE is a return value, never a raise: the (false, message)
// shape is returned (probes p03/p05/p06/msgs — pcall(coroutine.resume, ...)
// succeeds with the first result false). Only a Go-level failure rides the
// error channel (registered divergence — the official has no Go errors).
func ResumeNative(L *runtime.State) (int, error) {
	co, err := getco(L, "coroutine.resume")
	if err != nil {
		return 0, err
	}
	r, rerr := auxresume(L, co, L.GetTop()-1) // lua_gettop(L) - 1: exclude co
	if rerr != nil {
		return 0, rerr
	}
	if r < 0 {
		if err := L.Push(value.Bool(false)); err != nil {
			return 0, err
		}
		insertTop(L, L.Top()-2) // lua_insert(L, -2)
		return 2, nil
	}
	if err := L.Push(value.Bool(true)); err != nil {
		return 0, err
	}
	insertTop(L, L.Top()-(r+1)) // lua_insert(L, -(r + 1))
	return r + 1, nil
}

// auxwrap mirrors luaB_auxwrap (lcorolib.c:73-92) — the error-propagation
// wrapper coroutine.wrap installs. Unlike resume, a wrap call RAISES on
// failure (lua_error), after decorating a string error with the wrap call
// site:
//
//	co = lua_tothread(L, lua_upvalueindex(1));
//	r = auxresume(L, co, lua_gettop(L));
//	if (l_unlikely(r < 0)) {  /* error? */
//	  int stat = lua_status(co);
//	  if (stat != LUA_OK && stat != LUA_YIELD) {  /* error in the coroutine? */
//	    stat = lua_closethread(co, L);  /* close its tbc variables */
//	    lua_assert(stat != LUA_OK);
//	    lua_xmove(co, L, 1);  /* move error message to the caller */
//	  }
//	  if (stat != LUA_ERRMEM &&  /* not a memory error and ... */
//	      lua_type(L, -1) == LUA_TSTRING) {  /* ... error object is a string? */
//	    luaL_where(L, 1);  /* add extra info, if available */
//	    lua_insert(L, -2);
//	    lua_concat(L, 2);
//	  }
//	  return lua_error(L);  /* propagate error */
//	}
//	return r;
//
// The raw-status test (RawStatus, not CoroutineStatus) is load-bearing: a
// coroutine that COMPLETED normally carries status OK (resetthread leaves
// L->status = LUA_OK, lstate.c:339, and never restores it), so the second
// call on a wrap whose body errored skips the close pass and raises the
// bare precheck message (probe case3: "cannot resume dead coroutine",
// undecorated — the level-1 frame is the pcall C frame). Routing that case
// through the close pass instead would run ResetThread's success branch
// (top = stack+1) and DISCARD the message auxresume already placed on L.
//
// Registered divergences:
//
//   - The co upvalue (lua_upvalueindex(1)) has no golua54 NativeFunc
//     channel: WrapNative CAPTURES the thread in the Go closure (golua54's
//     natives carry no upvalue array — the historical harness PrintNative(out)
//     fixture used the same capture shape; STD-001 removed the fixture).
//     Observationally identical — the thread
//     is unreachable from Lua either way; debug.getupvalue exposure is a
//     Phase 8 concern.
//   - The error-value bridge: the official's resetthread re-derives the
//     error by COPYING co's top-1 (luaD_seterrorobj's default arm, ldo.c:
//     91-109 — the raise-site duplicate survives auxresume's xmove
//     decrement), then auxwrap xmove's it again: L transiently holds TWO
//     copies, the lower one unobservable garbage truncated at the
//     protection boundary. golua54's dead marking pushed exactly ONE copy
//     (COR-004), which auxresume already moved to L — so the value is put
//     BACK on co's top before CloseThread, letting ResetThread's closeErr
//     read (coro.go) see the original error. The observable end state
//     matches: the top copy is the (possibly close-replaced) error; the
//     lower one rides below it unobservable.
//   - The decoration's lua_insert+lua_concat collapses to a string replace:
//     both operands are plain strings after the type check (no __concat
//     metamethod exists for strings), so where..msg IS the concat result.
//     luaL_where's mirror is runtime.Where (error.go); a C-level-1 caller
//     yields "" (probes case3/where1: pcall(w) direct — the pcall C frame
//     carries no line; probe where4: a Lua caller decorates with its call
//     line, and error()'s own decoration nests inside — lbaselib.c:114-124).
func auxwrap(L *runtime.State, co *runtime.State) (int, error) {
	r, rerr := auxresume(L, co, L.GetTop()) // lua_gettop(L)
	if r >= 0 {
		return r, nil // results already on L
	}
	if rerr != nil {
		return 0, rerr // Go-level failure — ride the error channel
	}
	var stat runtime.ThreadStatus = co.RawStatus() // lua_status(co)
	if stat != runtime.StatusOK && stat != runtime.StatusYield {
		// Error in the coroutine: close its tbc variables (they see the
		// error as their err argument) and move the re-placed error object.
		v := L.Get(L.Top() - 1) // the error value auxresume moved to L
		if err := co.Push(v); err != nil {
			return 0, err // bridge: restore it on co's top for ResetThread
		}
		st, cerr := co.CloseThread(L) // lua_closethread(co, L)
		var luaErr *runtime.Error
		if cerr != nil && !errors.As(cerr, &luaErr) {
			// Go-level close failure — ride the error channel (registered,
			// same policy as CloseNative, close.go).
			return 0, cerr
		}
		stat = st
		if err := L.XMove(co, 1); err != nil {
			return 0, err
		}
	}
	if stat != runtime.StatusErrMem {
		if top := L.Top() - 1; L.Get(top).IsString() {
			// luaL_where(L, 1) + lua_insert(L, -2) + lua_concat(L, 2) —
			// collapsed to the string replace (registered divergence).
			L.Set(top, L.NewString(L.Where(1)+L.Get(top).Str()))
		}
	}
	return 0, L.Raise(L.Get(L.Top() - 1)) // lua_error(L)
}

// cocreate is the luaB_cocreate body (lcorolib.c:95-102), shared by create
// and wrap:
//
//	luaL_checktype(L, 1, LUA_TFUNCTION);
//	NL = lua_newthread(L);
//	lua_pushvalue(L, 1);  /* move function to NL */
//	lua_xmove(L, NL, 1);
//	return 1;  /* the new thread stays on L's top */
//
// On success the new thread's VALUE sits on L's top (the official `return 1`
// result) and the body function has been MOVED onto the new thread's stack
// (the resume geometry: the body is the single pushed value above the base
// sentinel — NewCoroutine's shape, harness.go).
//
// name is the qualified fallback of the official's dual name channel
// (lauxlib.c:180-190, the A1 seam — lauxlib.go): a Lua call site resolves
// the bare field name (probe cor4/cor5: coroutine.wrap(42) reports 'wrap',
// coroutine.create(42) reports 'create'), and the C-boundary NULL arm takes
// the package.loaded scan shape the official's pushglobalfuncname produces
// ('coroutine.wrap' / 'coroutine.create' — probe w6's pcall-boundary
// observations).
func cocreate(L *runtime.State, name string) (*runtime.State, error) {
	v, _ := stackArg(L, 1) // argument 1, frame-relative (index2value)
	if _, ok := runtime.AsFunction(v); !ok {
		// Official: luaL_checktype(L, 1, LUA_TFUNCTION) -> tag_error ->
		// luaL_typeerror (a missing argument reads LUA_TNONE -> "no value").
		return nil, typeError(L, 1, name, "function")
	}
	// SEC-001: the coroutine cap gates the creation entry — the official
	// lua_newthread has no counterpart (a golua54 restricted-mode budget,
	// ADR-0010): at the cap the raise is the lcorolib house style
	// ("too many active coroutines"), decorated and catchable like every
	// Lua error. The cap check precedes the slot take (NewThread).
	// SEC-002 adds the memory-budget dimension: the birth-thread estimate
	// projects before anything is created (the same caliber NewThread's
	// Link charge accounts).
	err := L.CheckCoroutineLimit()
	if err == nil {
		err = L.CheckNewThreadMemory()
	}
	if err != nil {
		return nil, err
	}
	nl := runtime.NewThread(L) // lua_newthread
	if err := L.Push(runtime.NewThreadValue(nl)); err != nil {
		return nil, err
	}
	if err := L.Push(v); err != nil { // lua_pushvalue(L, 1)
		return nil, err
	}
	if err := nl.XMove(L, 1); err != nil { // lua_xmove(L, NL, 1)
		return nil, err
	}
	return nl, nil
}

// CreateNative mirrors luaB_cocreate (lcorolib.c:95-102): coroutine.create(f)
// returns the new thread, suspended in the initial state (probe p01: status
// "suspended" before the first resume).
func CreateNative(L *runtime.State) (int, error) {
	if _, err := cocreate(L, "coroutine.create"); err != nil {
		return 0, err
	}
	return 1, nil // the thread value sits on top
}

// WrapNative mirrors luaB_cowrap (lcorolib.c:105-109):
//
//	luaB_cocreate(L);
//	lua_pushcclosure(L, luaB_auxwrap, 1);
//	return 1;
//
// The official's pushcclosure CONSUMES the thread value as upvalue 1;
// golua54's NativeFunc has no upvalue channel, so the Go closure captures
// the thread (registered divergence — auxwrap's doc) and the thread value
// is popped, leaving the closure as the single result exactly like the
// official.
func WrapNative(L *runtime.State) (int, error) {
	co, err := cocreate(L, "coroutine.wrap")
	if err != nil {
		return 0, err
	}
	if err := L.SetTop(L.Top() - 1); err != nil { // pop: pushcclosure consumes it
		return 0, err
	}
	if err := L.Push(runtime.WrapFunction(&runtime.Function{Native: func(L *runtime.State) (int, error) {
		return auxwrap(L, co)
	}})); err != nil {
		return 0, err
	}
	return 1, nil
}

// YieldNative mirrors luaB_yield (lcorolib.c:112-114):
//
//	return lua_yield(L, lua_gettop(L));
//
// Every value on the stack is yielded; the resumer receives them as the
// yield expression's results, and the next resume's arguments become the
// yield's return values (probe p01: yield(1,2,3) -> resume returns
// true 1 2 3; resume(co,"x","y") -> the body sees "x","y",nil). The
// yieldable guard fires inside runtime.Yield (ldo.c:905-913): the main
// thread raises "attempt to yield from outside a coroutine" (suite
// coroutine.lua:14: assert(not pcall(coroutine.yield))), a non-yieldable
// coroutine position raises "attempt to yield across a C-call boundary".
// The suspension rides the *YieldError sentinel up the Go chain to the
// resume boundary (YieldK's documented mechanism).
func YieldNative(L *runtime.State) (int, error) {
	return 0, L.Yield(L.GetTop()) // lua_gettop(L) = the yielded value count
}

// StatusNative mirrors luaB_costatus (lcorolib.c:149-153):
//
//	co = getco(L);
//	lua_pushstring(L, statname[auxstatus(L, co)]);
//	return 1;
//
// The four-state vocabulary (statname, lcorolib.c:123-124) is CoStateName's
// table; auxstatus is runtime.CoroutineStatus (coro.go). Probe p01: fresh ->
// "suspended", yielded -> "suspended", completed -> "dead"; probe p03:
// status(main) from main itself -> "running" (the self branch).
func StatusNative(L *runtime.State) (int, error) {
	co, err := getco(L, "coroutine.status")
	if err != nil {
		return 0, err
	}
	status := runtime.CoroutineStatus(L, co)
	if err := L.Push(L.NewString(runtime.CoStateName(status))); err != nil {
		return 0, err
	}
	return 1, nil
}

// YieldableNative mirrors luaB_yieldable (lcorolib.c:156-160):
//
//	co = lua_isnone(L, 1) ? L : getco(L);
//	lua_pushboolean(L, lua_isyieldable(co));
//	return 1;
//
// With no argument the query targets the RUNNING thread (probe p04:
// isyieldable() = false on the main thread; a fresh coroutine = true —
// coroutines are born yieldable, NewThread's noyield-mark clear).
func YieldableNative(L *runtime.State) (int, error) {
	target := L // lua_isnone(L, 1) ? L : getco(L)
	if L.GetTop() >= 1 {
		co, err := getco(L, "coroutine.isyieldable")
		if err != nil {
			return 0, err
		}
		target = co
	}
	if err := L.Push(value.Bool(target.Yieldable())); err != nil {
		return 0, err
	}
	return 1, nil
}

// RunningNative mirrors luaB_corunning (lcorolib.c:163-167):
//
//	int ismain = lua_pushthread(L);
//	lua_pushboolean(L, ismain);
//	return 2;
//
// lua_pushthread (lapi.c:624-630) pushes L's thread object — the official
// thread GC object IS the LX header, one per lua_State — and returns the
// ismain flag (G(L)->mainthread == L). NewThreadValue's per-State cache
// keeps the identity: coroutine.running() == coroutine.running() (suite
// coroutine.lua:788). Probe p03: on main -> (thread, true).
func RunningNative(L *runtime.State) (int, error) {
	if err := L.Push(runtime.NewThreadValue(L)); err != nil {
		return 0, err
	}
	if err := L.Push(value.Bool(L.IsMain())); err != nil {
		return 0, err
	}
	return 2, nil
}

// insertTop mirrors lua_insert (lua.h:401: lua_rotate(L, idx, 1); the
// rotate machinery, lapi.c:241-252) for the negative-index forms resume
// uses: move the top value down to absolute index dst, shifting the values
// above dst up one slot. The official's api_check bounds (dst within the
// frame) hold by construction at both call sites (dst = Top()-2 and
// Top()-(r+1), both at or above the frame base).
func insertTop(L *runtime.State, dst int) {
	v := L.Get(L.Top() - 1)
	for i := L.Top() - 1; i > dst; i-- {
		L.Set(i, L.Get(i-1))
	}
	L.Set(dst, v)
}

// NewLib builds the coroutine library table — the luaopen_coroutine surface
// (lcorolib.c:206-209): luaL_newlib over co_funcs (lcorolib.c:192-201), in
// the official registration order:
//
//	create      -> luaB_cocreate    (lcorolib.c:95-102)
//	resume      -> luaB_coresume    (lcorolib.c:56-70)
//	running     -> luaB_corunning   (lcorolib.c:163-167)
//	status      -> luaB_costatus    (lcorolib.c:149-153)
//	wrap        -> luaB_cowrap      (lcorolib.c:105-109)
//	yield       -> luaB_yield       (lcorolib.c:112-114)
//	isyieldable -> luaB_yieldable   (lcorolib.c:156-160)
//	close       -> luaB_close       (lcorolib.c:170-189, COR-005)
//
// The official luaL_newlib creates a plain table and registers the
// functions — 5.4 dropped 5.3's __index metatable shim. Phase 8 wires this
// into the standard-library loader (require'coroutine'); the test harness
// registers the table directly in NewEnv (COR-006). The State parameter is
// the GC-010 charge channel: the registration keys go through L.NewString
// (the official lua_pushstring bills on intern miss, lauxlib.c:344-352).
func NewLib(L *runtime.State) (value.Value, error) {
	lib := table.New()
	entries := []struct {
		name string
		fn   runtime.NativeFunc
	}{
		{"create", CreateNative},
		{"resume", ResumeNative},
		{"running", RunningNative},
		{"status", StatusNative},
		{"wrap", WrapNative},
		{"yield", YieldNative},
		{"isyieldable", YieldableNative},
		{"close", CloseNative},
	}
	for _, e := range entries {
		if err := lib.Set(L.NewString(e.name),
			runtime.WrapFunction(&runtime.Function{Native: e.fn})); err != nil {
			return value.Nil(), err
		}
	}
	return lib.Wrap(), nil
}
