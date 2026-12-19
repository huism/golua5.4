// Package lua is the public embedding API of golua54 (ADR-0006): the
// boundary through which Go hosts drive the interpreter — state lifecycle,
// the low-level stack API, value exchange, and the Check* argument-
// validation family.
//
// # Ownership and concurrency
//
// A State is owned by a single goroutine: the official lua_State carries
// no internal locking, and golua54 mirrors that — concurrent use of one
// State from multiple goroutines is a data race and not supported.
// Multiple independent States may run in parallel (each owns its runtime
// state and GC group; the CLI and the test harnesses follow this pattern).
//
// # Lifecycle
//
// NewState builds a state; Options bind the host I/O channels (the
// official stdio caliber defaults to the process's os.Stdin/os.Stdout/
// os.Stderr). Close tears the state down — the official lua_close mirror:
// frames unwind, <close> finalizers run protected, every object is freed
// — and is idempotent. Post-close behavior is defined, never a panic:
//
//   - every mutating operation (Push, Pop, Set, SetTop, Insert, Remove,
//     the Check* family) returns ErrStateClosed;
//   - every query answers with the empty-state value: Top() == 0, Get
//     yields Nil, Type yields TypeNone, the Is* family yields false.
//
// Closing the MAIN handle tears the whole group down (the official
// lua_close caliber); the coroutine handles of a torn-down group are then
// dead — the host must not use them (the official leaves
// use-after-lua_close undefined; the runtime drops the dead references,
// so nothing is physically corrupted, but running freed objects is not
// defined behavior). On a COROUTINE handle Close marks only that handle
// (registered deviation below): group teardown is the main handle's
// responsibility, and the coroutine's own lifetime is GC-managed —
// unanchored it is reclaimed like any object, anchored it lives as long
// as its anchor, CloseThread is the explicit release.
//
// Resource limits (ADR-0010) attach to NewState in a later Phase 10 task;
// WithContext binds a cancellation context whose expiry aborts the running
// evaluation as an error carrying the context's error (errors.Is reaches
// through the boundary).
//
// # Index caliber
//
// Stack indices follow the official C API caliber (index2stack,
// lapi.c:93-107; pinned by probe 2026-12-18 against the Lua 5.4.9
// reference build): positive indices address the frame's function slot
// plus the index — at host level (the base frame) index 1 is the first
// pushed value, inside a native-function frame index 1 is the first
// argument; negative indices count from the top (-1 is the top element).
// Index 0 and out-of-range indices are invalid (the official api_check
// "invalid index" arm); golua54 validates and reports instead of relying
// on the official debug-build assertions.
//
// # Stack operations
//
// SetTop, Pop, and Remove follow the official caliber exactly: lua_pop IS
// lua_settop(-(n)-1) (lua.h:405) and lua_remove IS rotate + lua_pop(1)
// (lua.h:403), so all three route through one close-aware settop
// implementation — truncation runs the popped region's <close> finalizers
// first (lapi.c:200-203), and a failing finalizer propagates its error
// before the truncation lands, leaving the stack state clean.
//
// # Error model
//
// All failable APIs return errors — the official longjmp channel becomes
// a Go error (ADR-0008). The host-facing error types of API-001 are in
// errors.go: ErrStateClosed (use after Close), OpError (stack-operation
// argument out of range), TypeError (Check* validation, carrying the
// official message body verbatim). Lua error values surfacing from
// evaluation are wrapped as *lua.Error with the official decoration rules
// (API-002). Go panics escaping host callbacks are caught at protection
// boundaries and converted to errors, never crossing the API surface.
//
// # Official correspondence and documented deviations
//
// Semantics mirror the official C API (lua.h/lauxlib.h) wherever the two
// interact. The deliberate deviations, registered here and in
// docs/compatibility/embedding.md (API-004):
//
//   - Push returns an error on stack exhaustion; the official raw pushes
//     assume reserved margin and longjmp "stack overflow".
//   - Get peeks without pushing; the official lua_get pushes a copy
//     (compose Get+Push for that pattern).
//   - Set writes a slot in place; the official has no raw in-place write
//     (the closest is lua_replace's top-to-index move).
//   - TypeError carries the official "X expected, got Y" body verbatim
//     with an "index N: " prefix in place of the official
//     "bad argument #N to 'func'" wrapper — a host-level call has no C
//     function context to name.
//   - The Is* family keeps the official per-function caliber exactly:
//     lua_isnumber counts numeric strings (the tonumber macro's l_strton
//     arm, lapi.c:309-313), lua_isstring counts strings and numbers
//     (cvt2str = ttisnumber, lvm.h:17), lua_isuserdata counts full and
//     light userdata (lapi.c:322-325).
//   - The Value accessors (Int/Float/Str/Bool) implement the official
//     lua_tointeger/lua_tonumber/lua_tostring/lua_toboolean chains,
//     including the string-coercion arms and the official failure
//     defaults (0 / "").
//
// # API-003 surfaces: coroutines, references, userdata, hooks
//
// The coroutine surface mirrors lua_newthread/lua_resume/lua_yield/
// lua_closethread behind the coroutine library's stack dances (auxresume,
// luaB_close): CreateThread anchors the thread value on the creator's
// stack exactly like lua_newthread (lstate.c:303-304) — the Go handle is
// invisible to the Lua-layer collector, so anchoring is the host's job
// (pop the anchor, or hold a Reference). Resume's "too many arguments to
// resume" is the coroutine library's caliber (auxresume's lua_checkstack);
// the official's "too many results to resume" has no counterpart (results
// travel in a Go slice). A Go-level failure inside a resumed body passes
// through with NO dead marking (the official has no Go-error channel; a
// diagnostic must not kill the thread). Yield on a frame-less handle
// reports an explicit Go error (the official lua_yield on a non-running
// thread is C-API misuse, undefined).
//
// The reference surface mirrors luaL_ref/luaL_unref verbatim (the registry
// free-list caliber, lauxlib.c:663-713): GetRef is RAW — a released
// reference reads the stale value its Unref left (the official does not
// nil the slot). The userdata surface mirrors lua_newuserdatauv/
// lua_getmetatable/lua_setmetatable; SetMetatable rejects kinds other
// than table, userdata and string — the official type-global G->mt[ttype]
// slots are unimplemented beyond strings (report loudly, never fake
// success). The hook surface mirrors lua_sethook with the event/mask
// vocabulary of lua.h.
//
// The GoFunc and HookFn State parameter is the view of the RUNNING
// thread: a native function or hook invoked inside a coroutine body acts
// on that coroutine's own stack (Yield/Resume/IsYieldable), sharing the
// creator's cancellation context.
package lua
