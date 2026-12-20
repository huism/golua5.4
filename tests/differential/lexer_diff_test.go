// Package differential holds differential tests: golua54 behavior is
// compared against the official Lua 5.4.9 reference implementation
// (built outside the repository; see docs/compatibility/upstream.md).
//
// Phase 1 scope (LEX-010): LEXER-level differential. For every case in
// testdata/scripts/lexer_diff the official luac is run and its output is
// classified:
//
//   - official lexical error  -> golua54 must report the same message,
//     near fragment and line number;
//   - otherwise (clean compile, parse error, ...) -> golua54's lexer must
//     accept the source without error (the parser is out of scope until
//     Phase 2).
//
// Value-level differential (numeral/string conversions) lands with the
// stdlib phases, when the CLI can run scripts end to end; until then the
// conversion semantics are pinned by unit tests with reference-verified
// expectations (internal/lexer/number_test.go, string_test.go).
//
// The harness SKIPs (honestly, with a reason) when the reference build is
// not present — see scripts/setup-reference.sh.
package differential

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/lexer"
)

// refLuac locates the official luac binary or skips the test. The
// listing output is platform-neutral (bytecode structure + C printf
// numeric calibers), so this differential runs two-sided on Windows
// too against the MSVC reference build (build-reference-msvc.ps1).
func refLuac(t *testing.T) string {
	t.Helper()
	path := refBin("luac")
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		t.Skipf("official Lua 5.4.9 reference (luac) not found at %q; "+
			"build it with scripts/setup-reference.sh (see docs/compatibility/upstream.md)", path)
	}
	if err := exec.Command(path, "-v").Run(); err != nil {
		t.Skipf("reference luac at %q not executable: %v", path, err)
	}
	return path
}

// lexErrPrefixes are the official lexical error messages (llex.c). A
// reference stderr message starting with one of these identifies a LEX
// error (as opposed to a parser error or a clean compile).
var lexErrPrefixes = []string{
	"malformed number",
	"unfinished string",
	"unfinished long string (starting at line ",
	"unfinished long comment (starting at line ",
	"invalid long string delimiter",
	"hexadecimal digit expected",
	"invalid escape sequence",
	"decimal escape too large",
	"missing '{'",
	"missing '}'",
	"UTF-8 value too large",
	"chunk has too many lines",
}

func isLexErrMsg(msg string) bool {
	for _, p := range lexErrPrefixes {
		if strings.HasPrefix(msg, p) {
			return true
		}
	}
	return false
}

// refError is a parsed official error report.
type refError struct {
	line int
	msg  string
	near string // "" when official passed no token
}

// parseRefStderr parses "<prog>: <chunk>:<LINE>: <msg>[ near <near>]"
// produced by luac when the chunk name is the file passed on the command
// line. The chunk path is known, so the parse anchors on it.
// chunkRendering returns how the official error reporter renders the chunk
// name (luaO_chunkid, lobject.c; LUA_IDSIZE=60): the full name when '@'+name
// fits in 60 bytes (len(name) <= 59), else "..." + the last 56 bytes of the
// name. Verified against reference output for 62- and 65-byte case paths.
func chunkRendering(chunk string) string {
	if len(chunk) < 60 {
		return chunk
	}
	return "..." + chunk[len(chunk)-56:]
}

func parseRefStderr(stderr, chunk string) (refError, bool) {
	// The chunk name appears right after "<prog>: ". Anchor on the last
	// occurrence of "<rendered chunk>:" followed by digits and ": ".
	anchor := chunkRendering(chunk) + ":"
	idx := strings.LastIndex(stderr, anchor)
	if idx < 0 {
		return refError{}, false
	}
	rest := stderr[idx+len(anchor):]
	colon := strings.Index(rest, ":")
	if colon < 0 {
		return refError{}, false
	}
	lineStr := rest[:colon]
	line, err := strconv.Atoi(lineStr)
	if err != nil || line < 1 {
		return refError{}, false
	}
	// official format (luaG_addinfo) is "<chunk>:<line>: <msg>" — exactly
	// one space follows the line number's colon
	rest = strings.TrimLeft(rest[colon+1:], " ")
	e := refError{line: line}
	if i := strings.Index(rest, " near "); i >= 0 {
		e.msg = rest[:i]
		e.near = rest[i+len(" near "):]
	} else {
		e.msg = rest
	}
	return e, true
}

func TestLexerDifferential(t *testing.T) {
	luac := refLuac(t)
	dir := filepath.Join("..", "..", "testdata", "scripts", "lexer_diff")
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
			// one error report per run, terminated by a newline; near
			// fragments never end in a newline, so trimming the line
			// terminator is exact.
			refOut := strings.TrimRight(stderr.String(), "\r\n")

			// golua54 side: lex the same bytes
			_, gotErr := lexer.New(data).All()

			if refOut != "" {
				if ref, ok := parseRefStderr(refOut, path); ok && isLexErrMsg(ref.msg) {
					// official lexical error: exact match required
					if gotErr == nil {
						t.Fatalf("official reported lex error %q but golua54 accepted the source (stderr: %s)",
							ref.msg, refOut)
					}
					ge, ok := gotErr.(*lexer.Error)
					if !ok {
						t.Fatalf("golua54 error type %T, want *lexer.Error", gotErr)
					}
					if ge.Msg != ref.msg {
						t.Errorf("Msg = %q, want %q", ge.Msg, ref.msg)
					}
					if ge.Near != ref.near {
						t.Errorf("Near = %q, want %q", ge.Near, ref.near)
					}
					if ge.Line != ref.line {
						t.Errorf("Line = %d, want %d", ge.Line, ref.line)
					}
					return
				}
				// not a lexical error (parse error / internal): the lexer
				// must still accept the source.
				if gotErr != nil {
					t.Fatalf("official did not report a lex error (%s) but golua54 did: %v",
						strings.TrimSpace(refOut), gotErr)
				}
				return
			}
			// clean official compile: golua54 must lex cleanly
			if gotErr != nil {
				t.Fatalf("official compiled cleanly but golua54 reported: %v", gotErr)
			}
		})
	}
	if cases == 0 {
		t.Errorf("no cases found in %s", dir)
	}
}
