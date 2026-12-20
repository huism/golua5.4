package compiler

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/ast"
	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/lexer"
	"github.com/huism/golua54/internal/parser"
	"github.com/huism/golua54/internal/value"
)

// CMP-004 expression codegen unit tests.
//
// Golden discipline (docs/PROGRESS.md): every expected instruction
// sequence below was derived by hand from the official sources (citations
// per function in the implementation files) and the official `luac -l -l`
// probe (p2.lua -> p2.out, 2026-12-13: 44 expression lines over preamble
// locals x=1, s="s", t={}, f=print, o={}), then verified against the
// actual output. Mismatches are adjudicated against the official source,
// never by pasting actual output into a golden.
//
// Harness: each case compiles `local _q = <expr>` on a freshly opened
// function with preamble locals x=R0, s=R1, t=R2, f=R3, o=R4 declared
// WITHOUT values (the constant pool therefore starts empty, unlike the
// probe), then fixes the result with exp2nextreg — the official "fix to
// the next register" primitive. The result lands in R5 and temporaries
// start above it. The probe's per-line registers are offset by statement
// index (each probe line re-declares _q, growing the stack); the
// instruction shapes match one-for-one.

// instructionLineRe matches a disassembly instruction line:
// "\t<pc+1>\t[<line>]\t<operands...>" (printCode, luac.c:334-662 /
// disasm.go). Header and debug-section lines do not match.
var instructionLineRe = regexp.MustCompile(`^\t\d+\t\[\d+\]\t(.*)$`)

// compileExprHarness parses "local _q = src", extracts the expression,
// opens a test function with the preamble locals, compiles the expression
// and materializes it with exp2nextreg. vararg marks the function as a
// vararg function (the parser's '...' gate is bypassed by the direct
// compileVararg call under test); env adds the _ENV upvalue exactly as
// CompileMain does (official mainfunc, lparser.c:1925-1944), enabling the
// global-name resolution path.
func compileExprHarness(t *testing.T, src string, vararg, env bool) (*Compiler, *bytecode.Proto) {
	t.Helper()
	block, err := parser.Parse(lexer.NewString("local _q = " + src))
	if err != nil {
		t.Fatalf("parse %q: %v", src, err)
	}
	la, ok := block.Stats[0].(*ast.LocalAssignStmt)
	if !ok || len(la.Values) != 1 {
		t.Fatalf("expected one local-assign value in %q", src)
	}
	c, fs, p := newTestFunc(t, 1)
	if vararg {
		// Test setup only: setvararg's VARARGPREP emission belongs to
		// function entry (CMP-006); the proto flag is what compileVararg
		// checks (official simpleexp TK_DOTS gate).
		fs.f.IsVararg = 1
	}
	if env {
		e := c.allocUpvalue(fs)
		e.InStack = true
		e.Idx = 0
		e.Kind = VdkReg
		e.Name = "_ENV"
	}
	for _, name := range []string{"x", "s", "t", "f", "o"} {
		c.newLocalVar(name)
	}
	c.adjustLocalVars(5)
	// adjustlocalvars does not update freereg (official, lparser.c:311-321);
	// the freereg == nvarstack invariant is established by localstat +
	// adjust_assign in the full pipeline. Sync it here for the harness.
	fs.freereg = fs.nvarStack()
	c.line = 1
	var out ExpDesc
	c.compileExpr(fs, la.Values[0], &out)
	c.exp2nextReg(fs, &out)
	if c.err != nil {
		t.Fatalf("compile %q: %v", src, c.err)
	}
	if out.Kind != VNonreloc || out.Info != 5 {
		t.Errorf("result placement = {%d, %d}; want VNonreloc R5", out.Kind, out.Info)
	}
	return c, p
}

// instructionLines extracts the operand+comment text of every instruction
// line from the full disassembly, one per line (no trailing newline).
func instructionLines(p *bytecode.Proto) string {
	var b strings.Builder
	for _, line := range strings.Split(bytecode.DisassembleString(p), "\n") {
		if m := instructionLineRe.FindStringSubmatch(line); m != nil {
			if b.Len() > 0 {
				b.WriteString("\n")
			}
			b.WriteString(m[1])
		}
	}
	return b.String()
}

// longStr is a 41-character string: longer than LUAI_MAXSHORTLEN (40), so
// it cannot be a KSTR short-string key and indexing must fall back to
// GETTABLE with the key loaded into a register (official isKstr,
// lcode.c:1229-1233 + ttisshrstring, lstring.c:223).
const longStr = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func TestExprCodegenGolden(t *testing.T) {
	cases := []struct{ src, want string }{
		// --- literals and plain variables ------------------------------
		{"1", "LOADI    \t5 1"},
		{"x", "MOVE     \t5 0"},
		{"(x)", "MOVE     \t5 0"}, // paren: compile + dischargevars (primaryexp)
		{"nil", "LOADNIL  \t5 0\t; 1 out"},
		{"true", "LOADTRUE \t5"},
		{"false", "LOADFALSE\t5"},
		{`"str"`, "LOADK    \t5 0\t; \"str\""},

		// --- arithmetic: immediate / K / register forms + metamethod ---
		// ADD with int immediate: codecommutative -> codebini (ADDI +
		// MMBINI sB=+I). Probe [6]: ADDI 5 0 1 / MMBINI 0 1 6 0.
		{"x + 1", "ADDI     \t5 0 1\nMMBINI   \t0 1 6 0\t; __add"},
		// constant on the left: codecommutative swaps and flips the MM hook.
		// Probe [7]: ADDI 6 0 1 / MMBINI 0 1 6 1 (flip).
		{"1 + x", "ADDI     \t5 0 1\nMMBINI   \t0 1 6 1\t; __add flip"},
		// two registers: codebinexpval -> ADD + MMBIN.
		{"x + s", "ADD      \t5 0 1\nMMBIN    \t0 1 6\t; __add"},
		// SUB with int constant: finishbinexpneg codes r1 + (-I) and corrects
		// the MMBINI sB back to +I. Probe [9]: ADDI 8 0 -3 / MMBINI 0 3 7 0.
		{"x - 1", "ADDI     \t5 0 -1\nMMBINI   \t0 1 7 0\t; __sub"},
		// non-+ ops with a K constant: codearith -> codebinK (K variant +
		// MMBINK). Probe [8]: MULK 7 0 2 / MMBINK 0 2 8 0.
		{"x * 2", "MULK     \t5 0 0\t; 2\nMMBINK   \t0 0 8 0\t; __mul 2"},
		{"x / 2", "DIVK     \t5 0 0\t; 2\nMMBINK   \t0 0 11 0\t; __div 2"},
		{"x // 2", "IDIVK    \t5 0 0\t; 2\nMMBINK   \t0 0 12 0\t; __idiv 2"},
		{"x % 2", "MODK     \t5 0 0\t; 2\nMMBINK   \t0 0 9 0\t; __mod 2"},
		{"x ^ 2", "POWK     \t5 0 0\t; 2\nMMBINK   \t0 0 10 0\t; __pow 2"},

		// --- bitwise: codebitwise moves an int constant right, flips MM --
		// Probe [12]: BANDK 11 0 3 / MMBINK 0 3 13 0.
		{"x & 1", "BANDK    \t5 0 0\t; 1\nMMBINK   \t0 0 13 0\t; __band 1"},
		// Probe [13]: constant on the left -> swap + flip.
		{"1 & x", "BANDK    \t5 0 0\t; 1\nMMBINK   \t0 0 13 1\t; __band 1 flip"},

		// --- shifts: the asymmetric immediates (lopcodes.h:241-242) ------
		// x << 2: finishbinexpneg(SHRI) codes x >> (-2) (a right shift by a
		// negative amount IS a left shift); MMBINI sB corrected to +2.
		{"x << 2", "SHRI     \t5 0 -2\nMMBINI   \t0 2 16 0\t; __shl"},
		// 2 << x: isSCint(e1) -> swap; SHLI computes sC << R[B], so the
		// immediate is the LEFT operand; flip marks the MM hook.
		// Probe [16]: SHLI 15 0 2 / MMBINI 0 2 16 1 (flip).
		{"2 << x", "SHLI     \t5 0 2\nMMBINI   \t0 2 16 1\t; __shl flip"},
		// x >> 1: isSCint(e2) -> codebini(SHRI) normal form.
		// Probe [15]: SHRI 14 0 1 / MMBINI 0 1 17 0.
		{"x >> 1", "SHRI     \t5 0 1\nMMBINI   \t0 1 17 0\t; __shr"},

		// --- concatenation: operands fixed to registers, chain merges ----
		// Probe [17]: MOVE/MOVE/CONCAT A 2.
		{"x .. s", "MOVE     \t5 0\nMOVE     \t6 1\nCONCAT   \t5 2"},
		// Right associativity: the inner concat (CONCAT 6 2) merges into the
		// outer one when the previous instruction is CONCAT (codeconcat):
		// A := e1, B := n+1. Probe [18] shows the merged shape.
		{"x .. s .. t", "MOVE     \t5 0\nMOVE     \t6 1\nMOVE     \t7 2\nCONCAT   \t5 3"},

		// --- unary operators (luaK_prefix) ------------------------------
		// Probe [19]-[22]: LEN/UNM/BNOT/NOT with the operand register.
		{"#x", "LEN      \t5 0"},
		{"-x", "UNM      \t5 0"},
		{"~x", "BNOT     \t5 0"},
		{"not x", "NOT      \t5 0"},
		// codenot folds constants: not nil -> true, not 1 -> false.
		{"not nil", "LOADTRUE \t5"},
		{"not 1", "LOADFALSE\t5"},

		// --- short-circuit and/or (goiftrue/goiffalse + TESTSET) --------
		// Probe [23]: TESTSET A 0 0 / JMP 1 / MOVE A 1 — the value lands in
		// the result register via TESTSET's A patch; the JMP skips the
		// materialization when the left operand is falsy.
		{"x and s", "TESTSET  \t5 0 0\nJMP      \t1\t; to 4\nMOVE     \t5 1"},
		// Probe [24]: `or` is TESTSET k=1 (third printed field is the k bit,
		// luac.c:592-594).
		{"s or x", "TESTSET  \t5 1 1\nJMP      \t1\t; to 4\nMOVE     \t5 0"},
		// not (x and s): codenot's removevalues demotes the TESTSET to TEST
		// (no value needed), then exp2reg materializes the boolean via
		// LFALSESKIP/LOADTRUE. Probe [46]: TEST 0 0 / JMP 3 / NOT A 1 /
		// JMP 2 / LFALSESKIP / LOADTRUE.
		{"not (x and s)", "TEST     \t0 0\nJMP      \t3\t; to 6\nNOT      \t5 1\nJMP      \t2\t; to 7\nLFALSESKIP\t5\nLOADTRUE \t5"},

		// --- comparisons: immediate / K / register + value materialization
		// Probe [25]-[32]: comparison jumps (k=1: jump when the comparison
		// holds) plus LFALSESKIP/LOADTRUE value materialization; EQI prints
		// "A sB k" (luac.c immediate-comparison format).
		{"x == 1", "EQI      \t0 1 1\nJMP      \t1\t; to 4\nLFALSESKIP\t5\nLOADTRUE \t5"},
		{"1 == x", "EQI      \t0 1 1\nJMP      \t1\t; to 4\nLFALSESKIP\t5\nLOADTRUE \t5"}, // codeeq swaps
		{"x == s", "EQ       \t0 1 1\nJMP      \t1\t; to 4\nLFALSESKIP\t5\nLOADTRUE \t5"},
		{"x ~= 1", "EQI      \t0 1 0\nJMP      \t1\t; to 4\nLFALSESKIP\t5\nLOADTRUE \t5"}, // k=0 for ~=
		{"x == 1.5", "EQK      \t0 0 1\t; 1.5\nJMP      \t1\t; to 4\nLFALSESKIP\t5\nLOADTRUE \t5"},
		{"x < 1", "LTI      \t0 1 1\nJMP      \t1\t; to 4\nLFALSESKIP\t5\nLOADTRUE \t5"},
		{"1 < x", "GTI      \t0 1 1\nJMP      \t1\t; to 4\nLFALSESKIP\t5\nLOADTRUE \t5"}, // codeorder flips to >
		{"x > 1", "GTI      \t0 1 1\nJMP      \t1\t; to 4\nLFALSESKIP\t5\nLOADTRUE \t5"}, // posfix swaps to <
		{"x >= 1", "GEI      \t0 1 1\nJMP      \t1\t; to 4\nLFALSESKIP\t5\nLOADTRUE \t5"},
		{"x < s", "LT       \t0 1 1\nJMP      \t1\t; to 4\nLFALSESKIP\t5\nLOADTRUE \t5"},

		// --- indexing: GETFIELD / GETI / GETTABLE (luaK_indexed) ---------
		// Probe [37]-[40]. The long key exceeds LUAI_MAXSHORTLEN, so it is
		// not a KSTR: the key loads into a register and GETTABLE follows.
		{"t.x", "GETFIELD \t5 2 0\t; \"x\""},
		{"t[1]", "GETI     \t5 2 1"},
		{"t[s]", "GETTABLE \t5 2 1"},
		{"t[" + `"` + longStr + `"` + "]", "LOADK    \t5 0\t; \"" + longStr + "\"\nGETTABLE \t5 2 5"},

		// --- calls (funcargs): CALL forms and multi-ret nesting ----------
		// Probe [41]-[43]: callee MOVE + CALL with "N in 1 out".
		{"f()", "MOVE     \t5 3\nCALL     \t5 1 2\t; 0 in 1 out"},
		{"f(1)", "MOVE     \t5 3\nLOADI    \t6 1\nCALL     \t5 2 2\t; 1 in 1 out"},
		{"f(1, 2)", "MOVE     \t5 3\nLOADI    \t6 1\nLOADI    \t7 2\nCALL     \t5 3 2\t; 2 in 1 out"},
		// f(g()): the inner call stays open (B=0, "all in") because the
		// outer last argument is multi-ret (setmultret rewrites C to 0).
		{"f(f())", "MOVE     \t5 3\nMOVE     \t6 3\nCALL     \t6 1 0\t; 0 in all out\nCALL     \t5 0 2\t; all in 1 out"},
		// Probe [44]: method call = SELF (key as RK) + args + CALL.
		{"o:m(1)", "SELF     \t5 4 0k\t; \"m\"\nLOADI    \t7 1\nCALL     \t5 3 2\t; 2 in 1 out"},

		// --- table constructors (constructor/recfield/listfield) --------
		// Probe [47]-[49]: NEWTABLE sizes rewritten by settablesize (rb =
		// ceil(log2(hsize))+1 for hash entries, rc = array size low bits)
		// with the EXTRAARG placeholder always present.
		{"{}", "NEWTABLE \t5 0 0\t; 0\nEXTRAARG \t0"},
		{"{x=1}", "NEWTABLE \t5 1 0\t; 0\nEXTRAARG \t0\nSETFIELD \t5 0 1k\t; \"x\" 1"},
		{"{[1]=2}", "NEWTABLE \t5 1 0\t; 0\nEXTRAARG \t0\nSETI     \t5 1 0k\t; 2"},
		{"{1,2,3}", "NEWTABLE \t5 0 3\t; 3\nEXTRAARG \t0\nLOADI    \t6 1\nLOADI    \t7 2\nLOADI    \t8 3\nSETLIST  \t5 3 0"},
		// multi-ret last list item: SETLIST opens (tostore=0) and the
		// element count is not incremented (lastlistfield na--).
		{"{f()}", "NEWTABLE \t5 0 0\t; 0\nEXTRAARG \t0\nMOVE     \t6 3\nCALL     \t6 1 0\t; 0 in all out\nSETLIST  \t5 0 0"},
		// mixed record + list: hash size 1 (rb=1), array size 1 (rc=1).
		{"{x=1, 2}", "NEWTABLE \t5 1 1\t; 1\nEXTRAARG \t0\nSETFIELD \t5 0 1k\t; \"x\" 1\nLOADI    \t6 2\nSETLIST  \t5 1 0"},

		// --- constant folding (constfolding + luaO_rawarith) ------------
		// Probe [33]-[36]: int+int folds to LOADI; float results fold to
		// LOADF when non-zero and non-NaN.
		{"1 + 2", "LOADI    \t5 3"},
		{"2.5 + 2.5", "LOADF    \t5 5"},
		{"1 + 0.0", "LOADF    \t5 1"},
		{"2 ^ 10", "LOADF    \t5 1024"}, // POW always folds to float
		// 0.0 + 0.0: the float result is 0.0, which constfolding refuses to
		// fold ("to avoid problems with -0.0", lcode.c) — the operation is
		// emitted: codecommutative swaps (both constants) and flips, then
		// codearith takes the K form.
		{"0.0 + 0.0", "LOADF    \t5 0\nADDK     \t5 5 0\t; 0.0\nMMBINK   \t5 0 6 1\t; __add 0.0 flip"},
		// unary folding: -1 -> UNM over VKINT 0 fake operand -> LOADI -1;
		// ~1 -> BNOT -> LOADI -2.
		{"-1", "LOADI    \t5 -1"},
		{"~1", "LOADI    \t5 -2"},
		// precedence: the AST nests 1 + (2 * 3); the inner mul folds first,
		// then the add folds — one LOADI.
		{"1 + 2 * 3", "LOADI    \t5 7"},
		// folding interacts with locals: x + (1 * 2) — the mul folds to 2,
		// the add cannot fold (x is a local) and takes the immediate form.
		{"x + 1 * 2", "ADDI     \t5 0 2\nMMBINI   \t0 2 6 0\t; __add"},
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			_, p := compileExprHarness(t, tc.src, false, false)
			if got := instructionLines(p); got != tc.want {
				t.Errorf("instruction selection mismatch:\n--- got ---\n%s\n--- want ---\n%s", got, tc.want)
			}
		})
	}
}

func TestExprCodegenGlobalName(t *testing.T) {
	// A name that is neither local nor upvalue resolves through the
	// environment: _ENV[name] (official singlevar, lparser.c:467-478).
	// With the main-chunk-style _ENV upvalue installed, indexed() takes the
	// VINDEXUP form (short-string key) and dischargevars emits GETTABUP.
	_, p := compileExprHarness(t, "g", false, true)
	want := "GETTABUP \t5 0 0\t; _ENV \"g\""
	if got := instructionLines(p); got != want {
		t.Errorf("global name mismatch:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

func TestExprCodegenVararg(t *testing.T) {
	// '...' inside a vararg function: VARARG fixed to one result by
	// setoneret (C=2), relocated to the result register.
	_, p := compileExprHarness(t, "...", true, false)
	want := "VARARG   \t5 2\t; 1 out"
	if got := instructionLines(p); got != want {
		t.Errorf("vararg mismatch:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
	// f(...): the vararg argument keeps the call open (setmultret rewrites
	// VARARG C to 0 and CALL B to 0 — "all in").
	_, p = compileExprHarness(t, "f(...)", true, false)
	want = "MOVE     \t5 3\nVARARG   \t6 0\t; all out\nCALL     \t5 0 2\t; all in 1 out"
	if got := instructionLines(p); got != want {
		t.Errorf("vararg call mismatch:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

func TestExprCodegenFuncExpr(t *testing.T) {
	// An anonymous function expression compiles to a CLOSURE in the
	// enclosing function (official simpleexp TK_FUNCTION -> body ->
	// codeclosure, lparser.c:722-726): the CMP-006 boundary is gone. The
	// harness pre-creates five locals (ridx 0-4), so the closure lands at
	// register 5; the child is the empty body — a lone final RETURN0
	// (not vararg, no captures: luaK_finish leaves it alone).
	c, p := compileExprHarnessRaw(t, "function() end")
	if c.err != nil {
		t.Fatalf("compile: %v", c.err)
	}
	if len(p.P) != 1 {
		t.Fatalf("child protos = %d; want 1", len(p.P))
	}
	// instructionLines covers the full recursive listing, so the child's
	// final RETURN0 follows the CLOSURE line.
	want := "CLOSURE  \t5 0\t; <t.lua:1,1>\nRETURN0  \t"
	if got := instructionLines(p); got != want {
		t.Errorf("closure mismatch:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

// TestCompileVarargGate exercises the defensive backstop in compileVararg:
// the parser rejects '...' outside a vararg function first, but codegen may
// be driven on any FuncState and must report the official error at the same
// point (mirror of the official check_condition).
func TestCompileVarargGate(t *testing.T) {
	c, fs, _ := newTestFunc(t, 1)
	var out ExpDesc
	c.compileVararg(fs, &out)
	if c.err == nil || !strings.Contains(c.err.Error(), "outside a vararg function") {
		t.Errorf("vararg gate error = %v; want 'cannot use ... outside a vararg function'", c.err)
	}
}

// compileExprHarnessRaw runs the harness without the fatal error/result
// checks, for boundary tests that expect a latched error.
func compileExprHarnessRaw(t *testing.T, src string) (*Compiler, *bytecode.Proto) {
	t.Helper()
	block, err := parser.Parse(lexer.NewString("local _q = " + src))
	if err != nil {
		t.Fatalf("parse %q: %v", src, err)
	}
	la, ok := block.Stats[0].(*ast.LocalAssignStmt)
	if !ok || len(la.Values) != 1 {
		t.Fatalf("expected one local-assign value in %q", src)
	}
	c, fs, p := newTestFunc(t, 1)
	for _, name := range []string{"x", "s", "t", "f", "o"} {
		c.newLocalVar(name)
	}
	c.adjustLocalVars(5)
	fs.freereg = fs.nvarStack()
	c.line = 1
	var out ExpDesc
	c.compileExpr(fs, la.Values[0], &out)
	c.exp2nextReg(fs, &out)
	return c, p
}

// ---------------------------------------------------------------------------
// Coverage extension cases (CMP-004 acceptance: Compiler/VM >= 90%)
// ---------------------------------------------------------------------------
//
// Each case below targets a specific official branch that the main golden
// table does not reach; the derivation comment cites the branch. All goldens
// were derived from the official sources before running (same discipline as
// TestExprCodegenGolden). JMP targets: fixjump stores sJ = dest-(pc+1) and
// luac prints "to sJ+pc+2" = dest+1 (1-based).

func TestExprCodegenCoverageCases(t *testing.T) {
	cases := []struct{ src, want string }{
		// constant folding across the rawarith op set (lobject.c:55-87:
		// intArith / numArith via constfolding).
		{"6 - 8", "LOADI    \t5 -2"},
		{"3 * 4", "LOADI    \t5 12"},
		{"6 // 3", "LOADI    \t5 2"},
		{"7 % 3", "LOADI    \t5 1"},
		{"6 & 3", "LOADI    \t5 2"},
		{"6 | 3", "LOADI    \t5 7"},
		{"6 ~ 3", "LOADI    \t5 5"},
		{"1 << 3", "LOADI    \t5 8"},
		{"8 >> 2", "LOADI    \t5 2"},
		// DIV/POW always fold to float; integral floats load via LOADF
		// (luaK_float), non-integral ones fall back to the pool.
		{"6 / 3", "LOADF    \t5 2"},
		{"7.0 // 2.0", "LOADF    \t5 3"}, // numArith IDIV = float floor
		{"7.0 % 2.0", "LOADF    \t5 1"},  // numArith MOD (luai_nummod)
		{"7 / 2", "LOADK    \t5 0\t; 3.5"},
		// validop rejections (lcode.c): a zero divisor cannot fold, and
		// bitwise ops need integer-convertible operands — the K form is
		// emitted with the real constant instead.
		{"1 // 0", "LOADI    \t5 1\nIDIVK    \t5 5 0\t; 0\nMMBINK   \t5 0 12 0\t; __idiv 0"},
		{"1 / 0", "LOADI    \t5 1\nDIVK     \t5 5 0\t; 0\nMMBINK   \t5 0 11 0\t; __div 0"},
		// 2.5 & 1: intK(1) takes pool 0 first, then the float operand's
		// numberK takes pool 1 (the operand is fixed before the K operand
		// in finishbinexpval's exp2anyreg(e1)).
		{"2.5 & 1", "LOADK    \t5 1\t; 2.5\nBANDK    \t5 5 0\t; 1\nMMBINK   \t5 0 13 0\t; __band 1"},
		// integral float in the K form: numberK builds the alternative key
		// (official luaH_newkey dedup, constpool.go) and stores Float(2.0);
		// the comment renders "2.0" (PrintConstant's all-digits+".0" rule,
		// luac.c:311-313).
		{"x + 2.0", "ADDK     \t5 0 0\t; 2.0\nMMBINK   \t0 0 6 0\t; __add 2.0"},
		// large literals exceed sBx: loadInt/loadFloat fall back to the
		// constant pool (official luaK_int/luaK_float, lcode.c:673-691).
		{"1000000", "LOADK    \t5 0\t; 1000000"},
		{"1e300", "LOADK    \t5 0\t; 1e+300"},
		// EQK with the singleton constants: exp2K's boolT/boolF/nilK
		// branches (lcode.c:1002-1006); each case's pool starts empty, so
		// the singleton lands at index 0.
		{"x == true", "EQK      \t0 0 1\t; true\nJMP      \t1\t; to 4\nLFALSESKIP\t5\nLOADTRUE \t5"},
		{"x == nil", "EQK      \t0 0 1\t; nil\nJMP      \t1\t; to 4\nLFALSESKIP\t5\nLOADTRUE \t5"},
		{"x == false", "EQK      \t0 0 1\t; false\nJMP      \t1\t; to 4\nLFALSESKIP\t5\nLOADTRUE \t5"},
		// isSCnumber float branches (lcode.c:1261-1272): 2.0 converts
		// (F2Ieq) so the immediate form is used — the isfloat bit lives in
		// C, which luac does not print for immediate comparisons; 1.5 does
		// not convert, so the operand loads into a register (LT reg form).
		// JMP targets: patchlistaux routes non-TESTSET controls to dtarget
		// (lcode.c:285-300) — here p_t (LOADTRUE). Integer case: JMP at pc1,
		// LOADTRUE at pc3, sJ = 3-2 = 1 -> "to 4". Float case: the LOADK
		// shifts everything by one, JMP at pc2, LOADTRUE at pc4,
		// sJ = 4-3 = 1 -> "to 5" (same p_t, different pc).
		{"x < 2.0", "LTI      \t0 2 1\nJMP      \t1\t; to 4\nLFALSESKIP\t5\nLOADTRUE \t5"},
		{"x < 1.5", "LOADK    \t5 0\t; 1.5\nLT       \t0 5 1\nJMP      \t1\t; to 5\nLFALSESKIP\t5\nLOADTRUE \t5"},
		// two-register bitwise: codebinNoK without a constant operand.
		{"x & s", "BAND     \t5 0 1\nMMBIN    \t0 1 13\t; __band"},
		// negatecondition via codenot's VJmp case: `not (x == 1)` flips the
		// EQI k bit (lcode.c:1104-1110, 1187-1218).
		{"not (x == 1)", "EQI      \t0 1 0\nJMP      \t1\t; to 4\nLFALSESKIP\t5\nLOADTRUE \t5"},
		// negatecondition via goiftrue's VJmp case: `(x == 1) and s` — the
		// comparison jump joins the false list (no value materialization
		// for the t side), and the f-side jump goes to LFALSESKIP.
		{"(x == 1) and s", "EQI      \t0 1 0\nJMP      \t2\t; to 5\nMOVE     \t5 1\nJMP      \t2\t; to 7\nLFALSESKIP\t5\nLOADTRUE \t5"},
		// jumponcond's OP_NOT cancellation (lcode.c:1115-1128): the NOT is
		// removed and the test re-emitted inverted (TEST k=1).
		{"(not x) and s", "TEST     \t0 1\nJMP      \t2\t; to 5\nMOVE     \t5 1\nJMP      \t2\t; to 7\nLFALSESKIP\t5\nLOADTRUE \t5"},
		// three-way and/or chains: luaK_concat walks the existing patch list
		// and splices (lcode.c:182-198); both TESTSETs take A=5 (the value
		// register), the JMPs chain to the final position.
		{"x and s and t", "TESTSET  \t5 0 0\nJMP      \t3\t; to 6\nTESTSET  \t5 1 0\nJMP      \t1\t; to 6\nMOVE     \t5 2"},
		{"x or s or t", "TESTSET  \t5 0 1\nJMP      \t3\t; to 6\nTESTSET  \t5 1 1\nJMP      \t1\t; to 6\nMOVE     \t5 2"},
		// call result feeding a test: setoneret fixes the VCALL to its base
		// register; patchtestreg demotes the TESTSET to TEST because the
		// destination register equals B (lcode.c:260-276) — the falsy call
		// result stays in R5, so no boolean load is needed (need_value
		// sees the TESTSET before the demotion).
		{"f() and s", "MOVE     \t5 3\nCALL     \t5 1 2\t; 0 in 1 out\nTEST     \t5 0\nJMP      \t1\t; to 6\nMOVE     \t5 1"},
		// nil as the left operand: goiftrue's default branch discharges the
		// constant to a register first (discharge2anyReg reserves it,
		// jumpOnCond's generic path), then the same demotion applies.
		{"nil and s", "LOADNIL  \t5 0\t; 1 out\nTEST     \t5 0\nJMP      \t1\t; to 5\nMOVE     \t5 1"},
		// goiffalse's always-false branch (lcode.c:1160-1182): `nil or s`
		// needs no test at all — the result is just the right operand.
		{"nil or s", "MOVE     \t5 1"},
		// exp2val's VJmp branch (lcode.c:985-991): a comparison used as an
		// index key is materialized through exp2anyreg first, then the
		// table access takes the VINDEXED (GETTABLE) form.
		{"t[(x == 1)]", "EQI      \t0 1 1\nJMP      \t1\t; to 4\nLFALSESKIP\t5\nLOADTRUE \t5\nGETTABLE \t5 2 5"},
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			_, p := compileExprHarness(t, tc.src, false, false)
			if got := instructionLines(p); got != tc.want {
				t.Errorf("instruction selection mismatch:\n--- got ---\n%s\n--- want ---\n%s", got, tc.want)
			}
		})
	}
}

// TestExprCodegenSetlistFlush covers the LFIELDS_PER_FLUSH boundary: 51
// positional fields flush the first 50 as one SETLIST (closelistfield,
// lparser.c:882-892: tostore == 50) and the last field forms a second
// SETLIST carrying nelems=50. Values 1..50 materialize into R6..R55.
func TestExprCodegenSetlistFlush(t *testing.T) {
	var src strings.Builder
	src.WriteString("{")
	for i := 1; i <= 51; i++ {
		if i > 1 {
			src.WriteString(",")
		}
		fmt.Fprintf(&src, "%d", i)
	}
	src.WriteString("}")
	var want strings.Builder
	// settablesize: asize=51 -> rb=0, rc=51, no EXTRAARG beyond the
	// placeholder; comment = array size.
	want.WriteString("NEWTABLE \t5 0 51\t; 51\nEXTRAARG \t0\n")
	for i := 1; i <= 50; i++ {
		fmt.Fprintf(&want, "LOADI    \t%d %d\n", 5+i, i)
	}
	want.WriteString("SETLIST  \t5 50 0\nLOADI    \t6 51\nSETLIST  \t5 1 50")
	_, p := compileExprHarness(t, src.String(), false, false)
	if got := instructionLines(p); got != want.String() {
		t.Errorf("setlist flush mismatch:\n--- got ---\n%s\n--- want ---\n%s", got, want.String())
	}
}

// ---------------------------------------------------------------------------
// Constant-surface unit tests (official lcode.c:75-78, 85-108, 693-715)
// ---------------------------------------------------------------------------

// valueEqual compares two Values by kind and payload for test assertions.
func valueEqual(a, b value.Value) bool {
	if a.Kind() != b.Kind() {
		return false
	}
	switch a.Kind() {
	case value.KindNil:
		return true
	case value.KindBool:
		return a.Bool() == b.Bool()
	case value.KindInt:
		return a.Int() == b.Int()
	case value.KindFloat:
		return a.Float() == b.Float()
	case value.KindString:
		return a.Str() == b.Str()
	}
	return false
}

// TestExp2ConstSurface unit-tests the constant-surface trio that CMP-005's
// local-statement const folding consumes (official luaK_exp2const,
// lcode.c:85-108; const2val, lcode.c:75-78; const2exp, lcode.c:693-715).
// Expression codegen (CMP-004) does not reach them through the grammar —
// no RdkCtc locals exist until the statement layer folds constants — so
// they are exercised directly against the official semantics.
func TestExp2ConstSurface(t *testing.T) {
	c, _, _ := newTestFunc(t, 1)
	// An RdkCtc actvar entry: the state semantic analysis produces for a
	// const-folded local. const2Val indexes the shared actvar array
	// ABSOLUTELY (Info already holds firstlocal+i, lcode.c:75-78); with
	// firstlocal == 0 the absolute index equals the relative one.
	c.actvar = append(c.actvar, Vardesc{Kind: RdkCtc, Name: "k", K: value.Int(42)})

	t.Run("const2Val", func(t *testing.T) {
		e := ExpDesc{Kind: VConst, Info: 0}
		if v := c.const2Val(&e); !valueEqual(v, value.Int(42)) {
			t.Errorf("const2Val = %v, want Int(42)", v.Kind())
		}
	})

	t.Run("exp2Const", func(t *testing.T) {
		cases := []struct {
			name string
			e    ExpDesc
			want value.Value
			ok   bool
		}{
			// The boolean/nil/string/VConst branches return the constant
			// directly (lcode.c:88-100).
			{"false", ExpDesc{Kind: VFalse}, value.Bool(false), true},
			{"true", ExpDesc{Kind: VTrue}, value.Bool(true), true},
			{"nil", ExpDesc{Kind: VNil}, value.Nil(), true},
			{"VKStr", ExpDesc{Kind: VKStr, SVal: "abc"}, value.Str("abc"), true},
			{"VConst", ExpDesc{Kind: VConst, Info: 0}, value.Int(42), true},
			// Numeric literals fall through to tonumeral (lcode.c:101-105).
			{"VKInt", ExpDesc{Kind: VKInt, IVal: 7}, value.Int(7), true},
			{"VKFlt", ExpDesc{Kind: VKFlt, NVal: 1.5}, value.Float(1.5), true},
			// Pending jumps disqualify the expression (lcode.c:86:
			// hasjumps -> return 0); T != F is the hasjumps test.
			{"jumps", ExpDesc{Kind: VKInt, IVal: 7, T: noJump, F: 0}, value.Value{}, false},
			// Non-constant kinds: the default branch's tonumeral fails
			// (VLocal names a register, not a numeral).
			{"VLocal", ExpDesc{Kind: VLocal}, value.Value{}, false},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				got, ok := c.exp2Const(&tc.e)
				if ok != tc.ok {
					t.Fatalf("exp2Const ok = %v, want %v", ok, tc.ok)
				}
				if ok && !valueEqual(got, tc.want) {
					t.Errorf("exp2Const = %v, want %v", got.Kind(), tc.want.Kind())
				}
			})
		}
	})

	t.Run("const2Exp", func(t *testing.T) {
		// const2exp materializes a constant value keeping its tag
		// (lcode.c:693-715): numbers keep their tag, booleans become
		// VTrue/VFalse, strings become VKStr (re-interned at use).
		cases := []struct {
			name string
			v    value.Value
			kind int
		}{
			{"int", value.Int(7), VKInt},
			{"float", value.Float(2.5), VKFlt},
			{"true", value.Bool(true), VTrue},
			{"false", value.Bool(false), VFalse},
			{"nil", value.Nil(), VNil},
			{"string", value.Str("x"), VKStr},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var e ExpDesc
				const2Exp(tc.v, &e)
				if e.Kind != tc.kind {
					t.Fatalf("const2Exp kind = %d, want %d", e.Kind, tc.kind)
				}
				switch tc.kind {
				case VKInt:
					if e.IVal != 7 {
						t.Errorf("IVal = %d, want 7", e.IVal)
					}
				case VKFlt:
					if e.NVal != 2.5 {
						t.Errorf("NVal = %v, want 2.5", e.NVal)
					}
				case VKStr:
					if e.SVal != "x" {
						t.Errorf("SVal = %q, want %q", e.SVal, "x")
					}
				}
			})
		}
	})
}

// TestExprCodegenSetlistExtraarg covers setList's EXTRAARG count split
// (official luaK_setlist, lcode.c:1540-1556; call sites closelistfield/
// lastlistfield lparser.c:882-909 pass cc.na — the count ALREADY stored —
// as nelems). 350 positional fields: the six 50-value flushes pass
// nelems 0..250 (all <= MAXARG_C, plain SETLIST), and the final
// lastlistfield flush passes nelems=300 > 255 -> the split form
// SETLIST C=300%256=44 k=1 + EXTRAARG 300/256=1. setTableSize rewrites
// the NEWTABLE to C=350%256=94 k=1 + EXTRAARG 1; the disasm comments
// render c+extraArg*256 (350 for the table, 300 for the split SETLIST).
// Values materialize into R6..R55 per group; freereg resets to base+1=6
// after every flush. Cross-checked against the official `luac -l -l`
// probe (/tmp/cmp004-probe350/p350.out): NEWTABLE 0 0 94 ; 350, flushes
// 0/50/100/150/200/250, final SETLIST 0 50 44 ; 300 + EXTRAARG 1.
func TestExprCodegenSetlistExtraarg(t *testing.T) {
	const n = 350
	var src strings.Builder
	src.WriteString("{")
	for i := 1; i <= n; i++ {
		if i > 1 {
			src.WriteString(",")
		}
		fmt.Fprintf(&src, "%d", i)
	}
	src.WriteString("}")
	var want strings.Builder
	// NEWTABLE + placeholder EXTRAARG, rewritten by setTableSize:
	// asize=350 -> extra=350/256=1, rc=350%256=94, k=1; comment 94+256=350.
	want.WriteString("NEWTABLE \t5 0 94\t; 350\nEXTRAARG \t1\n")
	// Six full 50-value groups (values 1..300): each materializes into
	// R6..R55 and flushes with a plain SETLIST (nelems 0..250 <= 255;
	// nelems is the count already stored, so the first flush is 0).
	for g := 0; g < 6; g++ {
		for i := 1; i <= 50; i++ {
			fmt.Fprintf(&want, "LOADI    \t%d %d\n", 5+i, g*50+i)
		}
		fmt.Fprintf(&want, "SETLIST  \t5 50 %d\n", g*50)
	}
	// Values 301..349: stored by closeListField of fields 302..350 into
	// R6..R54; value 350 by lastListField into R55; nelems=300 > 255 ->
	// SETLIST C=44 k=1 + EXTRAARG 1 (comment 44+256=300).
	for i := 301; i <= 349; i++ {
		fmt.Fprintf(&want, "LOADI    \t%d %d\n", 5+(i-300), i)
	}
	want.WriteString("LOADI    \t55 350\nSETLIST  \t5 50 44\t; 300\nEXTRAARG \t1")
	_, p := compileExprHarness(t, src.String(), false, false)
	got := strings.Split(instructionLines(p), "\n")
	wantLines := strings.Split(want.String(), "\n")
	if len(got) != len(wantLines) {
		t.Fatalf("instruction count = %d, want %d", len(got), len(wantLines))
	}
	for i := range got {
		if got[i] != wantLines[i] {
			t.Errorf("line %d:\n--- got ---\n%s\n--- want ---\n%s", i+1, got[i], wantLines[i])
			break
		}
	}
}
