package fuzz

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/ast"
	"github.com/huism/golua54/internal/lexer"
	"github.com/huism/golua54/internal/parser"
)

// FuzzParser asserts the parser never panics and never lies (PAR-007):
//   - every error is a *parser.Error or *lexer.Error with a non-empty
//     message (the lexer and parser share the sticky first-error discipline,
//     so a lexical error surfaces through Parse unchanged);
//   - a clean run yields a non-nil AST;
//   - parsing is deterministic: the same bytes always produce the same
//     outcome — identical error (kind/msg/near/line) or an identical AST
//     (compared via the deterministic ast.Dump serialization).
func FuzzParser(f *testing.F) {
	seeds := []string{
		"",
		"local x = 42",
		"function f(a, b, ...) return a + b end",
		"for i = 1, 10 do print(i) end",
		"for k, v in pairs({}) do end",
		"while true do break end",
		"repeat local x = 1 until x",
		"do ::lbl:: goto lbl end",
		"local x <const> = 1 print(x)",
		"local f <close> = io.close",
		"t = {1, 2, 3; a = 1, [2] = 'x'}",
		"x = a.b.c:d(1):e()",
		"return 1, 2, 3",
		"--[[ comment ]] local y = 2",
		// syntax errors
		"local",
		"function f(",
		"if then end",
		"x = ",
		"for i = 1 do end",
		"while do end",
		"end",
		")",
		"local x <const> = = 1",
		"f() = 1",
		"(a) = 2",
		// semantic errors
		"local x <const> = 1\nx = 2",
		"break",
		"goto undefined",
		"local x <foo>",
		"local a <close>, b <close>",
		"::x::\nlocal q = 1\n::x::",
		"goto L\nlocal x = 1\n::L::\nx = 2",
		// depth / shape edge cases
		"(((((1)))))",
		"local " + localNames(201), // MAXVARS boundary from seeded input
	}
	for _, s := range seeds {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		r1 := runParse(data)
		if r1.hadErr {
			if r1.msg == "" {
				t.Fatal("empty error message")
			}
			if r1.kind != "parser" && r1.kind != "lexer" {
				t.Fatalf("unexpected error kind %q (msg %q)", r1.kind, r1.msg)
			}
		}
		// determinism: an independent re-parse must match exactly.
		r2 := runParse(data)
		if !r1.equal(r2) {
			t.Fatalf("non-deterministic parse:\n  %+v\n  %+v", r1, r2)
		}
	})
}

// parseResult is a comparable snapshot of one Parse run.
type parseResult struct {
	hadErr bool
	kind   string // "parser" | "lexer" | "other"
	msg    string
	near   string
	line   int
	dump   string // deterministic AST serialization when clean
}

func runParse(data []byte) parseResult {
	blk, err := parser.Parse(lexer.New(data))
	if err == nil {
		if blk == nil {
			return parseResult{hadErr: true, kind: "other", msg: "nil AST on clean parse"}
		}
		return parseResult{dump: ast.Dump(blk)}
	}
	var pe *parser.Error
	if errors.As(err, &pe) {
		return parseResult{hadErr: true, kind: "parser", msg: pe.Msg, near: pe.Near, line: pe.Line}
	}
	var le *lexer.Error
	if errors.As(err, &le) {
		return parseResult{hadErr: true, kind: "lexer", msg: le.Msg, near: le.Near, line: le.Line}
	}
	return parseResult{hadErr: true, kind: "other", msg: err.Error()}
}

func (r parseResult) equal(o parseResult) bool {
	if r.hadErr != o.hadErr {
		return false
	}
	if r.hadErr {
		return r.kind == o.kind && r.msg == o.msg && r.near == o.near && r.line == o.line
	}
	return r.dump == o.dump
}

// localNames builds "a1, a2, ..., aN" (comma-separated valid local names)
// to exercise the MAXVARS boundary from fuzzed/seeded input.
func localNames(n int) string {
	var sb strings.Builder
	for i := 1; i <= n; i++ {
		if i > 1 {
			sb.WriteString(", ")
		}
		sb.WriteString("a")
		sb.WriteString(strconv.Itoa(i))
	}
	return sb.String()
}
