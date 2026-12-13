package vm

// VM-004: the call-error operand namer registered through the runtime seam
// (runtime.SetCallExtraNamer, wire.go). It builds the " (kind 'name')"
// suffix of "attempt to call a X value" — the official funcnamefromcall
// chain (ldebug.c:664-678 -> funcnamefromcode 617-660 -> getobjname
// 575-611 / varinfo 732-745), probed against 5.4.9 on 2026-12-14
// (p52b-e/q: local/upvalue/field/global/for-iterator forms; p39/p52k: the
// bare form from a C-frame context).

import (
	"golua54/internal/bytecode"
	"golua54/internal/runtime"
	"golua54/internal/value"
)

// callExtraNamer resolves the operand description for a call error raised
// through the runtime seam (Precall's non-function branch). The official
// luaG_callerror (ldebug.c:772-778) asks funcnamefromcall for a kind/name
// pair from the CALLING frame's current instruction and falls back to
// varinfo when no name resolves.
//
// Phase 4 scope (documented boundaries):
//   - C frames: funcnamefromcall returns NULL for non-Lua frames
//     (ldebug.c:676-677), and the official varinfo fallback resolves
//     nothing without a prototype — the message stays bare (probes p39/
//     p52k: error() called through pcall's C frame decorates nothing).
//   - CIST_HOOKED ("hook 'name'", Phase 5/8 hook frames) and CIST_FIN
//     ("metamethod '__gc'", Phase 7 finalizers) frame kinds do not exist
//     in golua54's CallInfo yet; they arrive with their phases.
//   - The metamethod opcodes of funcnamefromcode (MMBIN/comparison/concat
//     naming "(metamethod 'Y')") belong to the metamethod-execution path
//     (Phase 5 tmExec); in Phase 4 the VM's own tmmeta callError already
//     carries that suffix (VM-002, exec_varinfo_test.go).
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
		// funcnamefromcode OP_CALL/OP_TAILCALL (ldebug.c:619-622): name the
		// function operand (register A) via getobjname; when it resolves,
		// that is the description (probes p52b-e/q: local/upvalue/field/
		// global forms).
		if kind, name := getObjName(proto, proto.Code, pc, proto.Code[pc].A()); kind != "" {
			return formatVarInfo(kind, name)
		}
		// getobjname resolved nothing: the official falls back to varinfo
		// (ldebug.c:776), handled below.
	case bytecode.OpTforcall:
		// funcnamefromcode OP_TFORCALL (ldebug.c:628-630): the iterator is
		// never named — the official hard-codes "for iterator" (probe p52c).
		return formatVarInfo("for iterator", "for iterator")
	}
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
