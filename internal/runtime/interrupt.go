package runtime

import (
	"sync/atomic"
)

// interruptCell is the group-shared cancellation-hook storage (API-003,
// ADR-0010): one cell per lua_State group, created by the main thread and
// inherited by every coroutine through newState (the group-sharing pattern
// gc.Group and the mainthread link use). The atomic slot keeps the
// host-side install (WithContext's poll, the CLI's SIGINT hook, a budget
// hook) race-free against the VM goroutine's poll even if a host touches
// it from another goroutine; a single owner goroutine per group still sees
// it as a plain load.
type interruptCell struct {
	fn atomic.Pointer[func() error]
}

// SetInterrupt installs the host cancellation hook (API-003, ADR-0010),
// or clears it with fn == nil. The hook is polled at the two cancellation
// check points — the VM instruction boundary (vm.go's loop gate) and the
// native-call return (precallC) — so a cancelled run surfaces as a Lua
// error at the next check instead of killing goroutines (ADR-0006's
// WithContext rule). The official has no counterpart: upstream Lua has no
// budget or cancellation machinery, and golua54's CLI maps SIGINT through
// the same seam.
//
// The install is group-wide: the hook lives in the group's shared cell, so
// every thread the group spawns — coroutines included, whenever they were
// created — polls it. A host binding a context to the owner state (the
// public WithContext) therefore reaches a coroutine resume exactly as the
// owner's own run.
//
// A hook must not block and must not run Lua code: it is polled inside the
// instruction loop with no protection boundary around it, so its error is
// converted here (raiseInterrupt) rather than dispatched. The context
// poll installed by WithContext is a non-blocking select — the contract
// every hook follows.
func (L *State) SetInterrupt(fn func() error) {
	if fn == nil {
		L.interrupt.fn.Store(nil)
		return
	}
	wrap := func() error { return fn() }
	L.interrupt.fn.Store(&wrap)
}

// CheckInterrupt polls the installed hook and converts a non-nil result
// into the cancellation error (raiseInterrupt). With no hook installed —
// the default — this is a single atomic load: the near-zero-overhead
// branch ADR-0010's budget table promises. Exported for the VM package
// (the instruction-boundary check lives in vm.go's loop, across the
// ldo.c <-> lvm.c link edge like every other VM seam).
//
// Two guards keep the raise window clean (the official's lstop, lua.c:
// 63-67, resets the hook before raising for exactly these reasons):
//
//   - the InterruptedError sentinel is one-shot — the cell is cleared
//     when it fires (lstop's lua_sethook(L, NULL, 0, 0)): a script that
//     catches the interruption continues running exactly like the
//     official, instead of re-firing at the next check;
//   - interruptRaising suppresses re-entry while raiseInterrupt's errfunc
//     dispatch runs (a persistent hook — the context-cancellation caliber,
//     which must keep firing after the catch — would otherwise re-fire on
//     the handler's native return and bound out to "error in error
//     handling", replacing the handler's result the documented
//     replacement semantics say must win).
func (L *State) CheckInterrupt() error {
	fn := L.interrupt.fn.Load()
	if fn == nil {
		return nil
	}
	if L.interruptRaising.Load() {
		return nil // inside a raise: the unwinding error owns this window
	}
	err := (*fn)()
	if err == nil {
		return nil
	}
	if _, ok := err.(InterruptedError); ok {
		// lstop's hook reset (lua.c:65): one-shot. The CAS keeps a
		// concurrently installed replacement hook (a second signal's
		// install) intact.
		L.interrupt.fn.CompareAndSwap(fn, nil)
	}
	L.interruptRaising.Store(true)
	defer L.interruptRaising.Store(false)
	return L.raiseInterrupt(err)
}

// InterruptedError is the sentinel a cancellation hook returns to signal
// an official-style interruption — the CLI's SIGINT seam (the official
// laction/lstop pair, lua.c:62-80) and, later, a budget hook. The
// sentinel carries no position information: raiseInterrupt applies the
// official lstop decoration caliber to it (see that function's doc). The
// typed identity also lets a host distinguish an official-style
// interruption from the context-cancellation decoration via errors.Is.
type InterruptedError struct{}

// Error reports the official lstop message (lua.c:66:
// luaL_error(L, "interrupted!")).
func (InterruptedError) Error() string { return "interrupted!" }

// raiseInterrupt converts a cancellation hook's error into a Lua error
// value carrying the Go-level cause (Error.cause), so hosts can chain
// errors.Is(err, context.Canceled) through the public *Error boundary.
//
// The message decoration follows the official's raise calibers, one per
// check-point placement (the same split luaG_runerror vs luaL_error
// make, ldebug.c:848-860 / lauxlib.c:235-243):
//
//   - VM instruction boundary (ci is the interrupted Lua frame): the
//     frame's own current line decorates the message — where execution
//     stopped is the informative position, exactly the raiseRunError
//     rule. The VM hoists ci.SavedPc = pc before the check so the
//     decoration anchors to the interrupted instruction.
//   - native-call return (ci is the native's C frame): the C frame
//     carries no line, so Where(1) decorates with the Lua frame above —
//     the official luaL_where(L, 1) caller-frame caliber. A C caller or
//     the base sentinel yields the bare message.
//   - InterruptedError sentinel (the official lstop caliber, lua.c:
//     63-67): the decoration is the hook frame's PARENT line — the
//     official hook fires at the interrupted frame's next instruction
//     and luaL_error's luaL_where(L, 1, lauxlib.c:238) reads that frame's
//     parent (the
//     nested probe: the call-site line decorates, not the loop line;
//     the top-level probe stays bare). The VM gate maps the parent to
//     Where(1); the native gate to Where(2), because the official hook
//     fires at the caller Lua frame's next instruction after the native
//     returns. The context-cancellation branches above keep their
//     current-frame caliber — they have no official counterpart.
//
// The message then passes through the errfunc mechanism (applyErrfunc)
// like every other raise: an xpcall handler observes the cancellation
// error exactly like a lua_error. The handler's replacement result wins
// over the cause (official replacement semantics — the replaced error is
// a new error value, not the cancelled run's). The sentinel keeps its
// typed Go cause too (the official Lua object text is byte-identical;
// the cause is a Go-side-only channel).
func (L *State) raiseInterrupt(err error) error {
	msg := err.Error()
	if _, ok := err.(InterruptedError); ok {
		level := 1
		if !L.Ci().IsLua() {
			// Native gate: the official hook decorates from the caller
			// Lua frame's next instruction — one level further up.
			level = 2
		}
		msg = L.Where(level) + msg
	} else if ci := L.Ci(); ci.IsLua() {
		if src, srcNil, line, ok := L.frameSourceLine(ci); ok {
			msg = addInfo(msg, src, srcNil, line)
		}
	} else if w := L.Where(1); w != "" {
		msg = w + msg
	}
	return L.applyErrfunc(&Error{Value: L.NewString(msg), cause: err}) // GC-010: the surfaced message is a Lua value
}
