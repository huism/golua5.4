package parser

import (
	"strconv"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/ast"
	"github.com/huism/golua54/internal/lexer"
)

// The grammar tests parse with the real lexer (test-only dependency: the
// production import graph stays parser -> token).

func parseDump(t *testing.T, src string) string {
	t.Helper()
	blk, err := Parse(lexer.NewString(src))
	if err != nil {
		t.Fatalf("Parse(%q): unexpected error: %v", src, err)
	}
	return ast.Dump(blk)
}

// parseErrInfo parses src, requires a *parser.Error, and returns its
// Msg/Near/Line.
func parseErrInfo(t *testing.T, src string) (msg, near string, line int) {
	t.Helper()
	_, err := Parse(lexer.NewString(src))
	if err == nil {
		t.Fatalf("Parse(%q): expected an error, got nil", src)
	}
	pe, ok := err.(*Error)
	if !ok {
		t.Fatalf("Parse(%q): err = %v (%T), want *parser.Error", src, err, err)
	}
	return pe.Msg, pe.Near, pe.Line
}

// TestParseGoldens pins the AST shape via ast.Dump for representative
// programs. Goldens follow the dump formats documented in ast/dump.go.
func TestParseGoldens(t *testing.T) {
	tests := []struct{ src, want string }{
		// blocks / empty statements
		{"", "(block)"},
		{"-- just a comment", "(block)"},
		{";;; local x = 1 ;;;", "(block (local (var x) (int 1)))"},
		{"x = 1 --[[c]]", "(block (assign (lhs (name x)) (rhs (int 1))))"},

		// assignments
		{"x = 1", "(block (assign (lhs (name x)) (rhs (int 1))))"},
		{"local a, b; a, b = 1, 2",
			"(block (local (var a) (var b)) (assign (lhs (name a) (name b)) (rhs (int 1) (int 2))))"},
		{"local t = {}; t.x, t[1], a.b = 1, f(), g",
			"(block (local (var t) (table)) " +
				"(assign (lhs (sel (name t) x) (index (name t) (int 1)) (sel (name a) b)) " +
				"(rhs (int 1) (call (name f)) (name g))))"},
		{"x = (1)", "(block (assign (lhs (name x)) (rhs (paren (int 1)))))"},

		// locals and attributes
		{"local x = 1, 2", "(block (local (var x) (int 1) (int 2)))"},
		{"local x <const> = 1", "(block (local (var x const) (int 1)))"},
		{"local x <close>", "(block (local (var x close)))"},
		{"local x", "(block (local (var x)))"},

		// calls and method calls
		{"f()", "(block (exprstmt (call (name f))))"},
		{"f(1, \"s\")", "(block (exprstmt (call (name f) (int 1) (str \"s\"))))"},
		{"t:m(1)", "(block (exprstmt (mcall (name t) m (int 1))))"},
		{"local t = {}; t:m(1)", "(block (local (var t) (table)) (exprstmt (mcall (name t) m (int 1))))"},
		{`print"hi" print{"t"}`,
			`(block (exprstmt (call (name print) (str "hi"))) ` +
				`(exprstmt (call (name print) (table (field (str "t"))))))`},
		{"x = a.b:c(1).d",
			"(block (assign (lhs (name x)) (rhs (sel (mcall (sel (name a) b) c (int 1)) d))))"},

		// blocks and loops
		{"do end", "(block (do (block)))"},
		{"while x do end", "(block (while (name x) (block)))"},
		{"repeat until x", "(block (repeat (block) (name x)))"},
		{"repeat local x = 1 until x",
			"(block (repeat (block (local (var x) (int 1))) (name x)))"},
		{"for i = 1, 10 do end", "(block (fornum i (int 1) (int 10) (block)))"},
		{"for i = 1, 10, 2 do end", "(block (fornum i (int 1) (int 10) (int 2) (block)))"},
		{"for k, v in pairs(t) do end",
			"(block (forin (names k v) (exprs (call (name pairs) (name t))) (block)))"},
		{"while true do break end", "(block (while (true) (block (break))))"},

		// if / elseif / else
		{"if 1 then elseif 2 then else end",
			"(block (if (int 1) (block) (if (int 2) (block)) (block)))"},
		{"if a then f() elseif c then g() else h() end",
			"(block (if (name a) (block (exprstmt (call (name f)))) (if (name c) (block (exprstmt (call (name g))))) (block (exprstmt (call (name h))))))"},

		// function definitions
		{"function f() end", "(block (funcstmt (name f) (func (block))))"},
		{"function a.b() end",
			"(block (funcstmt (sel (name a) b) (func (block))))"},
		{"function a:b() end",
			"(block (funcstmt (sel (name a) b) (method) (func (block))))"},
		{"function a.b.c:m(...) end",
			"(block (funcstmt (sel (sel (sel (name a) b) c) m) (method) (func (dots) (block))))"},
		{"function a.b.c:m(...) return ... end",
			"(block (funcstmt (sel (sel (sel (name a) b) c) m) (method) " +
				"(func (dots) (block (return (vararg))))))"},
		{"local function f(x) return x end",
			"(block (localfunc f (func (param x) (block (return (name x))))))"},
		{"local function f(...) return ... end",
			"(block (localfunc f (func (dots) (block (return (vararg))))))"},
		{"x = function() end", "(block (assign (lhs (name x)) (rhs (func (block)))))"},
		{"local function f() return function() return 1 end end",
			"(block (localfunc f (func (block (return (func (block (return (int 1)))))))))"},

		// labels and gotos
		{"::lbl:: goto lbl", "(block (label lbl) (goto lbl))"},
		{"do goto continue ::continue:: end",
			"(block (do (block (goto continue) (label continue))))"},
		// consecutive labels: labelStat's official greedy skip (lparser.c:
		// 1462-1465) routes nested '::l::' no-ops through statement(); the
		// parser queues them (pendingLabels) and statList drains them back
		// in source order, so the block's Stats keep the written sequence.
		{"do ::a:: ::b:: end", "(block (do (block (label a) (label b))))"},
		{"do ::a:: ; ::b:: ;; end", "(block (do (block (label a) (label b))))"},
		{"do ::a:: ::b:: ::c:: end",
			"(block (do (block (label a) (label b) (label c))))"},

		// returns
		{"return", "(block (return))"},
		{"return 1, 2;", "(block (return (int 1) (int 2)))"},
		{"return ...", "(block (return (vararg)))"},
		{"function f() return 1; end function g() return; end",
			"(block (funcstmt (name f) (func (block (return (int 1))))) (funcstmt (name g) (func (block (return)))))"},

		// table constructors
		{"x = {1, 2, [3] = 4, k = 5, [\"s\"] = 6; 7}",
			"(block (assign (lhs (name x)) (rhs (table (field (int 1)) (field (int 2)) (field (int 3) (int 4)) (field (str \"k\") (int 5)) (field (str \"s\") (int 6)) (field (int 7))))))"},
		{"x = { { { 1 } }, a = { b = { c = 2 } } }",
			"(block (assign (lhs (name x)) (rhs (table (field (table (field (table (field (int 1)))))) (field (str \"a\") (table (field (str \"b\") (table (field (str \"c\") (int 2))))))))))"},

		// literals
		{"x = nil", "(block (assign (lhs (name x)) (rhs (nil))))"},
		{"x = 0x10", "(block (assign (lhs (name x)) (rhs (int 16))))"},
		{"x = .5", "(block (assign (lhs (name x)) (rhs (float 0.5))))"},
		{"x = 1e2", "(block (assign (lhs (name x)) (rhs (float 100))))"},

		// operator precedence and associativity (official priority table)
		{"x = 1 + 2 * 3", "(block (assign (lhs (name x)) (rhs (binop + (int 1) (binop * (int 2) (int 3))))))"},
		{"x = 2 ^ 3 ^ 4", "(block (assign (lhs (name x)) (rhs (binop ^ (int 2) (binop ^ (int 3) (int 4))))))"},
		{"x = 1 .. 2 .. 3", "(block (assign (lhs (name x)) (rhs (binop .. (int 1) (binop .. (int 2) (int 3))))))"},
		{"x = 1 - 2 - 3", "(block (assign (lhs (name x)) (rhs (binop - (binop - (int 1) (int 2)) (int 3)))))"},
		{"x = 1 // 2 % 3 * 4 / 5 + 6",
			"(block (assign (lhs (name x)) (rhs (binop + (binop / (binop * (binop % (binop // (int 1) (int 2)) (int 3)) (int 4)) (int 5)) (int 6)))))"},
		{"x = not -#~1",
			"(block (assign (lhs (name x)) (rhs (unop not (unop - (unop # (unop ~ (int 1))))))))"},
		{"x = 1 < 2 and 3 or 4",
			"(block (assign (lhs (name x)) (rhs (binop or (binop and (binop < (int 1) (int 2)) (int 3)) (int 4)))))"},
		{"x = 1 << 2 >> 3 & 4 | 5 ~ 6",
			"(block (assign (lhs (name x)) (rhs " +
				"(binop | (binop & (binop >> (binop << (int 1) (int 2)) (int 3)) (int 4)) (binop ~ (int 5) (int 6))))))"},
		{"x = 1 == 2 ~= 3 < 4 <= 5 > 6 >= 7",
			"(block (assign (lhs (name x)) (rhs " +
				"(binop >= (binop > (binop <= (binop < (binop ~= (binop == (int 1) (int 2)) (int 3)) (int 4)) (int 5)) (int 6)) (int 7)))))"},
	}
	for _, tt := range tests {
		t.Run(tt.src, func(t *testing.T) {
			if got := parseDump(t, tt.src); got != tt.want {
				t.Errorf("Dump =\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

// TestParseBoolLiterals covers the true/false literals.
func TestParseBoolLiterals(t *testing.T) {
	if got, want := parseDump(t, "x = true"), "(block (assign (lhs (name x)) (rhs (true))))"; got != want {
		t.Errorf("Dump = %s, want %s", got, want)
	}
	if got, want := parseDump(t, "x = false"), "(block (assign (lhs (name x)) (rhs (false))))"; got != want {
		t.Errorf("Dump = %s, want %s", got, want)
	}
}

// TestParseErrors pins the exact official error messages (Msg/Near/Line)
// for the probe corpus captured from the Lua 5.4.9 reference (luac -o
// /dev/null; see docs/compatibility/). near == "" means the official
// message carries no "near" token.
func TestParseErrors(t *testing.T) {
	tests := []struct {
		src  string
		msg  string
		near string
		line int
	}{
		// unexpected symbol (primaryexp default)
		{"1", "unexpected symbol", "'1'", 1},
		{`"s"`, "unexpected symbol", `'"s"'`, 1},
		{"x = ", "unexpected symbol", "<eof>", 1},
		{"x = then", "unexpected symbol", "'then'", 1},
		// "a.1" lexes as Name + Flt(".1"); the float is not a suffix,
		// so suffixedexp stops and the expression statement is not a
		// call -> "syntax error" (NOT "<name> expected")
		{"a.1", "syntax error", "'.1'", 1},
		{"a.", "<name> expected", "<eof>", 1},
		{"goto 1", "<name> expected", "'1'", 1},
		{"goto", "<name> expected", "<eof>", 1},
		{"::1::", "<name> expected", "'1'", 1},
		{"a:1()", "<name> expected", "'1'", 1},
		// expression statements
		{"f 1", "syntax error", "'1'", 1},
		{"f", "syntax error", "<eof>", 1},
		{"(print(1))", "syntax error", "<eof>", 1},
		// assignment targets must be lvalues (official vkisvar)
		{"f() = 1", "syntax error", "'='", 1},
		{"(1) = 2", "syntax error", "'='", 1},
		// for
		{"for i do end", "'=' or 'in' expected", "'do'", 1},
		{"for i", "'=' or 'in' expected", "<eof>", 1},
		// funcname requires NAME before '(' in statement form
		{"function(1) end", "<name> expected", "'('", 1},
		{"function(..., x) end", "<name> expected", "'('", 1},
		// anonymous-function parlist messages
		{"x = function(1) end", "<name> or '...' expected", "'1'", 1},
		{"x = function(..., x) end", "')' expected", "','", 1},
		{"x = function(,) end", "<name> or '...' expected", "','", 1},
		{"x = function(a,) end", "<name> or '...' expected", "')'", 1},
		{"x = function\nreturn 1", "'(' expected", "'return'", 2},
		// vararg
		{"local function f() return ... end",
			"cannot use '...' outside a vararg function", "'...'", 1},
		// attributes (semantic-error family: no "near")
		{"local x <foo>", "unknown attribute 'foo'", "", 1},
		{"local x <foo", "'>' expected", "<eof>", 1},
		{"local x <close>, y <close>",
			"multiple to-be-closed variables in local list", "", 1},
		{"local x <close>, y <close> = 1, 2",
			"multiple to-be-closed variables in local list", "", 1},
		// return / block endings
		{"return 1 print(2)", "<eof> expected", "'print'", 1},
		{"do return 1 print(2) end", "'end' expected", "'print'", 1},
		// missing do/then
		{"while 1 print(2) do end", "'do' expected", "'print'", 1},
		{"if 1 print(2) then end end", "'then' expected", "'print'", 1},
		// dangling elseif / else (extra 'end' reaches the top level)
		{"if 1 then elseif 2 then end end", "<eof> expected", "'end'", 1},
		{"if 1 then else 2 end", "unexpected symbol", "'2'", 1},
		{"repeat until 1 end", "<eof> expected", "'end'", 1},
		{"repeat 1", "unexpected symbol", "'1'", 1},
		// constructors
		{"x = {a.b = 1}", "'}' expected", "'='", 1},
		{"x = {, 1}", "unexpected symbol", "','", 1},
		{"x = {; 1}", "unexpected symbol", "';'", 1},
		{"x = {1,", "unexpected symbol", "<eof>", 1},
		{`x = {"s" = 6}`, "'}' expected", "'='", 1},
		// missing closers
		{"x = a[1", "']' expected", "<eof>", 1},
		{"x = (1", "')' expected", "<eof>", 1},
		{"f(1", "')' expected", "<eof>", 1},
		{"function f() return 1", "'end' expected", "<eof>", 1},
		{"x = function() return 1", "'end' expected", "<eof>", 1},
		{"local function f() return 1", "'end' expected", "<eof>", 1},
		{"::x", "'::' expected", "<eof>", 1},
		{"::x:;", "'::' expected", "':'", 1},
		// complex check_match forms (official: line of the CLOSER's
		// expectation vs the line where the opener sat)
		{"do\nreturn 1\nprint(2)\nend",
			"'end' expected (to close 'do' at line 1)", "'print'", 3},
		{"f(\n1", "')' expected (to close '(' at line 1)", "<eof>", 2},
		{"function f()\nreturn 1",
			"'end' expected (to close 'function' at line 1)", "<eof>", 2},
		// Multi-line long-string tokens (CLI-003 K family, 2026-12-20):
		// the official error line is ls->linenumber — the line the current
		// token's lexing COMPLETED on. For a multi-line long string that
		// is the CLOSING line (verified against reference lua: "unexpected
		// symbol" reported at line 4 for a string spanning lines 3-4;
		// check_match mismatch reported at the string's closing line).
		{"x = [[a\nb]]\n[[c\nd]]\n", "unexpected symbol", "'[[c\nd]]'", 4},
		{"f(1\n[[a\nb]])\n", "')' expected (to close '(' at line 1)", "'[[a\nb]]'", 3},
		// Regression: EOF after a multi-line string keeps the lexer's
		// trailing-newline count (already matched before the fix).
		{"x = 1\ny = [[a\nb]] z\n", "syntax error", "<eof>", 4},
	}
	for _, tt := range tests {
		t.Run(tt.src, func(t *testing.T) {
			msg, near, line := parseErrInfo(t, tt.src)
			if msg != tt.msg || near != tt.near || line != tt.line {
				t.Errorf("got (%q, near %q, line %d), want (%q, near %q, line %d)",
					msg, near, line, tt.msg, tt.near, tt.line)
			}
		})
	}
}

// TestParseAccepts pins sources the official reference accepts (rc=0 in
// the probe corpus); they must parse without error.
func TestParseAccepts(t *testing.T) {
	srcs := []string{
		"",
		"local t = {...}",              // vararg at top level
		";;; local x = 1 ;;;",          // empty statements
		"return 1, 2, 3",               // multi-value return
		"local t = {}; t:m(1)",         // method call
		"local a, b; a, b = 1, 2",      // multi-assign
		"local x <const> = 1 print(x)", // const attribute
		"local x <close> = setmetatable({}, {__close=function() end})", // close
		"do goto continue ::continue:: end",                            // goto/label
		"while true do break end",                                      // break
		"for k, v in pairs({}) do end",                                 // generic for
		"for i = 1, 10, 2 do end",                                      // numeric for with step
		"local function f(...) return ... end",
		"local function f() return function() return 1 end end",
		"x = {1, 2, [3] = 4, k = 5, [\"s\"] = 6; 7}",
		`print"hi" print{"t"}`, // call sugar
		"x = 1 + 2 * 3 ^ 4 % 5 // 6 & 7 | 8 ~ 9 << 10 >> 11 .. 12 == 13 < 14 and 15 or 16",
		"x = not -#~1",
		"local x = 1 --[[c]]",
		"do ::a:: goto b ::b:: goto a end",
		"function f() return 1; end function g() return; end",
		"x = { { { 1 } }, a = { b = { c = 2 } } }",
		"function a.b.c:m(...) return ... end",
		"local t = {}; t.x, t[1], a.b = 1, f(), g",
		"if 1 then elseif 2 then else end",
		"repeat local x = 1 until x",
		"-- just a comment",
		"--[[ ok ]] local x = 1", // long comment
	}
	for _, src := range srcs {
		t.Run(src, func(t *testing.T) {
			if _, err := Parse(lexer.NewString(src)); err != nil {
				t.Fatalf("Parse(%q): unexpected error: %v", src, err)
			}
		})
	}
}

// TestDepthThresholds pins the official "C stack overflow" thresholds
// (probe-verified against the reference CLI; base depth 1, error when
// the depth reaches 200).
func TestDepthThresholds(t *testing.T) {
	nots := func(n int) string { return strings.Repeat("not ", n) }
	parens := func(n int) string { return strings.Repeat("(", n) + "1" + strings.Repeat(")", n) }
	dos := func(n int) string {
		return strings.Repeat("do ", n) + strings.Repeat("end ", n)
	}
	targets := func(n int) string {
		return strings.Repeat("a,", n-1) + "a = 1"
	}
	concat := func(n int) string { // n terms; names avoid the greedy
		// numeral-dot lexing ("1..1" is a malformed number)
		return "return x" + strings.Repeat("..x", n-1)
	}
	nestedTables := func(n int) string {
		return "x = " + strings.Repeat("{ ", n) + "1" + strings.Repeat(" }", n)
	}
	nestedFuncs := func(n int) string {
		return strings.Repeat("function f() ", n) + "return 1" + strings.Repeat(" end", n)
	}
	pureFuncs := func(n int) string {
		return strings.Repeat("function f() ", n) + strings.Repeat("end ", n)
	}
	consecLabels := func(n int) string { // n distinct consecutive labels
		parts := make([]string, n)
		for i := range n {
			parts[i] = "::l" + strconv.Itoa(i+1) + "::"
		}
		return strings.Join(parts, " ")
	}

	tests := []struct {
		name    string
		src     string
		wantErr bool
	}{
		// statement nesting: do^198 ok, do^199 errors (depth 1+N)
		{"do x198", dos(198), false},
		{"do x199", dos(199), true},
		// consecutive labels: labelStat's greedy skip recurses through
		// statement() (one enterlevel per nested label), so N labels reach
		// depth N+1 (probe 2026-12-19: official and golua54 both accept
		// 198 and both raise 'C stack overflow' at 199)
		{"labels x198", consecLabels(198), false},
		{"labels x199", consecLabels(199), true},
		// unary nesting: not^N 1 needs N+1 subexpr levels + stmt (depth N+3)
		{"not x196", "return " + nots(196) + "1", false},
		{"not x197", "return " + nots(197) + "1", true},
		{"not x196 assign", "x = " + nots(196) + "1", false},
		{"not x197 assign", "x = " + nots(197) + "1", true},
		// paren nesting: ( ^N 1 -> N+1 subexpr levels (depth N+3)
		{"parens x196", "x = " + parens(196), false},
		{"parens x197", "x = " + parens(197), true},
		// restassign recursion: N targets -> depth N+2
		{"targets x197", targets(197), false},
		{"targets x198", targets(198), true},
		// right-assoc concat chain: N terms -> N subexpr levels (depth N+2)
		{"concat x197", concat(197), false},
		{"concat x198", concat(198), true},
		// constructor nesting: N tables -> N+1 subexpr levels (depth N+3)
		{"tables x196", nestedTables(196), false},
		{"tables x197", nestedTables(197), true},
		// nested functions with return: N funcs -> depth N+3
		{"funcs x196", nestedFuncs(196), false},
		{"funcs x197", nestedFuncs(197), true},
		// nested functions without return: depth N+1
		{"pure funcs x198", pureFuncs(198), false},
		{"pure funcs x199", pureFuncs(199), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse(lexer.NewString(tt.src))
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected C stack overflow, got nil")
				}
				pe, ok := err.(*Error)
				if !ok {
					t.Fatalf("err = %v (%T), want *parser.Error", err, err)
				}
				if pe.Msg != "C stack overflow" || pe.Near != "" || pe.Line != 0 {
					t.Errorf("err = %+v, want bare 'C stack overflow'", pe)
				}
			} else if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

// TestLeftAssocUnlimited verifies that LEFT-associative operator chains
// do not grow the parser recursion (the RHS recursion stops at equal
// priority): official accepts 5000-term '+' chains, and so must we.
func TestLeftAssocUnlimited(t *testing.T) {
	n := 5000
	src := "x = 1" + strings.Repeat("+1", n)
	if _, err := Parse(lexer.NewString(src)); err != nil {
		t.Fatalf("left-assoc chain of %d: unexpected error: %v", n, err)
	}
	// sequential statements do not accumulate depth either (enterlevel
	// is balanced by leavelevel): verified officially with ';'x500.
	semis := strings.Repeat(";", 500) + "local x = 1"
	if _, err := Parse(lexer.NewString(semis)); err != nil {
		t.Fatalf("500 semicolons: unexpected error: %v", err)
	}
	// deeply sequential statements balance as well. Assignments (not local
	// declarations) are used so the fixture does not trip MAXVARS — the
	// official 200-local limit that semantic analysis now enforces (the
	// limit itself is covered by internal/semantic's TestMaxVars). The
	// depth-balance under test is independent of the statement kind.
	var seq strings.Builder
	for i := range 300 {
		seq.WriteString("x = ")
		seq.WriteString(strconv.Itoa(i))
		seq.WriteByte('\n')
	}
	if _, err := Parse(lexer.NewString(seq.String())); err != nil {
		t.Fatalf("300 sequential assignments: unexpected error: %v", err)
	}
}

// TestBlockPos pins the Block.Pos conventions: first statement's Pos for
// non-empty blocks, the enclosing construct's fallback for empty ones.
func TestBlockPos(t *testing.T) {
	blk, err := Parse(lexer.NewString("do\nx = 1\nend\ny = 2"))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	// top-level block: first statement is the do at line 1
	if blk.Pos.Line != 1 {
		t.Errorf("block Pos = %+v, want line 1", blk.Pos)
	}
	doStmt := blk.Stats[0].(*ast.DoStmt)
	if doStmt.Body.Pos.Line != 2 {
		t.Errorf("do body Pos = %+v, want line 2 (first statement)", doStmt.Body.Pos)
	}
	if len(doStmt.Body.Stats) != 1 || doStmt.Body.Stats[0].(*ast.AssignStmt).Pos.Line != 2 {
		t.Error("do body stats wrong")
	}

	// empty do-block falls back to the 'do' token (line 3 here)
	blk, err = Parse(lexer.NewString("do end"))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	doStmt = blk.Stats[0].(*ast.DoStmt)
	if doStmt.Body.Pos.Line != 1 || doStmt.Body.Pos.Col != 1 {
		t.Errorf("empty do body Pos = %+v, want {1 1} ('do' token)", doStmt.Body.Pos)
	}

	// empty main chunk: zero Pos
	blk, err = Parse(lexer.NewString(""))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if blk.Pos.Line != 0 || blk.Pos.Col != 0 {
		t.Errorf("empty chunk Pos = %+v, want {0 0}", blk.Pos)
	}
}

// TestFuncBodyWhereLines pins the 'where' line quirks of the official
// body(): they decide the SIMPLE vs COMPLEX check_match form for 'end'.
func TestFuncBodyWhereLines(t *testing.T) {
	// funcstat: where = FUNCTION keyword line (1); 'end' missing but the
	// error token is on line 1 -> simple form
	_, err := Parse(lexer.NewString("function f() return 1"))
	if err == nil {
		t.Fatal("expected error")
	}
	if pe := err.(*Error); pe.Msg != "'end' expected" {
		t.Errorf("funcstat: msg = %q, want simple form", pe.Msg)
	}
	// funcstat spanning lines: complex form anchored at the FUNCTION line
	_, err = Parse(lexer.NewString("function f()\nreturn 1"))
	if err == nil {
		t.Fatal("expected error")
	}
	if pe := err.(*Error); pe.Msg != "'end' expected (to close 'function' at line 1)" {
		t.Errorf("funcstat multiline: msg = %q", pe.Msg)
	}
	// anonymous function: where = line AFTER 'function'
	// 'function' on line 1, error token 'return' on line 2 -> the '('
	// check fires first with near 'return' (line 2)
	_, err = Parse(lexer.NewString("x = function\nreturn 1"))
	if err == nil {
		t.Fatal("expected error")
	}
	if pe := err.(*Error); pe.Msg != "'(' expected" || pe.Line != 2 {
		t.Errorf("anon: got (%q, line %d)", pe.Msg, pe.Line)
	}
}
