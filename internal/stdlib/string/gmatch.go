package string

// gmatch (lstrlib.c:826-867): the generic-for iterator. The official packs
// a GMatchState into a full userdata upvalue; golua54 captures the Go state
// struct in the closure (the same lifetime story — the closure owns the
// state for as long as the iterator is reachable).

import (
	"golua54/internal/pattern"
	"golua54/internal/runtime"
)

// gmatchState mirrors the C GMatchState struct (lstrlib.c:827-832). Indices
// replace pointers: pos is the current start (C: gm->src), lastmatch the end
// of the previous match with -1 standing for NULL (C: gm->lastmatch).
type gmatchState struct {
	src       []byte // subject (immutable)
	pos       int    // C: gm->src — current start index
	lastmatch int    // C: gm->lastmatch — -1 = NULL
	pat       []byte // C: gm->p — pattern
	ms        pattern.MatchState
}

// GmatchNative mirrors the gmatch registration (lstrlib.c:852-867): check
// subject and pattern, relativize the init position, clamp a past-the-end
// init to ls+1 (the official's overflow avoidance), prep the match state and
// return the iterator closure. The pattern is NOT validated here — C's
// prepstate does not match either, so a malformed pattern only errors on the
// first iterator call (golden t06:31 "true function ...").
func GmatchNative(L *runtime.State) (int, error) {
	const fname = "gmatch"
	s, err := checkString(L, 1, fname)
	if err != nil {
		return 0, err
	}
	p, err := checkString(L, 2, fname)
	if err != nil {
		return 0, err
	}
	initArg, err := optInteger(L, 3, 1, fname)
	if err != nil {
		return 0, err
	}
	ls := int64(len(s))
	init := posrelatI(initArg, len(s)) - 1
	if int64(init) > ls { // start after string's end?
		init = int(ls) + 1 // avoid overflows in 's + init'
	}
	gm := &gmatchState{src: []byte(s), pos: int(init), lastmatch: -1, pat: []byte(p)}
	gm.ms.PrepState(gm.src, gm.pat)
	// SEC-002: the matcher-step budget is wired at generator construction —
	// it covers the WHOLE iteration sequence (every iterator call shares
	// one ceiling; a gmatch bomb cannot stretch the budget across
	// resumptions). ReprepState does not reset StepsLeft.
	gm.ms.StepsLeft = L.PatternStepLimit()
	fn := runtime.WrapFunction(&runtime.Function{
		Native: func(L *runtime.State) (int, error) { return gm.aux(L) },
	})
	return 1, L.Push(fn)
}

// aux mirrors gmatch_aux (lstrlib.c:834-849): walk positions pos..src_end
// inclusive, reprep the state per position, and return the captures of the
// first match that is not the previous match's end (the e != lastmatch rule
// that terminates empty-match iterations). Exhaustion returns 0 values —
// not nil (probe: select("#", exhausted) == 0).
func (gm *gmatchState) aux(L *runtime.State) (int, error) {
	for src := gm.pos; src <= gm.ms.SrcEnd; src++ {
		// C reprepstates INSIDE the position loop (gmatch_aux, lstrlib.c:840):
		// a skipped attempt must not leak its open captures into the next
		// attempt's push_captures.
		gm.ms.ReprepState()
		e := gm.ms.Match(src, 0)
		if gm.ms.Err != "" {
			return 0, libError(L, "%s", gm.ms.Err)
		}
		if e >= 0 && e != gm.lastmatch {
			gm.lastmatch = e
			gm.pos = e
			return pushCaptures(L, &gm.ms, src, e, true)
		}
	}
	return 0, nil // not found
}
