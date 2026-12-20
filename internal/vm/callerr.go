package vm

// VM-004: the call-error operand namer registered through the runtime seam
// (runtime.SetCallExtraNamer, wire.go). It builds the " (kind 'name')"
// suffix of "attempt to call a X value" — the official funcnamefromcall
// chain (ldebug.c:664-678 -> funcnamefromcode 620-658 -> getobjname
// 575-611 / varinfo 732-745), probed against 5.4.9 on 2026-12-14
// (p52b-e/q: local/upvalue/field/global/for-iterator forms; p39/p52k: the
// bare form from a C-frame context).

import (
	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// callExtraNamer resolves the operand description for a call error raised
// through the runtime seam (ResolveCallChain's dead end). The official
// luaG_callerror (ldebug.c:772-778) asks funcnamefromcall for a kind/name
// pair from the CALLING frame's current instruction and falls back to
// varinfo when no name resolves:
//
//	extra = kind ? formatvarinfo(L, kind, name) : varinfo(L, o)  (ldebug.c:776)
//
// VM-007 completed the funcnamefromcode mirror: the metamethod opcodes
// (ldebug.c:632-657) name a dead end "(metamethod 'X')" from the SavedPc
// instruction — the official reads currentpc, golua54 stamps SavedPc on
// every fetch (vm.go package doc), observationally equivalent here.
//
// Documented boundaries:
//   - C frames: funcnamefromcall returns NULL for non-Lua frames
//     (ldebug.c:676-677), and the official varinfo fallback resolves
//     nothing without a prototype — the message stays bare (probes p39/
//     p52k: error() called through pcall's C frame decorates nothing).
//   - CIST_HOOKED / CIST_FIN: the bits exist (callinfo.go) and mirror the
//     official placement — set on the frame executing when the hook/
//     finalizer fires (hook.go, ldo.c:377/385 set+clear; gcfin.go, lgc.c:
//     926-928), NOT on the nested hook/finalizer function frame where a
//     call error raises. funcnamefromcall tests the raising frame
//     (ldebug.c:775), so its hook/__gc arms are unreachable from this
//     path; getfuncname's ci->previous walk (ldebug.c:327) reaches them —
//     mirrored in argNameResolver. Empirical: probe hookerr.lua (a Lua
//     hook body calling a non-callable) decorates identically on both
//     sides — "(local 'x')" + traceback "in hook '?'" (2026-12-20).
func callExtraNamer(L *runtime.State, ci *runtime.CallInfo, v value.Value) string {
	if !ci.IsLua() {
		return ""
	}
	// Non-panicking resolution: frameClosure panics on contract violations,
	// but the namer runs on error paths (runtime.callError) — a panic there
	// would replace the Lua error message. A Lua frame always holds a
	// *bytecode.Proto closure (frame.go contract), so these guards are
	// defensive only.
	f, ok := runtime.AsFunction(L.Get(ci.Func))
	if !ok || f.Closure == nil {
		return ""
	}
	proto, ok := f.Closure.Proto.(*bytecode.Proto)
	if !ok {
		return ""
	}
	pc := ci.SavedPc
	if pc < 0 || pc >= len(proto.Code) {
		return ""
	}
	switch proto.Code[pc].Opcode() {
	case bytecode.OpCall, bytecode.OpTailcall:
		// funcnamefromcode OP_CALL/OP_TAILCALL (ldebug.c:625-627): name the
		// function operand (register A) via getobjname; when it resolves,
		// that is the description (probes p52b-e/q: local/upvalue/field/
		// global forms).
		if kind, name := getObjName(proto, proto.Code, pc, proto.Code[pc].A()); kind != "" {
			return formatVarInfo(kind, name)
		}
		// getobjname resolved nothing: the official falls back to varinfo
		// (ldebug.c:776), handled below.
	case bytecode.OpTforcall:
		// funcnamefromcode OP_TFORCALL (ldebug.c:628-631): the iterator is
		// never named — the official hard-codes "for iterator" (probe p52c).
		return formatVarInfo("for iterator", "for iterator")

	// --- the metamethod opcodes of funcnamefromcode (ldebug.c:632-657) ---
	// VM-007: a dead end inside a metamethod invocation (tryfuncTM finds no
	// __call, or a chain hop dies) raises luaG_callerror from the frame that
	// ran the metamethod — its SavedPc is the metamethod-site instruction,
	// so the official names it "(metamethod 'X')" with the event's short name
	// (ldebug.c:656: getshrstr(tmname[tm]) + 2). Probe p10 pins the family:
	// __lt dead end under OP_LE reports 'le' (the INSTRUCTION event, not the
	// metamethod that led there); __add dead end under OP_MMBIN reports 'add'.
	case bytecode.OpSelf, bytecode.OpGettabup, bytecode.OpGettable,
		bytecode.OpGeti, bytecode.OpGetfield:
		return formatVarInfo("metamethod", tmShortName(tmIndex)) // ldebug.c:633-636
	case bytecode.OpSettabup, bytecode.OpSettable, bytecode.OpSeti,
		bytecode.OpSetfield:
		return formatVarInfo("metamethod", tmShortName(tmNewindex)) // ldebug.c:637-639
	case bytecode.OpMmBin, bytecode.OpMmBinI, bytecode.OpMmBinK:
		// ldebug.c:640-643: tm = GETARG_C(i). An out-of-range event is a
		// hand-built shape: the official would index tmname[] out of bounds
		// (UB); golua54 falls through to the varinfo fallback instead
		// (documented defensive divergence — the exec handlers reject the
		// same shape as an illegal instruction, exec_arith.go).
		if event := proto.Code[pc].C(); event >= 0 && event < numTMEvents {
			return formatVarInfo("metamethod", tmShortName(event))
		}
	case bytecode.OpUnm:
		return formatVarInfo("metamethod", tmShortName(tmUnm)) // ldebug.c:644
	case bytecode.OpBnot:
		return formatVarInfo("metamethod", tmShortName(tmBnot)) // ldebug.c:645
	case bytecode.OpLen:
		return formatVarInfo("metamethod", tmShortName(tmLen)) // ldebug.c:646
	case bytecode.OpConcat:
		return formatVarInfo("metamethod", tmShortName(tmConcat)) // ldebug.c:647
	case bytecode.OpEq:
		return formatVarInfo("metamethod", tmShortName(tmEq)) // ldebug.c:648
		// (no OP_EQI/OP_EQK cases: they never call metamethods, ldebug.c:649)
	case bytecode.OpLt, bytecode.OpLti, bytecode.OpGti:
		return formatVarInfo("metamethod", tmShortName(tmLt)) // ldebug.c:650
	case bytecode.OpLe, bytecode.OpLei, bytecode.OpGei:
		return formatVarInfo("metamethod", tmShortName(tmLe)) // ldebug.c:651
	case bytecode.OpClose, bytecode.OpReturn:
		// ldebug.c:652: __close calls at frame teardown (VM-008) — the arm
		// exists now so hand-built protos and the future tbc path name it.
		return formatVarInfo("metamethod", tmShortName(tmClose))
	}
	// default (ldebug.c:653-654): no reasonable name — the official returns
	// NULL and luaG_callerror falls back to varinfo, handled below.
	// varinfo fallback (ldebug.c:776): resolve the blamed value itself —
	// upvalue cell first, then register scan + getobjname(currentpc) — the
	// same machinery the VM's own error family uses (objname.go, VM-002).
	x := execCtx{
		L:     L,
		ci:    ci,
		proto: proto,
		ups:   f.Closure.Upvalues,
		base:  ci.Func + 1,
		fsize: ci.Top - ci.Func - 1,
		code:  proto.Code,
		pc:    pc,
	}
	return x.varInfo(v)
}
