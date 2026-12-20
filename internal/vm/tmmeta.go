package vm

// VM-002 metamethod dispatch layer (official ltm.c) and error family
// (official ldebug.c). VM-007 turns the Phase 4 boundary into execution: a
// found metamethod value is invoked through the official push protocol
// (luaT_callTMres / luaT_callTM, ltm.c:103-134), and a non-function
// metamethod value follows the official tryfuncTM retry chain inside
// runtime.ResolveCallChain (ldo.c:438-450) — the same machinery OP_CALL
// reaches directly (KI-023 removed; KI-019's cap now lives there).
//
// Lookup covers tables, strings and userdata (getTMByObj): the string
// library's createmetatable (lstrlib.c:1851-1862, STD-002) installs the
// string type's default metatable (the arithmetic natives + __index = the
// library), read through the official default arm G(L)->mt[LUA_TSTRING]
// (ltm.c:71-84); the userdata arm (ltm.c:75-77, STD-007) reads the
// per-object Udata.metatable slot (the io library's file handles), and the
// official's remaining per-type mt[] slots are empty in the bare core.

import (
	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// getTMByObj looks up the metamethod for object o (official
// luaT_gettmbyobj, ltm.c:71-84). The official returns nilvalue when absent;
// golua54 reports found=false (the official notm() test is ttisnil).
func (x *execCtx) getTMByObj(o value.Value, event int) (value.Value, bool) {
	var mt *table.Table
	if o.IsString() {
		// Official default arm (ltm.c:80-82): G(L)->mt[LUA_TSTRING] — the
		// string type's default metatable (createmetatable, lstrlib.c:
		// 1851-1862; the slot is type-global, strings carry no per-object
		// metatable). nil until the string library installs it.
		mt = x.L.StringMetatable()
	} else if tbl, ok := table.AsTable(o); ok {
		mt = tbl.Metatable()
	} else {
		// STD-007: the userdata arm (ltm.c:75-77) — Udata.metatable, the
		// per-object slot (the io library's file handles). runtime owns the
		// typed view (userdata.go, the gc-leaf `any` precedent).
		mt = runtime.UserdataMetatable(o)
	}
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

// savestate is the official savestate (lvm.c:1120): 'savepc(L), L->top.p =
// ci->top.p'. The Protect wrapper (lvm.c:1127) runs it before every code
// path that can invoke a metamethod, so the TM's f/p1/p2 pushes land above
// the whole frame window instead of clobbering live registers (the loop top
// between instructions is otherwise meaningless — the official invalidates
// it for non-IT instructions, lvm.c:1188). golua54 stamps ci.SavedPc on
// every fetch (vm.go package doc), so the savepc half is already done; the
// top half is what remains. Sites whose official counterpart uses ProtectNT
// (OP_CONCAT: top = ra+n is set by the opcode itself, lvm.c:1591) do NOT
// savestate — see tryConcatTM/exec_concat.go.
func (x *execCtx) savestate() error {
	return x.L.SetTopUnfilled(x.ci.Top)
}

// callTMres is luaT_callTMres (ltm.c:119-134): push the metamethod and its
// two operands at top, call with ONE result, move the result to res.
//
//	official                                     golua54
//	func = L->top (EXTRA_STACK assumed)           L.Push x3 (bound-checked
//	                                             growth absorbs the margin —
//	                                             state.go ExtraStack doc)
//	luaD_call(func, 1) / callnoyield (isLuacode) isLuacode branch (ltm.c:
//	                                             110-115): L.Call (yieldable)
//	                                             when the caller frame is Lua,
//	                                             L.CallNoYield when C or the
//	                                             frame is running a hook
//	                                             (CIST_HOOKED, lstate.h:244) — a
//	                                             metamethod may yield across a
//	                                             coroutine resume (COR-003)
//	res = restorestack(...); setobjs2s(res,      result sits at funcIdx after
//	  --L->top.p)                                 poscall (moveresults wanted=1,
//	                                             ldo.c:466-471); top ends at
//	                                             funcIdx (the official '--top')
//
// The pushes land above top (after the caller's savestate, above the whole
// frame window); the transient slots are garbage after the move — the
// official leaves them too. The nCCalls budget is consumed exactly like the
// official luaD_call -> ccall (probe p12: a self-recursive __add dies with
// "C stack overflow"; the error leaks the count to the boundary per the
// Call contract). A non-function 'tm' is not special-cased here: the pushed
// value goes through runtime.Precall's tryfuncTM retry chain (the official
// callTMres likewise hands ANY found metamethod value to luaD_call).
func (x *execCtx) callTMres(tm, p1, p2 value.Value, res int) error {
	funcIdx := x.L.Top()
	if err := x.L.Push(tm); err != nil { // setobj2s(L, func, f)
		return err
	}
	if err := x.L.Push(p1); err != nil { // 1st argument
		return err
	}
	if err := x.L.Push(p2); err != nil { // 2nd argument
		return err
	}
	// ltm.c:110-115: isLuacode(L->ci) ? luaD_call : luaD_callnoyield. The
	// pushes above do not change the frame, so L.Ci() is still the caller's
	// frame here. Since STD-009 the hooked-frame arm is live, not future
	// C-caller speculation: a metamethod invoked while the caller frame is
	// running a hook (CIST_HOOKED) must not yield
	// (isLuacode = !(CIST_C|CIST_HOOKED), lstate.h:244).
	if x.L.Ci().IsLuacode() {
		if err := x.L.Call(funcIdx, 1); err != nil { // luaD_call(func, 1)
			return err
		}
	} else if err := x.L.CallNoYield(funcIdx, 1); err != nil { // luaD_callnoyield
		return err
	}
	// After the call the single result sits at funcIdx and top = funcIdx+1;
	// the official '--L->top.p' reads it and leaves top = funcIdx.
	result := x.L.Get(funcIdx)
	if err := x.L.SetTopUnfilled(funcIdx); err != nil {
		return err
	}
	x.L.Set(res, result)
	// Protect sync (lvm.c:1127): every official callTMres site wraps the
	// call in Protect — the metamethod runs arbitrary code (a sethook
	// inside it reaches this frame only here).
	x.syncTrap()
	return nil
}

// callTM is luaT_callTM (ltm.c:103-116): the __newindex form — four slots
// (f and three operands), called with ZERO results: the metamethod's return
// value is ignored (probe p04: "returned" vanished, no error). top ends at
// funcIdx by itself — moveresults wanted=0 sets 'L->top.p = res' (ldo.c:
// 463-465), so no top adjustment is needed here.
func (x *execCtx) callTM(tm, p1, p2, p3 value.Value) error {
	funcIdx := x.L.Top()
	if err := x.L.Push(tm); err != nil { // setobj2s(L, func, f)
		return err
	}
	if err := x.L.Push(p1); err != nil { // 1st argument
		return err
	}
	if err := x.L.Push(p2); err != nil { // 2nd argument
		return err
	}
	if err := x.L.Push(p3); err != nil { // 3rd argument
		return err
	}
	// isLuacode branch (ltm.c:110-115), as in callTMres: the yieldable call
	// for a plain Lua frame, the no-yield call for a C frame or a frame
	// running a hook (CIST_HOOKED).
	if x.L.Ci().IsLuacode() {
		if err := x.L.Call(funcIdx, 0); err != nil { // luaD_call(func, 0)
			return err
		}
	} else if err := x.L.CallNoYield(funcIdx, 0); err != nil { // luaD_callnoyield(func, 0)
		return err
	}
	x.syncTrap() // Protect sync (lvm.c:1127), as in callTMres
	return nil
}

// findBinTM is callbinTM (ltm.c:137-145): try the first operand's
// metamethod, then the second's.
func (x *execCtx) findBinTM(p1, p2 value.Value, event int) (value.Value, bool) {
	if tm, found := x.getTMByObj(p1, event); found {
		return tm, true
	}
	return x.getTMByObj(p2, event)
}

// tryBinTM is luaT_trybinTM (ltm.c:148-164): callbinTM — the first
// operand's metamethod, else the second's (ltm.c:137-145) — invoked with
// res (the ABSOLUTE result slot, the official StkId res: callers pass
// base+RA(i)), or the official error fallback: bitwise events blame a
// tointerror when both operands are numbers, opinterror otherwise;
// arithmetic events blame opinterror. Every official callbinTM site wraps
// the call in Protect (lvm.c:1524/1536/1545/1560/1571) — the savestate runs
// here so the TM's f/p1/p2 pushes land above the whole frame window.
func (x *execCtx) tryBinTM(p1, p2 value.Value, res int, event int) error {
	if err := x.savestate(); err != nil {
		return err
	}
	if tm, found := x.findBinTM(p1, p2, event); found {
		return x.callTMres(tm, p1, p2, res)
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
// order (the commutative form "1 + x", lcode.c codecommutative). res is the
// absolute result slot (see tryBinTM).
func (x *execCtx) tryBinAssocTM(p1, p2 value.Value, flip bool, res int, event int) error {
	if flip {
		return x.tryBinTM(p2, p1, res, event)
	}
	return x.tryBinTM(p1, p2, res, event)
}

// tryBinITM is luaT_trybiniTM (ltm.c:184-189): the immediate form wraps the
// integer in a value and delegates to trybinassocTM. res is absolute.
func (x *execCtx) tryBinITM(p1 value.Value, im int64, flip bool, res int, event int) error {
	return x.tryBinAssocTM(p1, value.Int(im), flip, res, event)
}

// tryConcatTM is luaT_tryconcatTM (ltm.c:167-172): callbinTM(TM_CONCAT) with
// res (absolute — the caller passes top-2, so the result replaces the FIRST
// operand slot), or concaterror. The official OP_CONCAT site (lvm.c:1592)
// uses ProtectNT — savepc only, NO savestate: the opcode itself sets
// top = ra+n before the call (lvm.c:1591), and the pushes must land above
// the whole operand block, not at the frame window.
func (x *execCtx) tryConcatTM(p1, p2 value.Value, res int) error {
	if tm, found := x.findBinTM(p1, p2, tmConcat); found {
		return x.callTMres(tm, p1, p2, res)
	}
	return x.concatError(p1, p2)
}

// callOrderTM is luaT_callorderTM (ltm.c:201-218): callbinTM(event) with the
// result at top (resIdx = top BEFORE the call — after poscall the single
// result sits exactly there), returning !isfalse(result); or for TM_LE the
// LUA_COMPAT_LT_LE fallback '!(p2 < p1)' via __lt — the negated form,
// probe-verified (p08: onlylt <= other with a truthy __lt(other, onlylt)
// returns FALSE); or ordererror. The official sites wrap the whole thing in
// Protect (lvm.c:1104/1117) — savestate runs here. The CIST_LEQ mark
// (ltm.c:210-213) brackets the fallback comparison so a yield suspended
// inside it is negated correctly on resume (COR-003; luaV_finishOp's
// comparison arm, lvm.c:845-848).
//
// There is NO function check on the found metamethod: ANY non-nil value goes
// through callTMres, and a non-function one dead-ends in runtime.Precall's
// tryfuncTM chain — the official luaD_call -> tryfuncTM path (ldo.c:438).
// The dead end names the INSTRUCTION event (le for the fallback), which the
// VM namer reconstructs from the current instruction (funcnamefromcode,
// ldebug.c:617-660 — probe p10: __lt dead end under OP_LE reports
// 'le', not 'lt').
func (x *execCtx) callOrderTM(p1, p2 value.Value, event int) (bool, error) {
	if err := x.savestate(); err != nil {
		return false, err
	}
	if tm, found := x.findBinTM(p1, p2, event); found {
		resIdx := x.L.Top() // res = L->top.p evaluated BEFORE callbinTM (ltm.c:203)
		if err := x.callTMres(tm, p1, p2, resIdx); err != nil {
			return false, err
		}
		return !x.L.Get(resIdx).IsFalse(), nil
	}
	if event == tmLe {
		if tm, found := x.findBinTM(p2, p1, tmLt); found {
			// 'p1 <= p2' is the negation of 'p2 < p1' (ltm.c:211).
			// ltm.c:210-213: mark CIST_LEQ so luaV_finishOp's comparison arm
			// negates a yield-resumed result inside the fallback comparison
			// (lvm.c:845-848). Cleared on success (ltm.c:212); on a yield or
			// error the mark stays on the frame (ltm.c:216: "error will remove
			// this ci; no need to clear mark") — resume#2's finishOp comparison
			// arm clears it.
			x.L.Ci().Status |= runtime.CistLeq
			resIdx := x.L.Top()
			if err := x.callTMres(tm, p2, p1, resIdx); err != nil {
				return false, err
			}
			x.L.Ci().Status &^= runtime.CistLeq
			return x.L.Get(resIdx).IsFalse(), nil // '!(b < a)'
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
// funcnamefromcode: getshrstr(tmname[tm]) + 2, ldebug.c:656). The VM namer
// (callerr.go) builds the " (metamethod 'X')" suffix with it.
func tmShortName(event int) string {
	name := bytecode.EventName(event)
	if len(name) > 2 && name[:2] == "__" {
		return name[2:]
	}
	return name
}

// --- the official error family (ldebug.c) -----------------------------------
//
// luaG_callerror (ldebug.c:772-778) has no VM counterpart any more: every
// dead-end call error is raised by runtime.callError (ResolveCallChain), and
// its " (metamethod 'X')" / " (kind 'name')" suffix comes from the registered
// VM namer (callerr.go) reading the frame's SavedPc instruction.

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

// luaTypeErrorUpval is luaG_typeerror for a GETTABUP/SETTABUP direct-cell
// operand: the official getupvalname pointer match (ldebug.c:706-717) names
// the cell's upvalue regardless of its value. golua54 threads the upvalue
// index in place of the pointer match (objname.go's varInfo doc — the cell
// match is unreachable from a value scan).
func (x *execCtx) luaTypeErrorUpval(o value.Value, op string, uvIdx int) error {
	return x.typeError(o, op, x.varInfoUpval(uvIdx))
}

// luaTypeErrorReg is luaG_typeerror for an operand whose blamed REGISTER is
// known: the official passes the operand's TValue pointer (the opcode's
// vRB(i)/s2v(RA(i)) slot) to varinfo, whose instack (ldebug.c:690-698) maps
// the pointer to its frame position and names that slot's writer. golua54
// threads the frame-relative register index in place of the pointer match —
// the value scan of varInfo lets an earlier equal-valued slot shadow the
// blamed one (big.lua:47: a nil callee slot shadows the nil operand slot,
// CONF-001).
func (x *execCtx) luaTypeErrorReg(o value.Value, op string, reg int) error {
	return x.typeError(o, op, x.varInfoReg(reg))
}

// luaTypeErrorBare is luaG_typeerror for an operand the official cannot
// name: chain positions of finishget/finishset blame the pointer
// luaT_gettmbyobj returned (a metatable-array slot or the nilvalue
// singleton, ltm.c:55-95) — never a frame slot nor an upvalue cell — so
// varinfo resolves to nothing (instack and getupvalname both fail). The
// C-API seams (api_table.go) pass reg -1 under a synthetic CistC ctx,
// where the official's isLua(ci) gate (ldebug.c:736) yields the same bare
// form.
func (x *execCtx) luaTypeErrorBare(o value.Value, op string) error {
	return x.typeError(o, op, "")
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

// objTypeName is luaT_objtypename (ltm.c:91-100) — runtime.ObjTypeName owns
// the __name lookup (the runtime call error needs it too, ldebug.c:753);
// the VM error family (typeError/luaTypeError) shares the one implementation.
func (x *execCtx) objTypeName(o value.Value) string {
	return runtime.ObjTypeName(x.L, o)
}
