package main

// The read-eval-print loop — a verbatim port of the official REPL section
// (lua.c:388-624): prompts from the _PROMPT/_PROMPT2 globals, 511-byte
// fgets lines, the '=' first-line expression shorthand, multiline
// continuation for incomplete statements, and the l_print result
// channel.
//
// Stack geometry caliber: the REPL runs inside the pmain C frame, so the
// official frame-relative indices resolve through the runtime seams
// (GetTop/index2stack); the official's settop(0) empties to the frame
// base (Ci().Func + 1), not to absolute slot zero — the public
// base-level SetTop caliber does not apply inside a C frame (main.go's
// port-caliber note).

import (
	"bufio"
	"fmt"
	"strings"

	"github.com/huism/golua54/internal/loader"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
	"github.com/huism/golua54/lua"
)

const (
	luaMaxInput    = 512      // LUA_MAXINPUT (lua.c:400) — fgets reads 511
	promptDefault  = "> "     // LUA_PROMPT (lua.c:393)
	prompt2Default = ">> "    // LUA_PROMPT2 (lua.c:394)
	eofMark        = "<eof>"  // EOFMARK (lua.c:410)
	stdinChunkName = "=stdin" // the REPL chunkname (lua.c:537/551)
)

// doREPL mirrors the official (lua.c:603-624): read lines, run them,
// print the results; the program-name prefix is suppressed (progname =
// NULL) for the interactive duration. REPL errors exit 0 — the official
// reports and keeps looping (the loadline EOF ends the session).
func doREPL(s *lua.State) error {
	oldProg, oldNull := progname, prognameNull
	prognameNull = true // no 'progname' on errors in interactive mode (lua.c:605-607)
	defer func() { progname, prognameNull = oldProg, oldNull }()
	rd := bufio.NewReader(s.L.Stdin())
	for {
		status, eof, err := loadline(s, rd)
		if err != nil {
			return err
		}
		if eof {
			break // official: loadline's -1 — no input (lua.c:608)
		}
		if status == runtime.StatusOK {
			status, err = docall(s, 0, runtime.MultRet)
			if err != nil {
				return err
			}
		}
		if status == runtime.StatusOK {
			if err := lPrint(s); err != nil {
				return err
			}
		} else {
			report(s, status)
		}
	}
	// lua_settop(L, 0) — empty to the frame base (lua.c:620).
	if err := s.L.SetTop(s.L.Ci().Func + 1); err != nil {
		return err
	}
	// lua_writeline() (lua.c:621): the newline to stdout.
	fmt.Fprint(s.L.Stdout(), "\n")
	return nil
}

// loadline mirrors the official (lua.c:570-583): read a line and try to
// load it first as an expression ('return <line>;'), then as a statement
// (multiline continuation). eof reports no input (the official's -1); on
// return the stack holds exactly one value above the base — the chunk
// (status OK) or the error object (status non-OK).
func loadline(s *lua.State, rd *bufio.Reader) (status runtime.ThreadStatus, eof bool, err error) {
	// lua_settop(L, 0) (lua.c:572) — empty to the frame base.
	if err := s.L.SetTop(s.L.Ci().Func + 1); err != nil {
		return 0, false, err
	}
	ok, err := pushline(s, rd, true)
	if err != nil {
		return 0, false, err
	}
	if !ok {
		return 0, true, nil // no input
	}
	status, err = addreturn(s)
	if err != nil {
		return 0, false, err
	}
	if status != runtime.StatusOK {
		// 'return ...' did not work? Try as a command (lua.c:578-579).
		status, err = multiline(s, rd)
		if err != nil {
			return 0, false, err
		}
	}
	// lua_remove(L, 1) — drop the line, keeping the chunk/error (lua.c:580).
	s.L.Remove(1)
	// lua_assert(lua_gettop(L) == 1) (lua.c:581) — one value above base.
	if s.L.GetTop() != 1 {
		return 0, false, fmt.Errorf("repl: loadline stack invariant broken (gettop = %d)", s.L.GetTop())
	}
	return status, false, nil
}

// pushline mirrors the official (lua.c:504-524): show the prompt, read
// one fgets line, push it (the '=' first-line shorthand rewrites to
// 'return ...'). ok reports EOF with no character (the official's NULL
// readstatus).
func pushline(s *lua.State, rd *bufio.Reader, firstline bool) (bool, error) {
	prmt, err := getPrompt(s, firstline)
	if err != nil {
		return false, err
	}
	// The official lua_readline fallback (lua.c:455-457): fputs to
	// stdout, fflush, fgets. Go's os.Stdout is unbuffered; a host-wrapped
	// channel that flushes gets the flush.
	out := s.L.Stdout()
	fmt.Fprint(out, prmt)
	if f, ok := out.(interface{ Flush() error }); ok {
		_ = f.Flush()
	}
	b, ok := readFgets(rd)
	if !ok {
		return false, nil // no input
	}
	// lua_freeline is the non-readline fallback's no-op (lua.c:461).
	if n := len(b); n > 0 && b[n-1] == '\n' { // remove one trailing newline
		b = b[:n-1]
	}
	if firstline && len(b) > 0 && b[0] == '=' {
		// For compatibility with 5.2 (lua.c:514-515: pushfstring
		// "return %s", b + 1).
		if err := s.L.Push(value.Str("return " + b[1:])); err != nil {
			return false, err
		}
	} else {
		if err := s.L.Push(value.Str(b)); err != nil {
			return false, err
		}
	}
	return true, nil
}

// readFgets mirrors fgets(b, LUA_MAXINPUT, stdin) (lua.c:455-457): at
// most 511 bytes, stopping after a newline; false on EOF with no
// character read (the official's NULL). The bufio wrapper matches the
// official's stdio buffering.
func readFgets(rd *bufio.Reader) (string, bool) {
	var buf []byte
	one := make([]byte, 1)
	for len(buf) < luaMaxInput-1 {
		n, err := rd.Read(one)
		if n > 0 {
			buf = append(buf, one[0])
			if one[0] == '\n' {
				break
			}
		}
		if err != nil {
			break
		}
	}
	if len(buf) == 0 {
		return "", false // fgets returned NULL
	}
	return string(buf), true
}

// getPrompt mirrors the official (lua.c:470-479): the _PROMPT/_PROMPT2
// global when set (rendered through the official tostring caliber —
// luaL_tolstring), else the compiled default. The official anchors the
// rendered string on the stack for the blocking read; golua54 returns a
// plain string (Go strings are GC-safe — the anchor exists only for the
// C read's lifetime).
func getPrompt(s *lua.State, firstline bool) (string, error) {
	name := "_PROMPT"
	if !firstline {
		name = "_PROMPT2"
	}
	v := s.L.Globals().Get(value.Str(name))
	if v.Kind() == value.KindNil {
		if firstline {
			return promptDefault, nil
		}
		return prompt2Default, nil
	}
	// Route through the base library's pinned tostring (render.go's
	// to_string — the luaL_tolstring mirror) by calling the global
	// function: the metamethod, number and reference-kind arms all carry.
	return tostringValue(s, v)
}

// tostringValue converts v through the global tostring — the registered
// base-library implementation of the official caliber. A user-corrupted
// global reports through the Go error channel (the official has no such
// channel; registered edge).
func tostringValue(s *lua.State, v value.Value) (string, error) {
	L := s.L
	fnSlot := L.Top()
	if err := L.Push(L.Globals().Get(value.Str("tostring"))); err != nil {
		return "", err
	}
	if err := L.Push(v); err != nil {
		return "", err
	}
	// lua_call(L, 1, 1): the single result lands at the function slot.
	if err := L.Call(fnSlot, 1); err != nil {
		return "", err
	}
	res := L.Get(fnSlot)
	L.Pop(1)
	if res.Kind() == value.KindString {
		return res.Str(), nil
	}
	return "", fmt.Errorf("tostring returned a %s", res.TypeName())
}

// incomplete mirrors the official (lua.c:490-501): a syntax-error status
// whose top-of-stack message ends with the EOFMARK — the incomplete-
// statement signal the continuation loop keys on.
func incomplete(s *lua.State, status runtime.ThreadStatus) bool {
	if status != runtime.StatusErrSyntax {
		return false
	}
	top := s.L.Top()
	if top == 0 {
		return false
	}
	v := s.L.Get(top - 1)
	if v.Kind() != value.KindString {
		return false // the official's lua_tolstring NULL arm
	}
	msg := v.Str()
	return len(msg) >= len(eofMark) && strings.HasSuffix(msg, eofMark)
}

// addreturn mirrors the official (lua.c:529-543): try to compile the
// line (top of stack) as 'return <line>;'. Stack on return: the chunk on
// top (status OK) or the original line alone (failure — the official's
// pushfstring/pop(2) choreography nets to this shape without the
// intermediate string).
func addreturn(s *lua.State) (runtime.ThreadStatus, error) {
	line := s.L.Get(s.L.Top() - 1).Str() // the official's lua_tostring(-1)
	chunk, _, goErr := loader.Load(s.L, "return "+line+";", stdinChunkName, loader.ModeNil, s.L.Globals().Wrap())
	if goErr != nil {
		return 0, goErr
	}
	if !chunk.IsNil() {
		// Official success: [line, retline, chunk] -> remove(-2) ->
		// [line, chunk]. The Go port never pushed retline.
		if err := s.L.Push(chunk); err != nil {
			return 0, err
		}
		return runtime.StatusOK, nil
	}
	// Official failure: pop(2) drops retline + err -> [line]. Nothing was
	// pushed here, so the stack already holds that shape (multiline
	// recompiles fresh).
	return runtime.StatusErrSyntax, nil
}

// multiline mirrors the official (lua.c:547-563): read continuation
// lines until the statement is complete (or cannot be). The accumulated
// text sits at the official index 1 (the frame's first slot above the
// base); after a failed compile the error object sits on top. The
// official's remove(-2)/push "\n"/insert(-2)/concat(3) choreography nets
// to the join at index 1 without the intermediate slots.
func multiline(s *lua.State, rd *bufio.Reader) (runtime.ThreadStatus, error) {
	lineSlot := s.L.Ci().Func + 1 // the official index 1
	for {
		line := s.L.Get(lineSlot).Str() // the official's lua_tolstring(L, 1)
		chunk, errObj, goErr := loader.Load(s.L, line, stdinChunkName, loader.ModeNil, s.L.Globals().Wrap())
		if goErr != nil {
			return 0, goErr
		}
		status := runtime.StatusOK
		if chunk.IsNil() {
			status = runtime.StatusErrSyntax
			// The official's luaL_loadbuffer leaves the error object on
			// top (lua.c:551).
			_ = s.L.Push(errObj)
		} else {
			_ = s.L.Push(chunk)
		}
		if !incomplete(s, status) {
			// Should not, or cannot, try to add a continuation line
			// (lua.c:553-556): the chunk (OK) or the error object stays
			// on top — loadline's remove(1) then lands the invariant.
			return status, nil
		}
		ok, err := pushline(s, rd, false)
		if err != nil {
			return 0, err
		}
		if !ok {
			// EOF mid-statement: return the status with [line, err] still
			// on the stack — loadline reports the "<eof>" error.
			return status, nil
		}
		// The official joins the two lines (lua.c:558-561): the net stack
		// effect is the accumulated text at index 1.
		next := s.L.Get(s.L.Top() - 1).Str()
		s.L.Set(lineSlot, value.Str(line+"\n"+next))
		s.L.Pop(2) // drop the error object and the fresh line
	}
}

// lPrint mirrors the official (lua.c:586-597): print the values left by
// a MULTRET docall through the global print; a print failure reports
// through l_message without the docall message handler (the official's
// plain lua_pcall).
func lPrint(s *lua.State) error {
	L := s.L
	n := L.GetTop() // lua_gettop — the result count
	if n == 0 {
		return nil
	}
	// The official luaL_checkstack(LUA_MINSTACK) (lua.c:590): Push is
	// bound-checked.
	if err := L.Push(L.Globals().Get(value.Str("print"))); err != nil {
		return err
	}
	L.Insert(1) // lua_getglobal + lua_insert(L, 1) (lua.c:591-592)
	funcIdx := L.Index2Stack(1)
	st, err := L.PcallK(funcIdx, 0, -1, 0, nil) // lua_pcall(L, n, 0, 0) (lua.c:593)
	if err != nil {
		return err
	}
	if st != runtime.StatusOK {
		// Official: l_message(progname, pushfstring("error calling
		// 'print' (%s)", lua_tostring(L, -1))) (lua.c:594-595). The
		// official pushes the formatted message and leaves it (the next
		// loadline's settop(0) clears it); the Go port builds the string
		// without the stack residue.
		msg := "(error message not a string)"
		if top := L.Top(); top > 0 {
			switch v := L.Get(top - 1); v.Kind() {
			case value.KindString:
				msg = v.Str()
			case value.KindInt, value.KindFloat:
				msg = value.NumberToString(v)
			}
		}
		lMessage(s, "error calling 'print' ("+msg+")")
	}
	return nil
}
