package compiler

// CMP-008 — <close> code generation (official checktoclose + localstat
// toclose bookkeeping, lparser.c:1719-1767; marktobeclosed lparser.c:
// 422-428; leaveblock CLOSE lparser.c:684-686; retstat tail-call
// suppression lparser.c:1826; OP_TBC execution: VM-008).
//
// Golden discipline: every expected sequence below was derived by hand
// from the official Lua 5.4.9 sources and verified against the official
// `luac -l -l` listings (fixed 5.4.9 build, probe /tmp/cmp008,
// 2026-12-14 — c01-c20). The byte-exact differential gate against
// official luac lives in tests/differential/compiler_diff_test.go.
//
// The key derivations:
//   - checktoclose emits OP_TBC at regLevel(toclose): the topmost
//     non-RdkCtc variable below the tbc variable plus one — exactly the
//     tbc variable's own register (local registers are contiguous;
//     const-folded variables occupy none). c01: TBC 0; c05/c15/c17:
//     TBC 1 (b is the second variable).
//   - marktobeclosed sets needclose, so luaK_finish (lcode.c:1847-1885)
//     puts k=1 on EVERY return of the function and promotes RETURN0/1 —
//     c03's function shows both returns with k; the main chunk's final
//     return carries k=1 too (c01/c05/... "1k").
//   - the block-exit CLOSE comes from leaveblock's existing upval path
//     (bl.Upval set by marktobeclosed): c02 "CLOSE 0" at the do-block's
//     entry register level (regLevel of the block's entry nactvar).
//   - retstat's tail-call promotion is suppressed inside a <close>
//     scope (lparser.c:1826 !fs->bl->insidetbc): c04 keeps CALL + a k=1
//     RETURN instead of TAILCALL.
//   - a <close> variable blocks the CTC fold only as a LAST variable
//     (the fold needs RdkConst); a non-final <const> keeps its register
//     (c17: a <const> unfolded before b <close>), while a trailing
//     <const> still folds with <close> earlier in the list (c15: c is
//     const-folded and inlined at its use site, LOADI 5 3).

import (
	"strings"
	"testing"

	"github.com/huism/golua54/internal/ast"
	"github.com/huism/golua54/internal/bytecode"
)

// protoInstructionLines extracts the instruction lines of proto p itself.
// instructionLines (expr_test.go) scans the FULL dump, which includes the
// nested sub-proto sections (printFunction: header, code, debug, children —
// disasm.go:89-96); the root proto's code section always ends at its
// "constants (n) for ..." debug line, so cutting there isolates it.
func protoInstructionLines(p *bytecode.Proto) string {
	var b strings.Builder
	for _, line := range strings.Split(bytecode.DisassembleString(p), "\n") {
		if strings.HasPrefix(line, "constants (") {
			break
		}
		if m := instructionLineRe.FindStringSubmatch(line); m != nil {
			if b.Len() > 0 {
				b.WriteString("\n")
			}
			b.WriteString(m[1])
		}
	}
	return b.String()
}

func TestCloseCodegenGolden(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{
			// c01: local x <close> = 1 — LOADI, TBC 0, then the final
			// return with k=1 (needclose). Official listing (main):
			// VARARGPREP / LOADI 0 1 / TBC 0 / RETURN 1 1 1k.
			name: "close init",
			src:  "local x <close> = 1\n",
			want: "VARARGPREP\t0\n" +
				"LOADI    \t0 1\n" +
				"TBC      \t0\n" +
				"RETURN   \t1 1 1k\t; 0 out",
		},
		{
			// c02: do-block — the block exit emits CLOSE 0 (leaveblock:
			// !hasclose && previous && bl->upval, stklevel = regLevel of
			// the block's entry nactvar = 0), then the main return with
			// k=1 and A=0 (x is out of scope at closeFunc).
			name: "close block exit",
			src:  "do local x <close> = 1 end\n",
			want: "VARARGPREP\t0\n" +
				"LOADI    \t0 1\n" +
				"TBC      \t0\n" +
				"CLOSE    \t0\n" +
				"RETURN   \t0 1 1k\t; 0 out",
		},
		{
			// c05: mid-list <close> — toclose = nactvar + nvars = 0 + 1 =
			// 1; regLevel(1) = a.ridx + 1 = 1. TBC 1.
			name: "close mid list",
			src:  "local a, b <close> = 1, 2\n",
			want: "VARARGPREP\t0\n" +
				"LOADI    \t0 1\n" +
				"LOADI    \t1 2\n" +
				"TBC      \t1\n" +
				"RETURN   \t2 1 1k\t; 0 out",
		},
		{
			// c06: no initializer — adjust_assign fills the variable with
			// LOADNIL (B=0: one register), then TBC 0. The official marks
			// nil to-be-closed; the runtime's newtbcupval skips false/nil
			// values (VM-008).
			name: "close no init",
			src:  "local x <close>\n",
			want: "VARARGPREP\t0\n" +
				"LOADNIL  \t0 0\t; 1 out\n" +
				"TBC      \t0\n" +
				"RETURN   \t1 1 1k\t; 0 out",
		},
		{
			// c08: <close> after a folded <const> — the const folds (no
			// register, no debug info), so x's value is the inlined
			// constant LOADI 0 1 and TBC 0.
			name: "close after const",
			src:  "local c <const> = 1\nlocal x <close> = c\n",
			want: "VARARGPREP\t0\n" +
				"LOADI    \t0 1\n" +
				"TBC      \t0\n" +
				"RETURN   \t1 1 1k\t; 0 out",
		},
		{
			// c17: <const> BEFORE <close> in one list — the fold only
			// applies to a trailing <const> last variable, so a keeps its
			// register (R0) and b <close> lands on R1: TBC 1.
			name: "close const before",
			src:  "local a <const>, b <close> = 1, 2\n",
			want: "VARARGPREP\t0\n" +
				"LOADI    \t0 1\n" +
				"LOADI    \t1 2\n" +
				"TBC      \t1\n" +
				"RETURN   \t2 1 1k\t; 0 out",
		},
		{
			// c09: nested blocks — the inner block (plain local y, no
			// upvalue) emits no CLOSE; the outer block emits CLOSE 0 at
			// its exit (bl.Upval from marktobeclosed). The inner LOADI
			// sits between TBC and CLOSE.
			name: "close nested blocks",
			src: "do\n" +
				"  local x <close> = 1\n" +
				"  do local y = 2 end\n" +
				"end\n",
			want: "VARARGPREP\t0\n" +
				"LOADI    \t0 1\n" +
				"TBC      \t0\n" +
				"LOADI    \t1 2\n" +
				"CLOSE    \t0\n" +
				"RETURN   \t0 1 1k\t; 0 out",
		},
		{
			// c14: two <close> variables in one block (separate localstat
			// statements — the duplicate check is per declaration list):
			// TBC 0 and TBC 1, one CLOSE 0 at the block exit.
			name: "close two in block",
			src: "do\n" +
				"  local x <close> = 1\n" +
				"  local y <close> = 2\n" +
				"end\n",
			want: "VARARGPREP\t0\n" +
				"LOADI    \t0 1\n" +
				"TBC      \t0\n" +
				"LOADI    \t1 2\n" +
				"TBC      \t1\n" +
				"CLOSE    \t0\n" +
				"RETURN   \t0 1 1k\t; 0 out",
		},
		{
			// c15: mixed list a, b <close>, c <const> — the trailing
			// <const> still folds (c has no register; its use inlines
			// LOADI 5 3), TBC 1 for b.
			name: "close mixed list with folded const",
			src:  "local a, b <close>, c <const> = 1, 2, 3\nprint(a, b, c)\n",
			want: "VARARGPREP\t0\n" +
				"LOADI    \t0 1\n" +
				"LOADI    \t1 2\n" +
				"TBC      \t1\n" +
				"GETTABUP \t2 0 0\t; _ENV \"print\"\n" +
				"MOVE     \t3 0\n" +
				"MOVE     \t4 1\n" +
				"LOADI    \t5 3\n" +
				"CALL     \t2 4 1\t; 3 in 0 out\n" +
				"RETURN   \t2 1 1k\t; 0 out",
		},
		{
			// c19: <close> captured by a closure — TBC 0, then CLOSURE
			// (the open upvalue for x), then CLOSE 0 at the block exit:
			// the closure keeps the value through the closed upvalue
			// while the tbc entry fires __close (runtime, VM-008). The
			// CLOSURE comment is the deterministic proto identity
			// (documented %p deviation, CMP-002).
			name: "close captured by closure",
			src: "do\n" +
				"  local x <close> = 1\n" +
				"  local y = function() return x end\n" +
				"end\n",
			want: "VARARGPREP\t0\n" +
				"LOADI    \t0 1\n" +
				"TBC      \t0\n" +
				"CLOSURE  \t1 0\t; <t.lua:3,3>\n" +
				"CLOSE    \t0\n" +
				"RETURN   \t0 1 1k\t; 0 out",
		},
	}
	for _, cs := range cases {
		t.Run(cs.name, func(t *testing.T) {
			p, err := compileMainSource(t, cs.src)
			if err != nil {
				t.Fatalf("CompileMain(%q): %v", cs.src, err)
			}
			// c19's main chunk holds a sub-proto (the closure), so the
			// extraction isolates the main section.
			got := protoInstructionLines(p)
			if got != cs.want {
				t.Errorf("listing mismatch for %s (%q):\n--- got ---\n%s\n--- want ---\n%s",
					cs.name, cs.src, got, cs.want)
			}
		})
	}
}

func TestCloseFunctionGolden(t *testing.T) {
	// Function-prototype shapes: the main chunk holds only
	// VARARGPREP/CLOSURE/RETURN, so the goldens run against p.P[0].
	cases := []struct{ name, src, want string }{
		{
			// c03: return inside a <close> scope — BOTH returns carry
			// k=1 (luaK_finish sets k on every RETURN/TAILCALL when
			// needclose): the mid "return x" was RETURN1 A=0 B=2,
			// promoted to RETURN by the finish pass; the final return is
			// RETURN A=nvarStack(1) B=1.
			name: "close return k=1",
			src: "local function f()\n" +
				"  local x <close> = 1\n" +
				"  return x\n" +
				"end\n",
			want: "LOADI    \t0 1\n" +
				"TBC      \t0\n" +
				"RETURN   \t0 2 0k\t; 1 out\n" +
				"RETURN   \t1 1 0k\t; 0 out",
		},
		{
			// c04: tail-call suppression — "return g()" keeps CALL (no
			// TAILCALL promotion; retstat's !insidetbc guard) and the
			// returns carry k=1. g is moved to first=R2 (nvarStack)
			// before the call, exactly as the tail-call path does
			// (c20 probe: MOVE 1 0 / TAILCALL 1 1 0 for the same shape
			// without <close>).
			name: "close suppresses tail call",
			src: "local function f(g)\n" +
				"  local x <close> = 1\n" +
				"  return g()\n" +
				"end\n",
			want: "LOADI    \t1 1\n" +
				"TBC      \t1\n" +
				"MOVE     \t2 0\n" +
				"CALL     \t2 1 0\t; 0 in all out\n" +
				"RETURN   \t2 0 0k\t; all out\n" +
				"RETURN   \t2 1 0k\t; 0 out",
		},
		{
			// c18: "return g" (single value, g in R1) — RETURN1 A=1 B=2
			// promoted to RETURN k=1; the final return A=nvarStack(2).
			// The captured closure g is P[1] (not inspected here — CMP-006
			// owns the upvalue machinery); f's CLOSURE line carries the
			// deterministic proto identity comment like every CLOSURE
			// (documented %p deviation, CMP-002).
			name: "close single-value return",
			src: "local function f()\n" +
				"  local x <close> = 1\n" +
				"  local function g() return x end\n" +
				"  return g\n" +
				"end\n",
			want: "LOADI    \t0 1\n" +
				"TBC      \t0\n" +
				"CLOSURE  \t1 0\t; <t.lua:3,3>\n" +
				"RETURN   \t1 2 0k\t; 1 out\n" +
				"RETURN   \t2 1 0k\t; 0 out",
		},
	}
	for _, cs := range cases {
		t.Run(cs.name, func(t *testing.T) {
			p, err := compileMainSource(t, cs.src)
			if err != nil {
				t.Fatalf("CompileMain(%q): %v", cs.src, err)
			}
			if len(p.P) != 1 {
				t.Fatalf("len(P) = %d; want 1 function proto", len(p.P))
			}
			// Isolate f's own section: c18's body holds the nested
			// closure proto g, which the full dump would append.
			got := protoInstructionLines(p.P[0])
			if got != cs.want {
				t.Errorf("listing mismatch for %s (%q):\n--- got ---\n%s\n--- want ---\n%s",
					cs.name, cs.src, got, cs.want)
			}
		})
	}
}

func TestCloseGotoInteractionGolden(t *testing.T) {
	// <close> × goto/label (CMP-007 machinery × CMP-008 marking). The
	// official scope-jump rule (solvegoto lparser.c:532-533: gt->nactvar <
	// label->nactvar → jumpscopeerror) has one escape: a label that is the
	// last no-op of its block (block_follow lparser.c — TK_END/TK_EOS) gets
	// its nactvar reset to the block's entry level in createlabel
	// (lparser.c:613-616, "assume that locals are already out of scope"),
	// so a forward goto skipping the <close> declaration is legal there.
	// Verified against the official 5.4.9 (probe /tmp/cmp008 c11/c16,
	// 2026-12-14: both run exit=0; the violation form p07 —
	// "do\ngoto L\nlocal x = 1\n::L::\nprint(x)\nend" — errors
	// "<goto L> at line 2 jumps into the scope of local 'x'", pinned by
	// internal/semantic tests).
	cases := []struct{ name, src, want string }{
		{
			// c11: goto L over "local x <close> = 1", label at end of
			// chunk (last → nactvar reset → legal). The jump skips
			// LOADI+TBC and lands on the final RETURN — which still
			// carries k=1 (needclose is function-wide, luaK_finish). At
			// runtime the jump path never created the tbc entry, so the
			// return's close is a no-op (runtime Close, empty list —
			// VM-008; pinned by TestTbcCompiledGotoOverDeclaration).
			name: "goto over close at chunk end",
			src: "goto L\n" +
				"local x <close> = 1\n" +
				"::L::\n",
			want: "VARARGPREP\t0\n" +
				"JMP      \t2\t; to 5\n" +
				"LOADI    \t0 1\n" +
				"TBC      \t0\n" +
				"RETURN   \t1 1 1k\t; 0 out",
		},
		{
			// c16: goto L over "local x <close> = 1" inside a do block,
			// label before 'end' (block_follow TK_END → last → legal).
			// The label's pc is where leaveblock emits CLOSE 0, so the
			// jump path executes CLOSE (no-op: no tbc entry on that
			// path) then the k=1 RETURN. print(x) after the declaration
			// is skipped by the jump.
			name: "goto over close in block",
			src: "do\n" +
				"  goto L\n" +
				"  local x <close> = 1\n" +
				"  print(x)\n" +
				"  ::L::\n" +
				"end\n",
			want: "VARARGPREP\t0\n" +
				"JMP      \t5\t; to 8\n" +
				"LOADI    \t0 1\n" +
				"TBC      \t0\n" +
				"GETTABUP \t1 0 0\t; _ENV \"print\"\n" +
				"MOVE     \t2 0\n" +
				"CALL     \t1 2 1\t; 1 in 0 out\n" +
				"CLOSE    \t0\n" +
				"RETURN   \t0 1 1k\t; 0 out",
		},
	}
	for _, cs := range cases {
		t.Run(cs.name, func(t *testing.T) {
			p, err := compileMainSource(t, cs.src)
			if err != nil {
				t.Fatalf("CompileMain(%q): %v", cs.src, err)
			}
			got := protoInstructionLines(p)
			if got != cs.want {
				t.Errorf("listing mismatch for %s (%q):\n--- got ---\n%s\n--- want ---\n%s",
					cs.name, cs.src, got, cs.want)
			}
		})
	}
}

func TestCloseDuplicateBackstop(t *testing.T) {
	// In the full pipeline the parser reports "multiple to-be-closed
	// variables in local list" first (internal/parser/stat.go:380 via
	// p.semError, ADR-0011; pinned by internal/parser/grammar_test.go).
	// The compiler keeps the check as a defensive backstop for direct
	// compiles (official localstat lparser.c:1741-1743 — the check lives
	// in the same pass as codegen there), never a fake success. This test
	// drives localStat directly with a hand-built AST (same pattern as
	// TestLocalAndUpvalueLimits), bypassing the parser.
	c, fs, _ := newTestFunc(t, 0)
	n := &ast.LocalAssignStmt{Vars: []ast.LocalVar{
		{Name: "a", Attr: ast.AttrClose},
		{Name: "b", Attr: ast.AttrClose},
	}}
	c.localStat(fs, n)
	if c.err == nil {
		t.Fatal("localStat with two <close> vars succeeded; want the duplicate error")
	}
	want := "1: multiple to-be-closed variables in local list"
	if c.err.Error() != want {
		t.Errorf("err = %q; want %q", c.err.Error(), want)
	}
}
