package compiler

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/lexer"
	"github.com/huism/golua54/internal/parser"
)

// Review wave 2 (PRJ-016, F1, 2026-12-20) pinned the MAXVARS backstop's
// clean-error contract (original panic probes /tmp/panic1.lua,
// /tmp/panic2.lua). PRJ-017 (2026-12-20) then aligned the semantic
// analysis with the official MAXVARS caliber (closes KI-009): the for
// head's hidden "(for state)" registers count toward the limit at the
// official declaration points, so overflow now fires at parse level with
// the official message AND the "near X" suffix; the codegen backstop is
// demoted to pure defense (TestMaxVarsBackstopDirect pins it at unit
// level). Expected values below are byte-identical to the reference 5.4.9
// binary (probes /tmp/prj017/f1_1..f1_4.lua, 2026-12-20).
func TestMaxVarsPipelineOfficialCaliber(t *testing.T) {
	cases := []struct {
		name     string
		src      string
		wantMsg  string
		wantNear string
		wantLine int
	}{
		{
			// 196 users + fornum head (hidden x3 + control) = 200; the body's
			// first local crosses at x (the token after x is ',').
			name:     "main-chunk-fornum-body-list",
			src:      localsLine(196, "") + "for i=1,10 do\n\tlocal x, y = 1, 2\nend\n",
			wantMsg:  "too many local variables (limit is 200) in main function",
			wantNear: "','",
			wantLine: 3,
		},
		{
			name: "nested-function-fornum-body-list",
			src: "local g <const> = 1\nlocal function f()\n" + localsLine(196, "  ") +
				"for i=1,10 do\n\tlocal x, y = 1, 2\nend\nend\n",
			wantMsg:  "too many local variables (limit is 200) in function at line 2",
			wantNear: "','",
			wantLine: 5,
		},
		{
			// 196 users + forlist head: the four hidden registers reach 200,
			// so the index name itself crosses (the token after it is 'in') —
			// the head fires before the body list is even seen.
			name:     "main-chunk-forlist-head",
			src:      localsLine(196, "") + "for k in pairs({}) do\n\tlocal x, y = 1, 2\nend\n",
			wantMsg:  "too many local variables (limit is 200) in main function",
			wantNear: "'in'",
			wantLine: 2,
		},
		{
			// 197 users: the fornum control variable crosses (the current
			// token is '=').
			name:     "main-chunk-fornum-head",
			src:      localsLine(197, "") + "for i=1,10 do\n\tprint(i)\nend\n",
			wantMsg:  "too many local variables (limit is 200) in main function",
			wantNear: "'='",
			wantLine: 2,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parser.Parse(lexer.NewString(tc.src))
			if err == nil {
				t.Fatal("want 'too many local variables' error, got nil")
			}
			var perr *parser.Error
			if !errors.As(err, &perr) {
				t.Fatalf("err = %v (%T), want *parser.Error", err, err)
			}
			if perr.Msg != tc.wantMsg {
				t.Errorf("Msg = %q, want %q", perr.Msg, tc.wantMsg)
			}
			if perr.Near != tc.wantNear {
				t.Errorf("Near = %q, want %q", perr.Near, tc.wantNear)
			}
			if perr.Line != tc.wantLine {
				t.Errorf("Line = %d, want %d", perr.Line, tc.wantLine)
			}
		})
	}
}

// TestMaxVarsBackstopDirect pins the codegen backstop's clean-error
// contract (review F1, PRJ-016) at unit level: 201 newLocalVar calls must
// latch the official error cleanly — no panic, no actvar desync (a fired
// declaration is never registered, so later index consumers cannot reach
// actvar[-1] or clobber an enclosing-scope Vardesc) — and later calls are
// no-ops (official single longjmp per compile). PRJ-017 demoted this path
// to pure defense: the semantic analysis reports the same overflow at the
// official check point first (ADR-0011), so a parser-driven pipeline never
// reaches it for MAXVARS.
func TestMaxVarsBackstopDirect(t *testing.T) {
	c := New("@t.lua")
	fs := &FuncState{c: c, f: &bytecode.Proto{}, firstlocal: 0}
	c.fs = fs
	for i := range maxVars {
		if idx := c.newLocalVar("v"); idx != i {
			t.Fatalf("newLocalVar #%d = %d, want %d (err = %v)", i, idx, i, c.err)
		}
	}
	if idx := c.newLocalVar("overflow"); idx != -1 {
		t.Errorf("201st newLocalVar = %d, want -1", idx)
	}
	if c.err == nil || !strings.Contains(c.err.Error(),
		"too many local variables (limit is 200) in main function") {
		t.Fatalf("err = %v, want the official MAXVARS message", c.err)
	}
	// F1: the fired variable is never registered — actvar stays in sync
	// with the callers' variable counts.
	if len(c.actvar) != maxVars {
		t.Errorf("len(actvar) = %d, want %d (the fired declaration must not register)",
			len(c.actvar), maxVars)
	}
	// Sticky: later calls are no-ops.
	if idx := c.newLocalVar("w"); idx != -1 {
		t.Errorf("newLocalVar after error = %d, want -1", idx)
	}
	if len(c.actvar) != maxVars {
		t.Errorf("len(actvar) = %d after sticky calls, want %d", len(c.actvar), maxVars)
	}
}

// localsLine builds "local v0, v1, ... = 1, 1, ..." (n names) for the
// MAXVARS boundary probes.
func localsLine(n int, indent string) string {
	var b strings.Builder
	b.WriteString(indent)
	b.WriteString("local ")
	for i := range n {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString("v")
		b.WriteString(strconv.Itoa(i))
	}
	b.WriteString(" = ")
	b.WriteString(strings.Repeat("1, ", n-1))
	b.WriteString("1\n")
	return b.String()
}
