package string

// str_gsub and its helpers (add_s, add_value), ported from lstrlib.c:869-1000.
// The replacement may be a string (with %n/%0/%% references), a number
// (stringified), a function (called with all captures, lua_call = callnoyield)
// or a table (indexed by the first capture via lua_gettable —
// lstrlib.c:916-918; metamethod-aware through the State.GetIndexed seam
// since the KI-027 closure, 2026-12-18: an __index-carrying replacement
// table is honored, the raw hit wins, a raise rides the error channel).
// The subject advances character by character past non-matches; the
// e != lastmatch rule keeps empty matches from spinning.

import (
	"strconv"
	"strings"

	"github.com/huism/golua54/internal/pattern"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// GsubNative mirrors str_gsub (lstrlib.c:941-1000).
func GsubNative(L *runtime.State) (int, error) {
	const fname = "gsub"
	src, err := checkString(L, 1, fname)
	if err != nil {
		return 0, err
	}
	p, err := checkString(L, 2, fname)
	if err != nil {
		return 0, err
	}
	// tr = lua_type(L, 3): the replacement's type, read RAW (a missing
	// argument is LUA_TNONE — "no value" — distinct from an explicit nil).
	hasRepl := L.GetTop() >= 3
	var repl value.Value
	if hasRepl {
		repl = L.Get(L.Ci().Func + 3)
	}
	// Official str_gsub (lstrlib.c:941-960) declares/initializes in source
	// order: tr = lua_type(L,3) never raises, luaL_optinteger(L,4,...) CAN
	// raise, and only then does the luaL_argexpected statement for #3 run —
	// C declaration initializers execute in order, so an invalid #4 error
	// precedes an invalid #3 type error (review C2, 2026-12-20).
	maxS, err := optInteger(L, 4, int64(len(src))+1, fname)
	if err != nil {
		return 0, err
	}
	// luaL_argexpected (lauxlib.h:136): the replacement must be a
	// string/function/table (numbers are allowed too — lua_type LUA_TNUMBER
	// is in the official's accepted set).
	switch repl.Kind() {
	case value.KindInt, value.KindFloat, value.KindString, value.KindFunction, value.KindTable:
		// accepted
	default:
		got := "no value"
		if hasRepl {
			got = repl.TypeName()
		}
		return 0, argError(L, 3, fname, "string/function/table expected, got "+got)
	}
	anchor := len(p) > 0 && p[0] == '^'
	if anchor {
		p = p[1:] // skip anchor character
	}
	var ms pattern.MatchState
	ms.PrepState([]byte(src), []byte(p))
	// SEC-002: the matcher-step budget covers the whole operation — every
	// substitution attempt shares one ceiling (ReprepState does not reset
	// StepsLeft).
	ms.StepsLeft = L.PatternStepLimit()
	lastmatch := -1 // C: const char *lastmatch = NULL
	var b strings.Builder
	var n int64      // replacement count
	changed := false // change flag
	si := 0          // current position in src (C: the src pointer)
	srcEnd := len(src)
	for n < maxS {
		ms.ReprepState() // (re)prepare state for new match
		e := ms.Match(si, 0)
		if ms.Err != "" {
			return 0, libError(L, "%s", ms.Err)
		}
		if e >= 0 && e != lastmatch { // match?
			n++
			c, err := addValue(L, &b, &ms, src, si, e, repl)
			if err != nil {
				return 0, err
			}
			// SEC-002: the builder-length gate at each replacement boundary —
			// the ceiling bounds the incremental growth (the builder is
			// Go-side; the probe runs where the Lua-visible result grows,
			// and the replacement itself is a Lua value built elsewhere).
			if err := L.CheckStringBuild(int64(b.Len())); err != nil {
				return 0, err
			}
			changed = c || changed
			si = e // C: src = lastmatch = e
			lastmatch = e
		} else if si < srcEnd { // otherwise, skip one character
			b.WriteByte(src[si])
			si++
		} else { // end of subject
			break
		}
		if anchor {
			break
		}
	}
	if !changed { // no changes? return the original (post-coercion) argument
		if err := L.Push(L.Get(L.Ci().Func + 1)); err != nil {
			return 0, err
		}
	} else { // something changed: buffer + remaining tail
		b.WriteString(src[si:])
		// SEC-002: the final result gate before the push (the tail write is
		// subject-bounded, but the memory projection still runs at the
		// construction chokepoint).
		if err := L.CheckStringBuild(int64(b.Len())); err != nil {
			return 0, err
		}
		if err := L.Push(L.NewString(b.String())); err != nil { // GC-008
			return 0, err
		}
	}
	// lua_pushinteger(L, n): the number of substitutions.
	if err := L.Push(value.Int(n)); err != nil {
		return 0, err
	}
	return 2, nil
}

// addValue mirrors add_value (lstrlib.c:903-938): it appends the replacement
// for the match src[s:e] to b and reports whether the subject changed. The
// function and table arms fall through the official's shared epilogue: a
// false/nil result keeps the original text (no change), a non-string result
// (after lua_isstring — numbers stringify) is "invalid replacement value
// (a %s)", a string result is appended (luaL_addvalue).
func addValue(L *runtime.State, b *strings.Builder, ms *pattern.MatchState,
	src string, s, e int, repl value.Value) (bool, error) {
	switch repl.Kind() {
	case value.KindFunction:
		// lua_pushvalue(L, 3) + push_captures(ms, s, e) + lua_call(L, n, 1).
		funcIdx := L.Top()
		if err := L.Push(repl); err != nil {
			return false, err
		}
		if _, err := pushCaptures(L, ms, s, e, true); err != nil {
			return false, err
		}
		// The official lua_call is callnoyield (lapi.c:1020 — TD-002): the
		// replacement cannot yield.
		if err := L.CallNoYield(funcIdx, 1); err != nil {
			return false, err
		}
		// After the call the single result sits at funcIdx (callTMres
		// geometry); both epilogue arms pop it.
		res := L.Get(funcIdx)
		if err := L.SetTopUnfilled(funcIdx); err != nil {
			return false, err
		}
		return addResult(L, b, src, s, e, res)
	case value.KindTable:
		// push_onecapture(ms, 0, s, e) + lua_gettable(L, 3): the get is
		// METAMETHOD-AWARE (KI-027 closure — the official add_value
		// dispatches the replacement table's __index; luaV_gettable takes
		// the raw hit first and follows the __index chain on a miss).
		// State.GetIndexed is the lua_geti/luaV_finishget mirror (the
		// STD-003 seam); the replacement is gsub's arg 3 — frame-relative
		// index 3 — and GetIndexed restores top, so the match loop's stack
		// geometry is untouched.
		init, length, isPosition, err := ms.GetOneCapture(0, s, e)
		if err != "" {
			return false, libError(L, "%s", err)
		}
		var key value.Value
		if isPosition {
			key = value.Int(int64(init))
		} else {
			key = L.NewString(src[init : init+length]) // GC-008: fresh capture content
		}
		v, gerr := L.GetIndexed(3, key)
		if gerr != nil {
			return false, gerr
		}
		return addResult(L, b, src, s, e, v)
	default: // LUA_TNUMBER or LUA_TSTRING: add_s, something changed
		var news string
		if repl.Kind() == value.KindString {
			news = repl.Str()
		} else {
			news = value.NumberToString(repl) // lua_tolstring(L, 3)
		}
		if err := addS(L, b, ms, src, s, e, news); err != nil {
			return false, err
		}
		return true, nil // something changed
	}
}

// addResult is the shared epilogue of the function/table arms (lstrlib.c:
// 926-937): false/nil keeps the original text unchanged, a non-string/non-
// number result is an error, a string result (numbers stringify through
// luaL_addvalue's lua_tolstring) is appended.
func addResult(L *runtime.State, b *strings.Builder, src string, s, e int, res value.Value) (bool, error) {
	if !res.IsTrue() { // nil or false? keep original text
		b.WriteString(src[s:e])
		return false, nil // no changes
	}
	if !res.IsString() && !res.IsNumber() {
		return false, libError(L, "invalid replacement value (a %s)", res.TypeName())
	}
	if res.IsString() {
		b.WriteString(res.Str())
	} else {
		b.WriteString(value.NumberToString(res)) // luaL_addvalue stringifies
	}
	return true, nil // something changed
}

// addS mirrors add_s (lstrlib.c:869-898): scan news for the escape '%' and
// expand '%%' -> '%', '%0' -> the whole match, '%n' -> capture n (position
// captures stringify their 1-based value — get_onecapture pushes it and
// luaL_addvalue consumes it, netting the same append). Anything else after
// the escape — including the NUL terminator at the string's end — is
// "invalid use of '%' in replacement string" (the official always prints
// L_ESC, lstrlib.c:892).
func addS(L *runtime.State, b *strings.Builder, ms *pattern.MatchState,
	src string, s, e int, news string) error {
	start := 0
	for i := 0; i < len(news); i++ {
		if news[i] != '%' {
			continue
		}
		b.WriteString(news[start:i])
		if i+1 >= len(news) { // C reads the NUL terminator past the escape
			return libError(L, "invalid use of '%%' in replacement string")
		}
		c := news[i+1]
		switch {
		case c == '%': // '%%'
			b.WriteByte('%')
		case c == '0': // '%0': the whole match
			b.WriteString(src[s:e])
		case c >= '1' && c <= '9': // '%n': capture n
			init, length, isPosition, err := ms.GetOneCapture(int(c-'1'), s, e)
			if err != "" {
				return libError(L, "%s", err)
			}
			if isPosition {
				b.WriteString(strconv.FormatInt(int64(init), 10))
			} else {
				b.WriteString(src[init : init+length])
			}
		default:
			return libError(L, "invalid use of '%%' in replacement string")
		}
		start = i + 2 // C: news = p + 1 resumes after the referenced character
		i++           // (the loop's i++ lands on start)
	}
	b.WriteString(news[start:])
	return nil
}
