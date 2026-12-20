package parser

import (
	"strconv"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/lexer"
)

// Semantic-analysis integration tests (PAR-006, ADR-0011): the parser drives
// internal/semantic at the official check points, so error Msg/Near/Line must
// match official Lua 5.4.9 exactly. Every expected value below was verified
// against the reference luac (~/code/lua-ref) before being pinned here.

// TestSemanticErrors pins the official semantic error messages. The "near"
// fragment is empty for the luaK_semerror family (const/close assignment,
// labels, gotos, break, attributes, to-be-closed) — official luaK_semerror
// clears the current token to drop "near X".
func TestSemanticErrors(t *testing.T) {
	tests := []struct {
		name     string
		src      string
		wantMsg  string
		wantNear string
		wantLine int
	}{
		{
			name:     "const local reassign",
			src:      "local x <const> = 1\nx = 2\n",
			wantMsg:  "attempt to assign to const variable 'x'",
			wantNear: "",
			wantLine: 2,
		},
		{
			name:     "const upvalue reassign in nested function",
			src:      "local x <const> = 1\nfunction f() x = 2 end\n",
			wantMsg:  "attempt to assign to const variable 'x'",
			wantNear: "",
			wantLine: 2,
		},
		{
			name:     "close local reassign",
			src:      "local x <close>\nx = 2\n",
			wantMsg:  "attempt to assign to const variable 'x'",
			wantNear: "",
			wantLine: 2,
		},
		{
			name:     "duplicate label (separated by a statement)",
			src:      "::x::\nlocal q = 1\n::x::\n",
			wantMsg:  "label 'x' already defined on line 1",
			wantNear: "",
			wantLine: 4,
		},
		{
			// official checkrepeated (lparser.c:1449-1456) reports the line
			// of the PREVIOUS definition; with consecutive labels the
			// greedy skip registers the inner one first, so the outer
			// reports "on line 2". Attachment is the token after the skip
			// (EOF, line 3). Probe 2026-12-19: official and golua54
			// identical ("dup.lua:3: label 'x' already defined on line 2").
			name:     "consecutive duplicate labels (inner registers first)",
			src:      "::x::\n::x::\n",
			wantMsg:  "label 'x' already defined on line 2",
			wantNear: "",
			wantLine: 3,
		},
		{
			name:     "goto with no visible label",
			src:      "goto L\n",
			wantMsg:  "no visible label 'L' for <goto> at line 1",
			wantNear: "",
			wantLine: 2,
		},
		{
			name:     "goto jumps into the scope of a local",
			src:      "goto L\nlocal x = 1\n::L::\nx = 2\n",
			wantMsg:  "<goto L> at line 1 jumps into the scope of local 'x'",
			wantNear: "",
			wantLine: 4,
		},
		{
			// goto.lua:72-77 shape with the label NOT last: the jumpscope
			// error raises from createlabel's solvegotos while the current
			// token is the statement after the label (line 5), mirroring
			// the official attach point. Probe 2026-12-19: identical
			// "gnb.lua:5: <goto l1> at line 2 jumps into the scope of
			// local 'a'".
			name:     "goto into local scope in do block (label not last)",
			src:      "do\n goto l1\n local a=1\n ::l1::\n print(a)\nend\n",
			wantMsg:  "<goto l1> at line 2 jumps into the scope of local 'a'",
			wantNear: "",
			wantLine: 5,
		},
		{
			name:     "break outside a loop",
			src:      "break\n",
			wantMsg:  "break outside loop at line 1",
			wantNear: "",
			wantLine: 2,
		},
		{
			name:     "unknown local attribute",
			src:      "local x <foo>\n",
			wantMsg:  "unknown attribute 'foo'",
			wantNear: "",
			wantLine: 2,
		},
		{
			name:     "multiple to-be-closed variables",
			src:      "local a <close>, b <close>\n",
			wantMsg:  "multiple to-be-closed variables in local list",
			wantNear: "",
			wantLine: 2,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msg, near, line := parseErrInfo(t, tt.src)
			if msg != tt.wantMsg {
				t.Errorf("Msg = %q, want %q", msg, tt.wantMsg)
			}
			if near != tt.wantNear {
				t.Errorf("Near = %q, want %q", near, tt.wantNear)
			}
			if line != tt.wantLine {
				t.Errorf("Line = %d, want %d", line, tt.wantLine)
			}
		})
	}
}

// TestSemanticOK pins programs that must parse cleanly — the semantic
// analysis must not produce false positives on valid Lua 5.4.
func TestSemanticOK(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{"break in while", "while true do break end"},
		{"break in numeric for", "for i = 1, 3 do break end"},
		{"break in generic for", "for k, v in pairs({}) do break end"},
		{"break in repeat", "repeat break until true"},
		{"nested break binds innermost", "while true do while true do break end end"},
		{"forward goto resolved", "goto L\n::L::"},
		{"backward goto resolved", "::L::\ngoto L"},
		{"goto to last-statement label with locals", "goto L\nlocal x = 1\n::L::"},
		// goto.lua:72-95 shapes — the official greedy skip (lparser.c:
		// 1462-1465) consumes ';'/nested-label no-ops after a label, so
		// block_follow sees the real block terminator and the goto stays
		// in scope. Official golden: all rc=0 (probe 2026-12-19).
		{"goto over local to label with trailing semicolon",
			"do goto l1 local a = 1 x = a ::l1::; end"},
		{"goto over local to nested labels",
			"do goto l1 goto l2 local x = 1 ::l1:: ; ::l2:: ;; end"},
		{"forward goto out of block to label after end",
			"while false do goto l4 goto l1 local x = 45 ::l1:: ;;; end\n::l4::"},
		{"consecutive labels parse in source order",
			"do ::a:: ::b:: ::c:: print(1) end"},
		{"const local is readable", "local x <const> = 1\nprint(x)"},
		{"const table field is assignable", "local t <const> = {}\nt.x = 1"},
		{"regular local reassign", "local x = 1\nx = 2"},
		{"shadowing a const with a regular local", "local x <const> = 1\ndo local x = 2 x = 3 end"},
		{"repeat body local visible in until", "repeat local x = 1 until x"},
		{"for control var not in scope of bounds", "local i = 5\nfor i = i, 3 do end"},
		{"label redefined after block end", "do ::L:: end\n::L::"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Parse(lexer.NewString(tt.src)); err != nil {
				t.Errorf("Parse(%q): unexpected error: %v", tt.src, err)
			}
		})
	}
}

// localNames builds "a1, a2, ..., aN".
func localNames(n int) string {
	names := make([]string, n)
	for i := range n {
		names[i] = "a" + strconv.Itoa(i+1)
	}
	return strings.Join(names, ", ")
}

// TestMaxVarsIntegration pins the official MAXVARS limit (200 locals per
// function) through the parser, including the "near" token that official
// errorlimit carries (luaX_syntaxerror, not luaK_semerror).
func TestMaxVarsIntegration(t *testing.T) {
	// Main chunk: 200 locals in one statement, then a 201st with '='.
	src := "local " + localNames(200) + "\nlocal b = 1\n"
	msg, near, line := parseErrInfo(t, src)
	want := "too many local variables (limit is 200) in main function"
	if msg != want {
		t.Errorf("main Msg = %q, want %q", msg, want)
	}
	if near != "'='" {
		t.Errorf("main Near = %q, want %q", near, "'='")
	}
	if line != 2 {
		t.Errorf("main Line = %d, want 2", line)
	}

	// Inside a function: "function at line N" uses the function's definition
	// line (the 'function' keyword's line for funcstat).
	src = "function f()\nlocal " + localNames(200) + "\nlocal b = 1\nend\n"
	msg, near, line = parseErrInfo(t, src)
	want = "too many local variables (limit is 200) in function at line 1"
	if msg != want {
		t.Errorf("func Msg = %q, want %q", msg, want)
	}
	if near != "'='" {
		t.Errorf("func Near = %q, want %q", near, "'='")
	}
	if line != 3 {
		t.Errorf("func Line = %d, want 3", line)
	}

	// Exactly 200 locals is fine (the limit is "> 200", not ">= 200").
	src = "local " + localNames(200) + "\n"
	if _, err := Parse(lexer.NewString(src)); err != nil {
		t.Errorf("200 locals should be OK, got %v", err)
	}
}
