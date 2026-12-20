package string

// str_find_aux and its two registrations (str_find, str_match), ported from
// lstrlib.c:772-825. The driver walks subject positions init..src_end
// INCLUSIVE (the C post-increment condition "s1++ < src_end"), tries the
// pattern at each, and extracts results through the pattern package's
// GetOneCapture/CaptureCount (the push_captures mirror).

import (
	"github.com/huism/golua54/internal/pattern"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// pushCaptures mirrors push_captures/push_onecapture (lstrlib.c:735-742,
// 725-732): with hasWhole and no open captures, the whole match s..e counts
// as one result; otherwise every open capture is a result. Position captures
// push their 1-based value (get_onecapture's lua_pushinteger arm); string
// captures push their span. Pattern errors ("invalid capture index %n",
// "unfinished capture") raise through libError exactly where the official
// luaL_error fires — after the start/end pushes for find, which the unwinding
// discards just as C's longjmp discards the partial stack.
func pushCaptures(L *runtime.State, ms *pattern.MatchState, s, e int, hasWhole bool) (int, error) {
	n := ms.CaptureCount(hasWhole)
	if err := L.CheckStack(n); err != nil { // luaL_checkstack "too many captures"
		return 0, err
	}
	for i := range n {
		init, length, isPosition, err := ms.GetOneCapture(i, s, e)
		if err != "" {
			return 0, libError(L, "%s", err)
		}
		var v value.Value
		if isPosition {
			v = value.Int(int64(init)) // (init - src_init) + 1
		} else {
			v = L.NewString(string(ms.Src[init : init+length])) // GC-008
		}
		if err := L.Push(v); err != nil {
			return 0, err
		}
	}
	return n, nil
}

// findAux mirrors str_find_aux (lstrlib.c:772-815). find selects the
// str_find registration (start/end + captures) and enables the plain-search
// path; match selects str_match (captures only, whole match when none).
func findAux(L *runtime.State, find bool) (int, error) {
	fname := "find"
	if !find {
		fname = "match"
	}
	s, err := checkString(L, 1, fname)
	if err != nil {
		return 0, err
	}
	p, err := checkString(L, 2, fname)
	if err != nil {
		return 0, err
	}
	ls := int64(len(s))
	initArg, err := optInteger(L, 3, 1, fname)
	if err != nil {
		return 0, err
	}
	init := posrelatI(initArg, len(s)) - 1
	if int64(init) > ls { // start after string's end
		if err := L.Push(value.Nil()); err != nil {
			return 0, err
		}
		return 1, nil
	}
	// Plain search: find with an explicit truthy flag or a pattern without
	// special characters (C: lua_toboolean(L, 4) || nospecials(p, lp)).
	if find && (toBoolean(L, 4) || pattern.NoSpecials([]byte(p))) {
		idx := pattern.LMemFind([]byte(s[init:]), []byte(p))
		if idx >= 0 {
			start := int64(init) + int64(idx) // (s2 - s) + 1 and (s2 - s) + lp
			if err := L.PushMany([]value.Value{
				value.Int(start + 1),
				value.Int(start + int64(len(p))),
			}); err != nil {
				return 0, err
			}
			return 2, nil
		}
		if err := L.Push(value.Nil()); err != nil {
			return 0, err
		}
		return 1, nil
	}
	// Pattern path: the leading '^' anchors (C: anchor = (*p == '^') -> p++,
	// lp--), then positions init..src_end inclusive are tried.
	var ms pattern.MatchState
	pat := p
	anchor := len(pat) > 0 && pat[0] == '^'
	if anchor {
		pat = pat[1:]
	}
	ms.PrepState([]byte(s), []byte(pat))
	// SEC-002: the matcher-step budget covers the whole operation — every
	// position attempt shares one ceiling (ReprepState does not reset
	// StepsLeft; the drivers wire the configured limit once per call).
	ms.StepsLeft = L.PatternStepLimit()
	srcEnd := len(s)
	s1 := init
	for {
		ms.ReprepState()
		res := ms.Match(s1, 0)
		if ms.Err != "" {
			return 0, libError(L, "%s", ms.Err)
		}
		if res >= 0 {
			if find {
				if err := L.PushMany([]value.Value{
					value.Int(int64(s1) + 1),
					value.Int(int64(res)),
				}); err != nil {
					return 0, err
				}
				n, err := pushCaptures(L, &ms, s1, res, false)
				if err != nil {
					return 0, err
				}
				return 2 + n, nil
			}
			return pushCaptures(L, &ms, s1, res, true)
		}
		// C: while (s1++ < ms.src_end && !anchor) — the post-increment tries
		// src_end itself (empty matches at the very end) before stopping.
		if anchor || s1 >= srcEnd {
			break
		}
		s1++
	}
	if err := L.Push(value.Nil()); err != nil {
		return 0, err
	}
	return 1, nil
}

// FindNative is the str_find registration (lstrlib.c:818-820).
func FindNative(L *runtime.State) (int, error) {
	return findAux(L, true)
}

// MatchNative is the str_match registration (lstrlib.c:823-825).
func MatchNative(L *runtime.State) (int, error) {
	return findAux(L, false)
}
