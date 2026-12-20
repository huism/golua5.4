package lua

import (
	"errors"

	"github.com/huism/golua54/internal/runtime"
)

// Hook event numbers — the official LUA_HOOK* constants (lua.h:441-446).
// The public vocabulary is literal (the internal runtime constants carry
// the same numbers; re-exporting them would name the internal package in
// the public godoc).
const (
	EventCall     = 0 // LUA_HOOKCALL
	EventReturn   = 1 // LUA_HOOKRET
	EventLine     = 2 // LUA_HOOKLINE
	EventCount    = 3 // LUA_HOOKCOUNT
	EventTailCall = 4 // LUA_HOOKTAILCALL
)

// Hook mask bits — the official LUA_MASK* constants (lua.h:448-454).
const (
	MaskCall   = 1 << 0 // LUA_MASKCALL
	MaskReturn = 1 << 1 // LUA_MASKRET
	MaskLine   = 1 << 2 // LUA_MASKLINE
	MaskCount  = 1 << 3 // LUA_MASKCOUNT
)

// HookFn is a host hook function — the official lua_Hook shape
// (lua.h:456-457: void (*)(lua_State *L, lua_Debug *ar)) on the Go error
// channel. It receives the State view of the thread being traced (a hook
// installed on the main thread fires for its coroutines too — the official
// hook inheritance, lstate.c:306-310 — and each firing names its own
// thread) and the event record.
//
// The error channel follows the GoFunc contract (library.go): an error
// chain carrying a runtime Lua error propagates its object (the official
// aborts the traced call through the longjmp channel); any other error
// becomes the Lua error value Str(err.Error()), catchable from the script
// (pcall/xpcall). A coroutine suspension signal from Yield passes through
// untouched. A Go panic never crosses: the enclosing protection boundary
// converts it (ADR-0008 (b)).
type HookFn func(s *State, ar *Debug) error

// Debug is the hook's event record — the official lua_Debug (lua.h:568-590)
// trimmed to what a hook dispatch fills: the official luaD_hook sets
// exactly Event and Currentline (plus the internal frame fields, ldo.c:
// 364-366); the richer introspection (source, linedefined, the stack
// walk) belongs to the debug library's getinfo surface, which fills the
// full record for its own consumers.
type Debug struct {
	// Event is the hook event (the Event* constants).
	Event int
	// Currentline is the current line — the official ar->currentline:
	// the line of the instruction being traced (line/count events) or -1
	// (call/return/tail-call events, which have no line of their own).
	Currentline int
}

// SetHook installs fn as the state's hook — the official lua_sethook
// caliber (ldebug.c:133-144): mask selects the events (the Mask* bits,
// OR-able), count is the instruction period for MaskCount (0 when the
// count event is not armed). A nil fn (or mask == 0) turns the hook off —
// the official's "turn off hooks?" arm (ldebug.c:134).
//
// The mask and count are permissive (the official release caliber: no
// validation beyond the api_checks a debug build runs) — a hook that
// errors aborts the traced call through its error channel. Coroutines
// created while the hook is armed inherit it (the official newthread
// inheritance, lstate.c:306-310 — golua54's runtime mirrors it).
//
// A closed state reports ErrStateClosed.
func (s *State) SetHook(fn HookFn, mask, count int) error {
	if s.closed {
		return ErrStateClosed
	}
	if fn == nil {
		s.L.SetHook(nil, 0, 0) // turn off hooks? (ldebug.c:134)
		return nil
	}
	hookFn := fn
	s.L.SetHook(&runtime.Hook{
		Fn: func(L *runtime.State, ar *runtime.Debug) error {
			err := hookFn(s.viewOf(L), &Debug{
				Event:       ar.Event,
				Currentline: ar.Currentline,
			})
			if err == nil {
				return nil
			}
			// The suspension signal passes through untouched (a Yield
			// from a GoFunc running in the traced thread).
			var yieldErr *runtime.YieldError
			if errors.As(err, &yieldErr) {
				return err
			}
			// The GoFunc contract's error mapping (library.go's
			// nativeWrap): a Lua-error chain propagates its object
			// verbatim, any other error becomes the string error value —
			// raised through the runtime channel (L.Raise, the official
			// lua_error caliber with the errfunc mechanism) so the abort
			// is catchable from the script exactly like a GoFunc's.
			return L.Raise(nativeErrorValue(err))
		},
	}, mask, count)
	return nil
}
