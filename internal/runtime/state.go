// Package runtime implements the Lua runtime foundation (Phase 3,
// ADR-0008): the thread state with its explicit register stack and call
// frames, the function object model, the call machinery (precall/poscall/
// moveresults), Lua error values as first-class objects, and protected-call
// boundaries. It mirrors the official 5.4.9 structures (lstate.h, ldo.c,
// lapi.c, ldebug.c) with Go-ized representations: stack positions are
// indices (relocation-safe by construction, replacing the official
// savestack/restorestack offset dance), and error propagation is explicit
// control flow (functions return *Error) instead of setjmp/longjmp — the
// ADR-0008 rule that panic/recover is only a safety net.
//
// The VM (Phase 4) plugs Lua-function execution into these primitives
// through the registration seams in call.go (SetLuaFramePrep / SetLuaExecute,
// the golua54 form of the official ldo.c <-> lvm.c link edges): Precall
// prepares a Lua frame through the registered seam and returns it for the
// caller to execute, exactly like the official luaD_precall contract
// (ldo.c:614); Call (ccall) executes prepared frames through the registered
// luaV_execute seam (ldo.c:666-669).
//
// Official structure mapping (line numbers against the 5.4.9 reference):
//
//	official                        golua54              notes
//	lua_State (lstate.h)            State                per-thread context
//	CallInfo (lstate.h)             CallInfo             CIST_C bit; SavedPc for VM
//	base_ci / stack[0]              frames[0] sentinel   func slot 0, Top=1+MinStack
//	stack[] + stackpos              L.stack + top        indices, growth-safe
//	lua_CFunction (lua.h)           NativeFunc           (nres, err) explicit
//	LClosure/CClosure (lobject.h)   Function             Closure/Native payloads
//	luaD_call (ldo.c:672)           Call                 nCcalls budget + checkCStack
//	luaD_precall (ldo.c:614)        Precall              dispatch contract
//	luaF_findupval/close (lfunc.c)  FindUpvalue/CloseUpvalues  upvalue lifecycle
//	luaV_execute (lvm.h, ldo.c:668) SetLuaExecute        VM execution seam
//	poscall/moveresults (ldo.c:511/459) poscall/moveResults  four-way adjustment
//	luaD_pcall (ldo.c:976)          Pcall                save/restore boundary
//	lua_rawrunprotected             protectedRun         panic → Lua error safety net
//	lua_errfunc slot (lapi.c)       SetErrfunc/ErrfuncSlot caller-managed (xpcall: Ph8)
//	luaE_incCstack/checkCstack      checkCStack          lstate.c:170 thresholds
//	(luaD_tryfuncTM)                — (Phase 5)          __call metamethod
//	luaG_runerror/typeerror         raiseRunError        isLua decoration rule
//	(ldebug.c:848)                  /callError
//	luaG_errormsg (ldebug.c:836)    applyErrfunc         handler replaces error
//	luaD_throw/seterrorobj          *Error channel       + boundary error object
//	luaL_where (lauxlib.c) +        Where                level → frame decision table
//	lua_getstack (ldebug.c:163)
//	luaO_chunkid (lobject.c:567)    ChunkID              60-byte cap, '='/'@'/plain
//	luaD_shrinkstack (ldo.c:990)    shrinkStack          stack recovery after overflow
//	L->status (lua.h:48-54)         status/ThreadStatus  thread codes (COR-001)
//	lua_newthread (lstate.c:293)    NewThread            coroutine thread (COR-001)
//	L == G(L)->mainthread (lstate.c:387) IsMain          main-thread test (COR-001)
//	lua_gettop (lapi.c:176-178)     GetTop               RELATIVE top (COR-001)
//	lua_getstack level 0 (ldebug.c:170) HasFrames        frame probe (COR-001)
//	auxstatus (lcorolib.c:127-146)  CoroutineStatus      four-state machine (COR-001)
//	luaE_resetthread (lstate.c:330) ResetThread          thread unwind base (COR-001)
//	nyci/yieldable (lstate.h:104-117) nyciInc/Yieldable  noyield marker (COR-001)
//	incnny (lstate.c:382)             incnnyInc          main non-yieldable mark (COR-002)
//	lua_yieldk (ldo.c:901-929)        Yield              suspension (COR-002, resume.go)
//	lua_resume (ldo.c:861-893)        Resume             resume entry (COR-002, resume.go)
//	luaD_rawrunprotected (ldo.c:135)  rawRunProtected    net + count restore (COR-002)
package runtime

import (
	"io"
	"os"
	"sync/atomic"

	"github.com/huism/golua54/internal/gc"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// Stack and call-depth budgets mirror the official defaults
// (luaconf.h:749, llimits.h:255, lstate.h:142-147, ldo.c:196). The values
// are observable through error behavior (the depth at which "stack
// overflow" and "C stack overflow" fire), so they must track the reference
// build (LUAI_IS32INT branch: LUAI_MAXSTACK = 1000000 on the reference
// toolchain). The SEC phase (ADR-0010) will make the budgets configurable.
const (
	// MinStack is LUA_MINSTACK (lua.h:80): the free space guaranteed above
	// top for a C function's results (precallC reserves it, ldo.c:542).
	MinStack = 20
	// BasicStackSize is BASIC_STACK_SIZE = 2*LUA_MINSTACK (lstate.h:145):
	// the initial usable stack size.
	BasicStackSize = 2 * MinStack
	// ExtraStack is EXTRA_STACK (lstate.h:142): the official emergency
	// margin beyond the usable size. golua54 bound-checks every push
	// instead of relying on the margin (Push grows the stack), so the
	// margin is absorbed into the usable size on growth; behavior is
	// equivalent.
	ExtraStack = 5
	// MaxStack is LUAI_MAXSTACK (luaconf.h:749, 32-bit-int branch): the
	// usable stack size cap. Growing beyond it raises "stack overflow".
	MaxStack = 1000000
	// ErrorStackSize is ERRORSTACKSIZE = LUAI_MAXSTACK + 200 (ldo.c:196):
	// the stack is resized to this on overflow so the error message can
	// still be built; further growth while handling it raises "error in
	// error handling" (ldo.c:271-277).
	ErrorStackSize = MaxStack + 200
	// MaxCCalls is LUAI_MAXCCALLS (llimits.h:255): the nested non-yieldable
	// C-call depth cap. Reaching it raises "C stack overflow" (lstate.c:170).
	MaxCCalls = 200
)

// State is a Lua thread (the official lua_State): the execution context
// owning the explicit register stack, the call-frame chain, and the
// per-thread error state. One State belongs to one goroutine at a time
// (ADR-0006); goroutines are not used for coroutines (ADR-0005).
//
// Stack representation: L.stack is the usable region (len = stacksize in
// official terms); positions are int indices, so stack growth (a fresh
// slice) never invalidates them — the Go analog of the official
// StkIdRel offsets (relstack/correctstack, ldo.c:162-193). value.Value
// holds *Object pointers, which Go's GC keeps alive as roots.
//
// Error discipline: every operation that can fail returns a *Error (the
// Lua error value); internal invariants (index ranges) are programming
// errors and panic per ADR-0008 case (a), converted at protection
// boundaries.
type State struct {
	stack []value.Value // usable register stack region
	top   int           // index of the first free slot (official L->top)

	frames []*CallInfo // frames[0] = base sentinel (official L->base_ci, lstate.c:194-205)
	ci     int         // index of the current frame (official L->ci)

	// nCCalls is the official L->nCcalls (lstate.h:100-117): the LOW 16 bits
	// count nested C-originated calls (getCcalls), the HIGH 16 bits count
	// non-yieldable calls in flight (the nyci addend of luaD_callnoyield).
	// Yieldable reports the high half; see Call/CallNoYield (call.go).
	nCCalls int

	// status is the official L->status (lua.h:48-54): the thread's coroutine
	// state (LUA_OK / LUA_YIELD / error codes). Set by preinit_thread
	// (LUA_OK, lstate.c:268), the yield/resume path (COR-002), and COR-004's
	// dead marking; read by the auxstatus state machine (coro.go).
	status ThreadStatus

	// mainthread is the official G(L)->mainthread (lstate.c:387): the main
	// thread of the group. Every thread of a group shares it — coroutines
	// inherit the creator's link (NewThread), so nested creation still
	// points at the true main. IsMain reports L == mainthread; consumers
	// are corunning's ismain flag and yield's message distinction
	// (ldo.c:908-913).
	mainthread *State

	// interrupt is the group-shared cancellation hook cell (API-003,
	// ADR-0010): the VM checks the hook at instruction boundaries and the
	// call machinery checks it on native return — the "context cancellation
	// runs through the native-call contract" surface. The cell is shared by
	// every thread of a group (newState: the main thread creates it, a
	// coroutine inherits the creator's pointer — the same group-sharing
	// pattern as gc.Group and the mainthread link): a host binding a
	// context to the owner state reaches every coroutine the group spawns,
	// whenever it was created, and the CLI's SIGINT / budget seams install
	// one hook the whole group polls. The official has no counterpart (no
	// budget machinery exists upstream); the cell starts empty, so
	// CheckInterrupt is a single atomic load with no branch (ADR-0010's
	// near-zero-overhead default mode).
	interrupt *interruptCell

	// interruptRaising marks the window inside raiseInterrupt's errfunc
	// dispatch: a hook that is still installed (the context-cancellation
	// caliber — the official has no analogue) must not re-fire into its own
	// error handling, or the handler's replacement result would be replaced
	// again and the nested raises bound out to "error in error handling"
	// (MaxCCalls/10*11, error.go). The flag is per-State: the raise unwinds
	// this thread's stack, and the group's threads run one at a time
	// (coroutines suspend/resume), so no other thread observes the window.
	interruptRaising atomic.Bool

	// budget is the group-shared resource-budget cell (SEC-001, ADR-0010):
	// nil unless a restricted-mode budget is configured (ApplyLimits on the
	// main thread), inherited by every coroutine through newState — the
	// same group-sharing pattern as the interrupt cell. With no cell the
	// budget gates (CheckBudget, CheckCoroutineLimit) are single nil
	// checks: ADR-0010's near-zero-overhead default mode.
	budget *budgetCell

	// caps is the group-shared capability-trimming policy (SEC-003,
	// ADR-0010): nil unless WithCapabilities installed a policy on the
	// main thread, inherited by every coroutine through newState (the
	// group caliber — a coroutine runs under its creator's policy). The
	// policy is immutable after installation; with no policy every trim
	// gate is a single nil check (the default-mode discipline).
	caps *capabilityPolicy

	// libValues is the group-private library value cache: one map per
	// lua_State group — the main thread creates it eagerly, coroutines
	// inherit the creator's pointer through newState (the group-sharing
	// pattern of interrupt/budget/caps). Consumers: the base library's
	// canonical values (STD-012 — ipairsaux/next, the official VLCF
	// light-C-function identity mirrors). The official C function
	// pointers are bare values with no GC object (lua.h:382,
	// lvm.c:597); golua54 represents functions as ref objects, so a
	// canonical value is ONE ref object per group. Process-level sharing
	// put the same GC header into two groups' mark traversals and raced
	// them — the GC ownership invariant is one object per group.
	// Single-goroutine contract + coroutine suspension alternation: a
	// plain map, no lock.
	libValues map[string]value.Value

	// threadCounted marks this thread as holding a slot in the group's
	// live-coroutine count (takeCoroutineSlot / releaseThreadCount,
	// budget.go): set at NewThread when the budget cell exists, cleared on
	// the first permanent finish — completion, error death, close, or GC
	// reclamation. The bool makes the release idempotent.
	threadCounted bool

	// maxStack is the usable stack-slot cap of this thread — the
	// configured MaxStackSlots or the official default (MaxStack,
	// LUAI_MAXSTACK). growStack and the overflow arm read the thread's
	// own cap; newState copies the creator's value (the ceiling is a
	// group property installed before any user code runs).
	maxStack int

	// maxCCalls is the nested non-yieldable C-call depth cap of this
	// thread — the configured MaxCCalls or the official default (MaxCCalls
	// constant, LUAI_MAXCCALLS). checkCStack, ccall and the resume chain
	// read the thread's own cap.
	maxCCalls int

	// threadObj is the cached LUA_TTHREAD object for this thread — the
	// official thread GC object IS the lua_State's own LX header (lstate.h:
	// 320-327): one per lua_State, so every push of the same thread yields
	// the same object (lua_pushthread, lapi.c:624-630: setthvalue stores L
	// itself). NewThreadValue creates it lazily; the cache preserves value
	// identity across calls (value.Equal compares reference kinds by object
	// pointer), which coroutine.running() == coroutine.running() requires
	// (official suite coroutine.lua:788).
	threadObj *value.Object

	// openupvals lists the thread's open upvalues sorted by descending
	// stack level (official L->openupval, lstate.h; machinery in upvalue.go).
	// Empty while no closure captures a live local.
	openupvals []*Upvalue

	// tbcList holds the stack indices of the to-be-closed (<close>)
	// variables, ascending — the last element is the list head (official
	// L->tbclist.p, lstate.h:320; machinery in tbc.go). The official stores
	// the chain INSIDE the stack via a delta field overlaid on each slot's
	// TValue (lobject.h:151-157) with MAXDELTA dummy nodes; that union
	// overlay is a C artifact — an index list is observationally identical
	// and relocation-safe. Empty while no <close> variable is live.
	tbcList []int

	errfunc int // stack index of the error handler function (xpcall); slotNone when unset

	// Debug hook state (STD-009, official lstate.h:312/325-331) — the
	// per-thread hook block preinit_thread initializes (lstate.c:261-270:
	// hook NULL, hookmask 0, basehookcount 0, allowhook 1,
	// resethookcount, oldpc 0) and lua_newthread re-arms from the creator
	// (lstate.c:306-309: hookmask/basehookcount/hook + resethookcount;
	// allowhook stays at the preinit 1). The machinery lives in hook.go.
	hook          *Hook // installed hook function (official L->hook)
	hookMask      int   // active event masks (official L->hookmask)
	baseHookCount int   // COUNT hook period (official L->basehookcount; lua_gethookcount returns THIS field, ldebug.c:158-160)
	hookCount     int   // instructions until the next COUNT hook (official L->hookcount)
	allowHook     bool  // hooks may fire (official L->allowhook; 0 inside a hook and inside a __gc finalizer, ldo.c:376 / lgc.c:923)
	oldPc         int   // last instruction index traced by a line hook (official L->oldpc, lstate.h:328)

	// gc is the group's GC state (GC-001): the official global_State's GC
	// block (allgc chain, currentwhite, the lmem.c accounting — lstate.h:
	// 404-451). One Group is shared by every thread of a lua_State group
	// (the official lua_newthread inherits the creator's G, lstate.c:
	// 293-317): the main thread creates its own (newState), coroutines
	// inherit through newState(parent). The registry root (official
	// g->l_registry) rides the group as Registry (initRegistry, STD-006)
	// and the string type's default-metatable slot (official
	// mt[LUA_TSTRING], lstate.h:299) as StringMeta (SetStringMetatable,
	// STD-002). The remaining g->mt[] slots — lua_setmetatable's default
	// arm for the other types (lapi.c:962-965) — have no counterpart yet
	// (the public API round decides their host-side caliber; registered
	// deviation, docs/TASKS.md GC-001).
	gc *gc.Group

	// stdin/stdout/stderr are the host I/O channels the io library's
	// standard handles wrap (STD-007). The official's stdin/stdout/stderr
	// FILE* are process-global C stdio (stdio.h) — one set for every
	// lua_State; golua54 injects them per State because a pure-Go build has
	// no process-global stdio contract to piggyback on (the harness swaps
	// bytes.Buffers per test; embedders redirect I/O through the public API
	// when it lands). Defaults are os.Stdin/os.Stdout/os.Stderr (newState);
	// coroutines inherit the creator's channels through newState(parent) —
	// the official's single process-global set is shared by every thread of
	// a group, and a coroutine created before any host swap sees the same
	// channels the creator does. SetStreams is the host injection point.
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer

	// Lua globals live here from Phase 4/8 onward (the official
	// global_State fields); Phase 3 exercises the call machinery with
	// native functions only, so they are not needed yet.
}

// slotNone marks "no stack slot" for optional positions (official 0/NULL).
const slotNone = -1

// SlotNone is the exported "no stack slot" sentinel for callers outside the
// runtime package — the errfunc argument of PcallK for a plain pcall (no error
// handler, the official lua_pcallk's errfunc == 0, lapi.c:1055), mirroring
// NewClosedUpvalue's role for the private upvalue sentinel. ErrfuncSlot
// returns SlotNone when no handler is installed.
const SlotNone = slotNone

// incnnyInc is the official incnny (lstate.h:111): the addend that marks
// a thread NON-yieldable — 1<<16 raises the HIGH half of nCCalls (the
// noyield count) and leaves the low half (getCcalls, the C-call depth)
// untouched. lua_newstate applies it to the main thread at creation
// (lstate.c:382: "main thread is always non yieldable"); lua_newthread does
// NOT (coroutines are born yieldable — NewThread clears the mark back to
// preinit_thread's 0, lstate.c:254-268). Yieldable (call.go) reads the
// high half.
const incnnyInc = 1 << 16

// NewState creates the MAIN thread with the official initial layout
// (stack_init, lstate.c:185-205): a usable stack of BASIC_STACK_SIZE slots,
// the base sentinel frame holding a nil "function" slot, and top past it.
// The preinit_thread fields shared by lua_newstate and lua_newthread
// (lstate.c:254-268) are set here too: status LUA_OK. The main thread is
// then marked non-yieldable — lua_newstate's incnny(L) between preinit and
// the mainthread assignment (lstate.c:379-387: "main thread is always non
// yieldable") — so nCCalls starts at incnnyInc: the masked C-call depth is
// 0, Yieldable is false. Coroutines clear the mark through NewThread
// (coro.go). The main-thread link follows lua_newstate's assignment
// g->mainthread = L (lstate.c:387): the main thread is its own mainthread;
// coroutines inherit the link through NewThread.
func NewState() *State { return newState(nil) }

// newState is the shared construction base of lua_newstate and
// lua_newthread (GC-001 refactor): the stack_init layout (lstate.c:185-205)
// and preinit_thread fields (lstate.c:254-268) are identical for both; the
// differences are the group link (a main thread creates its own
// global_State, a coroutine inherits the creator's — lstate.c:293-317), the
// mainthread assignment (g->mainthread = L, lstate.c:387), and the noyield
// mark (lua_newstate's incnny, lstate.c:382; lua_newthread does NOT run it,
// so coroutines are born yieldable).
//
// The thread GC object is created EAGERLY here and chained into the group
// allgc (GC-001): the official chains every thread from birth — the thread
// object IS the lua_State's own LX header, allocated with
// luaM_newobject(LUA_TTHREAD) in both lua_newstate and lua_newthread
// (lstate.c:370-393/293-317) — so every thread is chain-visible from birth
// and the collector can sweep unreachable coroutines (g03 golden: a
// coroutine whose value was dropped is collected, and its open upvalues are
// closed on the way out, luaE_freethread, lstate.c:320-327). The per-State
// threadObj cache field remains the identity anchor (NewThreadValue).
func newState(parent *State) *State {
	L := &State{
		stack:   make([]value.Value, BasicStackSize),
		errfunc: slotNone,
		status:  StatusOK, // preinit_thread: L->status = LUA_OK (lstate.c:268)
		// The remaining preinit_thread hook fields (lstate.c:261-270) are
		// Go zero values except allowhook: hook nil, hookmask 0,
		// basehookcount 0, hookCount 0 (= resethookcount of basehookcount),
		// oldPc 0.
		allowHook: true, // preinit_thread: L->allowhook = 1 (lstate.c:265)
		// SEC-001 defaults: the official compile-time ceilings (LUAI_MAXSTACK
		// luaconf.h:749, LUAI_MAXCCALLS llimits.h:255) — ApplyLimits replaces
		// them on the main thread before any user code runs, and a coroutine
		// inherits the creator's values below.
		maxStack:  MaxStack,
		maxCCalls: MaxCCalls,
	}
	if parent != nil {
		// lua_newthread: share the creator's global_State and mainthread
		// link; preinit_thread's nCcalls=0 WITHOUT lua_newstate's incnny
		// (lstate.c:382) — coroutines are born yieldable.
		L.mainthread = parent.mainthread
		L.gc = parent.gc
		// API-003: the cancellation-hook cell is group-shared like the GC
		// group — a coroutine polls the creator's hook (and whatever the
		// host installs on it later, whenever the coroutine was created).
		L.interrupt = parent.interrupt
		// SEC-001: the budget cell and the per-thread ceilings are group
		// properties — a coroutine inherits the creator's configured limits
		// (ApplyLimits runs on the main thread before any user code, and the
		// ceilings never change afterwards).
		L.budget = parent.budget
		// SEC-003: the capability policy is a group property too — the
		// coroutine inherits the creator's trim/jail/process/env posture
		// (immutable after installation, so no synchronization needed).
		L.caps = parent.caps
		// STD-012: the library value cache is group-shared like the
		// budget cell — a coroutine sees the creator's canonical values
		// (the official VLCF caliber: one process-lifetime C function
		// pointer per function, hence one canonical ref object per
		// group).
		L.libValues = parent.libValues
		L.maxStack = parent.maxStack
		L.maxCCalls = parent.maxCCalls
		L.nCCalls = 0
		// STD-007: the host I/O channels are process-global in the
		// official (stdio.h) — every thread sees the same FILE*. The
		// per-State slots inherit the creator's, so a coroutine shares the
		// main thread's channels unless the host re-points them later.
		L.stdin = parent.stdin
		L.stdout = parent.stdout
		L.stderr = parent.stderr
	} else {
		L.gc = gc.NewGroup()
		L.interrupt = &interruptCell{} // the group's cancellation-hook cell
		// STD-012: the group's library value cache — created eagerly so
		// every coroutine inherits a non-nil map (the parent branch
		// shares the pointer; the map itself rides the single-goroutine
		// + coroutine-alternation contract, no lock).
		L.libValues = make(map[string]value.Value)
		L.nCCalls = incnnyInc // incnny(L): main is always non-yieldable (lstate.c:382)
		// mainthread set below, once L exists.
		// STD-007: the default host channels (the official's process-global
		// stdio stand-ins).
		L.stdin = os.Stdin
		L.stdout = os.Stdout
		L.stderr = os.Stderr
	}
	// Base sentinel frame: func slot 0 holds nil, frame top = 1 + MinStack
	// (official base_ci: callstatus CIST_C, func = top, top = top+MINSTACK).
	L.frames = append(L.frames, &CallInfo{
		Func:   0,
		Top:    1 + MinStack,
		Status: CistC,
	})
	L.stack[0] = value.Nil() // 'function' entry for the base frame
	L.top = 1
	L.ci = 0
	if parent == nil {
		L.mainthread = L // g->mainthread = L (lstate.c:387)
	}
	// Eager chained thread object (see newState's doc).
	L.threadObj = value.NewRefObject(value.KindThread, L)
	L.gc.Link(&L.threadObj.GC, L.threadGCSize(), L.threadObj)
	if parent == nil {
		// init_registry (lstate.c:221-230, STD-006): the group's registry
		// table with its two predefined array slots — registry[LUA_RIDX_MAINTHREAD]
		// = the main thread object (lstate.c:227), registry[LUA_RIDX_GLOBALS] = a
		// fresh empty global table (lstate.c:229) that the harness adopts as the
		// program _ENV and the standard libraries fill. loadlib adds the
		// "_LOADED"/"_PRELOAD"/"_CLIBS" string keys and "LUA_NOENV" on top.
		// Coroutines inherit the registry through the shared group (the
		// parent!=nil branch shares gc and never rebuilds it — lua_newthread
		// does not re-run init_registry, lstate.c:293-317).
		initRegistry(L)
		// f_luaopen mirror (lstate.c:236-247, GC-002): lua_newstate starts
		// the collector stopped (g->gcstp = GCSTPGC, lstate.c:389 — "no GC
		// while building state"; golua54's NewGroup opens at GcStpGc the
		// same way); f_luaopen's last steps lift the stop (g->gcstp = 0,
		// lstate.c:244) at construction completion, so the first CheckGC
		// can run steps. The official f_luaopen loads no library — the host
		// opens the libraries after lua_newstate returns (luaL_openlibs),
		// exactly where golua54's stdlib open sits in the lua/ layer — so
		// lifting the stop at the end of newState IS the official timing;
		// no later move is warranted.
		L.gc.GcStp = 0
	}
	return L
}

// RidxMainthread is LUA_RIDX_MAINTHREAD (lua.h:84): the registry array index
// of the main thread object (the official stores it at array[RidxMainthread-1],
// lstate.c:227).
const RidxMainthread = 1

// RidxGlobals is LUA_RIDX_GLOBALS (lua.h:85): the registry array index of the
// global (environment) table (the official stores it at array[RidxGlobals-1],
// lstate.c:229; LUA_RIDX_LAST = LUA_RIDX_GLOBALS, lua.h:86).
const RidxGlobals = 2

// initRegistry builds the group's registry table (the official init_registry,
// lstate.c:221-230): registry[LUA_RIDX_MAINTHREAD] = the main thread object,
// registry[LUA_RIDX_GLOBALS] = a fresh empty global table. Called once for the
// main thread (newState's parent==nil branch); coroutines inherit the shared
// group's registry and never rebuild it. The two Set calls cannot fail on a
// freshly created table (integer keys, Go-backed storage) — a failure here is
// an internal-invariant violation and panics per ADR-0008 case (a).
//
// GC integration: the registry table and the global table are Lua GC objects
// (the official G(L)->l_registry is a traversed TValue, lstate.h:262; the
// global table is lua_createtable's product, lstate.c:229). Both are Join'd
// into the group so the collector chains them into allgc, traverses their
// contents (traversetable) and tracks them in the ledger; Wrap allocates and
// links the objects NOW (Wrap with gc!=nil Links), so the registry is accounted
// from construction exactly like the main thread (linked just above in
// newState) — a fresh state's ledger baseline includes it, and exact-reclamation
// goldens (g02) keep holding because the registry survives every cycle as a root.
func initRegistry(L *State) {
	reg := table.New()
	reg.Join(L.gc)
	globals := table.New()
	globals.Join(L.gc)
	reg.Wrap()                   // allocate + link the registry object into the ledger
	globalsVal := globals.Wrap() // allocate + link the global object; reuse for the slot
	if err := reg.Set(value.Int(RidxMainthread), value.Ref(L.threadObj)); err != nil {
		panic("runtime: init_registry: " + err.Error())
	}
	if err := reg.Set(value.Int(RidxGlobals), globalsVal); err != nil {
		panic("runtime: init_registry: " + err.Error())
	}
	L.gc.Registry = reg
}

// --- stack accessors ------------------------------------------------------

// Top returns the current stack top (the index of the first free slot).
func (L *State) Top() int { return L.top }

// SetTop moves the stack top (official lua_settop for the internal
// representation): truncation discards, extension fills with nil. Returns
// a *Error when extension exceeds the stack budget.
func (L *State) SetTop(n int) error {
	if n < 0 {
		n = 0
	}
	if n > L.top {
		if err := L.CheckStack(n - L.top); err != nil {
			return err
		}
	}
	for i := L.top; i < n; i++ {
		L.stack[i] = value.Nil()
	}
	L.top = n
	return nil
}

// Get returns the value at stack index i (absolute, 0-based).
func (L *State) Get(i int) value.Value { return L.stack[i] }

// Set writes v at stack index i (no growth; the slot must be within the
// used region).
func (L *State) Set(i int, v value.Value) {
	L.stack[i] = v
}

// Push appends v, growing the stack when needed (raising "stack overflow"
// beyond the budget). Unlike the official raw C-API pushes (which assume
// reserved margin and longjmp on exhaustion), Push is explicit: failures
// are returned to the caller.
func (L *State) Push(v value.Value) error {
	if err := L.CheckStack(1); err != nil {
		return err
	}
	L.stack[L.top] = v
	L.top++
	return nil
}

// PushMany appends vs in order (one growth check for the batch).
func (L *State) PushMany(vs []value.Value) error {
	if err := L.CheckStack(len(vs)); err != nil {
		return err
	}
	copy(L.stack[L.top:], vs)
	L.top += len(vs)
	return nil
}

// Args returns the argument region of the current frame: the values above
// the frame's function slot up to top (the official C function's view of
// its arguments; the C API reads them by index — Phase 10 maps the public
// stack API onto these positions).
func (L *State) Args() []value.Value {
	ci := L.Ci()
	return L.stack[ci.Func+1 : L.top]
}

// GetTop returns the number of values above the current frame's function
// slot — the official lua_gettop (lapi.c:176-178: top - (ci->func + 1)),
// NOT the absolute stack top (Top()). At the base sentinel this is top-1;
// inside a C frame it is the native function's argument count. The
// coroutine status machine (auxstatus's dead discriminator, lcorolib.c:139)
// and lua_resume's dead check (ldo.c:868: "top - (func+1) == nargs") read
// the relative count — see coro.go's header for the probe-pinned geometry.
func (L *State) GetTop() int { return L.top - (L.frames[L.ci].Func + 1) }

// --- stack manipulation (the C-API rotation primitives, STD-009) ----------
//
// The official stack API reorders the top of the stack through lua_rotate
// (lapi.c:241-252) and the two macros built on it — lua_insert =
// lua_rotate(L, idx, 1) and lua_remove = lua_rotate(L, idx, -1) + lua_pop
// (lua.h:401-403). The debug library is their main consumer (db_getlocal's
// result re-order, auxupvalue's name/value swap, db_gethook's table removal,
// treatstackoption's object/table exchange); Phase 10's public stack API
// maps onto the same primitives. Index caliber: negative = from top
// (top + idx), positive = the frame's function slot plus idx (ci.Func + idx)
// — the official index2stack (lapi.c:93-107).

// Rotate mirrors lua_rotate (lapi.c:241-252): rotate the stack segment from
// index idx up to the top by n slots (n > 0 moves the segment's head toward
// the top, n < 0 toward the segment's start). The three-reverse form is the
// official's verbatim (reverse prefix, reverse suffix, reverse whole).
func (L *State) Rotate(idx, n int) {
	t := L.top - 1          // end of stack segment being rotated (lapi.c:244)
	p := L.index2stack(idx) // start of segment (lapi.c:245)
	m := t - n              // end of prefix (lapi.c:247)
	if n < 0 {
		m = p - n - 1
	}
	L.reverse(p, m)   // reverse the prefix (lapi.c:248)
	L.reverse(m+1, t) // reverse the suffix (lapi.c:249)
	L.reverse(p, t)   // reverse the entire segment (lapi.c:250)
}

// Insert mirrors the lua_insert macro (lua.h:401): lua_rotate(L, idx, 1) —
// move the top element to index idx, shifting the segment above it up.
func (L *State) Insert(idx int) { L.Rotate(idx, 1) }

// Remove mirrors the lua_remove macro (lua.h:403): lua_rotate(L, idx, -1)
// then lua_pop(L, 1) — drop the slot at idx, shifting the segment above it
// down.
func (L *State) Remove(idx int) {
	L.Rotate(idx, -1)
	L.Pop(1)
}

// Pop discards the top n slots — pure truncation, no nil-fill (the official
// leaves the stale values above top; they are outside the root scan, so the
// collector never sees them and the Go GC owns their reclamation). The
// official lua_pop is a macro over lua_settop (lua.h:376), whose truncation
// arm runs the protected close when the new top falls below a registered tbc
// entry (lapi.c:200-203) — this internal primitive is for callers that never
// truncate that far (the debug library and the C-API call machinery pop
// their own call regions); the public API's truncation close routes through
// CloseRaw (lua/api.go). n must satisfy 0 <= n <= Top().
func (L *State) Pop(n int) { L.top -= n }

// index2stack converts a C-API stack index to an absolute stack slot — the
// official index2stack (lapi.c:93-107): negative counts from the top
// (top + idx), positive addresses the frame's function slot plus idx
// (o = ci->func.p + idx, lapi.c:95-98). At base level the function slot is
// the nil 'function' placeholder stack_init lays down (lstate.c:183-204),
// so index 1 is the first pushed value; inside a C frame index 1 is the
// first argument — the same caliber stackArg uses. Probe 2026-12-18 pinned
// both arms against the 5.4.9 reference build (TestStackIndexCaliber).
func (L *State) index2stack(i int) int {
	if i < 0 {
		return L.top + i
	}
	return L.frames[L.ci].Func + i
}

// Index2Stack converts a C-API stack index to an absolute stack slot — the
// exported seam for the Phase 10 public lua/ package (the official
// index2stack is file-local to lapi.c:95). Caliber: see index2stack.
func (L *State) Index2Stack(i int) int { return L.index2stack(i) }

// reverse swaps the stack slots [from, to] inclusive (the official reverse,
// lapi.c) — the inner loop of Rotate's three-reverse form.
func (L *State) reverse(from, to int) {
	for from < to {
		L.stack[from], L.stack[to] = L.stack[to], L.stack[from]
		from++
		to--
	}
}

// HasFrames reports whether any call frame exists above the base sentinel —
// the truth value of the official lua_getstack(co, 0, &ar) (ldebug.c:163-
// 177: level 0 resolves iff L->ci != &L->base_ci; negative levels never
// do). auxstatus uses it to tell "running" from "dead"/"suspended"
// (lcorolib.c:136-138).
func (L *State) HasFrames() bool { return L.ci != 0 }

// Ci returns the current frame.
func (L *State) Ci() *CallInfo { return L.frames[L.ci] }

// Frame returns the frame at chain index i (0 = base sentinel).
func (L *State) Frame(i int) *CallInfo { return L.frames[i] }

// FrameCount returns the number of frames including the base sentinel.
func (L *State) FrameCount() int { return len(L.frames) }

// --- type-default metatable accessors (the official G(L)->mt[] array) ---

// StringMetatable returns the string type's default metatable — the official
// G(L)->mt[LUA_TSTRING] slot (lstate.h:299). Readers mirror the official:
// lua_getmetatable's default arm (lapi.c:788-790), luaT_gettmbyobj's default
// arm (ltm.c:71-84) and luaL_getmetafield (lauxlib.c). nil until a library
// installs it (the string library's createmetatable, lstrlib.c:1851-1862,
// STD-002); the gc package is a leaf, so the slot rides the group typed
// `any` and this accessor owns the typed view.
func (L *State) StringMetatable() *table.Table {
	t, _ := L.gc.StringMeta.(*table.Table)
	return t
}

// SetStringMetatable installs the string type's default metatable — the
// effect of the official lua_setmetatable default arm on a string object
// (lapi.c:962-965: G(L)->mt[LUA_TSTRING] = mt). The official createmetatable
// reaches the slot by setting a dummy string's metatable; golua54 strings
// carry no per-object metatable, so the mirror writes the slot directly. No
// GC barrier: the official default arm has none either (the slot is marked
// by markmt in the atomic phase, lgc.c:1541 — golua54 mirrors that arm in
// atomicPhase; the install happens at library-open time, before any
// collection).
func (L *State) SetStringMetatable(mt *table.Table) { L.gc.StringMeta = mt }

// --- registry accessors (the official G(L)->l_registry, STD-006) ---

// Registry returns the group's registry table — the official G(L)->l_registry
// (lstate.h:262), built by init_registry (lstate.c:221-230). It is the
// per-group root for the predefined array slots (RidxMainthread, RidxGlobals)
// and the loadlib string keys ("_LOADED", "_PRELOAD", "_CLIBS", "LUA_NOENV";
// loadlib.c:53/278/603/651/727). The gc package is a leaf, so the slot rides
// the group typed `any` (StringMeta precedent) and this accessor owns the typed
// view. Never nil for a constructed state (newState builds it for the main
// thread; coroutines inherit the shared group).
func (L *State) Registry() *table.Table {
	reg, _ := L.gc.Registry.(*table.Table)
	return reg
}

// --- group-private library value cache (STD-012) ----------------------------

// LibValue returns the group's cached private value for key, creating it
// with make on the first miss (the maker runs at most once per group per
// key). The key namespace is library-private (base: "base:ipairsaux",
// "base:next"). Canonical values cached here live for the group's
// lifetime — the official VLCF caliber (lua.h:382: lua_pushcfunction =
// lua_pushcclosure(L, f, 0), the bare-pointer light-C-function variant
// compared by fvalue at lvm.c:597) carries process-lifetime identity with
// no GC object; under golua54's ref-object function representation the
// mirror is one ref object per group (process-level sharing raced two
// groups' mark traversals — the GC ownership invariant). Coroutines of a
// group see the same cache (newState inherits the map pointer). The
// single-goroutine contract makes the plain map lock-free.
func (L *State) LibValue(key string, make func() value.Value) value.Value {
	if v, ok := L.libValues[key]; ok {
		return v
	}
	v := make()
	L.libValues[key] = v
	return v
}

// --- host I/O channels (STD-007) --------------------------------------------

// Stdin/Stdout/Stderr return the host I/O channels the io library's
// standard handles wrap (the official's process-global stdin/stdout/stderr
// FILE*). The io library resolves them at access time — a host swap after
// NewLib is visible to every standard handle.
func (L *State) Stdin() io.Reader  { return L.stdin }
func (L *State) Stdout() io.Writer { return L.stdout }
func (L *State) Stderr() io.Writer { return L.stderr }

// SetStreams re-points the host I/O channels (the harness swaps bytes
// buffers per test; embedders redirect I/O). Passing nil for any channel
// keeps the current one — a partially-specified swap must not nil out a
// channel the io library would then write through.
func (L *State) SetStreams(in io.Reader, out, errOut io.Writer) {
	if in != nil {
		L.stdin = in
	}
	if out != nil {
		L.stdout = out
	}
	if errOut != nil {
		L.stderr = errOut
	}
}

// Globals returns the global (environment) table — the official getGtable
// (lapi.c:662-663: &hvalue(&G(L)->l_registry)->array[LUA_RIDX_GLOBALS-1]):
// registry[RidxGlobals], the table _ENV resolves against and the closure env
// upvalue lua_load binds to a freshly loaded chunk (lapi.c:1098-1104). All
// threads of a group share it (the registry is group-level), so a coroutine's
// loaded chunks see the same environment.
func (L *State) Globals() *table.Table {
	reg := L.Registry()
	if reg == nil {
		return nil
	}
	tbl, _ := table.AsTable(reg.Get(value.Int(RidxGlobals)))
	return tbl
}

// SetGlobals installs the global table — the official writes registry[RidxGlobals]
// once at init_registry (lstate.c:229) and has no setter; golua54 exposes this
// seam so an embedder (Phase 10) can adopt a custom environment table. The
// harness instead adopts the registry slot directly via Globals.
func (L *State) SetGlobals(g *table.Table) {
	if reg := L.Registry(); reg != nil {
		_ = reg.Set(value.Int(RidxGlobals), g.Wrap())
	}
}

// --- stack growth ---------------------------------------------------------

// CheckStack ensures n free slots above top, growing when needed (the
// official checkstackp macro, ldo.h:41 — used across files by the call
// machinery: luaD_precall reserves the Lua frame window with it, ldo.c:629,
// and precallC the C result margin, ldo.c:545). Gate caliber (registered
// nuance): the official macro grows when the free space is <= n
// (luaD_checkstackaux, ldo.h:26-29 — a conservative C-era gate that keeps
// headroom for unchecked raw pushes into the EXTRA_STACK margin); golua54
// grows when the free space is < n (exact fit — every push is bound-checked
// here, so the strict-headroom guarantee is unnecessary). The difference is
// inert: both chains double the same sizes, the overflow depth is
// needed-based (identical), and no API exposes the stack size. Exported for
// the VM (Phase 4), which prepares frames through the same primitive
// (vm.PrecallLua).
func (L *State) CheckStack(n int) error {
	if L.top+n > len(L.stack) {
		return L.growStack(n)
	}
	return nil
}

// SetTopUnfilled moves the stack top to n WITHOUT filling the extended
// region — the official raw 'L->top.p = n' assignments (e.g. OP_RETURN's
// 'L->top.p = ra + n', lvm.c:1741: the results live above top and must keep
// their contents; SetTop's nil-fill would erase them). Extension is
// bound-checked like SetTop (grows the stack; "stack overflow" beyond the
// budget); skipped slots keep whatever the frame region left there — the
// official never initializes them either (the stack is reused across calls).
func (L *State) SetTopUnfilled(n int) error {
	if n < 0 {
		n = 0
	}
	if n > L.top {
		if err := L.CheckStack(n - L.top); err != nil {
			return err
		}
	}
	L.top = n
	return nil
}

// growStack mirrors luaD_growstack (ldo.c:268-300): double the usable
// size, clamped to what was asked and to the thread's cap (maxStack —
// the configured MaxStackSlots or the official MaxStack default); beyond
// the cap the stack moves to cap+200 (the official ERRORSTACKSIZE arm,
// ldo.c:196) and "stack overflow" is raised. Growing while already
// handling an overflow (size > cap) raises "error in error handling"
// (ldo.c:271-277, ldo.c:200-211).
func (L *State) growStack(n int) error {
	// checkstackGC (ldo.h:40-60): the official steps the GC BEFORE the
	// growth — checkstackaux runs its 'pre' (luaC_checkGC) ahead of
	// luaD_growstack. The order matters now that a GC step can reach the
	// atomic phase and shrink the stack (traverseThread, lgc.c:648): a
	// step after the realloc would compute stackInUse from a top that has
	// not accounted for the pending request yet (CheckStack's caller has
	// not advanced it) and could cut the stack below what was just grown
	// for it. Stepping first keeps the official's invariant: no GC runs
	// between growing and the caller reserving the space.
	L.CheckGC()
	size := len(L.stack)
	if size > L.maxStack {
		// Handling a stack overflow already: cannot grow further.
		return L.raiseErrErr()
	}
	newSize := 2 * size
	needed := L.top + n
	if newSize > L.maxStack {
		newSize = L.maxStack
	}
	if newSize < needed {
		newSize = needed
	}
	if newSize <= L.maxStack {
		L.reallocStack(newSize)
		return nil
	}
	// Stack overflow (ldo.c:289-294): reserve the error stack so the
	// message can still be built, then raise with the official decoration
	// rule (source:line when the erroring frame is a Lua function).
	L.reallocStack(L.maxStack + 200)
	return L.raiseRunError("stack overflow")
}

// reallocStack resizes the usable stack region, preserving contents (the
// official luaD_reallocstack, ldo.c:238-266). Go slice growth keeps the
// old values and zero-fills the new segment — exactly the official
// "erase new segment" loop. Allocation failure is a Go runtime fatal
// (process-level), mirroring the official luaM_error only in spirit; the
// SEC phase bounds actual consumption.
func (L *State) reallocStack(newSize int) {
	if newSize > len(L.stack) {
		ns := make([]value.Value, newSize)
		copy(ns, L.stack)
		L.stack = ns
	} else {
		L.stack = L.stack[:newSize]
	}
}

// stackInUse mirrors the official stackinuse (ldo.c:302-314): the highest
// stack position touched by the current top or by any LIVE frame's top —
// the official walks the ci->previous chain from L->ci down to base_ci, so
// frames above L.ci (an unwound region) do not count — counted one-based
// exactly like the official (lim - L->stack.p + 1) and floored at
// LUA_MINSTACK.
func (L *State) stackInUse() int {
	lim := L.top
	for i := 0; i <= L.ci; i++ {
		if t := L.frames[i].Top; t > lim {
			lim = t
		}
	}
	if lim+1 < MinStack {
		return MinStack
	}
	return lim + 1
}

// shrinkStack mirrors luaD_shrinkstack (ldo.c:326-338): once an overflow
// error has been handled at a boundary, the grown stack comes back down to
// a "regular" size, so the NEXT deep recursion can overflow again instead
// of tripping growStack's already-handling arm ("error in error handling")
// — the official errors.lua "repeated stack overflows (to check stack
// recovery)" gate (CONF-001/B2; resolves the KI-017 deviation). The rules
// are the official's verbatim: shrink only when the live usage is within
// the cap AND the stack is larger than 3x that usage, down to 2x the
// usage (or to the cap when the usage is past half of it). The official's
// condmovestack arm is a LUA_DEBUG no-op, and luaE_shrinkCI (the CallInfo
// free-list trim, lstate.c) has no counterpart here: frames above L.ci are
// dropped by the boundary restore and Go's GC frees the structs.
func (L *State) shrinkStack() {
	inuse := L.stackInUse()
	maxSize := inuse * 3
	if inuse > L.maxStack/3 {
		maxSize = L.maxStack
	}
	// if thread is currently not handling a stack overflow and its
	// size is larger than maximum "reasonable" size, shrink it
	if inuse <= L.maxStack && len(L.stack) > maxSize {
		newSize := inuse * 2
		if inuse > L.maxStack/2 {
			newSize = L.maxStack
		}
		// "ok if that fails" (ldo.c:336): a Go slice realloc cannot fail
		// here (nsize >= inuse > top, so no live position is lost).
		L.reallocStack(newSize)
	}
}

// NCCalls returns the current nested C-call depth — the official getCcalls
// (lstate.h:107): the LOW 16 bits of nCCalls. The high half counts
// non-yieldable calls in flight (the nyci addend, lstate.h:117) and is
// invisible here; Yieldable (call.go) reports it. Comparisons against the
// depth budget must go through this accessor: the official luaE_checkcstack
// (lstate.c:170-175) reads the masked count, and a raw comparison would
// misfire once the noyield half is set.
func (L *State) NCCalls() int { return L.nCCalls & 0xffff }

// --- error handler (xpcall) state -----------------------------------------

// ErrfuncSlot returns the stack index of the error handler (slotNone when
// unset).
func (L *State) ErrfuncSlot() int { return L.errfunc }

// SetErrfunc sets (index) or clears (slotNone) the error handler slot
// (official L->errfunc; the xpcall machinery, RTB-003).
func (L *State) SetErrfunc(i int) { L.errfunc = i }
