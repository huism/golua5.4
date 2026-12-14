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
//	luaO_chunkid (lobject.c:567)    chunkID              60-byte cap, '='/'@'/plain
//	luaD_shrinkstack (ldo.c:990)    — (KI-017)           boundaries never shrink
package runtime

import (
	"golua54/internal/value"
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

	nCCalls int // nested C-originated call depth (official getCcalls, lower 16 bits)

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

	// Lua globals and the registry live here from Phase 4/8 onward (the
	// official global_State fields); Phase 3 exercises the call machinery
	// with native functions only, so they are not needed yet.
}

// slotNone marks "no stack slot" for optional positions (official 0/NULL).
const slotNone = -1

// NewState creates a thread with the official initial layout (stack_init,
// lstate.c:185-205): a usable stack of BASIC_STACK_SIZE slots, the base
// sentinel frame holding a nil "function" slot, and top past it.
func NewState() *State {
	L := &State{
		stack:   make([]value.Value, BasicStackSize),
		errfunc: slotNone,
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
	return L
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
func (L *State) Set(i int, v value.Value) { L.stack[i] = v }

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

// Ci returns the current frame.
func (L *State) Ci() *CallInfo { return L.frames[L.ci] }

// Frame returns the frame at chain index i (0 = base sentinel).
func (L *State) Frame(i int) *CallInfo { return L.frames[i] }

// FrameCount returns the number of frames including the base sentinel.
func (L *State) FrameCount() int { return len(L.frames) }

// --- stack growth ---------------------------------------------------------

// CheckStack ensures n free slots above top, growing when needed (the
// official checkstackp macro, ldo.h:41 — used across files by the call
// machinery: luaD_precall reserves the Lua frame window with it, ldo.c:629,
// and precallC the C result margin, ldo.c:545). Exported for the VM (Phase
// 4), which prepares frames through the same primitive (vm.PrecallLua).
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
// size, clamped to what was asked and to MaxStack; beyond MaxStack the
// stack moves to ErrorStackSize and "stack overflow" is raised. Growing
// while already handling an overflow (size > MaxStack) raises "error in
// error handling" (ldo.c:271-277, ldo.c:200-211).
func (L *State) growStack(n int) error {
	size := len(L.stack)
	if size > MaxStack {
		// Handling a stack overflow already: cannot grow further.
		return L.raiseErrErr()
	}
	newSize := 2 * size
	needed := L.top + n
	if newSize > MaxStack {
		newSize = MaxStack
	}
	if newSize < needed {
		newSize = needed
	}
	if newSize <= MaxStack {
		L.reallocStack(newSize)
		return nil
	}
	// Stack overflow (ldo.c:289-294): reserve the error stack so the
	// message can still be built, then raise with the official decoration
	// rule (source:line when the erroring frame is a Lua function).
	L.reallocStack(ErrorStackSize)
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

// NCCalls returns the current nested C-call depth (official getCcalls).
func (L *State) NCCalls() int { return L.nCCalls }

// --- error handler (xpcall) state -----------------------------------------

// ErrfuncSlot returns the stack index of the error handler (slotNone when
// unset).
func (L *State) ErrfuncSlot() int { return L.errfunc }

// SetErrfunc sets (index) or clears (slotNone) the error handler slot
// (official L->errfunc; the xpcall machinery, RTB-003).
func (L *State) SetErrfunc(i int) { L.errfunc = i }
