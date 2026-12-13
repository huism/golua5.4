package vm

// VM-002 metamethod dispatch layer (official ltm.c) and error family
// (official ldebug.c).
//
// Phase 4 covers tables only: string metatables are installed by the string
// library (lstrlib.c:277-294, Phase 8), userdata metatables arrive with the
// userdata library (Phase 5), and the official per-type default table
// G(L)->mt[] is empty in the bare core — so getTMByObj finds metamethods on
// tables only. Function metamethods are the Phase 5 call boundary
// (tmCallBoundary); a non-function metamethod follows the official
// tryfuncTM chain simulation and ends in luaG_callerror.

import (
	"golua54/internal/bytecode"
	"golua54/internal/runtime"
	"golua54/internal/table"
	"golua54/internal/value"
)

// getTMByObj looks up the metamethod for object o (official
// luaT_gettmbyobj, ltm.c:71-84). The official returns nilvalue when absent;
// golua54 reports found=false (the official notm() test is ttisnil).
func (x *execCtx) getTMByObj(o value.Value, event int) (value.Value, bool) {
	tbl, ok := table.AsTable(o)
	if !ok {
		return value.Nil(), false // Phase 4: tables only (see file doc)
	}
	mt := tbl.Metatable()
	if mt == nil {
		return value.Nil(), false
	}
	v := mt.Get(value.Str(bytecode.EventName(event)))
	if v.IsNil() {
		return value.Nil(), false
	}
	return v, true
}

// isFunctionValue reports whether v is callable (official ttisfunction:
// Lua closure / C function / Go closure). Phase 4: runtime.Function covers
// both Lua closures and natives.
func isFunctionValue(v value.Value) bool {
	_, ok := runtime.AsFunction(v)
	return ok
}

// tmCallBoundary is the Phase 5 boundary: the official callTMres/callTM hands
// the metamethod to the call machinery (luaD_call, ldo.c), which first runs
// tryfuncTM (ldo.c:438-457). VM-002 cannot call yet; the boundary names the
// metamethod Phase 5 would execute (the lookup event).
func (x *execCtx) tmCallBoundary(event int) error {
	return &runtime.ErrUnimplemented{
		What: "metamethod " + bytecode.EventName(event) + " execution",
	}
}

// tmExec simulates the tryfuncTM chain (luaD_tryfuncTM, ldo.c:438-457) for a
// metamethod value: a function is the Phase 5 call boundary (named by the
// lookup event); a non-function chains to its __call metamethod (capped at
// maxTagLoop); a dead end raises luaG_callerror naming the instruction's
// event (funcnamefromcode reads the current instruction — probe-verified: LE
// falling back to __lt reports 'le').
//
// Documented divergence: the official __call chain of non-functions ends in a
// hang (the call machinery retries the same dead end); golua54 caps the walk
// at maxTagLoop and reports "'__call' chain too long; possible loop".
func (x *execCtx) tmExec(tm value.Value, lookupEvent, instrEvent int) error {
	event := lookupEvent // the metamethod that led to 'tm' (its event)
	for loop := 0; loop < maxTagLoop; loop++ {
		if isFunctionValue(tm) {
			// Phase 5 would call 'tm'; the boundary names the metamethod we
			// reached it through — its own event when 'tm' is the looked-up
			// metamethod, __call once the chain followed __call.
			return x.tmCallBoundary(event)
		}
		next, found := x.getTMByObj(tm, tmCall)
		if !found {
			return x.callError(tm, instrEvent) // dead end: name the instruction
		}
		tm = next      // chain to __call (official tryfuncTM)
		event = tmCall // 'tm' is now the __call metamethod
	}
	return x.raiseRunError("'__call' chain too long; possible loop")
}

// findBinTM is callbinTM (ltm.c:137-145): try the first operand's
// metamethod, then the second's.
func (x *execCtx) findBinTM(p1, p2 value.Value, event int) (value.Value, bool) {
	if tm, found := x.getTMByObj(p1, event); found {
		return tm, true
	}
	return x.getTMByObj(p2, event)
}

// tryBinTM is luaT_trybinTM (ltm.c:148-164): callbinTM, or the official error
// fallback — bitwise events blame a tointerror when both operands are numbers,
// opinterror otherwise; arithmetic events blame opinterror. The third parameter
// is Phase 5's result register (callTMres would write there); Phase 4's tmExec
// always aborts, so it is unused.
func (x *execCtx) tryBinTM(p1, p2 value.Value, _ int, event int) error {
	if tm, found := x.findBinTM(p1, p2, event); found {
		return x.tmExec(tm, event, event)
	}
	switch event {
	case tmBand, tmBor, tmBxor, tmShl, tmShr, tmBnot:
		if p1.IsNumber() && p2.IsNumber() {
			return x.toIntError(p1, p2)
		}
		return x.opIntError(p1, p2, "perform bitwise operation on")
	default:
		return x.opIntError(p1, p2, "perform arithmetic on")
	}
}

// tryBinAssocTM is luaT_trybinassocTM (ltm.c:175-181): flip swaps the operand
// order (the commutative form "1 + x", lcode.c codecommutative).
func (x *execCtx) tryBinAssocTM(p1, p2 value.Value, flip bool, resReg int, event int) error {
	if flip {
		return x.tryBinTM(p2, p1, resReg, event)
	}
	return x.tryBinTM(p1, p2, resReg, event)
}

// tryBinITM is luaT_trybiniTM (ltm.c:184-189): the immediate form wraps the
// integer in a value and delegates to trybinassocTM.
func (x *execCtx) tryBinITM(p1 value.Value, im int64, flip bool, resReg int, event int) error {
	return x.tryBinAssocTM(p1, value.Int(im), flip, resReg, event)
}

// tryConcatTM is luaT_tryconcatTM (ltm.c:167-172): callbinTM(TM_CONCAT), or
// concaterror. The third parameter is Phase 5's result register (top-2, where
// callTMres would write); Phase 4's tmExec always aborts, so it is unused.
func (x *execCtx) tryConcatTM(p1, p2 value.Value, _ int) error {
	if tm, found := x.findBinTM(p1, p2, tmConcat); found {
		return x.tmExec(tm, tmConcat, tmConcat)
	}
	return x.concatError(p1, p2)
}

// callOrderTM is luaT_callorderTM (ltm.c:201-218): callbinTM(event), or for
// TM_LE the LUA_COMPAT_LT_LE fallback '!(p2 < p1)' via __lt, or ordererror.
// The CIST_LEQ mark (yield continuation) is skipped — Phase 4 has no yields.
// Phase 4 always aborts via tmExec or orderError; the bool is the Phase 5
// placeholder (callTMres result: !isfalse for the event, isfalse — negated —
// for the LE fallback).
func (x *execCtx) callOrderTM(p1, p2 value.Value, event int) (bool, error) {
	if tm, found := x.findBinTM(p1, p2, event); found {
		// Phase 5: return !isfalse(callTMres result).
		return false, x.tmExec(tm, event, event)
	}
	if event == tmLe {
		if tm, found := x.findBinTM(p2, p1, tmLt); found {
			// 'p1 <= p2' is the negation of 'p2 < p1' (ltm.c:211). The
			// callerror names the INSTRUCTION event (le), not the metamethod
			// (lt) — funcnamefromcode reads the current instruction.
			return false, x.tmExec(tm, tmLt, tmLe)
		}
	}
	return false, x.orderError(p1, p2)
}

// callOrderITM is luaT_callorderiTM (ltm.c:221-235): wrap the small
// immediate (float when isfloat, else integer), flip swaps the operands.
func (x *execCtx) callOrderITM(p1 value.Value, im int64, flip, isfloat bool, event int) (bool, error) {
	var aux value.Value
	if isfloat {
		aux = value.Float(float64(im))
	} else {
		aux = value.Int(im)
	}
	if flip {
		return x.callOrderTM(aux, p1, event)
	}
	return x.callOrderTM(p1, aux, event)
}

// tmShortName is the metamethod name without the "__" prefix (official
// funcnamefromcode: getshrstr(tmname[tm]) + 2, ldebug.c:656).
func tmShortName(event int) string {
	name := bytecode.EventName(event)
	if len(name) > 2 && name[:2] == "__" {
		return name[2:]
	}
	return name
}

// --- the official error family (ldebug.c) -----------------------------------

// typeError is the official typeerror (ldebug.c:751-755): "attempt to %s a
// %s value%s" (op, objtypename, extra).
func (x *execCtx) typeError(o value.Value, op, extra string) error {
	return x.raiseRunError("attempt to " + op + " a " + x.objTypeName(o) + " value" + extra)
}

// luaTypeError is luaG_typeerror (ldebug.c:762-764): typeerror with the
// object's varinfo suffix.
func (x *execCtx) luaTypeError(o value.Value, op string) error {
	return x.typeError(o, op, x.varInfo(o))
}

// callError is luaG_callerror (ldebug.c:772-778): "attempt to call a X value"
// with the " (metamethod 'Y')" suffix when the call came from a metamethod
// site. The named event is the instruction's (funcnamefromcode reads the
// current instruction — probe-verified). Phase 4 always has a valid event;
// the invalid-event fallback (varInfo only) is reserved for VM-003 CALL sites.
func (x *execCtx) callError(o value.Value, instrEvent int) error {
	if instrEvent >= 0 && instrEvent < numTMEvents {
		return x.typeError(o, "call", " (metamethod '"+tmShortName(instrEvent)+"')")
	}
	return x.luaTypeError(o, "call")
}

// opIntError is luaG_opinterror (ldebug.c:793-798): p1 is blamed unless it is
// a number (then p2 is blamed).
func (x *execCtx) opIntError(p1, p2 value.Value, msg string) error {
	if !p1.IsNumber() {
		p2 = p1
	}
	return x.luaTypeError(p2, msg)
}

// toIntError is luaG_tointerror (ldebug.c:804-809): when p1 has no integer
// representation (LUA_FLOORN2I = F2Ieq), p1 is blamed; the number value
// itself is not printed.
func (x *execCtx) toIntError(p1, p2 value.Value) error {
	if _, ok := p1.ToInt(value.F2Ieq); !ok {
		p2 = p1
	}
	return x.raiseRunError("number" + x.varInfo(p2) + " has no integer representation")
}

// orderError is luaG_ordererror (ldebug.c:812-819): same typename -> "two X
// values", otherwise "X with Y". No varinfo, no "value" suffix in the mixed.
func (x *execCtx) orderError(p1, p2 value.Value) error {
	t1 := x.objTypeName(p1)
	t2 := x.objTypeName(p2)
	if t1 == t2 {
		return x.raiseRunError("attempt to compare two " + t1 + " values")
	}
	return x.raiseRunError("attempt to compare " + t1 + " with " + t2)
}

// concatError is luaG_concaterror (ldebug.c:787-790): p1 is blamed unless it
// is a string or number-convertible (then p2 is blamed).
func (x *execCtx) concatError(p1, p2 value.Value) error {
	if p1.IsString() || p1.IsNumber() {
		p1 = p2
	}
	return x.luaTypeError(p1, "concatenate")
}

// objTypeName is luaT_objtypename (ltm.c:91-100): a table/userdata with a
// metatable reports its __name string metafield; everything else gets the
// official type name. Phase 4: only tables can be renamed (userdata
// metatables arrive with Phase 5).
func (x *execCtx) objTypeName(o value.Value) string {
	if o.Kind() == value.KindTable {
		if tbl, ok := table.AsTable(o); ok {
			if mt := tbl.Metatable(); mt != nil {
				if name := mt.Get(value.Str("__name")); name.IsString() {
					return name.Str()
				}
			}
		}
	}
	// Userdata __name: Phase 5 (no userdata library yet).
	return value.TypeName(o.Kind())
}
