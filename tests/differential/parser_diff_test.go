package differential

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/lexer"
	"github.com/huism/golua54/internal/parser"
)

// Phase 2 scope (PAR-007): PARSER-level differential. For every case in
// testdata/scripts/parser_diff the official luac is run and golua54's
// lexer+parser pipeline is run over the same bytes. The two must agree on
// the FIRST error:
//
//   - official clean compile   -> golua54 must parse cleanly (no false
//     rejection of valid Lua 5.4);
//   - official error report    -> golua54 must report the same Msg/Near/Line.
//
// Scope boundary: golua54's parser performs lexing, parsing and the PAR-006
// semantic analysis, but NOT code generation. Cases are therefore curated to
// error classes the parser pipeline produces (lexical, syntax, and the
// semantic family); official code-generation errors ("control structure too
// long", upvalue/register limits, ...) are out of scope and not included.
// The corpus is verified case-by-case against the reference before being
// pinned (see docs/TASKS.md PAR-007).
func TestParserDifferential(t *testing.T) {
	luac := refLuac(t)
	dir := filepath.Join("..", "..", "testdata", "scripts", "parser_diff")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read case dir %s: %v", dir, err)
	}
	cases := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".lua") {
			continue
		}
		name := e.Name()
		t.Run(name, func(t *testing.T) {
			cases++
			path := filepath.Join(dir, name)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read %s: %v", name, err)
			}
			// official side: compile (never execute) with luac
			cmd := exec.Command(luac, "-o", os.DevNull, path)
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			_ = cmd.Run() // exit code varies; stderr carries the report
			refOut := strings.TrimRight(stderr.String(), "\r\n")

			// golua54 side: lex + parse the same bytes
			_, gotErr := parser.Parse(lexer.New(data))

			if refOut == "" {
				// clean official compile: golua54 must parse cleanly
				if gotErr != nil {
					t.Fatalf("official compiled cleanly but golua54 reported: %v", gotErr)
				}
				return
			}
			ref, ok := parseRefStderr(refOut, path)
			if !ok {
				t.Fatalf("could not parse official stderr %q", refOut)
			}
			// official reported an error: golua54 must report the same first error
			if gotErr == nil {
				t.Fatalf("official reported %q (line %d) but golua54 accepted the source",
					ref.msg, ref.line)
			}
			msg, near, line := parserErrFields(gotErr)
			if msg != ref.msg {
				t.Errorf("Msg = %q, want %q", msg, ref.msg)
			}
			if near != ref.near {
				t.Errorf("Near = %q, want %q", near, ref.near)
			}
			if line != ref.line {
				t.Errorf("Line = %d, want %d", line, ref.line)
			}
		})
	}
	if cases == 0 {
		t.Errorf("no cases found in %s", dir)
	}
}

// parserErrFields extracts Msg/Near/Line from the parser pipeline's error,
// which is either a *parser.Error (syntax/semantic) or a *lexer.Error
// (lexical surfaces through Parse unchanged via the sticky first-error).
func parserErrFields(err error) (msg, near string, line int) {
	if pe, ok := err.(*parser.Error); ok {
		return pe.Msg, pe.Near, pe.Line
	}
	if le, ok := err.(*lexer.Error); ok {
		return le.Msg, le.Near, le.Line
	}
	return "", "", 0
}
