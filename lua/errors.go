package lua

import (
	"errors"
	"fmt"
	"strconv"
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

func (e *TypeError) Error() string {
	return "lua: index " + strconv.Itoa(e.Index) + ": " + e.Msg
}
