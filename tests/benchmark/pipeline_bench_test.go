// Pipeline stage benchmarks (PRJ-014): lexer, parser, and compiler
// throughput on generated Lua sources of three sizes. The semantic
// analyzer runs inside the parser pipeline (internal/parser/stat.go
// wires it as the analyzer sink), so the parser benchmarks cover the
// semantic stage as well — there is no standalone semantic entry point.
package benchmark

import (
	"fmt"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/compiler"
	"github.com/huism/golua54/internal/lexer"
	"github.com/huism/golua54/internal/parser"
)

// Pipeline source sizes (generated statement lines). Workload magnitudes
// follow the vm_bench discipline: every timed operation stays in the
// sub-100ms band so the default 1s benchtime yields a stable b.N.
const (
	pipelineSmall  = 64
	pipelineMedium = 512
	pipelineLarge  = 2048
)

// pipelineGroup caps the generated locals per block: the official local
// ceiling is 200 per main-function scope (MAXVARS — "too many local
// variables"), so statement lines are emitted in do…end groups. Block
// scope releases the locals at each "end", keeping every size under the
// ceiling while preserving the full statement mix.
const pipelineGroup = 48

// pipelineSource generates a syntactically valid Lua source with `lines`
// statement lines mixing the common lexical and grammar paths: integer
// and float literals, string literals, table constructors, blocks,
// comments, arithmetic, and calls into one reusable function. Every
// generated line is self-contained (seed and benchFunc are declared up
// front), so the generator cannot emit an undeclared name.
func pipelineSource(lines int) string {
	var sb strings.Builder
	sb.WriteString("-- generated pipeline benchmark source\n")
	sb.WriteString("local seed = 1\n")
	sb.WriteString("function benchFunc(a, b)\n")
	sb.WriteString("  local s = 0\n")
	sb.WriteString("  for i = 1, 10 do\n")
	sb.WriteString("    s = s + a * i - b\n")
	sb.WriteString("  end\n")
	sb.WriteString("  return s\n")
	sb.WriteString("end\n")
	for start := 0; start < lines; start += pipelineGroup {
		end := start + pipelineGroup
		if end > lines {
			end = lines
		}
		sb.WriteString("do\n")
		for i := start; i < end; i++ {
			switch i % 6 {
			case 0:
				fmt.Fprintf(&sb, "local n%d = %d * 2 + 7\n", i, i)
			case 1:
				fmt.Fprintf(&sb, "local s%d = \"line %d with some text\"\n", i, i)
			case 2:
				fmt.Fprintf(&sb, "local t%d = { %d, %d.5, true, false, nil }\n", i, i, i)
			case 3:
				fmt.Fprintf(&sb, "do local y%d = seed + %d * 3 end -- comment %d\n", i, i, i)
			case 4:
				fmt.Fprintf(&sb, "if seed > 0 then seed = seed + %d end\n", i)
			case 5:
				fmt.Fprintf(&sb, "local f%d = benchFunc(%d, seed)\n", i, i)
			}
		}
		sb.WriteString("end\n")
	}
	return sb.String()
}

// BenchmarkLexerTokens measures tokenization throughput (the full token
// stream via Lexer.All) at the three source sizes.
func BenchmarkLexerTokens(b *testing.B) {
	sizes := []struct {
		name  string
		lines int
	}{
		{"Small", pipelineSmall},
		{"Medium", pipelineMedium},
		{"Large", pipelineLarge},
	}
	for _, sz := range sizes {
		src := pipelineSource(sz.lines)
		b.Run(sz.name, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				l := lexer.NewString(src)
				toks, err := l.All()
				if err != nil {
					b.Fatal(err)
				}
				if len(toks) == 0 {
					b.Fatal("lexer produced no tokens")
				}
			}
		})
	}
}

// BenchmarkParserAST measures parse throughput (source → AST, semantic
// analysis included via the parser's analyzer sink) at the three sizes.
func BenchmarkParserAST(b *testing.B) {
	sizes := []struct {
		name  string
		lines int
	}{
		{"Small", pipelineSmall},
		{"Medium", pipelineMedium},
		{"Large", pipelineLarge},
	}
	for _, sz := range sizes {
		src := pipelineSource(sz.lines)
		b.Run(sz.name, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				blk, err := parser.Parse(lexer.NewString(src))
				if err != nil {
					b.Fatal(err)
				}
				if blk == nil {
					b.Fatal("parser returned nil block")
				}
			}
		})
	}
}

// BenchmarkCompilerCompile measures front-end compile throughput
// (source → proto). The parse stage is included per iteration (a fresh
// AST each time — the compiler is treated as read-only on the AST, and
// re-parsing keeps the workload honest); the isolated parse-stage number
// is BenchmarkParserAST.
func BenchmarkCompilerCompile(b *testing.B) {
	sizes := []struct {
		name  string
		lines int
	}{
		{"Small", pipelineSmall},
		{"Medium", pipelineMedium},
		{"Large", pipelineLarge},
	}
	for _, sz := range sizes {
		src := pipelineSource(sz.lines)
		b.Run(sz.name, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				blk, err := parser.Parse(lexer.NewString(src))
				if err != nil {
					b.Fatal(err)
				}
				proto, err := compiler.New(src).CompileMain(blk)
				if err != nil {
					b.Fatal(err)
				}
				if proto == nil {
					b.Fatal("compiler returned nil proto")
				}
			}
		})
	}
}
