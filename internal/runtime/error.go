package runtime

import (
	"strconv"
	"strings"

	"golua54/internal/value"
)

// Error is a Lua error value in flight (ADR-0008). The official carries
// the error object on the stack and unwinds via longjmp (luaD_throw,
// ldo.c:111); golua54 carries it as a Go error so protection boundaries
// catch it explicitly and restore stack/frames. Value is the official
// error object: any Lua value — runtime-raised errors are strings, while
// error() accepts arbitrary objects (string/table/..., probe p38 E-H:
// table and number objects pass through pcall unchanged, identity kept).
type Error struct {
	Value value.Value
}

// Error implements the Go error interface with a safe rendering for logs
// and host interop. The official CLI renders non-string error objects as
// "error object is a %s value" in its msghandler (lua.c:161-170) — that
// is embedder policy (Phase 10), not runtime behavior.
func (e *Error) Error() string {
	if e.Value.Kind() == value.KindString {
		return e.Value.Str()
	}
	return "error object of type " + value.TypeName(e.Value.Kind())
}

// ErrUnimplemented reports a Phase 4/5 feature the runtime has not built
// yet (CLAUDE.md §6: unimplemented features must fail explicitly, never
// masquerade as official behavior). It is a Go-level error, not a Lua
// error value: it must not surface to Lua code as if it were official.
type ErrUnimplemented struct {
	What string
}

func (e *ErrUnimplemented) Error() string {
	return "runtime: " + e.What + " is not implemented yet"
}

// --- raising ---------------------------------------------------------------

// Raise throws a Lua error value (official lua_error, lapi.c: via
// luaG_errormsg): the object passes through unchanged — no decoration
// (the "src:line: " prefix on error() strings is luaB_error's own
// concatenation with luaL_where, Phase 8) — after the errfunc mechanism
// (luaG_errormsg invokes the xpcall handler, if any). The result is
// always an *Error.
func (L *State) Raise(v value.Value) error {
	return L.applyErrfunc(&Error{Value: v})
}

// RaiseRunError raises a runtime error message with the official message
// and decoration rule (luaG_runerror, ldebug.c:848-860) — the exported
// channel for the VM's Lua-level errors (VM-002): the lvm.c error family
// (luaG_typeerror/opinterror/tointerror/ordererror/concaterror/forerror)
// all funnel through luaG_runerror, so the VM builds the official message
// body and hands it here for the "src:line: " decoration and the errfunc
// mechanism. The result is always an *Error.
func (L *State) RaiseRunError(msg string) error {
	return L.raiseRunError(msg)
}

// raiseRunError raises a runtime error with the official message and
// decoration rule (luaG_runerror, ldebug.c:848-860): "src:line: " is
// prepended only when the erroring frame is a Lua function (isLua) and
// its prototype resolves a line; C-frame errors arrive bare (probe p39
// A-E vs F, p41b inner value). The message then passes through the
// errfunc mechanism before surfacing. The result is always an *Error.
func (L *State) raiseRunError(msg string) error {
	if ci := L.Ci(); ci.IsLua() {
		if src, line, ok := L.frameSourceLine(ci); ok && line > 0 {
			msg = addInfo(msg, src, line)
		}
	}
	return L.applyErrfunc(&Error{Value: value.Str(msg)})
}

// raiseErrErr raises "error in error handling" (official luaD_errerr,
// ldo.c:200-211, LUA_ERRERR): thrown directly, WITHOUT the errfunc
// mechanism — that is what stops the error-inside-handler recursion
// (probe p43 C: a failing xpcall handler ends in this message).
func (L *State) raiseErrErr() *Error {
	return &Error{Value: value.Str("error in error handling")}
}

// checkCStack mirrors luaE_checkcstack (lstate.c:170-175): at exactly
// MaxCCalls nested C calls the official raises "C stack overflow"; at
// MaxCCalls/10*11 (220) or beyond — reachable only while errors are being
// handled and the count leaks upward (the official longjmp skips the
// ccall decrement) — it raises "error in error handling" instead. Both
// tests read the MASKED count (getCcalls, lstate.h:107 — the official
// macro): a raw comparison would misfire once the noyield half is set
// (bit 16 makes the raw value >= 220 always true, masking the == 200
// "C stack overflow" case) — COR-001's nyci port.
func (L *State) checkCStack() error {
	if L.NCCalls() == MaxCCalls {
		return L.raiseRunError("C stack overflow")
	}
	if L.NCCalls() >= MaxCCalls/10*11 {
		return L.raiseErrErr()
	}
	return nil
}

// applyErrfunc mirrors luaG_errormsg (ldebug.c:836-846): when an error
// handler exists (errfunc, set by xpcall — Phase 8 builtin), it is called
// with the error object via the call machinery, and its single result
// replaces the error value (the official leaves it on top so the boundary's
// luaD_seterrorobj copies it). An error raised by the handler itself
// propagates instead — its own errfunc processing already happened at its
// raise site — and the recursion is bounded by MaxCCalls because every
// handler call goes through Call ("C stack overflow" at 200, "error in
// error handling" at 220; probe p43 C traces exactly this path).
func (L *State) applyErrfunc(e *Error) error {
	if L.errfunc == slotNone {
		return e
	}
	// The official assumes EXTRA_STACK for these pushes (luaG_errormsg:
	// "assume EXTRA_STACK"); golua54 Push is bound-checked, so a failure
	// here raises in turn (bounded by the same MaxCCalls mechanism).
	funcIdx := L.top
	if err := L.Push(L.Get(L.errfunc)); err != nil {
		return err
	}
	if err := L.Push(e.Value); err != nil {
		return err
	}
	if err := L.Call(funcIdx, 1); err != nil {
		return err // handler's error (already errfunc-processed) propagates
	}
	// The handler's single result sits at funcIdx (moveresults wanted=1;
	// a handler returning nothing yields nil, matching the official).
	return &Error{Value: L.Get(funcIdx)}
}

// --- message formatting ----------------------------------------------------

// luaIDSize is LUA_IDSIZE (luaconf.h:768): the maximum source-description
// length used by chunkid.
const luaIDSize = 60

// chunkID mirrors luaO_chunkid (lobject.c:567-600): the official source
// name formatting behind every "src:line: " decoration. The official C
// copies rely on NUL-terminated string content (createstrobj,
// lstring.c:152); this port builds Go strings with the same observable
// results (probe p45):
//
//   - '=' prefix (literal source): the content after '='; when the full
//     source length exceeds LUA_IDSIZE the content truncates to
//     LUA_IDSIZE-1 characters (p45 B: 59 characters).
//   - '@' prefix (file source): the file name; the truncated form is
//     "..." plus the last LUA_IDSIZE-4 characters.
//   - otherwise: [string "<content>"] with the content cut at the first
//     newline or at LUA_IDSIZE-15 characters, "..." appended when cut
//     (p45 C/E).
func chunkID(source string) string {
	const pre, rets, pos = "[string \"", "...", "\"]"
	switch {
	case strings.HasPrefix(source, "="):
		if len(source) <= luaIDSize {
			return source[1:]
		}
		return source[1:luaIDSize]
	case strings.HasPrefix(source, "@"):
		if len(source) <= luaIDSize {
			return source[1:]
		}
		// "..." + the last (LUA_IDSIZE - len(rets) - 1) characters:
		// the official copies 57 bytes ending at the NUL terminator,
		// i.e. 56 content characters after the prefix.
		tail := luaIDSize - len(rets) - 1
		return rets + source[len(source)-tail:]
	default:
		// Space for the truncated content: the official subtracts
		// PRE+RETS+POS+NUL from LUA_IDSIZE (lobject.c:589).
		maxContent := luaIDSize - (len(pre) + len(rets) + len(pos) + 1)
		nl := strings.IndexByte(source, '\n')
		if len(source) < maxContent && nl < 0 {
			return pre + source + pos
		}
		n := len(source)
		if nl >= 0 {
			n = nl
		}
		if n > maxContent {
			n = maxContent
		}
		return pre + source[:n] + rets + pos
	}
}

// addInfo mirrors luaG_addinfo (ldebug.c:823-833): "src:line: msg" with
// the chunkid-formatted source; a missing source renders as a bare "?"
// used verbatim — NOT chunkid-processed (the official writes '?' into
// the buffer directly, ldebug.c:827-828).
func addInfo(msg, src string, line int) string {
	if src == "" {
		return "?:" + strconv.Itoa(line) + ": " + msg
	}
	return chunkID(src) + ":" + strconv.Itoa(line) + ": " + msg
}

// Where mirrors luaL_where (lauxlib.c:228-236) on top of lua_getstack
// (ldebug.c:163-176): the "src:line: " prefix for error levels. Level n
// counts frames up from the current one (C frames included in the walk);
// a frame decorates only when it carries line info (currentline > 0 — a
// Lua frame whose current instruction resolves to a line). C frames, the
// base sentinel and out-of-range levels yield "" (probe p38: level 1
// from a C-invoked error resolves to the pcall C frame → bare "x";
// level 3 reaches the main Lua chunk → "p38.lua:5: "; level 10 exceeds
// the stack → bare).
func (L *State) Where(level int) string {
	if level < 0 {
		return ""
	}
	target := L.ci - level
	if target <= 0 {
		// Out of range, or exactly the base sentinel: lua_getstack stops
		// at base_ci and finds nothing there.
		return ""
	}
	ci := L.frames[target]
	if ci.IsC() {
		return "" // C frames carry no line (lua_getinfo "Sl" → currentline <= 0)
	}
	src, line, ok := L.frameSourceLine(ci)
	if !ok || line <= 0 {
		return ""
	}
	return addInfo("", src, line)
}

// frameSourceLine resolves the decoration info of a Lua frame: the
// prototype source and the current instruction's line (official
// luaG_addinfo callers: ci_func(ci)->p->source + getcurrentline). Phase 3
// has no real Lua frames; the path is exercised by synthetic frames in
// tests and by real ones from Phase 4 (SavedPc + bytecode.Proto).
func (L *State) frameSourceLine(ci *CallInfo) (src string, line int, ok bool) {
	f, okf := AsFunction(L.Get(ci.Func))
	if !okf || f.Closure == nil || f.Closure.Proto == nil {
		return "", 0, false
	}
	return f.Closure.Proto.Source(), f.Closure.Proto.LineAt(ci.SavedPc), true
}
