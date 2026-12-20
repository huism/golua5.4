package semantic

import (
	"testing"

	"github.com/huism/golua54/internal/ast"
)

// name builds a bare-name assignment target expression.
func name(s string) ast.Expr {
	return &ast.NameExpr{Pos: ast.Pos{Line: 1, Col: 1}, Name: s}
}

// index builds an indexed target expression (t.x).
func index() ast.Expr {
	return &ast.SelectorExpr{Pos: ast.Pos{Line: 1, Col: 1}, X: name("t"), Sel: "x"}
}

// run drives a scenario and returns the first Diagnostic (or nil).
func run(t *testing.T, fn func(a *Analyzer)) *Diagnostic {
	t.Helper()
	a := NewAnalyzer(nil)
	fn(a)
	return a.Err()
}

func TestReadonlyConst(t *testing.T) {
	tests := []struct {
		name    string
		fn      func(a *Analyzer)
		wantMsg string
		wantNil bool
	}{
		{
			"const local reassign",
			func(a *Analyzer) {
				a.PushFunc(0)
				a.EnterBlock(false)
				a.DeclareLocal("x", KindConst, Pos{1, 1}, "")
				a.CheckAssignTarget(name("x"), Pos{2, 1}) // '=' on line 2
				a.LeaveBlock(Pos{3, 1})
				a.PopFunc()
			},
			"attempt to assign to const variable 'x'", false,
		},
		{
			"close local reassign",
			func(a *Analyzer) {
				a.PushFunc(0)
				a.EnterBlock(false)
				a.DeclareLocal("f", KindClose, Pos{1, 1}, "")
				a.CheckAssignTarget(name("f"), Pos{2, 1})
				a.LeaveBlock(Pos{3, 1})
				a.PopFunc()
			},
			"attempt to assign to const variable 'f'", false,
		},
		{
			// Official removevars decrements dyd->actvar.n (lparser.c:328-
			// 336), so a later declaration OVERWRITES the ended block's
			// slot (newlocal places at actvar[nactvar++], lparser.c:316).
			// golua54's append-only mirror must truncate at LeaveBlock the
			// same way — otherwise the stale <close> entry sits at index 0
			// (inside the [0, nactvar) resolve window) and shadows the
			// later plain local of the same name (files.lua:376, CONF-001).
			"close local of an ended block does not shadow a later same-name local",
			func(a *Analyzer) {
				a.PushFunc(0)
				a.EnterBlock(false)                           // outermost
				a.EnterBlock(false)                           // inner block
				a.DeclareLocal("f", KindClose, Pos{1, 1}, "") // <close> f inside
				a.LeaveBlock(Pos{2, 1})                       // inner end: f out of scope
				a.DeclareLocal("f", KindReg, Pos{3, 1}, "")   // plain f in the outer block
				a.CheckAssignTarget(name("f"), Pos{4, 1})     // resolves to the plain f
				a.LeaveBlock(Pos{5, 1})
				a.PopFunc()
			},
			"", true,
		},
		{
			"regular local assignable",
			func(a *Analyzer) {
				a.PushFunc(0)
				a.EnterBlock(false)
				a.DeclareLocal("x", KindReg, Pos{1, 1}, "")
				a.CheckAssignTarget(name("x"), Pos{2, 1})
				a.LeaveBlock(Pos{3, 1})
				a.PopFunc()
			},
			"", true,
		},
		{
			"global assignable",
			func(a *Analyzer) {
				a.PushFunc(0)
				a.EnterBlock(false)
				a.CheckAssignTarget(name("g"), Pos{1, 1}) // never declared
				a.LeaveBlock(Pos{2, 1})
				a.PopFunc()
			},
			"", true,
		},
		{
			"indexed target never readonly",
			func(a *Analyzer) {
				a.PushFunc(0)
				a.EnterBlock(false)
				a.DeclareLocal("t", KindConst, Pos{1, 1}, "")
				a.CheckAssignTarget(index(), Pos{2, 1}) // t.x = 1
				a.LeaveBlock(Pos{3, 1})
				a.PopFunc()
			},
			"", true,
		},
		{
			"const upvalue from enclosing function",
			func(a *Analyzer) {
				a.PushFunc(0) // main
				a.EnterBlock(false)
				a.DeclareLocal("x", KindConst, Pos{1, 1}, "")
				a.PushFunc(5) // function at line 5
				a.EnterBlock(false)
				a.CheckAssignTarget(name("x"), Pos{6, 1}) // x = 2 inside f
				a.LeaveBlock(Pos{7, 1})
				a.PopFunc()
				a.LeaveBlock(Pos{8, 1})
				a.PopFunc()
			},
			"attempt to assign to const variable 'x'", false,
		},
		{
			"shadowing const with regular local",
			func(a *Analyzer) {
				a.PushFunc(0)
				a.EnterBlock(false)
				a.DeclareLocal("x", KindConst, Pos{1, 1}, "")
				a.EnterBlock(false) // inner scope
				a.DeclareLocal("x", KindReg, Pos{2, 1}, "")
				a.CheckAssignTarget(name("x"), Pos{3, 1}) // assigns inner (regular) x
				a.LeaveBlock(Pos{4, 1})
				a.LeaveBlock(Pos{5, 1})
				a.PopFunc()
			},
			"", true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := run(t, tt.fn)
			if tt.wantNil {
				if d != nil {
					t.Fatalf("unexpected diagnostic: %+v", d)
				}
				return
			}
			if d == nil {
				t.Fatal("no diagnostic")
			}
			if d.Msg != tt.wantMsg {
				t.Errorf("Msg = %q, want %q", d.Msg, tt.wantMsg)
			}
			if d.Near != "" {
				t.Errorf("Near = %q, want empty (semerror family)", d.Near)
			}
		})
	}
}

func TestMaxVars(t *testing.T) {
	// 200 locals: OK.
	d := run(t, func(a *Analyzer) {
		a.PushFunc(0)
		a.EnterBlock(false)
		for i := 0; i < 200; i++ {
			a.DeclareLocal("v", KindReg, Pos{1, 1}, "")
		}
		a.LeaveBlock(Pos{2, 1})
		a.PopFunc()
	})
	if d != nil {
		t.Fatalf("200 locals should be OK, got %+v", d)
	}
	// 201st local: error, "main function", line = pos after the name.
	d = run(t, func(a *Analyzer) {
		a.PushFunc(0)
		a.EnterBlock(false)
		for i := 0; i < 200; i++ {
			a.DeclareLocal("v", KindReg, Pos{1, 1}, "")
		}
		// 201st: pass a sentinel near token to verify the parser-supplied
		// "near X" fragment reaches the Diagnostic (official errorlimit
		// carries one, unlike the luaK_semerror family).
		a.DeclareLocal("v", KindReg, Pos{1, 500}, "'='")
		a.LeaveBlock(Pos{2, 1})
		a.PopFunc()
	})
	if d == nil {
		t.Fatal("201st local should error")
	}
	want := "too many local variables (limit is 200) in main function"
	if d.Msg != want {
		t.Errorf("Msg = %q, want %q", d.Msg, want)
	}
	if d.Line != 1 {
		t.Errorf("Line = %d, want 1", d.Line)
	}
	if d.Near != "'='" {
		t.Errorf("Near = %q, want %q (MAXVARS carries a near token)", d.Near, "'='")
	}
	// Inside a function: "function at line N".
	d = run(t, func(a *Analyzer) {
		a.PushFunc(3)
		a.EnterBlock(false)
		for i := 0; i < 201; i++ {
			a.DeclareLocal("v", KindReg, Pos{3, 1}, "")
		}
		a.LeaveBlock(Pos{4, 1})
		a.PopFunc()
	})
	if d == nil {
		t.Fatal("201st local in function should error")
	}
	want = "too many local variables (limit is 200) in function at line 3"
	if d.Msg != want {
		t.Errorf("Msg = %q, want %q", d.Msg, want)
	}
}

func TestLabelsAndGotos(t *testing.T) {
	tests := []struct {
		name    string
		fn      func(a *Analyzer)
		wantMsg string
		wantNil bool
	}{
		{
			"forward goto resolved in same block",
			func(a *Analyzer) {
				a.PushFunc(0)
				a.EnterBlock(false)
				a.AddGoto("L", 2)                       // goto L (line 2), forward
				a.DefineLabel("L", 3, Pos{3, 3}, false) // ::L:: (line 3), not last
				a.LeaveBlock(Pos{4, 1})
				a.PopFunc()
			},
			"", true,
		},
		{
			"backward goto (label exists) no error",
			func(a *Analyzer) {
				a.PushFunc(0)
				a.EnterBlock(false)
				a.DefineLabel("L", 2, Pos{2, 3}, false) // ::L::
				a.AddGoto("L", 3)                       // goto L (backward)
				a.LeaveBlock(Pos{4, 1})
				a.PopFunc()
			},
			"", true,
		},
		{
			"undefined goto -> no visible label",
			func(a *Analyzer) {
				a.PushFunc(0)
				a.EnterBlock(false)
				a.AddGoto("nowhere", 2) // goto nowhere, never defined
				a.LeaveBlock(Pos{5, 1}) // outermost block, pos = token after
				a.PopFunc()
			},
			"no visible label 'nowhere' for <goto> at line 2", false,
		},
		{
			"outer goto to inner label -> not visible",
			func(a *Analyzer) {
				a.PushFunc(0)
				a.EnterBlock(false)                     // outer do
				a.AddGoto("L", 2)                       // goto L (outer)
				a.EnterBlock(false)                     // inner do
				a.DefineLabel("L", 4, Pos{4, 5}, false) // ::L:: (inner)
				a.LeaveBlock(Pos{5, 1})                 // inner end
				a.LeaveBlock(Pos{7, 1})                 // outer end (main chunk outermost)
				a.PopFunc()
			},
			"no visible label 'L' for <goto> at line 2", false,
		},
		{
			"goto into local scope -> jumpscopeerror",
			func(a *Analyzer) {
				a.PushFunc(0)
				a.EnterBlock(false)
				a.AddGoto("L", 2)                           // goto L, nactvar=0
				a.DeclareLocal("x", KindReg, Pos{3, 1}, "") // local x, nactvar=1
				a.DefineLabel("L", 4, Pos{5, 1}, false)     // ::L:: not last, nactvar=1
				a.LeaveBlock(Pos{6, 1})
				a.PopFunc()
			},
			"<goto L> at line 2 jumps into the scope of local 'x'", false,
		},
		{
			"goto to last-statement label (locals out of scope) OK",
			func(a *Analyzer) {
				a.PushFunc(0)
				a.EnterBlock(false)
				a.AddGoto("L", 2)                           // goto L, nactvar=0
				a.DeclareLocal("x", KindReg, Pos{3, 1}, "") // local x, nactvar=1
				a.DefineLabel("L", 4, Pos{5, 1}, true)      // ::L:: LAST, nactvar=block entry=0
				a.LeaveBlock(Pos{6, 1})
				a.PopFunc()
			},
			"", true,
		},
		{
			"duplicate label",
			func(a *Analyzer) {
				a.PushFunc(0)
				a.EnterBlock(false)
				a.DefineLabel("x", 2, Pos{2, 5}, false) // ::x:: line 2
				a.DefineLabel("x", 4, Pos{5, 1}, false) // ::x:: line 4, pos after = line 5
				a.LeaveBlock(Pos{6, 1})
				a.PopFunc()
			},
			"label 'x' already defined on line 2", false,
		},
		{
			"label scope: redefining after block end OK",
			func(a *Analyzer) {
				a.PushFunc(0)
				a.EnterBlock(false)                     // outer
				a.EnterBlock(false)                     // inner
				a.DefineLabel("L", 3, Pos{3, 5}, false) // ::L:: in inner
				a.LeaveBlock(Pos{4, 1})                 // inner end drops L
				a.DefineLabel("L", 5, Pos{5, 5}, false) // ::L:: in outer (L was dropped)
				a.LeaveBlock(Pos{6, 1})
				a.PopFunc()
			},
			"", true,
		},
		{
			// Official movegotosout (lparser.c:628-639): leaving a NESTED
			// block drops the pending gotos' nactvar to the block-entry
			// count, so a goto that leaves the block is scope-checked
			// against the enclosing level at its label. Without the
			// lowering, "do local bb, cc; goto L end / local aa / ::L::"
			// resolves silently where the official reports jumpscopeerror
			// (goto.lua:24-28, CONF-001; official probe: "at line 1 jumps
			// into the scope of local 'aa'").
			"goto leaving a nested block jumps into an outer local scope",
			func(a *Analyzer) {
				a.PushFunc(0)
				a.EnterBlock(false) // outer
				a.EnterBlock(false) // inner do
				a.DeclareLocal("bb", KindReg, Pos{1, 1}, "")
				a.DeclareLocal("cc", KindReg, Pos{1, 2}, "")
				a.AddGoto("L", 1)       // goto L, nactvar=2
				a.LeaveBlock(Pos{2, 1}) // inner end: movegotosout -> nactvar=0
				a.DeclareLocal("aa", KindReg, Pos{3, 1}, "")
				a.DefineLabel("L", 4, Pos{4, 5}, false) // ::L:: nactvar=1 (aa active)
				a.LeaveBlock(Pos{5, 1})
				a.PopFunc()
			},
			"<goto L> at line 1 jumps into the scope of local 'aa'", false,
		},
		{
			// Acceptance guard for the same lowering: a goto leaving a
			// nested block to a label at the enclosing entry level (no new
			// local since) is legal — "do local x; goto L end / ::L::".
			"goto leaving a nested block to a same-level outer label is OK",
			func(a *Analyzer) {
				a.PushFunc(0)
				a.EnterBlock(false) // outer
				a.EnterBlock(false) // inner do
				a.DeclareLocal("x", KindReg, Pos{1, 1}, "")
				a.AddGoto("L", 1)                       // goto L, nactvar=1
				a.LeaveBlock(Pos{2, 1})                 // inner end: movegotosout -> nactvar=0
				a.DefineLabel("L", 3, Pos{3, 5}, false) // ::L:: nactvar=0
				a.LeaveBlock(Pos{4, 1})
				a.PopFunc()
			},
			"", true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := run(t, tt.fn)
			if tt.wantNil {
				if d != nil {
					t.Fatalf("unexpected diagnostic: %+v", d)
				}
				return
			}
			if d == nil {
				t.Fatal("no diagnostic")
			}
			if d.Msg != tt.wantMsg {
				t.Errorf("Msg = %q, want %q", d.Msg, tt.wantMsg)
			}
		})
	}
}

func TestBreak(t *testing.T) {
	// break inside a loop: resolved by the loop's LeaveBlock.
	d := run(t, func(a *Analyzer) {
		a.PushFunc(0)
		a.EnterBlock(false)     // main chunk
		a.EnterBlock(true)      // while loop block
		a.AddBreak(3)           // break (line 3)
		a.LeaveBlock(Pos{4, 1}) // loop end resolves break
		a.LeaveBlock(Pos{5, 1})
		a.PopFunc()
	})
	if d != nil {
		t.Fatalf("break in loop should be OK, got %+v", d)
	}
	// break outside any loop: "break outside loop".
	d = run(t, func(a *Analyzer) {
		a.PushFunc(0)
		a.EnterBlock(false)
		a.AddBreak(2) // break (line 2), no enclosing loop
		a.LeaveBlock(Pos{4, 1})
		a.PopFunc()
	})
	if d == nil {
		t.Fatal("break outside loop should error")
	}
	if d.Msg != "break outside loop at line 2" {
		t.Errorf("Msg = %q", d.Msg)
	}
	// break in nested loop resolves to innermost.
	d = run(t, func(a *Analyzer) {
		a.PushFunc(0)
		a.EnterBlock(false)
		a.EnterBlock(true) // outer loop
		a.EnterBlock(true) // inner loop
		a.AddBreak(4)      // break resolves to inner
		a.LeaveBlock(Pos{5, 1})
		a.LeaveBlock(Pos{6, 1})
		a.LeaveBlock(Pos{7, 1})
		a.PopFunc()
	})
	if d != nil {
		t.Fatalf("nested break should be OK, got %+v", d)
	}
}

func TestStickyFirstError(t *testing.T) {
	// The first diagnostic wins; later reports are ignored.
	a := NewAnalyzer(nil)
	a.PushFunc(0)
	a.EnterBlock(false)
	a.DeclareLocal("x", KindConst, Pos{1, 1}, "")
	a.CheckAssignTarget(name("x"), Pos{2, 1}) // first error
	first := a.Err()
	a.CheckAssignTarget(name("x"), Pos{3, 1}) // ignored
	if a.Err() != first {
		t.Fatal("diagnostic changed after first error")
	}
	if first.Msg != "attempt to assign to const variable 'x'" {
		t.Errorf("Msg = %q", first.Msg)
	}
}

func TestSinkReceivesDiagnostic(t *testing.T) {
	var got []Diagnostic
	a := NewAnalyzer(func(d Diagnostic) { got = append(got, d) })
	a.PushFunc(0)
	a.EnterBlock(false)
	a.DeclareLocal("x", KindConst, Pos{1, 1}, "")
	a.CheckAssignTarget(name("x"), Pos{2, 7})
	if len(got) != 1 {
		t.Fatalf("sink calls = %d, want 1", len(got))
	}
	if got[0].Line != 2 || got[0].Col != 7 {
		t.Errorf("sink diagnostic position = %+v, want line 2 col 7", got[0])
	}
}
