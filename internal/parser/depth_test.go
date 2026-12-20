package parser

import (
	"strings"
	"testing"

	"github.com/huism/golua54/internal/lexer"
)

// SEC-002 parse-depth battery (ParseWithDepth): the configured recursion
// ceiling and its two message calibers. The official depth is a
// compile-time constant (LUAI_MAXCCALLS = 200, "C stack overflow"); a
// configured ceiling other than the default is a golua54 extension and
// reports the registered "parse depth budget exhausted" instead — both
// bare (no line, no near), the decoration-free shape the official
// message carries.
//
// The nesting fixture drives one subexpr recursion per open paren
// (Parse starts the depth at 1); the fixtures below stay far from the
// exact boundary on purpose — the assertions pin the MESSAGE per
// caliber, not the per-paren enterLevel count (a grammar detail the
// official-parity grammar tests already pin).

// nested returns a valid statement whose expression nests n parens —
// the recursion-depth fixture (a bare parenthesized expression is not a
// valid statement: the official accepts only call statements).
func nested(n int) string {
	return "local x = " + strings.Repeat("(", n) + "1" + strings.Repeat(")", n)
}

// TestParseDepthDefault pins the default mode: Parse (and
// ParseWithDepth(0)) keep the official limit and the official wording.
func TestParseDepthDefault(t *testing.T) {
	if _, err := Parse(lexer.NewString(nested(10))); err != nil {
		t.Fatalf("shallow nesting: %v, want a successful parse", err)
	}
	_, err := Parse(lexer.NewString(nested(300)))
	if err == nil {
		t.Fatal("300-deep nesting parsed; want the official overflow")
	}
	perr, ok := err.(*Error)
	if !ok {
		t.Fatalf("err = %T, want *Error", err)
	}
	if perr.Msg != "C stack overflow" || perr.Line != 0 || perr.Near != "" {
		t.Errorf("err = %+v, want the bare official message", perr)
	}
	if got := perr.Error(); got != "C stack overflow" {
		t.Errorf("Error() = %q, want the bare rendering", got)
	}
}

// TestParseWithDepthConfigured pins the ceiling calibers: a limit equal
// to DefaultMaxDepth (however configured) keeps the official wording;
// any other configured limit reports the registered budget wording when
// it fires; a generous ceiling relaxes the official limit; non-positive
// limits select the default.
func TestParseWithDepthConfigured(t *testing.T) {
	cases := []struct {
		name  string
		limit int
		depth int
		want  string // "" = want a successful parse
	}{
		{"tight ceiling fires the budget wording", 32, 100, "parse depth budget exhausted"},
		{"shallow within a tight ceiling", 32, 5, ""},
		{"explicit default keeps the official wording", DefaultMaxDepth, 300, "C stack overflow"},
		{"zero selects the default", 0, 300, "C stack overflow"},
		{"negative selects the default", -5, 300, "C stack overflow"},
		{"a generous ceiling relaxes the official limit", 1000, 300, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := ParseWithDepth(lexer.NewString(nested(c.depth)), c.limit)
			if c.want == "" {
				if err != nil {
					t.Fatalf("parse: %v, want success", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("depth %d under limit %d parsed; want %q", c.depth, c.limit, c.want)
			}
			perr, ok := err.(*Error)
			if !ok {
				t.Fatalf("err = %T, want *Error", err)
			}
			if perr.Msg != c.want || perr.Line != 0 || perr.Near != "" {
				t.Errorf("err = %+v, want the bare %q", perr, c.want)
			}
		})
	}
}
