package compiler

import (
	"testing"

	"github.com/huism/golua54/internal/bytecode"
)

// TestFuncCodegenGolden is the CMP-006 golden gate: function statements
// (funcstat/localfunc), function expressions, upvalue capture (newupvalue's
// two branches), methods (the implicit self parameter), vararg bodies and
// the upvalue-of-upvalue chain — observed as full recursive disassembly
// listings (the luac -l -l format the differential harness compares against
// the reference).
//
// Golden discipline: every expected listing was derived from the official
// `luac -l -l` probe output (Lua 5.4.9 reference build, probes 2026-12-13,
// chunk renamed t.lua to match the test compiler's source) with the
// documented deterministic normalization — proto addresses replaced by the
// <name:l1,l2> identities, " at <addr>" stripped — and the semantic anchors
// verified against the official sources cited per case (lparser.c
// body/parlist/codeclosure/funcstat/localfunc/singlevaraux/newupvalue,
// lcode.c luaK_finish/luaK_setreturns/funcargs, lopcodes.h). The
// implementation was never bent to fit a test.
func TestFuncCodegenGolden(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{

		{
			// localfunc (lparser.c:1690-1699): the local is scoped BEFORE the body,
			// codeclosure (lparser.c:722-726) emits CLOSURE 0 0 into the parent and
			// exp2nextreg fixes it at the last register — the statement-boundary
			// invariant freereg == nvarstack puts it directly in f's register. f's
			// locvar startpc is fixed to the pc after the body (listed 3 = 0-based 2
			// + luac's +1; without the fixup it would list 2). The empty body's final
			// ret stays RETURN0 in the child (not vararg, needclose=0) while main's
			// promotes to RETURN 1 1 1 (is_vararg -> C = numparams+1, luaK_finish).
			name: "localfunc-empty",
			src:  "local function f() end",
			want: "\n" +
				"main <t.lua:0,0> (3 instructions)\n" +
				"0+ params, 2 slots, 1 upvalue, 1 local, 0 constants, 1 function\n" +
				"\t1\t[1]\tVARARGPREP\t0\n" +
				"\t2\t[1]\tCLOSURE  \t0 0\t; <t.lua:1,1>\n" +
				"\t3\t[1]\tRETURN   \t1 1 1\t; 0 out\n" +
				"constants (0) for <t.lua:0,0>:\n" +
				"locals (1) for <t.lua:0,0>:\n" +
				"\t0\tf\t3\t4\n" +
				"upvalues (1) for <t.lua:0,0>:\n" +
				"\t0\t_ENV\t1\t0\n" +
				"\n" +
				"function <t.lua:1,1> (1 instruction)\n" +
				"0 params, 2 slots, 0 upvalues, 0 locals, 0 constants, 0 functions\n" +
				"\t1\t[1]\tRETURN0  \t\n" +
				"constants (0) for <t.lua:1,1>:\n" +
				"locals (0) for <t.lua:1,1>:\n" +
				"upvalues (0) for <t.lua:1,1>:\n",
		},
		{
			// funcstat (lparser.c:1783-1792): funcname's singlevar resolves f as a
			// global (VINDEXUP _ENV["f"]); check_readonly is a no-op for indexed
			// targets; storeVar -> SETTABUP 0 0 0 (upvalue _ENV, key K[0]="f", value
			// RK register 0 — the CLOSURE result reaches it via exp2anyReg because
			// VReloc is not RK). fixline re-stamps the store with the FUNCTION line.
			name: "funcstat-global",
			src:  "function f() end",
			want: "\n" +
				"main <t.lua:0,0> (4 instructions)\n" +
				"0+ params, 2 slots, 1 upvalue, 0 locals, 1 constant, 1 function\n" +
				"\t1\t[1]\tVARARGPREP\t0\n" +
				"\t2\t[1]\tCLOSURE  \t0 0\t; <t.lua:1,1>\n" +
				"\t3\t[1]\tSETTABUP \t0 0 0\t; _ENV \"f\"\n" +
				"\t4\t[1]\tRETURN   \t0 1 1\t; 0 out\n" +
				"constants (1) for <t.lua:0,0>:\n" +
				"\t0\tS\t\"f\"\n" +
				"locals (0) for <t.lua:0,0>:\n" +
				"upvalues (1) for <t.lua:0,0>:\n" +
				"\t0\t_ENV\t1\t0\n" +
				"\n" +
				"function <t.lua:1,1> (1 instruction)\n" +
				"0 params, 2 slots, 0 upvalues, 0 locals, 0 constants, 0 functions\n" +
				"\t1\t[1]\tRETURN0  \t\n" +
				"constants (0) for <t.lua:1,1>:\n" +
				"locals (0) for <t.lua:1,1>:\n" +
				"upvalues (0) for <t.lua:1,1>:\n",
		},
		{
			// funcname: singlevar(t) -> GETTABUP register 0; fieldsel('.a') ->
			// exp2anyregup + indexed -> the store target is VINDEXSTR (key K[1]="a");
			// body -> CLOSURE 1 0 (register 1 = freereg after t); storeVar ->
			// SETFIELD 0 1 1 (t.a = R[1]).
			name: "funcstat-indexed",
			src:  "function t.a() end",
			want: "\n" +
				"main <t.lua:0,0> (5 instructions)\n" +
				"0+ params, 2 slots, 1 upvalue, 0 locals, 2 constants, 1 function\n" +
				"\t1\t[1]\tVARARGPREP\t0\n" +
				"\t2\t[1]\tGETTABUP \t0 0 0\t; _ENV \"t\"\n" +
				"\t3\t[1]\tCLOSURE  \t1 0\t; <t.lua:1,1>\n" +
				"\t4\t[1]\tSETFIELD \t0 1 1\t; \"a\"\n" +
				"\t5\t[1]\tRETURN   \t0 1 1\t; 0 out\n" +
				"constants (2) for <t.lua:0,0>:\n" +
				"\t0\tS\t\"t\"\n" +
				"\t1\tS\t\"a\"\n" +
				"locals (0) for <t.lua:0,0>:\n" +
				"upvalues (1) for <t.lua:0,0>:\n" +
				"\t0\t_ENV\t1\t0\n" +
				"\n" +
				"function <t.lua:1,1> (1 instruction)\n" +
				"0 params, 2 slots, 0 upvalues, 0 locals, 0 constants, 0 functions\n" +
				"\t1\t[1]\tRETURN0  \t\n" +
				"constants (0) for <t.lua:1,1>:\n" +
				"locals (0) for <t.lua:1,1>:\n" +
				"upvalues (0) for <t.lua:1,1>:\n",
		},
		{
			// funcname's ':' sets ismethod; body(ismethod=1) inserts
			// new_localvarliteral("self") + adjustlocalvars(1) BEFORE parlist
			// (lparser.c:1000-1002), so the child carries NumParams=1 (self, ridx 0)
			// and the locvar self startpc=1 (the pc after VARARGPREP — the child's
			// only instruction precedes it). The store is the SETFIELD shape of the
			// indexed case.
			name: "method-self",
			src:  "function t:a() end",
			want: "\n" +
				"main <t.lua:0,0> (5 instructions)\n" +
				"0+ params, 2 slots, 1 upvalue, 0 locals, 2 constants, 1 function\n" +
				"\t1\t[1]\tVARARGPREP\t0\n" +
				"\t2\t[1]\tGETTABUP \t0 0 0\t; _ENV \"t\"\n" +
				"\t3\t[1]\tCLOSURE  \t1 0\t; <t.lua:1,1>\n" +
				"\t4\t[1]\tSETFIELD \t0 1 1\t; \"a\"\n" +
				"\t5\t[1]\tRETURN   \t0 1 1\t; 0 out\n" +
				"constants (2) for <t.lua:0,0>:\n" +
				"\t0\tS\t\"t\"\n" +
				"\t1\tS\t\"a\"\n" +
				"locals (0) for <t.lua:0,0>:\n" +
				"upvalues (1) for <t.lua:0,0>:\n" +
				"\t0\t_ENV\t1\t0\n" +
				"\n" +
				"function <t.lua:1,1> (1 instruction)\n" +
				"1 param, 2 slots, 0 upvalues, 1 local, 0 constants, 0 functions\n" +
				"\t1\t[1]\tRETURN0  \t\n" +
				"constants (0) for <t.lua:1,1>:\n" +
				"locals (1) for <t.lua:1,1>:\n" +
				"\t0\tself\t1\t2\n" +
				"upvalues (0) for <t.lua:1,1>:\n",
		},
		{
			// The recursive reference resolves through singlevaraux(base=false):
			// fact is a local of the PARENT, so markupval marks it (needclose on
			// main) and newupvalue captures it — instack=1 idx=0 (fact's ridx). The
			// body reads it with GETUPVAL 1 0. Main's final RETURN carries k=1
			// (needclose -> luaK_finish SETARG_k, lcode.c:1847-1885). Child: n at
			// ridx 0, 3 slots (n + two temporaries), the arithmetic shapes are the
			// CMP-004-verified immediate/K/MMBINI machinery.
			name: "recursion-upvalue",
			src:  "local function fact(n) if n == 0 then return 1 else return n * fact(n - 1) end end",
			want: "\n" +
				"main <t.lua:0,0> (3 instructions)\n" +
				"0+ params, 2 slots, 1 upvalue, 1 local, 0 constants, 1 function\n" +
				"\t1\t[1]\tVARARGPREP\t0\n" +
				"\t2\t[1]\tCLOSURE  \t0 0\t; <t.lua:1,1>\n" +
				"\t3\t[1]\tRETURN   \t1 1 1k\t; 0 out\n" +
				"constants (0) for <t.lua:0,0>:\n" +
				"locals (1) for <t.lua:0,0>:\n" +
				"\t0\tfact\t3\t4\n" +
				"upvalues (1) for <t.lua:0,0>:\n" +
				"\t0\t_ENV\t1\t0\n" +
				"\n" +
				"function <t.lua:1,1> (13 instructions)\n" +
				"1 param, 3 slots, 1 upvalue, 1 local, 0 constants, 0 functions\n" +
				"\t1\t[1]\tEQI      \t0 0 0\n" +
				"\t2\t[1]\tJMP      \t3\t; to 6\n" +
				"\t3\t[1]\tLOADI    \t1 1\n" +
				"\t4\t[1]\tRETURN1  \t1\n" +
				"\t5\t[1]\tJMP      \t7\t; to 13\n" +
				"\t6\t[1]\tGETUPVAL \t1 0\t; fact\n" +
				"\t7\t[1]\tADDI     \t2 0 -1\n" +
				"\t8\t[1]\tMMBINI   \t0 1 7 0\t; __sub\n" +
				"\t9\t[1]\tCALL     \t1 2 2\t; 1 in 1 out\n" +
				"\t10\t[1]\tMUL      \t1 0 1\n" +
				"\t11\t[1]\tMMBIN    \t0 1 8\t; __mul\n" +
				"\t12\t[1]\tRETURN1  \t1\n" +
				"\t13\t[1]\tRETURN0  \t\n" +
				"constants (0) for <t.lua:1,1>:\n" +
				"locals (1) for <t.lua:1,1>:\n" +
				"\t0\tn\t1\t14\n" +
				"upvalues (1) for <t.lua:1,1>:\n" +
				"\t0\tfact\t1\t0\n",
		},
		{
			// parlist (lparser.c:961-990): two names -> adjustlocalvars(2) (a ridx 0,
			// b ridx 1, locvar startpc=1 = the pc after VARARGPREP), NumParams=2,
			// reserveregs(nactvar). `return a + b`: ADD into temporary register 2
			// (3 slots = maxstacksize), MMBIN __add fallback (event 6), RETURN1 2;
			// the final ret stays RETURN0 (not vararg, no captures).
			name: "params-arith",
			src:  "local function add(a, b) return a + b end",
			want: "\n" +
				"main <t.lua:0,0> (3 instructions)\n" +
				"0+ params, 2 slots, 1 upvalue, 1 local, 0 constants, 1 function\n" +
				"\t1\t[1]\tVARARGPREP\t0\n" +
				"\t2\t[1]\tCLOSURE  \t0 0\t; <t.lua:1,1>\n" +
				"\t3\t[1]\tRETURN   \t1 1 1\t; 0 out\n" +
				"constants (0) for <t.lua:0,0>:\n" +
				"locals (1) for <t.lua:0,0>:\n" +
				"\t0\tadd\t3\t4\n" +
				"upvalues (1) for <t.lua:0,0>:\n" +
				"\t0\t_ENV\t1\t0\n" +
				"\n" +
				"function <t.lua:1,1> (4 instructions)\n" +
				"2 params, 3 slots, 0 upvalues, 2 locals, 0 constants, 0 functions\n" +
				"\t1\t[1]\tADD      \t2 0 1\n" +
				"\t2\t[1]\tMMBIN    \t0 1 6\t; __add\n" +
				"\t3\t[1]\tRETURN1  \t2\n" +
				"\t4\t[1]\tRETURN0  \t\n" +
				"constants (0) for <t.lua:1,1>:\n" +
				"locals (2) for <t.lua:1,1>:\n" +
				"\t0\ta\t1\t5\n" +
				"\t1\tb\t1\t5\n" +
				"upvalues (0) for <t.lua:1,1>:\n",
		},
		{
			// parlist's TK_DOTS -> setvararg (lparser.c:954-957): is_vararg=1 +
			// VARARGPREP A=NumParams=0. simpleexp TK_DOTS emits VARARG 0 0 1 with the
			// A=0 placeholder (lparser.c:1175); retstat's hasmultret branch ->
			// setmultret -> luaK_setreturns rewrites C to LUA_MULTRET+1=0 ("all") and
			// A=freereg=0, reserveregs(1) (lcode.c:719-731); nret=LUA_MULTRET ->
			// luaK_ret(first=0,-1) -> RETURN 0 0 0, then luaK_finish's vararg fix
			// C=numparams+1=1 -> "RETURN 0 0 1 ; all out". close_func's ret(0,0) ->
			// RETURN0 promoted (vararg) -> RETURN 0 1 1.
			name: "vararg-return",
			src:  "local function va(...) return ... end",
			want: "\n" +
				"main <t.lua:0,0> (3 instructions)\n" +
				"0+ params, 2 slots, 1 upvalue, 1 local, 0 constants, 1 function\n" +
				"\t1\t[1]\tVARARGPREP\t0\n" +
				"\t2\t[1]\tCLOSURE  \t0 0\t; <t.lua:1,1>\n" +
				"\t3\t[1]\tRETURN   \t1 1 1\t; 0 out\n" +
				"constants (0) for <t.lua:0,0>:\n" +
				"locals (1) for <t.lua:0,0>:\n" +
				"\t0\tva\t3\t4\n" +
				"upvalues (1) for <t.lua:0,0>:\n" +
				"\t0\t_ENV\t1\t0\n" +
				"\n" +
				"function <t.lua:1,1> (4 instructions)\n" +
				"0+ params, 2 slots, 0 upvalues, 0 locals, 0 constants, 0 functions\n" +
				"\t1\t[1]\tVARARGPREP\t0\n" +
				"\t2\t[1]\tVARARG   \t0 0\t; all out\n" +
				"\t3\t[1]\tRETURN   \t0 0 1\t; all out\n" +
				"\t4\t[1]\tRETURN   \t0 1 1\t; 0 out\n" +
				"constants (0) for <t.lua:1,1>:\n" +
				"locals (0) for <t.lua:1,1>:\n" +
				"upvalues (0) for <t.lua:1,1>:\n",
		},
		{
			// The global select makes the child capture _ENV from MAIN's upvalue list
			// (newupvalue's VUPVAL branch: instack=0 idx=0). `select(2, ...)`: the
			// last argument is the open vararg, so funcargs takes nparams=LUA_MULTRET
			// -> CALL 0 0 2 (B=0 "all"); retstat promotes it to TAILCALL (SET_OPCODE
			// preserves A/B/C/k); luaK_finish's vararg fix C=numparams+1=1 ->
			// TAILCALL 0 0 1. VARARG 2 0: A=freereg=2 (register 0 select, 1 the
			// literal 2, vararg results from register 2).
			name: "vararg-tailcall",
			src:  "local function va2(...) return select(2, ...) end",
			want: "\n" +
				"main <t.lua:0,0> (3 instructions)\n" +
				"0+ params, 2 slots, 1 upvalue, 1 local, 0 constants, 1 function\n" +
				"\t1\t[1]\tVARARGPREP\t0\n" +
				"\t2\t[1]\tCLOSURE  \t0 0\t; <t.lua:1,1>\n" +
				"\t3\t[1]\tRETURN   \t1 1 1\t; 0 out\n" +
				"constants (0) for <t.lua:0,0>:\n" +
				"locals (1) for <t.lua:0,0>:\n" +
				"\t0\tva2\t3\t4\n" +
				"upvalues (1) for <t.lua:0,0>:\n" +
				"\t0\t_ENV\t1\t0\n" +
				"\n" +
				"function <t.lua:1,1> (7 instructions)\n" +
				"0+ params, 3 slots, 1 upvalue, 0 locals, 1 constant, 0 functions\n" +
				"\t1\t[1]\tVARARGPREP\t0\n" +
				"\t2\t[1]\tGETTABUP \t0 0 0\t; _ENV \"select\"\n" +
				"\t3\t[1]\tLOADI    \t1 2\n" +
				"\t4\t[1]\tVARARG   \t2 0\t; all out\n" +
				"\t5\t[1]\tTAILCALL \t0 0 1\t; -1 in\n" +
				"\t6\t[1]\tRETURN   \t0 0 1\t; all out\n" +
				"\t7\t[1]\tRETURN   \t0 1 1\t; 0 out\n" +
				"constants (1) for <t.lua:1,1>:\n" +
				"\t0\tS\t\"select\"\n" +
				"locals (0) for <t.lua:1,1>:\n" +
				"upvalues (1) for <t.lua:1,1>:\n" +
				"\t0\t_ENV\t0\t0\n",
		},
		{
			// x is a main-chunk local (LOADI 0 1, ridx 0); f's body reference runs
			// singlevaraux(base=false) -> markupval + newupvalue (instack=1 idx=0) ->
			// GETUPVAL 0 0 ; x. Main's needclose=1 puts k=1 on the final RETURN
			// (RETURN 2 1 1k). The print(f()) shapes (MOVE callee, open inner call,
			// print call) are the CMP-004/005 machinery.
			name: "local-capture",
			src:  "local x = 1; local function f() return x end; print(f())",
			want: "\n" +
				"main <t.lua:0,0> (8 instructions)\n" +
				"0+ params, 4 slots, 1 upvalue, 2 locals, 1 constant, 1 function\n" +
				"\t1\t[1]\tVARARGPREP\t0\n" +
				"\t2\t[1]\tLOADI    \t0 1\n" +
				"\t3\t[1]\tCLOSURE  \t1 0\t; <t.lua:1,1>\n" +
				"\t4\t[1]\tGETTABUP \t2 0 0\t; _ENV \"print\"\n" +
				"\t5\t[1]\tMOVE     \t3 1\n" +
				"\t6\t[1]\tCALL     \t3 1 0\t; 0 in all out\n" +
				"\t7\t[1]\tCALL     \t2 0 1\t; all in 0 out\n" +
				"\t8\t[1]\tRETURN   \t2 1 1k\t; 0 out\n" +
				"constants (1) for <t.lua:0,0>:\n" +
				"\t0\tS\t\"print\"\n" +
				"locals (2) for <t.lua:0,0>:\n" +
				"\t0\tx\t3\t9\n" +
				"\t1\tf\t4\t9\n" +
				"upvalues (1) for <t.lua:0,0>:\n" +
				"\t0\t_ENV\t1\t0\n" +
				"\n" +
				"function <t.lua:1,1> (3 instructions)\n" +
				"0 params, 2 slots, 1 upvalue, 0 locals, 0 constants, 0 functions\n" +
				"\t1\t[1]\tGETUPVAL \t0 0\t; x\n" +
				"\t2\t[1]\tRETURN1  \t0\n" +
				"\t3\t[1]\tRETURN0  \t\n" +
				"constants (0) for <t.lua:1,1>:\n" +
				"locals (0) for <t.lua:1,1>:\n" +
				"upvalues (1) for <t.lua:1,1>:\n" +
				"\t0\tx\t1\t0\n",
		},
		{
			// The body's simpleexp TK_FUNCTION -> body(ismethod=0): the inner proto is
			// appended to OUTER's P (CLOSURE 1 0 inside outer — register 1 = freereg
			// after y). y is captured by the inner body (upvalue y instack=1 idx=0);
			// outer's needclose=1 -> the return carries k=1 (RETURN 1 2 0k ; 1 out —
			// B=2 means B-1=1 value, the closure at register 1). y's locvar startpc=2
			// (after LOADI, the localstat value-first ordering).
			name: "nested-closure",
			src:  "local function outer() local y = 2 return function() return y end end",
			want: "\n" +
				"main <t.lua:0,0> (3 instructions)\n" +
				"0+ params, 2 slots, 1 upvalue, 1 local, 0 constants, 1 function\n" +
				"\t1\t[1]\tVARARGPREP\t0\n" +
				"\t2\t[1]\tCLOSURE  \t0 0\t; <t.lua:1,1>\n" +
				"\t3\t[1]\tRETURN   \t1 1 1\t; 0 out\n" +
				"constants (0) for <t.lua:0,0>:\n" +
				"locals (1) for <t.lua:0,0>:\n" +
				"\t0\touter\t3\t4\n" +
				"upvalues (1) for <t.lua:0,0>:\n" +
				"\t0\t_ENV\t1\t0\n" +
				"\n" +
				"function <t.lua:1,1> (4 instructions)\n" +
				"0 params, 2 slots, 0 upvalues, 1 local, 0 constants, 1 function\n" +
				"\t1\t[1]\tLOADI    \t0 2\n" +
				"\t2\t[1]\tCLOSURE  \t1 0\t; <t.lua:1,1>\n" +
				"\t3\t[1]\tRETURN   \t1 2 0k\t; 1 out\n" +
				"\t4\t[1]\tRETURN   \t1 1 0k\t; 0 out\n" +
				"constants (0) for <t.lua:1,1>:\n" +
				"locals (1) for <t.lua:1,1>:\n" +
				"\t0\ty\t2\t5\n" +
				"upvalues (0) for <t.lua:1,1>:\n" +
				"\n" +
				"function <t.lua:1,1> (3 instructions)\n" +
				"0 params, 2 slots, 1 upvalue, 0 locals, 0 constants, 0 functions\n" +
				"\t1\t[1]\tGETUPVAL \t0 0\t; y\n" +
				"\t2\t[1]\tRETURN1  \t0\n" +
				"\t3\t[1]\tRETURN0  \t\n" +
				"constants (0) for <t.lua:1,1>:\n" +
				"locals (0) for <t.lua:1,1>:\n" +
				"upvalues (1) for <t.lua:1,1>:\n" +
				"\t0\ty\t1\t0\n",
		},
		{
			// restassign: the RHS simpleexp TK_FUNCTION -> body -> CLOSURE 0 0
			// (register 0); storeVar VINDEXUP -> SETTABUP 0 0 0 (_ENV "f", value =
			// register 0). The empty body is RETURN0 (not vararg, no captures).
			name: "anon-global",
			src:  "f = function() end",
			want: "\n" +
				"main <t.lua:0,0> (4 instructions)\n" +
				"0+ params, 2 slots, 1 upvalue, 0 locals, 1 constant, 1 function\n" +
				"\t1\t[1]\tVARARGPREP\t0\n" +
				"\t2\t[1]\tCLOSURE  \t0 0\t; <t.lua:1,1>\n" +
				"\t3\t[1]\tSETTABUP \t0 0 0\t; _ENV \"f\"\n" +
				"\t4\t[1]\tRETURN   \t0 1 1\t; 0 out\n" +
				"constants (1) for <t.lua:0,0>:\n" +
				"\t0\tS\t\"f\"\n" +
				"locals (0) for <t.lua:0,0>:\n" +
				"upvalues (1) for <t.lua:0,0>:\n" +
				"\t0\t_ENV\t1\t0\n" +
				"\n" +
				"function <t.lua:1,1> (1 instruction)\n" +
				"0 params, 2 slots, 0 upvalues, 0 locals, 0 constants, 0 functions\n" +
				"\t1\t[1]\tRETURN0  \t\n" +
				"constants (0) for <t.lua:1,1>:\n" +
				"locals (0) for <t.lua:1,1>:\n" +
				"upvalues (0) for <t.lua:1,1>:\n",
		},
		{
			// Three protos. deep: a ridx 0; mid ridx 1 (localfunc scopes it before
			// its body). `return mid()`: suffixedexp's funcargs case runs
			// exp2nextreg on the callee — mid is a local (freereg refuses to free it)
			// so a fresh register R[2] follows -> MOVE 2 1; TAILCALL 2 1 (retstat's
			// lua_assert requires A == nvarstack=2); RETURN 2 0 0k (LUA_MULTRET "all
			// out") then the promoted RETURN0. `a` is captured from deep by mid's
			// body (markupval -> k bits), and the innermost function captures a from
			// MID's upvalue list (instack=0 idx=0 — an upvalue of an upvalue,
			// newupvalue's VUPVAL branch).
			name: "three-level-chain",
			src:  "local function deep() local a = 1 local function mid() return function() return a end end return mid() end",
			want: "\n" +
				"main <t.lua:0,0> (3 instructions)\n" +
				"0+ params, 2 slots, 1 upvalue, 1 local, 0 constants, 1 function\n" +
				"\t1\t[1]\tVARARGPREP\t0\n" +
				"\t2\t[1]\tCLOSURE  \t0 0\t; <t.lua:1,1>\n" +
				"\t3\t[1]\tRETURN   \t1 1 1\t; 0 out\n" +
				"constants (0) for <t.lua:0,0>:\n" +
				"locals (1) for <t.lua:0,0>:\n" +
				"\t0\tdeep\t3\t4\n" +
				"upvalues (1) for <t.lua:0,0>:\n" +
				"\t0\t_ENV\t1\t0\n" +
				"\n" +
				"function <t.lua:1,1> (6 instructions)\n" +
				"0 params, 3 slots, 0 upvalues, 2 locals, 0 constants, 1 function\n" +
				"\t1\t[1]\tLOADI    \t0 1\n" +
				"\t2\t[1]\tCLOSURE  \t1 0\t; <t.lua:1,1>\n" +
				"\t3\t[1]\tMOVE     \t2 1\n" +
				"\t4\t[1]\tTAILCALL \t2 1 0k\t; 0 in\n" +
				"\t5\t[1]\tRETURN   \t2 0 0k\t; all out\n" +
				"\t6\t[1]\tRETURN   \t2 1 0k\t; 0 out\n" +
				"constants (0) for <t.lua:1,1>:\n" +
				"locals (2) for <t.lua:1,1>:\n" +
				"\t0\ta\t2\t7\n" +
				"\t1\tmid\t3\t7\n" +
				"upvalues (0) for <t.lua:1,1>:\n" +
				"\n" +
				"function <t.lua:1,1> (3 instructions)\n" +
				"0 params, 2 slots, 1 upvalue, 0 locals, 0 constants, 1 function\n" +
				"\t1\t[1]\tCLOSURE  \t0 0\t; <t.lua:1,1>\n" +
				"\t2\t[1]\tRETURN1  \t0\n" +
				"\t3\t[1]\tRETURN0  \t\n" +
				"constants (0) for <t.lua:1,1>:\n" +
				"locals (0) for <t.lua:1,1>:\n" +
				"upvalues (1) for <t.lua:1,1>:\n" +
				"\t0\ta\t1\t0\n" +
				"\n" +
				"function <t.lua:1,1> (3 instructions)\n" +
				"0 params, 2 slots, 1 upvalue, 0 locals, 0 constants, 0 functions\n" +
				"\t1\t[1]\tGETUPVAL \t0 0\t; a\n" +
				"\t2\t[1]\tRETURN1  \t0\n" +
				"\t3\t[1]\tRETURN0  \t\n" +
				"constants (0) for <t.lua:1,1>:\n" +
				"locals (0) for <t.lua:1,1>:\n" +
				"upvalues (1) for <t.lua:1,1>:\n" +
				"\t0\ta\t0\t0\n",
		},
		{
			// `local a <const> = 1` const-folds (RdkCtc: no register, no LOADI, no
			// debug info — localstat's luaK_exp2const path, lparser.c:1740-1746).
			// searchvar returns VCONST (not VLOCAL), so singlevaraux does NOT
			// markupval and the child needs NO upvalue: the value is inlined through
			// const2Exp -> LOADI 0 1 (the child shows 0 upvalues). f's ridx is 0
			// (regLevel skips RdkCtc variables) -> CLOSURE 0 0. Main's needclose=0 ->
			// the final RETURN carries no k bit. f's locvar startpc=3 (fixed after
			// the body, luac's +1 display).
			name: "const-inline",
			src:  "local a <const> = 1; local function f() return a end; print(f())",
			want: "\n" +
				"main <t.lua:0,0> (7 instructions)\n" +
				"0+ params, 3 slots, 1 upvalue, 1 local, 1 constant, 1 function\n" +
				"\t1\t[1]\tVARARGPREP\t0\n" +
				"\t2\t[1]\tCLOSURE  \t0 0\t; <t.lua:1,1>\n" +
				"\t3\t[1]\tGETTABUP \t1 0 0\t; _ENV \"print\"\n" +
				"\t4\t[1]\tMOVE     \t2 0\n" +
				"\t5\t[1]\tCALL     \t2 1 0\t; 0 in all out\n" +
				"\t6\t[1]\tCALL     \t1 0 1\t; all in 0 out\n" +
				"\t7\t[1]\tRETURN   \t1 1 1\t; 0 out\n" +
				"constants (1) for <t.lua:0,0>:\n" +
				"\t0\tS\t\"print\"\n" +
				"locals (1) for <t.lua:0,0>:\n" +
				"\t0\tf\t3\t8\n" +
				"upvalues (1) for <t.lua:0,0>:\n" +
				"\t0\t_ENV\t1\t0\n" +
				"\n" +
				"function <t.lua:1,1> (3 instructions)\n" +
				"0 params, 2 slots, 0 upvalues, 0 locals, 0 constants, 0 functions\n" +
				"\t1\t[1]\tLOADI    \t0 1\n" +
				"\t2\t[1]\tRETURN1  \t0\n" +
				"\t3\t[1]\tRETURN0  \t\n" +
				"constants (0) for <t.lua:1,1>:\n" +
				"locals (0) for <t.lua:1,1>:\n" +
				"upvalues (0) for <t.lua:1,1>:\n",
		},
		{
			// f's body references f itself: singlevaraux(base=false) finds f as a
			// parent local -> markupval(main, f) -> main's needclose=1 (the final
			// RETURN 1 1 1k carries k=1); the child captures f as an upvalue
			// (instack=1 idx=0) -> GETUPVAL 0 0 ; f. At runtime the register is
			// filled by the CLOSURE before any call — the classic local-function
			// idiom (and why `local function f` + recursion works at all).
			name: "self-reference",
			src:  "local function f() return f end",
			want: "\n" +
				"main <t.lua:0,0> (3 instructions)\n" +
				"0+ params, 2 slots, 1 upvalue, 1 local, 0 constants, 1 function\n" +
				"\t1\t[1]\tVARARGPREP\t0\n" +
				"\t2\t[1]\tCLOSURE  \t0 0\t; <t.lua:1,1>\n" +
				"\t3\t[1]\tRETURN   \t1 1 1k\t; 0 out\n" +
				"constants (0) for <t.lua:0,0>:\n" +
				"locals (1) for <t.lua:0,0>:\n" +
				"\t0\tf\t3\t4\n" +
				"upvalues (1) for <t.lua:0,0>:\n" +
				"\t0\t_ENV\t1\t0\n" +
				"\n" +
				"function <t.lua:1,1> (3 instructions)\n" +
				"0 params, 2 slots, 1 upvalue, 0 locals, 0 constants, 0 functions\n" +
				"\t1\t[1]\tGETUPVAL \t0 0\t; f\n" +
				"\t2\t[1]\tRETURN1  \t0\n" +
				"\t3\t[1]\tRETURN0  \t\n" +
				"constants (0) for <t.lua:1,1>:\n" +
				"locals (0) for <t.lua:1,1>:\n" +
				"upvalues (1) for <t.lua:1,1>:\n" +
				"\t0\tf\t1\t0\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, err := compileMainSource(t, tc.src)
			if err != nil {
				t.Fatalf("compile: %v", err)
			}
			if got := bytecode.DisassembleString(p); got != tc.want {
				t.Errorf("listing mismatch:\n--- want ---\n%s\n--- got ---\n%s", tc.want, got)
			}
		})
	}
}
