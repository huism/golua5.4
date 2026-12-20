package string

// gmatch (lstrlib.c:828-867): the generic-for iterator. The official packs
// a GMatchState into a full userdata and pushes gmatch_aux as a CClosure
// over THREE upvalues — [1] the subject string, [2] the pattern, [3] the
// state userdata (lua_settop(L, 2) keeps the strings "on closure to avoid
// being collected", lstrlib.c:858-865); gmatch_aux reads the state from
// upvalue 3 (lstrlib.c:838). golua54 mirrors the shape with the KI-030
// Function.Upvals plain-slot array: the same lifetime story (the closure
// owns the state and the strings for as long as the iterator is
// reachable) and the same debug-family observability (getupvalue/upvalueid
// see all three — official closure.lua:262).

import (
	"github.com/huism/golua54/internal/pattern"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// gmatchState mirrors the C GMatchState struct (lstrlib.c:829-834). Indices
// replace pointers: pos is the current start (C: gm->src), lastmatch the end
// of the previous match with -1 standing for NULL (C: gm->lastmatch).
type gmatchState struct {
	src       []byte // subject (immutable)
	pos       int    // C: gm->src — current start index
	lastmatch int    // C: gm->lastmatch — -1 = NULL
	pat       []byte // C: gm->p — pattern
	ms        pattern.MatchState
}

// GmatchNative mirrors the gmatch registration (lstrlib.c:853-867): check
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
	// The official closure shape (lstrlib.c:859-865): the state userdata
	// plus the two strings as upvalues [1]=s, [2]=p, [3]=gm — the strings
	// ride the closure for retention exactly as the official keeps them
	// alive on the CClosure.
	ud := L.NewUserdata(gm)
	fn := runtime.WrapFunction(&runtime.Function{
		Native: gmatchAuxUpval,
		// GC-010 not wired: the official gmatch keeps the ORIGINAL strings as
		// upvalues (lua_settop(L, 2) + pushcclosure captures the existing
		// values — lstrlib.c:859-865: zero creation, zero charge); these
		// extraction copies stay unbilled, matching the official per-call zero.
		Upvals: []value.Value{value.Str(s), value.Str(p), ud},
	})
	return 1, L.Push(fn)
}

// gmatchAuxUpval mirrors gmatch_aux's state fetch: the official reads
// ((GMatchState*)lua_touserdata(L, lua_upvalueindex(3))) (lstrlib.c:838).
// The corrupted-slot arm follows the KI-030 policy: debug.setupvalue
// replacing upvalue 3 makes the official dereference garbage (UB — a crash
// with no official error message exists); golua54 raises a clear Lua error
// instead (message is golua54's own, registered divergence).
func gmatchAuxUpval(L *runtime.State) (int, error) {
	gm, ok := gmatchStateOf(L)
	if !ok {
		return 0, libError(L, "invalid gmatch state: upvalue 3 was replaced (the official crashes here)")
	}
	return gm.aux(L)
}

// gmatchStateOf extracts the GMatchState from the CALLING closure's
// upvalue 3 — the same shape as math's randStateOf (rand.go:189-204,
// KI-030): at the native boundary the frame's function slot holds the
// closure, whose upvalue 3 is the state userdata. ok=false is the
// corrupted-slot arm.
func gmatchStateOf(L *runtime.State) (*gmatchState, bool) {
	f, ok := runtime.AsFunction(L.Get(L.Ci().Func))
	if !ok || len(f.Upvals) < 3 {
		return nil, false
	}
	u, ok := runtime.UserDataObjOf(f.Upvals[2])
	if !ok {
		return nil, false
	}
	gm, ok := u.Data.(*gmatchState)
	if !ok {
		return nil, false
	}
	return gm, true
}

// aux mirrors gmatch_aux (lstrlib.c:837-850): walk positions pos..src_end
// inclusive, reprep the state per position, and return the captures of the
// first match that is not the previous match's end (the e != lastmatch rule
// that terminates empty-match iterations). Exhaustion returns 0 values —
// not nil (probe: select("#", exhausted) == 0).
func (gm *gmatchState) aux(L *runtime.State) (int, error) {
	for src := gm.pos; src <= gm.ms.SrcEnd; src++ {
		// C reprepstates INSIDE the position loop (gmatch_aux, lstrlib.c:843):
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
