package compiler

import (
	"testing"

	"github.com/huism/golua54/internal/bytecode"
)

// CMP-005 statement codegen unit tests.
//
// Golden discipline (docs/PROGRESS.md): every expected instruction sequence
// below was derived by hand from the official Lua 5.4.9 sources (citations
// per case) and the official `luac -l -l` probe listings (fixed 5.4.9 build,
// 2026-12-13), then verified against the actual output. Mismatches are
// adjudicated against the official source, never by pasting actual output
// into a golden. The byte-exact differential gate against the reference
// luac lives in tests/differential/compiler_diff_test.go.
//
// Harness: each case compiles the source as a main chunk (compileMainSource)
// and compares the instruction lines (instructionLines: operand+comment
// text, one per line, line tags stripped). Every listing carries the
// main-chunk preamble (VARARGPREP) and the promoted final RETURN; the
// RETURN's C=1 is luaK_finish's vararg fix-up (the main chunk is always
// vararg — lparser.c:1932).
//
// Instruction semantics referenced below (official lopcodes.h:218-221 and
// the VM cases):
//
//	SETTABUP A B Ck  UpValue[A][K[B]] := RK(C)   (global store; table = _ENV)
//	SETFIELD A B Ck  R[A][K[B]]       := RK(C)   (register table, string key)
//	SETI     A B Ck  R[A][B]          := RK(C)   (register table, int key)
//	SETTABLE A B C   R[A][R[B]]       := R[C]
//	GETTABUP A B C   R[A] := UpValue[B][K[C]]    (global read)
//	TEST     A k     jump taken when R[A] == k   (TESTSET demoted to TEST)
//	FORPREP  A Bx    loop prep; exit skips past FORLOOP
//	FORLOOP  A Bx    numeric-for step, back to the body top
//	TFOR*    the generic-for counterparts (CLOSE + needclose k=1 follow)
//	RETURN   A B C   B = nret+1 (B=0 = all); C = numparams+1 for vararg

func TestStatementCodegenGolden(t *testing.T) {
	cases := []struct {
		src  string
		want string
	}{
		// --- assignments (official restassign, lparser.c:1376-1405;
		// luaK_storevar, lcode.c). The fast path (nexps == nvars) does
		// setoneret + storevar + return at the deepest level; every ','
		// level then falls through to the default tail
		// init_exp(VNONRELOC, freereg-1) + storevar — stores complete
		// right-to-left. Constant values ride the RK form of the store
		// instruction (no LOADI); register values ride C without k.
		{"x = 1",
			"VARARGPREP\t0\n" +
				"SETTABUP \t0 0 1k\t; _ENV \"x\" 1\n" + // storevar VINDEXUP: _ENV["x"] = RK(I 1)
				"RETURN   \t0 1 1\t; 0 out"},
		{"a, b = 1, 2",
			"VARARGPREP\t0\n" +
				"LOADI    \t0 1\n" + // explist fixes the first value (exp2nextreg)
				"SETTABUP \t0 1 2k\t; _ENV \"b\" 2\n" + // fast path: b = RK(I 2)
				"SETTABUP \t0 0 0\t; _ENV \"a\"\n" + // tail: a = R[0]
				"RETURN   \t0 1 1\t; 0 out"},
		{"a, b = 1",
			"VARARGPREP\t0\n" +
				"LOADI    \t0 1\n" + // adjust_assign: close the one value
				"LOADNIL  \t1 0\t; 1 out\n" + // missing value completed with nil
				"SETTABUP \t0 1 1\t; _ENV \"b\"\n" + // b = nil
				"SETTABUP \t0 0 0\t; _ENV \"a\"\n" + // a = R0
				"RETURN   \t0 1 1\t; 0 out"},
		{"a, b, c = 1, 2, 3",
			"VARARGPREP\t0\n" +
				"LOADI    \t0 1\n" +
				"LOADI    \t1 2\n" +
				"SETTABUP \t0 2 3k\t; _ENV \"c\" 3\n" + // fastest target first (RK)
				"SETTABUP \t0 1 1\t; _ENV \"b\"\n" + // then R1
				"SETTABUP \t0 0 0\t; _ENV \"a\"\n" + // then R0
				"RETURN   \t0 1 1\t; 0 out"},
		{"t[1] = 2",
			"VARARGPREP\t0\n" +
				"GETTABUP \t0 0 0\t; _ENV \"t\"\n" + // global table read into R0
				"SETI     \t0 1 1k\t; 2\n" + // storevar VINDEXI: R0[1] = RK(I 2)
				"RETURN   \t0 1 1\t; 0 out"},
		{"t.x = 2",
			"VARARGPREP\t0\n" +
				"GETTABUP \t0 0 0\t; _ENV \"t\"\n" +
				"SETFIELD \t0 1 2k\t; \"x\" 2\n" + // storevar VINDEXSTR: R0["x"] = RK(I 2)
				"RETURN   \t0 1 1\t; 0 out"},
		// check_conflict (lparser.c:1332-1373): the second target 'p' is
		// the index register of the first target 't[p]' — the index is
		// copied to a safe register (MOVE 2 1) and the store uses the copy
		// (SETTABLE 0 2 3). The local store 'p = 20' computes the value
		// directly into the target register (storevar VLOCAL: exp2reg —
		// lcode.c), hence LOADI 1 20 and not a MOVE.
		{"local t = {}; local p = 1; t[p], p = 10, 20",
			"VARARGPREP\t0\n" +
				"NEWTABLE \t0 0 0\t; 0\n" + // local t = {}
				"EXTRAARG \t0\n" +
				"LOADI    \t1 1\n" + // local p = 1
				"MOVE     \t2 1\n" + // check_conflict: safe copy of p
				"LOADI    \t3 10\n" + // explist value for t[p]
				"LOADI    \t1 20\n" + // fast-path store: p = 20 (into R1)
				"SETTABLE \t0 2 3\n" + // t[p_copy] = R3
				"RETURN   \t2 1 1\t; 0 out"},

		// --- local declarations (official localstat, lparser.c:1727-1767;
		// adjust_assign, lparser.c:482-512). Without values the register is
		// nilled (adjust_assign with a VVOID expression); the <const> fold
		// (local4) turns the declaration into a compile-time constant — no
		// register, no instructions, no debug info (RdkCtc; reglevel skips
		// it, so the final RETURN starts at R0).
		{"local x = 1",
			"VARARGPREP\t0\n" +
				"LOADI    \t0 1\n" + // adjust_assign closes the value into R0
				"RETURN   \t1 1 1\t; 0 out"}, // nvarStack = 1
		{"local x, y = 1, 2",
			"VARARGPREP\t0\n" +
				"LOADI    \t0 1\n" +
				"LOADI    \t1 2\n" +
				"RETURN   \t2 1 1\t; 0 out"},
		{"local x",
			"VARARGPREP\t0\n" +
				"LOADNIL  \t0 0\t; 1 out\n" + // no values: nil the register
				"RETURN   \t1 1 1\t; 0 out"},
		{"local x <const> = 1",
			"VARARGPREP\t0\n" +
				"RETURN   \t0 1 1\t; 0 out"}, // CTC fold: the local vanishes
		{"local x <const>",
			"VARARGPREP\t0\n" +
				"LOADNIL  \t0 0\t; 1 out\n" + // no value: no fold, register nilled
				"RETURN   \t1 1 1\t; 0 out"},
		{"local a, b = 1",
			"VARARGPREP\t0\n" +
				"LOADI    \t0 1\n" +
				"LOADNIL  \t1 0\t; 1 out\n" + // one missing value
				"RETURN   \t2 1 1\t; 0 out"},

		// --- if / elseif / else (official ifstat + test_then_block,
		// lparser.c:1639-1688). cond -> goiftrue emits TESTSET+k=0 (jump
		// when false); the patch demotes it to TEST. hasMore branches add
		// the escape jump to the escapelist; the final patchtohere points
		// the whole chain at the 'if' end. The trailing ELSE belongs to the
		// OUTERMOST IfStmt (parser elseIfChain nodes never carry it).
		{"if x then y = 1 end",
			"VARARGPREP\t0\n" +
				"GETTABUP \t0 0 0\t; _ENV \"x\"\n" +
				"TEST     \t0 0\n" + // jump when x is false
				"JMP      \t1\t; to 6\n" + // false-exit -> RETURN
				"SETTABUP \t0 1 2k\t; _ENV \"y\" 1\n" +
				"RETURN   \t0 1 1\t; 0 out"},
		{"if x then y = 1 else y = 2 end",
			"VARARGPREP\t0\n" +
				"GETTABUP \t0 0 0\t; _ENV \"x\"\n" +
				"TEST     \t0 0\n" +
				"JMP      \t2\t; to 7\n" + // false-exit -> else body
				"SETTABUP \t0 1 2k\t; _ENV \"y\" 1\n" +
				"JMP      \t1\t; to 8\n" + // then-escape -> 'if' end
				"SETTABUP \t0 1 3k\t; _ENV \"y\" 2\n" +
				"RETURN   \t0 1 1\t; 0 out"},
		{"if x then y = 1 elseif z then y = 2 else y = 3 end",
			"VARARGPREP\t0\n" +
				"GETTABUP \t0 0 0\t; _ENV \"x\"\n" +
				"TEST     \t0 0\n" +
				"JMP      \t2\t; to 7\n" + // false-exit -> elseif cond
				"SETTABUP \t0 1 2k\t; _ENV \"y\" 1\n" +
				"JMP      \t6\t; to 13\n" + // then-escape (chain -> RETURN)
				"GETTABUP \t0 0 3\t; _ENV \"z\"\n" +
				"TEST     \t0 0\n" +
				"JMP      \t2\t; to 12\n" + // false-exit -> else body
				"SETTABUP \t0 1 4k\t; _ENV \"y\" 2\n" +
				"JMP      \t1\t; to 13\n" + // elseif-escape (outer Else!)
				"SETTABUP \t0 1 5k\t; _ENV \"y\" 3\n" +
				"RETURN   \t0 1 1\t; 0 out"},

		// --- loops (official whilestat/repeatstat/breakstat,
		// lparser.c:1439-1515). The break goto is resolved by the loop
		// block's leaveblock -> createlabel("break"); the TESTSET control
		// of the break jump demotes to TEST there (k=1: jump when true).
		// A constant 'true' condition emits nothing, so the while's
		// back jump targets the body's first instruction directly.
		{"while x do y = 1 end",
			"VARARGPREP\t0\n" +
				"GETTABUP \t0 0 0\t; _ENV \"x\"\n" +
				"TEST     \t0 0\n" +
				"JMP      \t2\t; to 7\n" + // false-exit -> RETURN
				"SETTABUP \t0 1 2k\t; _ENV \"y\" 1\n" +
				"JMP      \t-5\t; to 2\n" + // back jump -> condition
				"RETURN   \t0 1 1\t; 0 out"},
		{"repeat x = 1 until y",
			"VARARGPREP\t0\n" +
				"SETTABUP \t0 0 1k\t; _ENV \"x\" 1\n" +
				"GETTABUP \t0 0 2\t; _ENV \"y\"\n" +
				"TEST     \t0 0\n" +
				"JMP      \t-4\t; to 2\n" + // repeat loops back to the body top
				"RETURN   \t0 1 1\t; 0 out"},
		{"while true do x = 1 break x = 2 end",
			"VARARGPREP\t0\n" +
				"SETTABUP \t0 0 1k\t; _ENV \"x\" 1\n" +
				"JMP      \t2\t; to 6\n" + // break -> label at 'while' end
				"SETTABUP \t0 0 2k\t; _ENV \"x\" 2\n" +
				"JMP      \t-4\t; to 2\n" + // back jump (cond 'true': no code)
				"RETURN   \t0 1 1\t; 0 out"},
		// The special "if x then break" path (lparser.c:1650-1663): the
		// token right after THEN is TK_BREAK, so goiffalse emits the
		// jump-when-TRUE chain (TEST k=1) and the break goto binds to it —
		// no escape jump, no false-exit patching.
		{"while true do if x then break end end",
			"VARARGPREP\t0\n" +
				"GETTABUP \t0 0 0\t; _ENV \"x\"\n" +
				"TEST     \t0 1\n" + // jump when x is TRUE -> break
				"JMP      \t1\t; to 6\n" + // break -> RETURN
				"JMP      \t-4\t; to 2\n" + // back jump -> body top
				"RETURN   \t0 1 1\t; 0 out"},

		// --- numeric for (official fornum/forbody, lparser.c:1545-1591).
		// Three hidden "(for state)" registers (index, limit, step) sit
		// below the visible control variable; FORPREP's Bx exits past
		// FORLOOP, FORLOOP steps back to the body top. The default step is
		// loadInt(freereg, 1) (fornum1) or the explicit exp1 (fornum2).
		{"for i = 1, 10 do x = i end",
			"VARARGPREP\t0\n" +
				"LOADI    \t0 1\n" + // init    -> R0
				"LOADI    \t1 10\n" + // limit   -> R1
				"LOADI    \t2 1\n" + // step    -> R2 (default 1)
				"FORPREP  \t0 1\t; exit to 8\n" + // skip past FORLOOP when done
				"SETTABUP \t0 0 3\t; _ENV \"x\"\n" + // x = R3 (i)
				"FORLOOP  \t0 2\t; to 6\n" + // step + back to body top
				"RETURN   \t0 1 1\t; 0 out"},
		{"for i = 1, 10, 2 do x = i end",
			"VARARGPREP\t0\n" +
				"LOADI    \t0 1\n" +
				"LOADI    \t1 10\n" +
				"LOADI    \t2 2\n" + // explicit step
				"FORPREP  \t0 1\t; exit to 8\n" +
				"SETTABUP \t0 0 3\t; _ENV \"x\"\n" +
				"FORLOOP  \t0 2\t; to 6\n" +
				"RETURN   \t0 1 1\t; 0 out"},

		// --- generic for (official forlist/forbody, lparser.c:1593-1619).
		// Four hidden "(for state)" registers (iterator, state, control,
		// toclose); adjust_assign(4, nexps) opens the generator call for
		// 4 results (CALL C=5) when it is multi-ret. marktobeclosed flags
		// the loop block Upval + needclose: leaveblock emits CLOSE at the
		// level outside the block and luaK_finish stamps the final RETURN
		// k=1. TFORCALL's B counts the visible control variables.
		{"for k, v in pairs(t) do x = k end",
			"VARARGPREP\t0\n" +
				"GETTABUP \t0 0 0\t; _ENV \"pairs\"\n" +
				"GETTABUP \t1 0 1\t; _ENV \"t\"\n" +
				"CALL     \t0 2 5\t; 1 in 4 out\n" + // generator, 4 results
				"TFORPREP \t0 1\t; to 7\n" + // skip to TFORCALL on first iteration
				"SETTABUP \t0 2 4\t; _ENV \"x\"\n" + // x = R4 (k)
				"TFORCALL \t0 2\n" + // call iterator with 2 control vars
				"TFORLOOP \t0 3\t; to 6\n" + // step + back to body top
				"CLOSE    \t0\n" + // close the to-be-closed control var
				"RETURN   \t0 1 1k\t; 0 out"}, // k=1: needclose
		{"for k in pairs(t) do x = k end",
			"VARARGPREP\t0\n" +
				"GETTABUP \t0 0 0\t; _ENV \"pairs\"\n" +
				"GETTABUP \t1 0 1\t; _ENV \"t\"\n" +
				"CALL     \t0 2 5\t; 1 in 4 out\n" +
				"TFORPREP \t0 1\t; to 7\n" +
				"SETTABUP \t0 2 4\t; _ENV \"x\"\n" +
				"TFORCALL \t0 1\n" + // one control variable
				"TFORLOOP \t0 3\t; to 6\n" +
				"CLOSE    \t0\n" +
				"RETURN   \t0 1 1k\t; 0 out"},

		// --- do block (official block, lparser.c:1306-1312): a scope block
		// with no code of its own; the local's register is released at the
		// block leave (the final RETURN starts at R0 again).
		{"do local x = 1 end",
			"VARARGPREP\t0\n" +
				"LOADI    \t0 1\n" +
				"RETURN   \t0 1 1\t; 0 out"},

		// --- return (official retstat, lparser.c:1814-1844; luaK_ret,
		// lcode.c:208-217). B = nret+1 (B=0 = LUA_MULTRET "all out");
		// RETURN0/1 promote to RETURN under vararg (luaK_finish) with
		// C = numparams+1 = 1. A single call with multi-ret is promoted to
		// TAILCALL via SET_OPCODE (A/B/C/k preserved) — the tail-call
		// optimization — and the return becomes "all out".
		{"return",
			"VARARGPREP\t0\n" +
				"RETURN   \t0 1 1\t; 0 out\n" + // retstat: nret=0
				"RETURN   \t0 1 1\t; 0 out"}, // closeFunc final
		{"return 1",
			"VARARGPREP\t0\n" +
				"LOADI    \t0 1\n" + // nret==1: exp2anyreg keeps the slot
				"RETURN   \t0 2 1\t; 1 out\n" + // RETURN1 promoted (B=2)
				"RETURN   \t0 1 1\t; 0 out"},
		{"return 1, 2",
			"VARARGPREP\t0\n" +
				"LOADI    \t0 1\n" +
				"LOADI    \t1 2\n" +
				"RETURN   \t0 3 1\t; 2 out\n" + // B = nret+1 = 3
				"RETURN   \t0 1 1\t; 0 out"},
		{"return f()",
			"VARARGPREP\t0\n" +
				"GETTABUP \t0 0 0\t; _ENV \"f\"\n" +
				"TAILCALL \t0 1 1\t; 0 in\n" + // promoted: A/B/C/k preserved
				"RETURN   \t0 0 1\t; all out\n" + // nret = LUA_MULTRET
				"RETURN   \t0 1 1\t; 0 out"},
		{"return f(1, 2)",
			"VARARGPREP\t0\n" +
				"GETTABUP \t0 0 0\t; _ENV \"f\"\n" +
				"LOADI    \t1 1\n" +
				"LOADI    \t2 2\n" +
				"TAILCALL \t0 3 1\t; 2 in\n" +
				"RETURN   \t0 0 1\t; all out\n" +
				"RETURN   \t0 1 1\t; 0 out"},

		// --- expression statements (official exprstat, lparser.c:1796-1812):
		// the call's result count is fixed to zero (SETARG_C = 1 — the
		// statement discards results). Method calls compile through
		// luaK_self: SELF loads obj and obj:m into two registers, the CALL
		// then passes self as the first argument.
		{"f()",
			"VARARGPREP\t0\n" +
				"GETTABUP \t0 0 0\t; _ENV \"f\"\n" +
				"CALL     \t0 1 1\t; 0 in 0 out\n" +
				"RETURN   \t0 1 1\t; 0 out"},
		{"f(1)",
			"VARARGPREP\t0\n" +
				"GETTABUP \t0 0 0\t; _ENV \"f\"\n" +
				"LOADI    \t1 1\n" +
				"CALL     \t0 2 1\t; 1 in 0 out\n" +
				"RETURN   \t0 1 1\t; 0 out"},
		{"obj:m()",
			"VARARGPREP\t0\n" +
				"GETTABUP \t0 0 0\t; _ENV \"obj\"\n" +
				"SELF     \t0 0 1k\t; \"m\"\n" + // R0=obj, R1=obj.m
				"CALL     \t0 2 1\t; 1 in 0 out\n" + // self = R1
				"RETURN   \t0 1 1\t; 0 out"},

		// --- nesting (while > for > if break): the break jumps to the for
		// loop's end label, which is the while's back jump — luaK_finish's
		// finalTarget chain compression re-aims it straight to the while
		// condition (JMP -10, not JMP 1 through the chain). FORPREP exits
		// past FORLOOP to the while's back jump.
		{"while x do for i = 1, 2 do if y then break end end end",
			"VARARGPREP\t0\n" +
				"GETTABUP \t0 0 0\t; _ENV \"x\"\n" +
				"TEST     \t0 0\n" +
				"JMP      \t9\t; to 14\n" + // while false-exit -> RETURN
				"LOADI    \t0 1\n" +
				"LOADI    \t1 2\n" +
				"LOADI    \t2 1\n" +
				"FORPREP  \t0 3\t; exit to 13\n" + // past FORLOOP -> while back jump
				"GETTABUP \t4 0 1\t; _ENV \"y\"\n" +
				"TEST     \t4 1\n" + // special break path: jump when y TRUE
				"JMP      \t-10\t; to 2\n" + // break, compressed -> while cond
				"FORLOOP  \t0 4\t; to 9\n" +
				"JMP      \t-12\t; to 2\n" + // while back jump
				"RETURN   \t0 1 1\t; 0 out"},
	}
	for _, cs := range cases {
		t.Run(cs.src, func(t *testing.T) {
			p, err := compileMainSource(t, cs.src)
			if err != nil {
				t.Fatalf("CompileMain(%q): %v", cs.src, err)
			}
			if got := instructionLines(p); got != cs.want {
				t.Errorf("listing mismatch for %q:\n--- got ---\n%s\n--- want ---\n%s",
					cs.src, got, cs.want)
			}
		})
	}
}

// TestSemibreakSpecialPath pins the KI-018 deviation: "if x then ; break"
// takes the SPECIAL break path in golua54 but the regular one officially.
//
// The official test_then_block (lparser.c:1650) fires on the TOKEN right
// after THEN being TK_BREAK — an explicit ';' sends the block down the
// regular path (goiftrue: jump-when-false, TEST k=0). golua54's parser
// drops empty statements (internal/parser stat.go), so the ';' is
// invisible at the AST level and Then.Stats[0] is the BreakStmt either
// way — the special path fires for both forms.
//
// Official listing (luac -l -l, 7 instructions):
//
//	GETTABUP 0 0 0  / TEST 0 0 / JMP -3 (to 2, finalTarget-compressed)
//	JMP 1 (to 7) / JMP -5 (to 2) / RETURN 0 1 1
//
// golua54 (special path, 6 instructions):
//
//	GETTABUP 0 0 0 / TEST 0 1 / JMP 1 (to 6) / JMP -4 (to 2) / RETURN 0 1 1
//
// Both forms were verified instruction-by-instruction against the official
// sources and are semantically identical: the loop re-evaluates x, breaks
// (exits to the RETURN) when x is true, and jumps back to the body top
// when x is false. Only the instruction shapes differ — the official's
// extra JMP compresses through the finalTarget chain (see the nested case
// in TestStatementCodegenGolden). Registered as KI-018
// (docs/KNOWN_ISSUES.md).
func TestSemibreakSpecialPath(t *testing.T) {
	const src = "while true do if x then ; break end end"
	p, err := compileMainSource(t, src)
	if err != nil {
		t.Fatalf("CompileMain(%q): %v", src, err)
	}
	want := "VARARGPREP\t0\n" +
		"GETTABUP \t0 0 0\t; _ENV \"x\"\n" +
		"TEST     \t0 1\n" + // special path: jump-when-TRUE (goiffalse)
		"JMP      \t1\t; to 6\n" + // break -> RETURN
		"JMP      \t-4\t; to 2\n" + // back jump -> body top
		"RETURN   \t0 1 1\t; 0 out"
	if got := instructionLines(p); got != want {
		t.Errorf("KI-018 special-path listing mismatch:\n--- got ---\n%s\n--- want ---\n%s",
			got, want)
	}
}

// TestActvarTruncationRegression pins the fix for a pre-existing bug that
// surfaced while wiring CMP-006 function bodies: removeVars must truncate
// the shared actvar array (official removevars, lparser.c:326-334:
// dyd->actvar.n -= (fs->nactvar - tolevel)). Without the truncation, stale
// Vardesc entries accumulate after a block closes: a later newLocalVar
// appends past them while adjustLocalVars indexes by nactvar, so the two
// views desynchronize — the new local inherits the STALE entry's name (the
// second locvar below listed "x" instead of "y" on the pre-fix compiler)
// and the MAXVARS check counts dead variables.
//
// Golden discipline: the expected listing is the official `luac -l -l`
// output for this script (Lua 5.4.9 reference build, probe 2026-12-13,
// chunk renamed t.lua), address-normalized to the <t.lua:0,0> identity —
// verified byte-exact against the reference listing before being embedded.
func TestActvarTruncationRegression(t *testing.T) {
	const src = "do local x = 1 end\nlocal y = 2\n"
	p, err := compileMainSource(t, src)
	if err != nil {
		t.Fatalf("CompileMain(%q): %v", src, err)
	}
	want := `
main <t.lua:0,0> (4 instructions)
0+ params, 2 slots, 1 upvalue, 2 locals, 0 constants, 0 functions
	1	[1]	VARARGPREP	0
	2	[1]	LOADI    	0 1
	3	[2]	LOADI    	0 2
	4	[2]	RETURN   	1 1 1	; 0 out
constants (0) for <t.lua:0,0>:
locals (2) for <t.lua:0,0>:
	0	x	3	3
	1	y	4	5
upvalues (1) for <t.lua:0,0>:
	0	_ENV	1	0
`
	if got := bytecode.DisassembleString(p); got != want {
		t.Errorf("listing mismatch:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}
