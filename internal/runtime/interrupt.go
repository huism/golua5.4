package runtime

import (
	"sync/atomic"

	"golua54/internal/value"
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
func (L *State) CheckInterrupt() error {
	fn := L.interrupt.fn.Load()
	if fn == nil {
		return nil
	}
	if err := (*fn)(); err == nil {
		return nil
	} else {
		return L.raiseInterrupt(err)
	}
}

// raiseInterrupt converts a cancellation hook's error into a Lua error
// value carrying the Go-level cause (Error.cause), so hosts can chain
// errors.Is(err, context.Canceled) through the public *Error boundary.
//
// The message decoration follows the official's two raise calibers, one
// per check-point placement (the same split luaG_runerror vs luaL_error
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
//
// The message then passes through the errfunc mechanism (applyErrfunc)
// like every other raise: an xpcall handler observes the cancellation
// error exactly like a lua_error. The handler's replacement result wins
// over the cause (official replacement semantics — the replaced error is
// a new error value, not the cancelled run's).
func (L *State) raiseInterrupt(err error) error {
	msg := err.Error()
	if ci := L.Ci(); ci.IsLua() {
		if src, line, ok := L.frameSourceLine(ci); ok {
			msg = addInfo(msg, src, line)
		}
	} else if w := L.Where(1); w != "" {
		msg = w + msg
	}
	return L.applyErrfunc(&Error{Value: value.Str(msg), cause: err})
}
