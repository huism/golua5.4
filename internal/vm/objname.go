package vm

// VM-002 varinfo name-resolution machinery (official ldebug.c:420-745): the
// "description" suffixes on error messages (" (local 'x')", " (field 'y')",
// " (global 'z')", " (method 'm')", " (upvalue 'u')", " (constant 'c')").
//
// Structure (verified against the reference): varinfo resolves the operand
// via a register scan (instack) + the symbolic-execution name lookup
// (getobjname(currentpc)); the official's getupvalname cell-pointer match
// (reachable only for GETTABUP/SETTABUP direct-cell operands) is mirrored
// by the explicit uvIdx threading into varInfoUpval — see varInfo's doc.
// currentpc = the erroring instruction (golua54's SavedPc; the official
// reads savedpc-1, ldebug.c:44-47 — observationally the same instruction).
//
// Documented Go divergence (pinned in exec_varinfo_test.go's header):
//   - instack scans by value equality (value.Equal: object-pointer identity
//     for reference kinds, value equality for immediates) instead of the
//     official TValue pointer identity — an earlier equal slot may shadow the
//     blamed one, and a NaN immediates never matches. The table-access sites
//     thread the blamed register (varInfoReg) where the official's pointer
//     match is exact; the scan survives only at the arithmetic/concat/
//     callerr/toInt sites, probe-verified to parity against the official
//     binary (CONF-001).

import (
	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// filterPC is filterpc (ldebug.c:426-430): a write inside a conditional
// region (skipped over by a JMP) cannot be named.
func filterPC(pc, jmptarget int) int {
	if pc < jmptarget {
		return -1
	}
	return pc
}

// findSetReg is findsetreg (ldebug.c:436-479): the last instruction before
// lastpc that modified register reg. The MMMode exclusion (lastpc--) mirrors
// the official: the paired MMBIN* instruction never wrote its result (the
// arithmetic instruction fell through), so the scan stops before it.
func findSetReg(code []bytecode.Instruction, lastpc, reg int) int {
	setreg := -1
	jmptarget := 0
	if lastpc >= 0 && lastpc < len(code) && code[lastpc].Opcode().IsMMFallback() {
		lastpc-- // the previous instruction was not actually executed
	}
	for pc := 0; pc < lastpc; pc++ {
		i := code[pc]
		op := i.Opcode()
		a := i.A()
		var change bool
		switch op {
		case bytecode.OpLoadnil: // sets registers a..a+b
			change = a <= reg && reg <= a+i.B()
		case bytecode.OpTforcall: // affects all registers above the base
			change = reg >= a+2
		case bytecode.OpCall, bytecode.OpTailcall: // affects all registers above the base
			change = reg >= a
		case bytecode.OpJmp: // doesn't change registers but changes jmptarget
			dest := pc + 1 + i.SJ()
			if dest <= lastpc && dest > jmptarget {
				jmptarget = dest
			}
			change = false
		default: // any instruction that sets A
			change = op.ModifiesA() && reg == a
		}
		if change {
			setreg = filterPC(pc, jmptarget)
		}
	}
	return setreg
}

// kName is kname (ldebug.c:485-495): a string constant is named
// ("constant", content); anything else sets name="?" and returns kind "".
func kName(p *bytecode.Proto, index int) (string, string) {
	if index < 0 || index >= len(p.K) {
		return "", "?" // out of range: not a named constant (boundary, no panic)
	}
	if v := p.K[index]; v.IsString() {
		return "constant", v.Str()
	}
	return "", "?"
}

// getLocalName is luaF_getlocalname (lfunc.c:283-292): the name of the local
// declared in register reg, active at pc (counts active locvars in order).
func getLocalName(p *bytecode.Proto, reg, pc int) (string, bool) {
	number := reg + 1
	for _, lv := range p.LocVars {
		if lv.StartPc <= pc && pc < lv.EndPc {
			number--
			if number == 0 {
				return lv.Name, true
			}
		}
	}
	return "", false
}

// tbcVarName is the VM implementation of the runtime tbcVarNamer seam
// (VM-008): the name lookup behind the official checkclosemth
// (lfunc.c:127-131 -> luaG_findlocal -> luaF_getlocalname, lfunc.c:283-
// 292). idx is the 0-based register of the closing slot; the frame's
// SavedPc selects the LocVar window exactly as currentpc does (the
// documented savedpc-vs-savedpc-1 equivalence applies — objname.go header).
// "" selects the runtime's geometry fallback ("(temporary)"/"?" — the
// official NULL path). Defensive guards mirror callExtraNamer: the namer
// runs on error paths, where a panic would replace the Lua error message.
func tbcVarName(L *runtime.State, ci *runtime.CallInfo, idx int) string {
	if !ci.IsLua() || idx < 0 {
		return ""
	}
	f, ok := runtime.AsFunction(L.Get(ci.Func))
	if !ok || f.Closure == nil {
		return ""
	}
	proto, ok := f.Closure.Proto.(*bytecode.Proto)
	if !ok {
		return ""
	}
	name, ok := getLocalName(proto, idx, ci.SavedPc)
	if !ok {
		return ""
	}
	return name
}

// upvalName is the official upvalname (ldebug.c:180-184): the upvalue's
// declared name; out-of-range or unnamed reports "?".
func upvalName(p *bytecode.Proto, v int) string {
	if v < 0 || v >= len(p.Upvalues) {
		return "?"
	}
	if p.Upvalues[v].Name == "" {
		return "?"
	}
	return p.Upvalues[v].Name
}

// basicGetObjName is basicgetobjname (ldebug.c:498-526): the local
// declaration first ("local"), else symbolic execution over the writer
// instruction (MOVE recurses when b<a, GETUPVAL names the upvalue,
// LOADK/LOADKX name the constant). ppc is updated to the writer's pc
// (findsetreg's side effect). kind == "" means "not found" (official NULL);
// name is set regardless (content, local/upval name, or "?").
func basicGetObjName(p *bytecode.Proto, code []bytecode.Instruction, ppc *int, reg int) (string, string) {
	pc := *ppc
	if name, ok := getLocalName(p, reg, pc); ok {
		return "local", name
	}
	pc = findSetReg(code, pc, reg)
	*ppc = pc
	if pc != -1 && pc < len(code) {
		i := code[pc]
		switch i.Opcode() {
		case bytecode.OpMove:
			b := i.B() // move from 'b' to 'a'
			if b < i.A() {
				return basicGetObjName(p, code, ppc, b) // get name for 'b'
			}
		case bytecode.OpGetupval:
			return "upvalue", upvalName(p, i.B())
		case bytecode.OpLoadk:
			return kName(p, i.Bx())
		case bytecode.OpLoadkx:
			if pc+1 < len(code) {
				return kName(p, code[pc+1].Ax())
			}
			return "", "?"
		}
	}
	return "", ""
}

// rName is rname (ldebug.c:532-536): names the key register; the name
// survives ONLY when it is a constant — anything else becomes "?" (probe:
// local k; t[k] -> "(field '?')").
func rName(p *bytecode.Proto, code []bytecode.Instruction, pc, c int) string {
	kind, name := basicGetObjName(p, code, &pc, c)
	if kind != "constant" {
		return "?"
	}
	return name
}

// rkName is rkname (ldebug.c:542-548): an RK key is a constant (k=1) or a
// register (k=0).
func rkName(p *bytecode.Proto, code []bytecode.Instruction, pc int, i bytecode.Instruction) string {
	c := i.C() // key index
	if i.K() != 0 {
		_, name := kName(p, c)
		return name
	}
	return rName(p, code, pc, c)
}

// isEnv is isEnv (ldebug.c:558-569): whether the indexed table is the
// environment '_ENV' -> "global", else "field".
func isEnv(p *bytecode.Proto, code []bytecode.Instruction, pc int, i bytecode.Instruction, isup bool) string {
	t := i.B() // table index
	var name string
	if isup {
		name = upvalName(p, t)
	} else {
		what, n := basicGetObjName(p, code, &pc, t)
		if what != "local" && what != "upvalue" {
			name = "" // cannot be the variable _ENV
		} else {
			name = n
		}
	}
	if name == "_ENV" {
		return "global"
	}
	return "field"
}

// getObjName is getobjname (ldebug.c:575-611): basicgetobjname extended with
// the table-access switch (field/method/global naming). kind == "" means
// "not found"; name is set regardless.
func getObjName(p *bytecode.Proto, code []bytecode.Instruction, lastpc, reg int) (string, string) {
	kind, name := basicGetObjName(p, code, &lastpc, reg)
	if kind != "" {
		return kind, name
	}
	if lastpc == -1 || lastpc >= len(code) {
		return "", ""
	}
	i := code[lastpc]
	switch i.Opcode() {
	case bytecode.OpGettabup:
		_, name = kName(p, i.C())
		return isEnv(p, code, lastpc, i, true), name
	case bytecode.OpGettable:
		name = rName(p, code, lastpc, i.C())
		return isEnv(p, code, lastpc, i, false), name
	case bytecode.OpGeti:
		return "field", "integer index"
	case bytecode.OpGetfield:
		_, name = kName(p, i.C())
		return isEnv(p, code, lastpc, i, false), name
	case bytecode.OpSelf:
		name = rkName(p, code, lastpc, i)
		return "method", name
	}
	return "", ""
}

// inStack is instack (ldebug.c:690-698): scans [base, ci.Top) for o. The
// official uses TValue pointer identity; golua54 uses value equality
// (documented divergence — see file doc).
func (x *execCtx) inStack(o value.Value) int {
	limit := x.ci.Top
	for pos := x.base; pos < limit; pos++ {
		if value.Equal(x.L.Get(pos), o) {
			return pos - x.base
		}
	}
	return -1
}

// varInfo builds the "description" suffix for a value (the official varinfo,
// ldebug.c:732-745). The official's first step, getupvalname (ldebug.c:
// 706-717), matches the upvalue CELL POINTER (c->upvals[i]->v.p == o) — per
// its comment, reachable only for the OP_GETTABUP/OP_SETTABUP direct-cell
// operands (lvm.c:1257-1268/1313-1325 pass cl->upvals[i]->v.p as the object
// through luaV_finishget/finishset). golua54 error sites pass values, not
// pointers, so that match cannot be recovered by a value scan — a scan
// shadows: with several equal-valued upvalues (e.g. nil captures a, b, c)
// the first cell wins where the official's symbolic execution names the
// actual writer (errors.lua:169 "upvalue 'b'", CONF-001/B2). The cell sites
// instead thread the upvalue index explicitly (the uvIdx parameter of
// finishGet/finishSet) into varInfoUpval. Every other operand is a
// register: instack + the symbolic-execution getobjname(currentpc).
//
// currentpc = the erroring instruction (golua54's SavedPc; the official
// reads savedpc-1, ldebug.c:44-47 — observationally the same instruction).
//
// The official gates the whole lookup on isLua(ci) (ldebug.c:736): a C frame
// yields no description. STD-003's C-API seams (api_table.go) run under a
// synthetic CistC ctx with no prototype or upvalues — the gate keeps them
// off the register scan (which would read the native frame's slots and, for
// a synthetic ctx, dereference a nil proto) and reproduces the official
// bare-C-frame shape ("attempt to get length of a number value", probe
// tb05). In the VM context x.ci is always a Lua frame, so the gate is a
// no-op there.
func (x *execCtx) varInfo(o value.Value) string {
	if !x.ci.IsLua() {
		return ""
	}
	reg := x.inStack(o)
	if reg < 0 {
		return formatVarInfo("", "")
	}
	kind, name := getObjName(x.proto, x.code, x.pc, reg)
	return formatVarInfo(kind, name)
}

// varInfoUpval is the official getupvalname's direct-cell arm (ldebug.c:
// 706-717): the operand IS the value of upvalue uvIdx — GETTABUP/SETTABUP
// operate directly on the upvalue cell, and the official's pointer match
// names it regardless of the cell's value (an earlier equal-valued upvalue
// does NOT shadow it). uvIdx is the site's own operand (i.B() for GETTABUP,
// i.A() for SETTABUP); golua54 threads it in place of the pointer match.
func (x *execCtx) varInfoUpval(uvIdx int) string {
	if !x.ci.IsLua() {
		return ""
	}
	return formatVarInfo("upvalue", upvalName(x.proto, uvIdx))
}

// varInfoReg is varinfo at an explicitly-threaded register: the official's
// instack (ldebug.c:690-698) maps the blamed operand's TValue pointer (the
// opcode's vRB(i)/s2v(RA(i)) slot) to its frame position, and the symbolic
// execution names that slot. Sites whose erroring operand's register is
// known (the table-access opcodes' finishget/finishset/objlen entries)
// thread the index instead of scanning — varInfo's value scan lets an
// earlier equal-valued slot shadow the blamed one (big.lua:47, CONF-001).
// The getupvalname cell arm cannot apply to register operands (that is the
// uvIdx path — varInfoUpval). The isLua gate mirrors varInfo: a C frame
// yields no description (the official ldebug.c:736).
func (x *execCtx) varInfoReg(reg int) string {
	if !x.ci.IsLua() {
		return ""
	}
	kind, name := getObjName(x.proto, x.code, x.pc, reg)
	return formatVarInfo(kind, name)
}

// formatVarInfo is formatvarinfo (ldebug.c:720-726): " (kind 'name')", or ""
// when kind is unknown.
func formatVarInfo(kind, name string) string {
	if kind == "" {
		return "" // no information
	}
	return " (" + kind + " '" + name + "')"
}
