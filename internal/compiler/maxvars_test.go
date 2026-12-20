package compiler

import (
	"strconv"
	"strings"
	"testing"
)

// Review wave 2 (PRJ-016, F1, 2026-12-20): the MAXVARS backstop firing
// inside a multi-variable local list or a for head used to corrupt state —
// newLocalVar appended after checkLimit latched the error, and localStat's
// loop had no sticky-error check, so the next variable's -1 index reached
// localVar (actvar[firstlocal-1]: panic when firstlocal == 0, silent
// enclosing-scope Vardesc clobber otherwise; adjustLocalVars then indexed
// out of range). Official caliber (probes /tmp/panic1.lua, /tmp/panic2.lua,
// 2026-12-20): a clean "too many local variables" error, e.g.
//
//	panic1: "too many local variables (limit is 200) in main function near ','"
//	panic2: "... in function at line 2 near ','"
//
// The compiler backstop message carries no "near X" suffix (the compiler is
// AST-driven and has no current token) — the KI-009 family deviation; the
// contract pinned here: clean error, no panic, no corruption.
func TestMaxVarsBackstopCleanError(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{
			"main-chunk-fornum-body-list",
			localsLine(196, "") + "for i=1,10 do\n\tlocal x, y = 1, 2\nend\n",
		},
		{
			"nested-function-fornum-body-list",
			"local g <const> = 1\nlocal function f()\n" + localsLine(196, "  ") +
				"for i=1,10 do\n\tlocal x, y = 1, 2\nend\nend\n",
		},
		{
			"main-chunk-forlist-body-list",
			localsLine(196, "") + "for k in pairs({}) do\n\tlocal x, y = 1, 2\nend\n",
		},
		{
			// KI-009 family: semantic counts 197+1 (silent), codegen counts
			// the hidden for-state registers and the backstop reports.
			"fornum-head-overflow",
			localsLine(197, "") + "for i=1,10 do\n\tprint(i)\nend\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := compileMainSource(t, tc.src)
			if err == nil {
				t.Fatal("want 'too many local variables' error, got nil")
			}
			if !strings.Contains(err.Error(), "too many local variables") {
				t.Errorf("error = %q, want it to report 'too many local variables'", err)
			}
		})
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
