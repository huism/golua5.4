package lua

import (
	"errors"
	"fmt"

	"github.com/huism/golua54/internal/runtime"
)

// ThreadStatus reports a coroutine's run outcome — the official L->status
// byte (lua.h:48-54: LUA_OK / LUA_YIELD / the error codes). Resume's status
// result carries the official lua_resume return code; the coroutine library
// folds it into the four-state status() vocabulary internally.
type ThreadStatus uint8

const (
	StatusOK        ThreadStatus = 0 // LUA_OK (lua.h:49)
	StatusYield     ThreadStatus = 1 // LUA_YIELD (lua.h:50)
	StatusErrRun    ThreadStatus = 2 // LUA_ERRRUN (lua.h:51)
	StatusErrSyntax ThreadStatus = 3 // LUA_ERRSYNTAX (lua.h:52)
	StatusErrMem    ThreadStatus = 4 // LUA_ERRMEM (lua.h:53)
	StatusErrErr    ThreadStatus = 5 // LUA_ERRERR (lua.h:54)
)

// statusOf maps a runtime status onto the public type (the numeric values
// are the official codes — a defined type keeps the internal package out of
// the public vocabulary).
func statusOf(s runtime.ThreadStatus) ThreadStatus { return ThreadStatus(s) }

// CreateThread creates a new coroutine carrying body — the official
// lua_newthread + the coroutine library's cocreate composition
// (lcorolib.c:95-102: checktype FIRST, then lua_newthread, then the body
// xmove'd onto the new thread's stack). The body lands at the coroutine's
// first argument slot (stack slot 1 above the nil function entry), exactly
// where cocreate's lua_xmove places it, and is called on the first Resume.
//
// The anchor (the load-bearing caliber, lstate.c:303-304): lua_newthread
// pushes the new thread's value on the CREATOR's stack, which is what keeps
// the coroutine reachable from the Lua layer. CreateThread mirrors it — the
// thread value is pushed on this state's stack and stays there. Pop it when
// you are done with the coroutine (or hold the thread value through a
// Reference for a long-lived anchor); the official reclaims every unanchored
// thread (the g03/f13 goldens: an unanchored fresh thread is swept with its
// open upvalues closed; an abandoned yielded coroutine's __gc fires). The
// Go handle keeps the *State object alive for the GO collector but is
// invisible to the Lua-layer collector — anchoring is the host's job,
// exactly as upstream (ADR-0005/ADR-0006).
//
// A non-function body is rejected before anything is created (cocreate's
// luaL_checktype order): the official "function expected, got X" body with
// the host-level index prefix (the R1 TypeError caliber).
func (s *State) CreateThread(body Value) (*State, error) {
	if s.closed {
		return nil, ErrStateClosed
	}
	if !body.IsFunction() {
		return nil, &TypeError{Index: 1, Msg: "function expected, got " + body.TypeName()}
	}
	// SEC-001: the coroutine cap gates the public creation entry too (the
	// official lua_newthread has no counterpart — a golua54 restricted-mode
	// budget, ADR-0010): wrap the runtime raise like Resume does, so the
	// host observes the same *Error shape (Value/Traceback/inner). SEC-002
	// adds the memory-budget dimension: the birth-thread estimate projects
	// before anything is created (the same caliber as the stdlib cocreate
	// entry and NewThread's Link charge).
	err := s.L.CheckCoroutineLimit()
	if err == nil {
		err = s.L.CheckNewThreadMemory()
	}
	if err != nil {
		var re *runtime.Error
		if errors.As(err, &re) {
			return nil, &Error{
				Value:     Value{v: re.Value},
				Traceback: s.captureTraceback(),
				inner:     re,
			}
		}
		return nil, err
	}
	co := runtime.NewThread(s.L)
	if err := s.L.Push(runtime.NewThreadValue(co)); err != nil {
		// The anchor push failed (stack budget): the thread exists but is
		// unanchored — the official caliber reclaims it, so report the
		// failure without a handle.
		return nil, err
	}
	if err := co.Push(body.v); err != nil {
		// Defensive (structurally unreachable: a fresh thread carries
		// MinStack headroom and the body is one value). Remove the anchor
		// so a failed creation leaves this state's stack clean.
		_ = s.L.SetTop(s.L.Top() - 1)
		return nil, err
	}
	return &State{L: co, ctx: s.ctx}, nil
}

// Resume runs the coroutine co with the given arguments — the official
// lua_resume (ldo.c:861-893) behind the coroutine library's auxresume stack
// dance (lcorolib.c:32-53): the arguments are placed on the coroutine's
// stack (the xmove-equivalent landing), the body runs under the resume
// worker, and the outcome is classified:
//
//   - the body completed: (results, StatusOK, nil) — all results are
//     collected (the official MULTRET caliber); zero results yield a nil
//     slice;
//   - the body yielded: (yielded values, StatusYield, nil) — the coroutine
//     stays suspended and can be resumed again (the arguments of this Resume
//     become the yield call's return values, the official poscall shape);
//   - a pre-check failed (dead / non-suspended / C-stack overflow): the
//     official message rides the error channel as an *Error carrying the
//     string value (auxresume's xmove of the message, lcorolib.c:50);
//   - the body raised a Lua error: (*Error, the classified error status,
//     the error) — the official dead marking ran (the coroutine is dead: a
//     later Resume reports "cannot resume dead coroutine"), the error object
//     is the one auxresume's xmove would have moved, and the Traceback is
//     "" (the frames unwound with the dead thread);
//   - the body failed with a Go-level error: the error passes through
//     untouched and the coroutine is NOT dead (the official has no Go-error
//     channel; a diagnostic must not kill the thread — registered).
//
// "too many arguments to resume" is the coroutine library's caliber
// (auxresume's lua_checkstack, lcorolib.c:34-37): the C API's lua_resume
// has no such check (its api_checknelems presumes the args already sit on
// the stack), but the public form takes the arguments as values, so the
// room check lands here and the Lua-level message is the caliber
// (registered). The official's "too many results to resume" check has NO
// counterpart: the results travel in a Go slice, which has no stack budget.
//
// co must belong to s's group (created through s.CreateThread). Resuming a
// nil handle reports the getco caliber ("thread expected, got no value"); a
// closed handle reports ErrStateClosed like every mutating operation. A
// coroutine resumed from inside its own group (a GoFunc running in
// coroutine A resumes B) inherits the masked C-call depth from the running
// thread (the official getCcalls, ldo.c:873).
func (s *State) Resume(co *State, args ...Value) ([]Value, ThreadStatus, error) {
	if s.closed {
		return nil, StatusErrRun, ErrStateClosed
	}
	if co == nil {
		return nil, StatusErrRun, &TypeError{Index: 1, Msg: "thread expected, got no value"}
	}
	if co.closed {
		return nil, StatusErrRun, ErrStateClosed
	}
	// The argument placement: the official auxresume xmove's the arguments
	// onto the coroutine's stack (lcorolib.c:38) and lua_resume's worker
	// reads them from the top (firstArg = L->top.p - n, ldo.c:813). Pushing
	// them onto the coroutine's stack directly lands them at the same slots
	// — for the first Resume above the body, after a yield above the empty
	// argument area of the suspended frame.
	narg := len(args)
	if narg > 0 {
		if err := co.L.CheckStack(narg); err != nil {
			return nil, StatusErrRun, &Error{
				Value: Str("too many arguments to resume"),
			}
		}
		for _, a := range args {
			if err := co.L.Push(a.v); err != nil {
				return nil, StatusErrRun, err
			}
		}
	}
	st, nres, rerr := co.L.Resume(s.L, narg)
	switch {
	case rerr != nil:
		var luaErr *runtime.Error
		if errors.As(rerr, &luaErr) {
			// The dead marking placed the error object at the coroutine's
			// top (seterrorobj, ldo.c:886); auxresume's xmove moves it out
			// (lcorolib.c:50). The public form reads it (the object IS
			// luaErr.Value — seterrorobj pushes exactly that, resume.go)
			// and shrinks the stack like the xmove does. The Traceback
			// stays "": the frames unwound with the dead thread, and the
			// official host receives the bare object.
			if t := co.L.Top(); t >= 1 {
				_ = co.L.SetTop(t - 1)
			}
			return nil, statusOf(st), &Error{
				Value: Value{v: luaErr.Value},
				inner: luaErr,
			}
		}
		// A Go-level failure: no official counterpart (C has no Go errors),
		// NO dead marking — the coroutine survives for the enclosing
		// boundary and a later Resume reports "non-suspended". The status
		// is meaningless when the error is non-nil (registered).
		return nil, statusOf(st), rerr
	case st == runtime.StatusOK || st == runtime.StatusYield:
		// The results / yielded values sit at the coroutine's top: collect
		// them and shrink the stack like auxresume's xmove (lcorolib.c:46)
		// — a raw truncation is correct (call results and yield values are
		// not <close> entries; their frames closed at teardown).
		absTop := co.L.Top()
		if nres > 0 {
			out := make([]Value, 0, nres)
			for i := absTop - nres; i < absTop; i++ {
				out = append(out, Value{v: co.L.Get(i)})
			}
			if err := co.L.SetTop(absTop - nres); err != nil {
				return nil, statusOf(st), err
			}
			return out, statusOf(st), nil
		}
		return nil, statusOf(st), nil
	default:
		// A pre-check failed (ldo.c:865-872): resumeError popped the
		// arguments and pushed the message on the coroutine's stack; read
		// it out and shrink like auxresume's one-value xmove
		// (lcorolib.c:50). Self-resume (s.L == co.L) lands here too — the
		// running coroutine is never suspended — and the pop restores this
		// state's stack exactly (resumeError removed the pushed arguments).
		if t := co.L.Top(); t >= 1 {
			obj := co.L.Get(t - 1)
			_ = co.L.SetTop(t - 1)
			return nil, statusOf(st), &Error{Value: Value{v: obj}}
		}
		return nil, statusOf(st), &Error{Value: Str("cannot resume dead coroutine")}
	}
}

// Yield suspends the running coroutine with the given values — the official
// lua_yield caliber (lua.h:316: lua_yield(L,n) == lua_yieldk(L,n,0,NULL);
// the sole Lua-reachable producer, luaB_yield, passes every value on the
// stack). The values become the Resume results of the resumer; the next
// Resume's arguments become this yield call's return values.
//
// Yield is only legal inside a coroutine (the official yieldable guard,
// ldo.c:908-913): on the main thread it raises the official "attempt to
// yield from outside a coroutine" error, wrapped for the host as *Error
// with the frame snapshot. Inside a non-yieldable C call the official
// "attempt to yield across a C-call boundary" error takes the same shape.
//
// CALLED FROM A REGISTERED GoFunc INSIDE A COROUTINE: the returned error is
// the suspension signal itself — return it AS-IS from the GoFunc
// (`return nil, err`) so the runtime's yield machinery can complete the
// suspension (the frame leaks exactly like the official longjmp skips its
// pop, and Resume's yield branch classifies it). The public layer's native
// wrapper passes the signal through untouched; swallowing it would turn the
// suspension into a normal return.
func (s *State) Yield(args ...Value) error {
	if s.closed {
		return ErrStateClosed
	}
	if !s.L.IsMain() && !s.L.HasFrames() {
		// The official lua_yield presumes the calling thread IS the running
		// coroutine (a C function executing inside it). A host calling
		// Yield on a frame-less handle (never started, finished, or reset)
		// is C-API misuse the official leaves undefined — and on a
		// frame-less thread the suspension would write its geometry onto
		// the base sentinel, corrupting the next Resume. Report explicitly
		// (CLAUDE.md §6) instead.
		return fmt.Errorf("lua: Yield: the coroutine is not running")
	}
	oldTop := s.L.Top()
	for _, a := range args {
		if err := s.L.Push(a.v); err != nil {
			// Push failed (stack budget): leave the stack as the caller
			// found it — the official raw pushes assume reserved margin,
			// the public form restores.
			_ = s.L.SetTop(oldTop)
			return err
		}
	}
	err := s.L.Yield(len(args))
	var yieldErr *runtime.YieldError
	switch {
	case err == nil:
		// The hook-yield branch (ldo.c:916-920): a yield inside a hook
		// returns without throwing — the status stays LUA_YIELD and the
		// dispatch resumes (TraceExec throws there instead). The yielded
		// values stay on the stack for that path.
		return nil
	case errors.As(err, &yieldErr):
		// The suspension signal: pass it through for a GoFunc caller to
		// forward (documented above). The values stay on the stack — they
		// ARE the yield results the resumer collects.
		return err
	default:
		// The yieldable-guard raises (main thread / C-call boundary):
		// restore the stack (the official longjmp carries the dirty stack
		// to the protection boundary, which restores it) and wrap the Lua
		// error for the host.
		_ = s.L.SetTop(oldTop)
		var re *runtime.Error
		if errors.As(err, &re) {
			return &Error{
				Value:     Value{v: re.Value},
				Traceback: s.captureTraceback(),
				inner:     re,
			}
		}
		return err
	}
}

// IsYieldable reports whether the state can yield right now — the official
// lua_isyieldable (lua.h:314 + lstate.h:104: the nCcalls noyield mask is clear). The
// main thread is permanently non-yieldable (created with the mask set,
// lstate.c:382); a coroutine is yieldable unless it sits inside a
// non-yieldable C call. A closed state reports false.
func (s *State) IsYieldable() bool {
	if s.closed {
		return false
	}
	return s.L.Yieldable()
}

// CloseThread closes the coroutine co — the official lua_closethread
// (lstate.c:350-357) behind the coroutine library's luaB_close guard
// (lcorolib.c:170-189): only a dead or suspended coroutine may be closed
// (the official status switch, COS_DEAD/COS_YIELD arms); closing runs the
// <close> variables and open upvalues of the coroutine's frames protected,
// then the reset (the frame unwind, the stack empty). A running or normal
// coroutine is rejected with the official "cannot close a %s coroutine"
// error (bare — the host boundary has no C-function context to decorate,
// probe c04).
//
// When the close pass itself fails, the official luaB_close reports false
// plus the error message moved from the coroutine (lcorolib.c:180-183); the
// public form surfaces that message as an *Error carrying the object the
// xmove would have moved. A Go-level close failure passes through (the
// official has no such channel — registered).
//
// A nil handle reports the getco caliber ("thread expected, got no value");
// a closed handle reports ErrStateClosed.
func (s *State) CloseThread(co *State) error {
	if s.closed {
		return ErrStateClosed
	}
	if co == nil {
		return &TypeError{Index: 1, Msg: "thread expected, got no value"}
	}
	if co.closed {
		return ErrStateClosed
	}
	status := runtime.CoroutineStatus(s.L, co.L)
	switch status {
	case runtime.CosDead, runtime.CosSuspended:
		st, cerr := co.L.CloseThread(s.L)
		if st == runtime.StatusOK {
			if cerr != nil {
				// A Go-level failure (registered): the unwind completed so
				// the coroutine stays consistent; the diagnostic rides the
				// channel (the official has no such channel).
				return cerr
			}
			return nil // luaB_close's true arm (lcorolib.c:176-178)
		}
		// The close pass failed with a Lua error (the official's false +
		// xmove arm, lcorolib.c:180-183): a dead coroutine's in-flight
		// death error rides ResetThread's classified-error channel, and
		// the error branch placed the object at the coroutine's top
		// (stack[1], top=2 — lstate.c:340-341). Surface the object like
		// the xmove would have moved it, with the runtime error as the
		// Go-level cause so errors.Is/As chains reach the original.
		var inner *runtime.Error
		if rerr, ok := cerr.(*runtime.Error); ok {
			inner = rerr
		} else if cerr != nil {
			// A Go-level failure on the error branch (registered): the
			// object placement is not guaranteed — pass the diagnostic.
			return cerr
		}
		if t := co.L.Top(); t >= 1 {
			obj := co.L.Get(t - 1)
			_ = co.L.SetTop(t - 1)
			return &Error{Value: Value{v: obj}, Traceback: s.captureTraceback(), inner: inner}
		}
		if inner != nil {
			return inner
		}
		return nil
	default:
		// Running or normal: the official luaL_error caliber
		// (lcorolib.c:187) — the status vocabulary is the official
		// statname table (lcorolib.c:123-124).
		return &Error{
			Value:     Str("cannot close a " + runtime.CoStateName(status) + " coroutine"),
			Traceback: s.captureTraceback(),
		}
	}
}
