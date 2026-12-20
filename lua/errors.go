package lua

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/huism/golua54/internal/runtime"
)

// ErrStateClosed is returned by every mutating operation on a closed
// State. The query methods have no error channel and answer with the
// empty-state values instead (doc.go's lifecycle section); errors.Is
// matches the sentinel.
var ErrStateClosed = errors.New("lua: state is closed")

// OpError reports a stack-operation argument outside the official valid
// range: the index must lie in [1, Top()] or [-Top(), -1] (the official
// api_check "invalid index" arms, lapi.c:93-107), and Pop's count in
// [0, Top()] (the official "invalid 'n'" check, lapi.c:247). The official
// release builds leave these undefined; golua54 validates and reports.
type OpError struct {
	Op   string // the operation name ("pop", "set", "insert", "remove")
	Arg  int    // the offending argument (stack index or pop count)
	Size int    // the stack size (lua_gettop) at the check
}

// Error implements the error interface. Message shape: "lua: <op>:
// argument <n> out of range (stack size <s>)" — the validated report of
// the type doc above (the official release builds leave the check out).
func (e *OpError) Error() string {
	return fmt.Sprintf("lua: %s: argument %d out of range (stack size %d)",
		e.Op, e.Arg, e.Size)
}

// TypeError reports a Check* validation failure. Msg holds the official
// message body verbatim — the luaL_typeerror "X expected, got Y" shape
// (lauxlib.c:194-205, probe 2026-12-18) or interrror's "number has no
// integer representation" (lauxlib.c:436-438) — with the index prefix in
// place of the official "bad argument #N to 'func'" wrapper: a host-level
// call has no C function context to name (ADR-0006 revision, doc.go).
type TypeError struct {
	Index int    // the stack index checked, as the host passed it
	Msg   string // the official message body verbatim
}

// Error implements the error interface. Message shape: "lua: index <n>:
// <Msg>" — the index prefix ahead of the official message body verbatim
// (the type doc above; a host-level call has no C function context to
// name, ADR-0006 revision).
func (e *TypeError) Error() string {
	return "lua: index " + strconv.Itoa(e.Index) + ": " + e.Msg
}

// Error is the host-boundary error type (ADR-0008): a Lua error value
// that crossed a protection boundary into host code. It carries the
// original error object and the frame-chain snapshot captured at the
// error point; the official error value itself is preserved unchanged —
// string decoration ("src:line: ") is luaB_error's own raise-time
// concatenation (probe 2026-12-18), not something the boundary adds, and
// non-string objects (tables, threads) pass through as-is.
//
// The ADR-0008 internal shape is {value, level, traceback}: level is a
// raise-time policy already baked into a string object's decoration
// (error(obj, 0) yields the undecorated object), so the public carrier
// keeps {Value, Traceback}; Traceback is "" when no frame chain existed
// at the capture point (load-phase errors) or when the boundary's
// <close> pass replaced the error (the official replacement rule,
// ldo.c:954-972).
//
// Error() renders the safe host-facing message (the runtime.Error
// caliber: a string object renders verbatim, anything else names its
// type). Displaying the traceback alongside is embedder policy — the
// official CLI's msghandler (lua.c:161-170) does exactly that in
// CLI-001.
type Error struct {
	Value     Value  // the original Lua error object (any value)
	Traceback string // frame-chain snapshot at the error point (debug.traceback caliber, no message prefix)
	inner     *runtime.Error
}

// Error implements the Go error interface with the safe rendering: a
// string error object renders verbatim, any other object names its type
// (the official CLI's "error object is a %s value" wording is embedder
// display policy, registered for CLI-001 — not this method's job).
func (e *Error) Error() string {
	if e.Value.Type() == TypeString {
		return e.Value.Str()
	}
	return "error object of type " + e.Value.TypeName()
}

// Unwrap exposes the underlying runtime error so errors.As/errors.Is can
// classify the boundary error through the chain (a *runtime.Error inside
// is the Lua-error category of the Pcall taxonomy; nothing else is). The
// nil guard is load-bearing: returning the nil *runtime.Error directly
// would hand errors.As a TYPED-nil error interface — its `err == nil`
// arm misses that, the walk then matches the target type against the nil
// pointer and reports a false positive (the typed-nil trap, the same one
// runtime's CloseProtected documents).
func (e *Error) Unwrap() error {
	if e.inner == nil {
		return nil
	}
	return e.inner
}

// classifyBoundaryError converts the error a protection boundary returned
// into the host-facing shape (ADR-0008's taxonomy):
//
//   - a *runtime.Error (a Lua error value in flight, possibly wrapped by
//     *ErrErrHandling) becomes *Error. The traceback snapshot belongs to
//     it only when the error survived the boundary's <close> pass
//     unchanged (inFlight: the returned object is the one captured for)
//     or when it came from the Go-panic conversion path (panicked —
//     protectedRun creates it after the closure unwound, so the snapshot
//     always describes it); a replacement by a failing __close
//     (ldo.c:954-972) no longer matches the captured raise, so its
//     Traceback stays "".
//   - anything else (a Go-level failure, or a coroutine suspension the
//     host boundary never produces — API-003 owns those) passes through
//     untouched.
func classifyBoundaryError(err error, tb string, inFlight, panicked bool) error {
	var re *runtime.Error
	if !errors.As(err, &re) {
		return err
	}
	if !panicked && !inFlight {
		tb = ""
	}
	return &Error{Value: Value{v: re.Value}, Traceback: tb, inner: re}
}
