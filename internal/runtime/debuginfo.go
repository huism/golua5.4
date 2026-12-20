package runtime

// STD-009: the debug introspection primitives — the runtime half of the
// debug library. These mirror the official ldebug.c / lapi.c query layer that
// ldblib.c sits on: lua_getstack (frame walk), luaG_findlocal +
// luaF_getlocalname + findvararg (local-variable lookup), lua_getlocal /
// lua_setlocal, aux_upvalue + lua_getupvalue / lua_setupvalue /
// lua_upvalueid / lua_upvaluejoin (upvalue access), funcinfo +
// collectvalidlines + auxgetinfo + lua_getinfo (debug.getinfo's field fill),
// and getfuncname -> funcnamefromcall -> funcnamefromcode (the 'n' option,
// shared with the argument-error name seam — argname.go).
//
// Offset mapping (hook.go's package comment, load-bearing): the official
// ci->u.l.savedpc points ONE PAST the current instruction and every consumer
// subtracts one (pcRel, currentpc); golua54's CallInfo.SavedPc IS the current
// instruction index. So currentpc(ci) maps to ci.SavedPc directly, and
// getcurrentline(ci) = luaG_getfuncline(p, currentpc(ci)) = p.LineAt(ci.SavedPc)
// (bytecode.Proto.LineAt mirrors the getbaseline+walk absolute-line computation,
// proto.go:92).
//
// NULL-string convention: the official query layer signals "no answer" with a
// NULL const char*; golua54 carries "" for NULL (the same convention
// ProtoInfo.UpvalueName uses). The one place the distinction is observable is
// debug.getinfo's 'n' option (a NULL name pushes nil, not ""): the invariant
// name == NULL <=> namewhat == "" (auxgetinfo, ldebug.c:361-367) lets the
// stdlib recover it from Debug.NameWhat.
//
// C-closure upvalue boundary (KI-030 closure, 2026-12-18): the official VCCL
// closures carry a plain TValue upvalue array (CClosure.upvalue[],
// lobject.h), so debug.getupvalue/getinfo 'u' see math.random's RanState
// capture. golua54 natives carry Function.Upvals (the same plain-slot shape)
// — the math random family mounts the shared RanState userdata there; every
// other native carries none (n out of range -> NULL, nups = 0, exactly the
// official's arms for upvalue-less C closures).

import (
	"strings"

	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// --- frame walk (lua_getstack, ldebug.c:163-177) ----------------------------

// GetStack resolves the frame at stack 'level' (0 = the current frame, 1 =
// its caller, ...). Returns false for a negative level, a level past the base
// sentinel, or the no-frames state (level 0 with L->ci == &L->base_ci — the
// same truth value HasFrames reports). The walk stops AT the sentinel (its
// Prev is never read past the terminus), mirroring the official's
// ci != &L->base_ci loop guard (ldebug.c:168-170).
func (L *State) GetStack(level int) (*CallInfo, bool) {
	if level < 0 { // invalid (negative) level (ldebug.c:166)
		return nil, false
	}
	ci := L.Ci()
	for level > 0 && ci != L.frames[0] { // walk up 'level' frames
		level--
		ci = L.frames[ci.Prev]
	}
	if level == 0 && ci != L.frames[0] { // level found? (ldebug.c:170)
		return ci, true
	}
	return nil, false // no such level (ldebug.c:174)
}

// --- local variables (luaG_findlocal, ldebug.c:187-220) ---------------------

// findVararg mirrors findvararg (ldebug.c:187-196): resolve a negative local
// index n to a vararg slot. Only a vararg Lua frame has varargs; n >= -nextra
// counts back from the frame's virtual func slot. The name is the generic
// "(vararg)" for any vararg. Returns ok=false when the frame is not a vararg
// function or n is out of range.
func (L *State) findVararg(ci *CallInfo, n int) (name string, pos int, ok bool) {
	p := L.frameProto(ci)
	if p == nil || !p.HasVararg() {
		return "", 0, false
	}
	nextra := ci.NextraArgs
	if n >= -nextra { // 'n' is negative (ldebug.c:190)
		pos = ci.Func - nextra - (n + 1) // ldebug.c:191
		return "(vararg)", pos, true     // generic name (ldebug.c:192)
	}
	return "", 0, false // no such vararg (ldebug.c:195)
}

// getLocalName mirrors luaF_getlocalname (lfunc.c:283-294): the name of the
// n-th (1-based) local variable active at instruction pc. The official scan
// relies on the locvar table's startpc ordering (it breaks at the first
// startpc > pc); golua54's LocVars preserves the compiler's emission order, so
// the same linear scan is faithful. "" stands for the official NULL.
func getLocalName(p ProtoInfo, n, pc int) string {
	for _, lv := range p.LocalVars() {
		if lv.StartPc > pc { // startpc <= pc loop guard (lfunc.c:284)
			break
		}
		if pc < lv.EndPc { // is variable active? (lfunc.c:285)
			n--
			if n == 0 {
				return lv.Name
			}
		}
	}
	return "" // not found (lfunc.c:293)
}

// calleeFunc returns the func slot of ci's callee — the official ci->next->func
// (ldebug.c:209), the frame directly above ci that ends ci's stack region.
// golua54's chain points DOWNWARD (PushFrame sets Prev = the then-current
// index and appends), so the chain is linear in frame order: the frame at
// index k has Prev == k-1 and ci's callee sits at ci's index + 1. Returns
// false when ci is the current frame (no callee — the caller uses L.top).
func (L *State) calleeFunc(ci *CallInfo) (int, bool) {
	for i, f := range L.frames {
		if f == ci {
			if i+1 < len(L.frames) {
				return L.frames[i+1].Func, true
			}
			return 0, false
		}
	}
	return 0, false
}

// findLocal mirrors luaG_findlocal (ldebug.c:199-220): resolve the n-th local
// of frame ci (n >= 1 = params/locals, n < 0 = varargs). Returns the name and
// the stack slot (pos); ok is false when there is no name. The
// "(temporary)"/"(C temporary)" arm covers a slot with no debug name that is
// still inside the frame's stack region (the limit is L->top for the current
// frame, the callee's func slot otherwise, ldebug.c:209).
func (L *State) findLocal(ci *CallInfo, n int) (name string, pos int, ok bool) {
	base := ci.Func + 1 // ldebug.c:200
	if ci.IsLua() {
		if n < 0 { // access to vararg values? (ldebug.c:203-204)
			return L.findVararg(ci, n)
		}
		if p := L.frameProto(ci); p != nil {
			name = getLocalName(p, n, ci.SavedPc) // currentpc ≡ SavedPc
		}
	}
	if name == "" { // no 'standard' name? (ldebug.c:208)
		limit := L.top
		if ci != L.Ci() { // (ci == L->ci) ? L->top.p : ci->next->func.p
			if f, found := L.calleeFunc(ci); found {
				limit = f
			}
			// else: defensive — ci is non-current yet has no callee (an
			// invariant violation); keep L.top, unobservable.
		}
		if limit-base >= n && n > 0 { // is 'n' inside 'ci' stack? (ldebug.c:210)
			if ci.IsLua() {
				name = "(temporary)"
			} else {
				name = "(C temporary)"
			}
			return name, base + (n - 1), true
		}
		return "", 0, false // no name (ldebug.c:215)
	}
	return name, base + (n - 1), true // *pos = base + (n - 1) (ldebug.c:218)
}

// GetLocal mirrors lua_getlocal (ldebug.c:223-242). With ar == nil it queries
// the function ON TOP of the stack (a non-active function: the live variables
// at function start — the parameters, pc 0, ldebug.c:226-231); otherwise it
// reads ar.I_ci's frame. On a name hit it pushes the local's value (the
// official setobjs2s + api_incr_top). "" / ok=false is the official NULL.
func (L *State) GetLocal(ar *Debug, n int) (name string, err error) {
	if ar == nil { // information about non-active function? (ldebug.c:226)
		f, ok := AsFunction(L.Get(L.top - 1))
		if !ok || f.Closure == nil {
			return "", nil // not a Lua function -> NULL (ldebug.c:227-228)
		}
		return getLocalName(f.Closure.Proto, n, 0), nil // pc 0: parameters
	}
	name, pos, ok := L.findLocal(ar.I_ci, n)
	if ok {
		if err = L.Push(L.Get(pos)); err != nil { // setobjs2s + api_incr_top
			return "", err
		}
	}
	return name, nil
}

// SetLocal mirrors lua_setlocal (ldebug.c:245-256): write the value on top of
// the stack into ar.I_ci's n-th local and pop it. Returns the name ("" = NULL,
// nothing written). Unlike GetLocal it has no ar == nil arm — the official
// requires an active frame (db_setlocal resolves the level first).
func (L *State) SetLocal(ar *Debug, n int) (name string, err error) {
	name, pos, ok := L.findLocal(ar.I_ci, n)
	if ok {
		L.Set(pos, L.Get(L.top-1)) // setobjs2s(L, pos, top-1) (ldebug.c:251)
		L.Pop(1)                   // pop value (ldebug.c:252)
	}
	return name, nil
}

// --- upvalues (aux_upvalue et al., lapi.c:1356-1462) ------------------------

// auxUpvalue mirrors aux_upvalue (lapi.c:1356-1380): resolve upvalue n of the
// function at stack index funcindex. Returns the name ("" = the official "" /
// "(no name)" / NULL distinctions collapsed — see below), the *Upvalue, and
// ok. The VLCL arm returns the closure's upvalue and its proto debug name
// ("(no name)" for a NULL name, lapi.c:1374-1377); the VCCL arm (C closure)
// and every other value report NULL — the C-closure slot read lives in
// GetUpvalue/SetUpvalue/UpvalueID's own f.Closure == nil arms (Function.
// Upvals, KI-030), which do not produce an *Upvalue box.
//
// The official distinguishes three name outcomes: "" (VCCL — no debug name),
// "(no name)" (VLCL with a NULL proto name), and the proto's name. golua54
// keeps "(no name)" verbatim; the VCCL "" arm is handled in the callers'
// native arms, so a VLCL found upvalue always carries a non-empty name here.
func (L *State) auxUpvalue(funcindex, n int) (name string, uv *Upvalue, ok bool) {
	f, isFunc := AsFunction(L.Get(funcindex))
	if !isFunc {
		return "", nil, false // default: not a closure (lapi.c:1379)
	}
	if f.Closure == nil {
		// VCCL / VLCF: golua54 natives have no upvalue array (KI-030), so the
		// official's 'n' not in [1, nupvalues] check fails for every n -> NULL.
		return "", nil, false
	}
	if n < 1 || n > len(f.Closure.Upvalues) {
		return "", nil, false // 'n' not in [1, sizeupvalues] (lapi.c:1369-1371)
	}
	uv = f.Closure.Upvalues[n-1]
	if p := f.Closure.Proto; p != nil {
		if upname := p.UpvalueName(n); upname != "" {
			return upname, uv, true
		}
	}
	return "(no name)", uv, true // VLCL with a NULL proto name (lapi.c:1377)
}

// GetUpvalue mirrors lua_getupvalue (lapi.c:1383-1392): resolve upvalue n of
// the function at funcindex and push its current value. found=false is the
// official NULL arm (out of range / not a closure — aux_upvalue, lapi.c:
// 1356-1380); found=true carries the name: "" = the VCCL arm (the C closure
// has no debug names, lapi.c:1365), "(no name)" = a VLCL with a NULL proto
// name, otherwise the proto's name. The VLCL value read follows the
// open/closed distinction (UpvalueValue: open upvalues dereference the
// OWNING thread's slot, closed ones the stored value); the VCCL value is
// the plain slot (CClosure.upvalue[], lobject.h).
func (L *State) GetUpvalue(funcindex, n int) (name string, found bool, err error) {
	f, isFunc := AsFunction(L.Get(funcindex))
	if !isFunc {
		return "", false, nil // default: not a closure (lapi.c:1379)
	}
	if f.Closure == nil {
		// VCCL arm (lapi.c:1359-1365): the plain slot, name "".
		if n < 1 || n > len(f.Upvals) {
			return "", false, nil // 'n' not in [1, f->nupvalues]
		}
		if err = L.Push(f.Upvals[n-1]); err != nil {
			return "", false, err
		}
		return "", true, nil
	}
	name, uv, ok := L.auxUpvalue(funcindex, n)
	if !ok {
		return "", false, nil
	}
	if err = L.Push(L.UpvalueValue(uv)); err != nil {
		return "", false, err
	}
	return name, true, nil
}

// SetUpvalue mirrors lua_setupvalue (lapi.c:1395-1408): pop the value on top
// of the stack and write it through upvalue n of the function at funcindex.
// found=false is the NULL arm — the value stays on the stack (the official
// pops only when aux_upvalue found the slot, lapi.c:1400-1403; see ldblib.c
// auxupvalue). found=true carries the name ("" = VCCL). The writes ride the
// official barriers: the VLCL write the Upvalue box's (luaC_barrier(L, owner,
// val), lapi.c:1404-1405), the VCCL write the CLOSURE's (obj2gco(f)).
func (L *State) SetUpvalue(funcindex, n int) (name string, found bool, err error) {
	fv := L.Get(funcindex)
	f, isFunc := AsFunction(fv)
	if !isFunc {
		return "", false, nil // default: not a closure (lapi.c:1379)
	}
	if f.Closure == nil {
		// VCCL arm: the plain slot write, owner = the closure object.
		if n < 1 || n > len(f.Upvals) {
			return "", false, nil
		}
		L.Pop(1) // L->top.p-- (lapi.c:1403)
		val := L.Get(L.top)
		f.Upvals[n-1] = val // setobj (lapi.c:1404)
		if obj := fv.Object(); obj != nil {
			L.barrierForward(&obj.GC, val) // luaC_barrier(L, obj2gco(f), val)
		}
		return "", true, nil
	}
	name, uv, ok := L.auxUpvalue(funcindex, n)
	if !ok {
		return "", false, nil
	}
	L.Pop(1)                         // L->top.p-- (lapi.c:1403)
	L.WriteUpvalue(uv, L.Get(L.top)) // setobj + luaC_barrier (lapi.c:1404-1405)
	return name, true, nil
}

// UpvalueID mirrors lua_upvalueid (lapi.c:1432-1452): the identity token of
// upvalue n of the function at funcindex. The VLCL arm returns the *Upvalue's
// cached lightuserdata token (two closures sharing an upvalue yield EQUAL
// tokens, official suite closure.lua:253-259); the VCCL arm (lapi.c:1438-
// 1441) returns the SLOT address &f->upvalue[n-1] — distinct per closure
// (the official randfuncs closures hold separate upvalue arrays), stable
// per closure+index (golua54 caches one LightUserData per slot: value.Equal
// is pointer identity for reference kinds). VLCF / non-function report
// NULL. ok=false is the NULL arm.
func (L *State) UpvalueID(funcindex, n int) (id value.Value, ok bool) {
	fv := L.Get(funcindex)
	f, isFunc := AsFunction(fv)
	if !isFunc {
		return value.Nil(), false // api_check "function expected" is debug-only
	}
	if f.Closure == nil {
		// VCCL arm: the slot address, minted once per slot (Function.
		// upvalIDs — the cache is only as stable as the slice: Upvals is
		// fixed at closure creation, mirroring the official flexible array).
		if n < 1 || n > len(f.Upvals) {
			return value.Nil(), false
		}
		slot := &f.Upvals[n-1]
		if f.upvalIDs == nil {
			f.upvalIDs = make([]value.Value, len(f.Upvals))
		}
		if f.upvalIDs[n-1].IsNil() { // not yet created: mint the stable token
			f.upvalIDs[n-1] = L.LightUserData(slot)
		}
		return f.upvalIDs[n-1], true
	}
	if n < 1 || n > len(f.Closure.Upvalues) {
		return value.Nil(), false // getupvalref's nullup arm (lapi.c:1424-1427)
	}
	uv := f.Closure.Upvalues[n-1]
	if uv.idObj.IsNil() { // not yet created: mint the stable token
		uv.idObj = L.LightUserData(uv)
	}
	return uv.idObj, true
}

// UpvalueJoin mirrors lua_upvaluejoin (lapi.c:1455-1462): make upvalue n1 of
// the Lua closure at fidx1 refer to the same UpVal as upvalue n2 of the Lua
// closure at fidx2 ('*up1 = *up2'), then barrier the closure object (the
// official luaC_objbarrier(L, f1, *up1), lapi.c:1461). Both arguments must be
// Lua closures — db_upvaluejoin rejects C functions ("Lua function expected",
// ldblib.c:312-313) before reaching here, and the official getupvalref's
// api_check(ttisLclosure) is debug-only. A bad upvalue index is the official's
// api_check("invalid upvalue index") — also debug-only; golua54 reports it as
// an error rather than continuing with a null pointer.
func (L *State) UpvalueJoin(fidx1, n1, fidx2, n2 int) error {
	v1 := L.Get(fidx1)
	f1, ok1 := AsFunction(v1)
	if !ok1 || f1.Closure == nil {
		return L.RaiseRunError("Lua function expected")
	}
	v2 := L.Get(fidx2)
	f2, ok2 := AsFunction(v2)
	if !ok2 || f2.Closure == nil {
		return L.RaiseRunError("Lua function expected")
	}
	if n1 < 1 || n1 > len(f1.Closure.Upvalues) {
		return L.RaiseRunError("invalid upvalue index")
	}
	if n2 < 1 || n2 > len(f2.Closure.Upvalues) {
		return L.RaiseRunError("invalid upvalue index")
	}
	up2 := f2.Closure.Upvalues[n2-1]
	f1.Closure.Upvalues[n1-1] = up2 // *up1 = *up2 (lapi.c:1460)
	// luaC_objbarrier(L, f1, *up1): the closure object is the barrier parent.
	if o := v1.Object(); o != nil {
		L.barrierUpvalue(&o.GC, up2)
	}
	return nil
}

// --- debug.getinfo field fill (funcinfo / collectvalidlines / auxgetinfo) ---

// funcInfo mirrors funcinfo (ldebug.c:259-282): fill ar's source fields from
// the closure f (nil for a non-Lua function). A C function reports "=[C]" /
// what="C" / linedefined=lastlinedefined=-1; a Lua closure reports its proto's
// source (or "=?" for a NULL source), defined lines, and what = "main" (a main
// chunk, linedefined==0) or "Lua". short_src is the chunkid rendering.
func funcInfo(ar *Debug, f *Function) {
	if f == nil || f.Closure == nil { // !LuaClosure (ldebug.c:260-266)
		ar.Source = "=[C]"
		ar.SrcLen = 4 // LL("=[C]")
		ar.LineDefined = -1
		ar.LastLineDefined = -1
		ar.What = "C"
	} else {
		p := f.Closure.Proto
		src := p.Source()
		if p.SourceNil() { // p->source == NULL (ldebug.c:269-276)
			src = "=?"
		}
		ar.Source = src
		ar.SrcLen = len(src)
		ar.LineDefined = p.FirstLineDefined()
		ar.LastLineDefined = p.LastLineDefined()
		if ar.LineDefined == 0 {
			ar.What = "main" // a main chunk (ldebug.c:279)
		} else {
			ar.What = "Lua"
		}
	}
	ar.ShortSrc = ChunkID(ar.Source) // luaO_chunkid (ldebug.c:281)
}

// collectValidLines mirrors collectvalidlines (ldebug.c:293-321): build the
// table of source lines that carry at least one instruction (debug.getinfo
// 'L', "activelines"). A non-Lua function pushes nil; a Lua closure pushes a
// fresh table {line: true} for every instruction line. A vararg function skips
// instruction 0 (OP_VARARGPREP, ldebug.c:308-314). The official's nextline
// delta walk and Proto.LineAt's baseline walk compute the same absolute line
// (the equivalence the line hook already relies on, hook.go TraceExec), so
// LineAt(i) stands in for currentline; a proto without line info yields -1 for
// every pc, which is skipped — the empty-table arm (ldebug.c:304).
func (L *State) collectValidLines(f *Function) (value.Value, error) {
	if f == nil || f.Closure == nil { // !LuaClosure -> nil (ldebug.c:294-297)
		return value.Nil(), nil
	}
	p := f.Closure.Proto
	t := table.New() // luaH_new + push (ldebug.c:301-303)
	start := 0
	if p.HasVararg() { // vararg function: skip OP_VARARGPREP (ldebug.c:311-313)
		start = 1
	}
	for i := start; i < p.SizeCode(); i++ {
		line := p.LineAt(i) // nextline(p, currentline, i) — absolute line
		if line < 0 {       // no line info (or out of range): skip
			continue
		}
		if err := t.Set(value.Int(int64(line)), value.Bool(true)); err != nil {
			return value.Nil(), err // luaH_setint (ldebug.c:317)
		}
	}
	return t.Wrap(), nil
}

// GetInfo mirrors lua_getinfo (ldebug.c:388-416): fill ar's fields per the
// option string 'what' (auxgetinfo, ldebug.c:332-385), then push the function
// ('f') and/or the activelines table ('L') — in that order, matching the
// official (db_getinfo's treatstackoption consumes them 'L' first, 'f' second).
//
// A leading '>' in 'what' means "the function on top of the stack": ci is nil,
// the function is popped (ldebug.c:394-400). Otherwise ar.I_ci is the frame and
// its func slot the function. The returned bool is the official status (false =
// an invalid option character); a push failure (stack overflow) is the error.
func (L *State) GetInfo(what string, ar *Debug) (bool, error) {
	var ci *CallInfo
	funcidx := 0
	if strings.HasPrefix(what, ">") { // ldebug.c:394-400
		ci = nil
		funcidx = L.top - 1
		what = what[1:] // skip the '>'
		L.Pop(1)        // pop function (L->top.p--)
	} else {
		ci = ar.I_ci
		funcidx = ci.Func
	}
	fv := L.Get(funcidx)
	f, _ := AsFunction(fv)
	var cl *Function
	if f != nil && f.Closure != nil {
		cl = f // a Lua closure; nil for C / light C / non-function
	}

	status := true
	for i := 0; i < len(what); i++ {
		switch what[i] {
		case 'S':
			funcInfo(ar, cl) // ldebug.c:337-340
		case 'l':
			if ci != nil && ci.IsLua() { // ldebug.c:341-344
				if p := L.frameProto(ci); p != nil {
					ar.Currentline = p.LineAt(ci.SavedPc) // getcurrentline
				} else {
					ar.Currentline = -1
				}
			} else {
				ar.Currentline = -1
			}
		case 'u':
			// nups = (f == NULL) ? 0 : (LuaClosure ? sizeupvalues :
			// f->c.nupvalues) (ldebug.c:345-356) — a C closure WITH
			// upvalues reports its count (KI-030 closure: math.random's
			// RanState slot -> 1).
			if f == nil {
				ar.NUps = 0
			} else if cl == nil {
				ar.NUps = len(f.Upvals)
			} else {
				ar.NUps = len(cl.Closure.Upvalues)
			}
			if cl == nil { // !LuaClosure (ldebug.c:347-350)
				ar.IsVararg = true
				ar.NParams = 0
			} else {
				ar.IsVararg = cl.Closure.Proto.HasVararg()
				ar.NParams = cl.Closure.Proto.ParamCount()
			}
		case 't':
			ar.IsTailCall = ci != nil && ci.Status&CistTail != 0 // ldebug.c:357-360
		case 'n':
			name, kind := L.getFuncName(ci) // getfuncname (ldebug.c:361-367)
			ar.Name = name
			ar.NameWhat = kind
			// ("", "") is the NULL arm: name == nil, namewhat == "" (the
			// stdlib recovers nil from the empty namewhat).
		case 'r':
			if ci == nil || ci.Status&CistTran == 0 { // ldebug.c:369-377
				ar.FTransfer = 0
				ar.NTransfer = 0
			} else {
				ar.FTransfer = ci.FTransfer
				ar.NTransfer = ci.NTransfer
			}
		case 'L', 'f':
			// handled after the loop (ldebug.c:378-380)
		default:
			status = false // invalid option (ldebug.c:381)
		}
	}

	if strings.ContainsRune(what, 'f') { // ldebug.c:408-411
		if err := L.Push(fv); err != nil {
			return status, err
		}
	}
	if strings.ContainsRune(what, 'L') { // ldebug.c:412-413
		lv, err := L.collectValidLines(cl)
		if err != nil {
			return status, err
		}
		if err := L.Push(lv); err != nil {
			return status, err
		}
	}
	return status, nil
}
