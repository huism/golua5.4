package compiler

// CMP-007 — goto/label code generation (official gotostat/labelstat,
// lparser.c:1417-1437/1459-1467).
//
// Golden discipline: every expected sequence below was derived by hand
// from the official Lua 5.4.9 sources (gotostat, labelstat, createlabel
// lparser.c:609-624, solvegoto lparser.c:527-541, block_follow
// lparser.c:788-796) and verified against the official `luac -l -l`
// listings (fixed 5.4.9 build, probe 2026-12-14). The byte-exact
// differential gate against official luac lives in
// tests/differential/compiler_diff_test.go.

import (
	"strings"
	"testing"

	"github.com/huism/golua54/internal/ast"
	"github.com/huism/golua54/internal/bytecode"
)

func TestGotoLabelCodegenGolden(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{
			// u1: forward jump to an adjacent label. The JMP is emitted
			// unpatched (noJump) and createlabel resolves it to the slot
			// right after the label. Official listing: 3 instructions,
			// "JMP 0 ; to 3".
			name: "forward adjacent",
			src:  "goto skip\n::skip::\n",
			want: "VARARGPREP\t0\n" +
				"JMP      \t0\t; to 3\n" +
				"RETURN   \t0 1 1\t; 0 out",
		},
		{
			// g01: backward loop. gotostat patches the JMP to the label
			// pc immediately; no CLOSE (the loop keeps i live at the same
			// level). "LTI 0 4 0" skips the exit JMP when i < 4 holds,
			// falling into the back jump; the false path exits past the
			// loop body.
			name: "backward loop",
			src:  "local i = 0\n::top::\ni = i + 1\nif i < 4 then goto top end\nprint(i)\n",
			want: "VARARGPREP\t0\n" +
				"LOADI    \t0 0\n" +
				"ADDI     \t0 0 1\n" +
				"MMBINI   \t0 1 6 0\t; __add\n" +
				"LTI      \t0 4 0\n" +
				"JMP      \t1\t; to 8\n" +
				"JMP      \t-5\t; to 3\n" +
				"GETTABUP \t1 0 0\t; _ENV \"print\"\n" +
				"MOVE     \t2 0\n" +
				"CALL     \t1 2 1\t; 1 in 0 out\n" +
				"RETURN   \t1 1 1\t; 0 out",
		},
		{
			// u3: backward jump leaving local x's scope. gotostat:
			// nvarstack (2) > lblevel (reglevel of the label's nactvar=1,
			// i.e. 1) -> CLOSE 1 emitted BEFORE the back JMP. The label
			// was recorded at nactvar=1 (x not yet declared), so jumping
			// back to it re-declares x each iteration.
			name: "backward close",
			src:  "local n = 0\n::L::\nlocal x = 1\nn = n + 1\nif n < 3 then goto L end\n",
			want: "VARARGPREP\t0\n" +
				"LOADI    \t0 0\n" +
				"LOADI    \t1 1\n" +
				"ADDI     \t0 0 1\n" +
				"MMBINI   \t0 1 6 0\t; __add\n" +
				"LTI      \t0 3 0\n" +
				"JMP      \t2\t; to 10\n" +
				"CLOSE    \t1\n" +
				"JMP      \t-7\t; to 3\n" +
				"RETURN   \t2 1 1\t; 0 out",
		},
		{
			// u4: last label. ::L:: is the do-block's last statement
			// (block_follow sees `end`) so createlabel records
			// nactvar = block entry ("assume that locals are already out
			// of scope", lparser.c:617-619): the forward goto over local
			// x passes the solvegoto guard. The block end emits nothing
			// (x is not an upvalue — no CLOSE).
			name: "last label over local",
			src:  "do\nlocal x = 1\ngoto L\n::L::\nend\n",
			want: "VARARGPREP\t0\n" +
				"LOADI    \t0 1\n" +
				"JMP      \t0\t; to 4\n" +
				"RETURN   \t0 1 1\t; 0 out",
		},
		{
			// u5: two pending gotos resolve to one label (both patched by
			// the single createlabel).
			name: "multi goto",
			src:  "goto L\nprint(1)\ngoto L\n::L::\nprint(2)\n",
			want: "VARARGPREP\t0\n" +
				"JMP      \t4\t; to 7\n" +
				"GETTABUP \t0 0 0\t; _ENV \"print\"\n" +
				"LOADI    \t1 1\n" +
				"CALL     \t0 2 1\t; 1 in 0 out\n" +
				"JMP      \t0\t; to 7\n" +
				"GETTABUP \t0 0 0\t; _ENV \"print\"\n" +
				"LOADI    \t1 2\n" +
				"CALL     \t0 2 1\t; 1 in 0 out\n" +
				"RETURN   \t0 1 1\t; 0 out",
		},
	}
	for _, cs := range cases {
		t.Run(cs.name, func(t *testing.T) {
			p, err := compileMainSource(t, cs.src)
			if err != nil {
				t.Fatalf("CompileMain(%q): %v", cs.src, err)
			}
			if got := instructionLines(p); got != cs.want {
				t.Errorf("listing mismatch for %s (%q):\n--- got ---\n%s\n--- want ---\n%s",
					cs.name, cs.src, got, cs.want)
			}
		})
	}
}

// TestGotoLabelMechanics pins the statement-level branches directly: the
// checkrepeated backstop, forward pending resolution, backward immediate
// patching, and the backward CLOSE. The full front end covers the same
// paths through the goldens above; these tests keep each branch
// individually observable.
func TestGotoLabelMechanics(t *testing.T) {
	t.Run("duplicate label backstop", func(t *testing.T) {
		c, fs, _ := newTestFunc(t, 0)
		c.labelStat(fs, &ast.LabelStmt{Pos: ast.Pos{Line: 1}, Name: "x"})
		if c.err != nil {
			t.Fatalf("first labelStat: err = %v; want nil", c.err)
		}
		c.labelStat(fs, &ast.LabelStmt{Pos: ast.Pos{Line: 2}, Name: "x"})
		// checkrepeated mirror (lparser.c:1450-1457): the semantic
		// analysis normally reports the duplicate first (ADR-0011);
		// the compiler keeps the official wording as a backstop.
		if c.err == nil || !strings.Contains(c.err.Error(),
			"label 'x' already defined on line 1") {
			t.Errorf("err = %v; want the checkrepeated backstop error", c.err)
		}
	})
	t.Run("forward goto resolves at the label", func(t *testing.T) {
		c, fs, _ := newTestFunc(t, 0)
		c.gotoStat(fs, &ast.GotoStmt{Pos: ast.Pos{Line: 1}, Name: "L"})
		if len(c.gts) != 1 {
			t.Fatalf("pending gotos = %d; want 1", len(c.gts))
		}
		if op := fs.f.Code[0].Opcode(); op != bytecode.OpJmp {
			t.Errorf("Code[0] = %s; want JMP", fmtWord(fs.f.Code[0]))
		}
		c.labelStat(fs, &ast.LabelStmt{Pos: ast.Pos{Line: 2}, Name: "L"})
		if c.err != nil {
			t.Fatalf("labelStat: err = %v; want nil", c.err)
		}
		if len(c.gts) != 0 {
			t.Errorf("pending gotos not resolved: %d; want 0", len(c.gts))
		}
		// createlabel records the label at the pc after the JMP; the
		// pending entry's jump is patched to it (solvegoto).
		if got := fs.getJump(0); got != 1 {
			t.Errorf("jump target = %d; want 1 (label pc)", got)
		}
	})
	// A backward JMP emitted AT the label's own pc would patch to
	// sJ = -1 — which IS the noJump sentinel, the same collision the
	// official fixjump arithmetic produces (lcode.c:168-180; the VM reads
	// the raw sJ and still loops, but getJump cannot distinguish the
	// patched word from the list tail). The inert LOADNIL fillers keep
	// the label and the jump at distinct pcs so the patch is observable.
	t.Run("backward goto patches immediately", func(t *testing.T) {
		c, fs, _ := newTestFunc(t, 0)
		c.codeABC(fs, bytecode.OpLoadnil, 0, 0, 0) // filler at pc 0
		c.labelStat(fs, &ast.LabelStmt{Pos: ast.Pos{Line: 1}, Name: "L"})
		c.codeABC(fs, bytecode.OpLoadnil, 0, 0, 0) // filler between label and goto
		c.gotoStat(fs, &ast.GotoStmt{Pos: ast.Pos{Line: 2}, Name: "L"})
		if c.err != nil {
			t.Fatalf("gotoStat: err = %v; want nil", c.err)
		}
		if len(c.gts) != 0 {
			t.Errorf("pending gotos = %d; want 0 (backward patched here)", len(c.gts))
		}
		// No variables in scope: nvarstack (0) is not above the label
		// level (0), so no CLOSE — just the JMP at pc 2 patched to the
		// label pc 1.
		if op := fs.f.Code[2].Opcode(); op != bytecode.OpJmp {
			t.Errorf("Code[2] = %s; want JMP", fmtWord(fs.f.Code[2]))
		}
		if got := fs.getJump(2); got != 1 {
			t.Errorf("jump target = %d; want 1 (label pc)", got)
		}
	})
	t.Run("backward goto leaving a local emits CLOSE", func(t *testing.T) {
		c, fs, _ := newTestFunc(t, 0)
		c.codeABC(fs, bytecode.OpLoadnil, 0, 0, 0) // filler at pc 0
		c.labelStat(fs, &ast.LabelStmt{Pos: ast.Pos{Line: 1}, Name: "L"})
		c.newLocalVar("x") // actvar entry, no scope yet
		c.adjustLocalVars(1)
		c.gotoStat(fs, &ast.GotoStmt{Pos: ast.Pos{Line: 2}, Name: "L"})
		if c.err != nil {
			t.Fatalf("gotoStat: err = %v; want nil", c.err)
		}
		// gotostat: nvarstack (1) > lblevel (reglevel of the label's
		// nactvar=0 -> 0) -> CLOSE at the label's level before the back
		// jump (the official emits OP_CLOSE then luaK_jump). The CLOSE
		// itself separates the label pc from the JMP pc, so the patch is
		// observable: CLOSE at pc 1, JMP at pc 2 -> label pc 1.
		if op := fs.f.Code[1].Opcode(); op != bytecode.OpClose {
			t.Fatalf("Code[1] = %s; want CLOSE", fmtWord(fs.f.Code[1]))
		}
		if a := fs.f.Code[1].A(); a != 0 {
			t.Errorf("CLOSE A = %d; want 0 (lblevel)", a)
		}
		if op := fs.f.Code[2].Opcode(); op != bytecode.OpJmp {
			t.Errorf("Code[2] = %s; want JMP", fmtWord(fs.f.Code[2]))
		}
		if got := fs.getJump(2); got != 1 {
			t.Errorf("jump target = %d; want 1 (label pc)", got)
		}
	})
	t.Run("jumpscope backstop halts the solve scan", func(t *testing.T) {
		c, fs, _ := newTestFunc(t, 0)
		var blInner BlockCnt
		fs.enterBlock(&blInner, false) // nested "do" block
		c.newLocalVar("x")
		c.adjustLocalVars(1) // x in scope: nactvar = 1
		c.gotoStat(fs, &ast.GotoStmt{Pos: ast.Pos{Line: 1}, Name: "L"})
		c.leaveBlock() // nested end: moveGotosOut drops the goto to level 0,
		// actvar truncates back — the slot below is reused
		c.newLocalVar("y")
		c.adjustLocalVars(1) // y takes slot 0: nactvar = 1
		c.labelStat(fs, &ast.LabelStmt{Pos: ast.Pos{Line: 2}, Name: "L"})
		// Label L's nactvar (1, y active) exceeds the goto's moved-out
		// level (0) — the official jumpscopeerror fires (lparser.c:511-
		// 518, "do local x; goto L end / local y / ::L::"). Before
		// CONF-001's sentinel check, solveGoto's fail-then-return left the
		// entry in the list and solveGotos retried the same index forever,
		// hanging the compiler; the scan must stop where the official
		// raises (l_noret).
		if c.err == nil || !strings.Contains(c.err.Error(),
			"<goto L> at line 1 jumps into the scope of local 'y'") {
			t.Errorf("err = %v; want the jumpscope backstop error", c.err)
		}
	})
}
