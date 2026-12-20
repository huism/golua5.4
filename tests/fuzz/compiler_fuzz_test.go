package fuzz

// FuzzCompiler asserts the full source→bytecode pipeline (lexer →
// parser → codegen — the golua54 split of the official luaY_parser,
// lparser.c) never panics and never lies. It complements FuzzParser,
// which stops at the AST:
//
//   - every failure is a *lexer.Error, *parser.Error or *compiler.Error
//     with a non-empty message (the three-stage sticky first-error
//     discipline — the first error wins, later failures are no-ops);
//   - a clean compile yields the main-chunk proto with the official
//     mainfunc contract: vararg, exactly one _ENV upvalue (instack,
//     idx 0 — lparser.c:1925-1944, the same invariant loader.Load
//     asserts);
//   - determinism: compiling the same source twice yields the
//     identical outcome — identical error, or byte-identical
//     bytecode.Dump serialization (the BC-001..006 dump machinery;
//     the same channel the string.dump / luac -l surfaces ride).

import (
	"errors"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/compiler"
	"github.com/huism/golua54/internal/lexer"
	"github.com/huism/golua54/internal/parser"
)

func FuzzCompiler(f *testing.F) {
	for _, s := range compilerSeeds() {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		src := string(data)
		r1 := compileOnce(src)
		r2 := compileOnce(src)
		if !r1.equal(r2) {
			t.Fatalf("non-deterministic compile of %q:\n  %+v\n  %+v", preview(data), r1, r2)
		}
		if r1.hadErr {
			if r1.msg == "" {
				t.Fatal("empty error message")
			}
			switch r1.kind {
			case "lexer", "parser", "compiler":
			default:
				t.Fatalf("unexpected error kind %q (msg %q)", r1.kind, r1.msg)
			}
			return
		}
		p := r1.proto
		if p == nil {
			t.Fatal("nil proto on clean compile")
		}
		if !p.HasVararg() {
			t.Errorf("main chunk is not vararg (official mainfunc: lparser.c:1932)")
		}
		if len(p.Upvalues) != 1 || !p.Upvalues[0].InStack || p.Upvalues[0].Idx != 0 {
			t.Errorf("main chunk upvalues = %v, want the single _ENV (instack, idx 0)", p.Upvalues)
		}
	})
}

// compileResult is a comparable snapshot of one pipeline run.
type compileResult struct {
	hadErr bool
	kind   string // "lexer" | "parser" | "compiler" | "other"
	msg    string
	proto  *bytecode.Proto
	dump   string // deterministic bytecode serialization when clean
}

// compileOnce runs lexer → parser → codegen over src and snapshots the
// outcome (error classification or proto + Dump bytes).
func compileOnce(src string) compileResult {
	blk, err := parser.Parse(lexer.New([]byte(src)))
	if err != nil {
		return classifyCompileError(err)
	}
	if blk == nil {
		return compileResult{hadErr: true, kind: "other", msg: "nil AST on clean parse"}
	}
	main, cerr := compiler.New("[fuzz]").CompileMain(blk)
	if cerr != nil {
		var ce *compiler.Error
		if errors.As(cerr, &ce) {
			return compileResult{hadErr: true, kind: "compiler", msg: ce.Error()}
		}
		return compileResult{hadErr: true, kind: "other", msg: cerr.Error()}
	}
	var buf []byte
	w := bytecode.Writer(func(data []byte) error {
		buf = append(buf, data...)
		return nil
	})
	if derr := bytecode.Dump(main, w, false); derr != nil {
		return compileResult{hadErr: true, kind: "other", msg: "dump failed: " + derr.Error()}
	}
	return compileResult{proto: main, dump: string(buf)}
}

// classifyCompileError mirrors runParse's classification (parser_fuzz_
// test.go): the lexer and parser share the sticky first-error
// discipline, so a lexical error surfaces through Parse unchanged.
func classifyCompileError(err error) compileResult {
	var pe *parser.Error
	if errors.As(err, &pe) {
		return compileResult{hadErr: true, kind: "parser", msg: pe.Error()}
	}
	var le *lexer.Error
	if errors.As(err, &le) {
		return compileResult{hadErr: true, kind: "lexer", msg: le.Error()}
	}
	return compileResult{hadErr: true, kind: "other", msg: err.Error()}
}

func (r compileResult) equal(o compileResult) bool {
	if r.hadErr != o.hadErr {
		return false
	}
	if r.hadErr {
		return r.kind == o.kind && r.msg == o.msg
	}
	return r.dump == o.dump
}

// compilerSeeds covers the codegen-heavy syntax families (closures,
// varargs, goto/labels, <close>/<const>, method calls, mixed table
// constructors, operator precedence, long strings/comments, deep
// nesting) plus the known error shapes from every pipeline stage.
func compilerSeeds() []string {
	return []string{
		"",
		"local x = 42",
		"return 1, 2, 3",
		"function f(a, b, ...) return a + b, ... end return f(1, 2)",
		"local function g() local t = {1,2,3}; return #t end print(g())",
		"for i = 1, 10 do print(i) end",
		"for k, v in pairs({a = 1}) do end",
		"while true do break end",
		"repeat local x = 1 until x",
		"do ::lbl:: goto lbl end",
		"local x <const> = 1 print(x)",
		"t = {1, 2, 3; a = 1, [2 + 1] = 'x', [1] = nil}",
		"x = a.b.c:d(1):e()",
		"x = -a^b #c",
		"x = 1 // 2 % 3",
		"--[[ comment ]] local y = 2 -- line comment",
		"if 1 then elseif 2 then else end",
		"x = (function(...) return ... end)(1, 2)",
		"local function fact(n) if n <= 1 then return 1 end return n * fact(n - 1) end print(fact(10))",
		"local t = {}\nfor i = 1, 50 do t[i] = function() return i end end\nprint(t[1]())",
		"x = 0x1p10 + 1e10 % 7 - 3.5",
		"local s = [[long\nstring]] print(#s)",
		"print(((" + strings.Repeat("1+", 50) + "1)))",
		"local a, b = 1, 2\na, b = b, a\nprint(a, b)",
		"print(('a'):rep(3):len())",
		// error shapes — every stage
		"if then end",
		"local",
		"function f(",
		"f() = 1",
		"(a) = 2",
		"x = ",
		"for i = 1 do end",
		"while do end",
		"end",
		")",
		"goto undefined",
		"::x::\nlocal q = 1\n::x::",
		"goto L\nlocal x = 1\n::L::\nx = 2",
		"break",
		"local x <const> = 1\nx = 2",
		"local x <foo>",
		"local a <close>, b <close>",
		"return",
		"x = 1 +",
	}
}
