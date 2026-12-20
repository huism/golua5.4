package compiler

import (
	"strconv"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/bytecode"
)

// mainLineSeq returns the source-line attribution of each MAIN-chunk
// instruction, comma-separated in pc order. It reads Proto.LineAt directly
// so nested function prototypes (separate Proto objects) are excluded — the
// assertions below pin main-chunk line attribution only.
func mainLineSeq(p *bytecode.Proto) string {
	var b strings.Builder
	for pc := 0; pc < p.SizeCode(); pc++ {
		if pc > 0 {
			b.WriteString(",")
		}
		b.WriteString(strconv.Itoa(p.LineAt(pc)))
	}
	return b.String()
}

// TestMultiLineLineAttribution pins the official line-attribution rules for
// multi-line statements. The official stamps every instruction with
// ls->lastline (luaK_code -> savelineinfo, lcode.c:389), where lastline is
// the line of the last CONSUMED token (luaX_next, llex.c:565-573). Each case
// isolates one rule from that family; the expected sequences were extracted
// from the official Lua 5.4.9 `luac -l -l` main-chunk listing of the
// corresponding probe (golden-first), and the golua listing matches
// instruction-for-instruction (only the proto-identity rendering differs).
//
//	A  do-statement body: the trailing RETURN carries the do's 'end' line
//	   (official do-stat check_match(TK_END) advances lastline; the main
//	   chunk's RETURN rides it).
//	B  if-condition test jump carries the THEN line: test_then_block's
//	   checknext(TK_THEN) consumes THEN before luaK_goiftrue/goiffalse emit.
//	C  numeric for: FORPREP carries the DO line, the body-scope CLOSE carries
//	   the body's last line (forbody's leaveblock runs before forstat's
//	   check_match), and FORLOOP is luaK_fixline'd back to the header line.
//	D  break-special path: the escape JMP carries the break line; the
//	   enclosing while back jump carries the if's 'end' line (ifstat's
//	   check_match(END) advances lastline before whilestat's luaK_jumpto).
//	E  binary operator: the left operand's deferred discharge (GETI for b[1])
//	   carries the OPERATOR line — subexpr's luaX_next skips the operator
//	   before luaK_infix -> luaK_dischargevars emits it.
//	F  minimal if-end repro: the while back jump carries the if's 'end' line.
//	G  do-end repro: the while back jump carries the do's 'end' line.
//
// The H family pins the closing-delimiter / entry-line attribution rules
// (CLI-003 corpus probe 2026-12-20): every emission point stamps with the
// lastline the official lexer had reached there, so for multi-line
// expressions the DELIMITER lines decide —
//
//	H1 constructor entry: NEWTABLE/EXTRAARG are emitted before
//	   checknext('{'), so they carry the line of the token preceding '{'
//	   (here the '=' line), not the '{' line; the last list item's
//	   placement + SETLIST carry the '}' line (lastlistfield runs after
//	   check_match('}')).
//	H2 return-constructor: RETURN carries the last value's end ('}' line).
//	H3 call arguments: an intermediate argument's placement carries the ','
//	   line after it (explist: exp2nextreg after testnext(',')), the last
//	   argument's placement the ')' line (funcargs closes it after
//	   check_match(')')), CALL is fixline'd to the opener line.
//	H4 table list fields: field i's placement carries the separator line
//	   after it (closelistfield runs after the do-while's testnext(sep)),
//	   the last field's placement + SETLIST the '}' line.
//	H6 fieldsel: the deferred GETFIELD (discharged by storevar) carries
//	   the NAME line — fieldsel's codename advances lastline past the base.
//	H7 method call: SELF carries the NAME line (codename before luaK_self),
//	   the last argument the ')' line, CALL the opener line.
//	H8 to-be-closed: TBC and the block-exit CLOSE carry the value's end
//	   (the ')' line); CLOSE runs in leaveblock before check_match(END).
//	H9 assignment '=' line: restassign's checknext('=') advances lastline,
//	   so the RHS constructor's NEWTABLE entry carries the '=' line (not
//	   the statement-start line); SETI carries the RHS end.
//	H10 parenthesized expression: primaryexp discharges after
//	   check_match(')'), so the GETI carries the ')' line.
//	H11 index in return: the GETI discharge (retstat's exp2anyreg) carries
//	   the ']' line.
func TestMultiLineLineAttribution(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string // official main-chunk line sequence
	}{
		{"A-do-return-endline", "local x = 1\ndo\nx = 2\nend\n", "1,1,3,4"},
		{"B-if-then-line", "if x\nthen\ny = 1\nend\n", "1,2,2,2,3,4"},
		{"C-for-prep-close-loop", "for i = 1, 2\ndo\nlocal f = function() return i end\nend\n", "1,1,1,1,2,3,3,1,4"},
		{"D-break-special-and-if-end", "while true do\nif x then\nbreak\na = 1\nend\nend\n", "1,2,2,2,3,4,5,6"},
		{"E-binop-operator-line", "local b = {1}\nlocal c = b[1]\n+\nb[1]\n", "1,1,1,1,1,3,4,3,3,4"},
		{"F-if-end-backjump", "while true do\nif x then\na = 1\nend\nend\n", "1,2,2,2,3,4,5"},
		{"G-do-end-backjump", "while true do\ndo\na = 1\nend\nend\n", "1,3,4,5"},
		// H family: closing-delimiter / entry-line attribution (official
		// sequences extracted from `luac -l -l` of the standalone probes
		// /tmp/lineattr/h*.lua, 2026-12-20).
		{"H1-newtable-entry-eqline", "local x =\n{\n1\n}\n", "1,1,1,4,4,4"},
		{"H2-return-constructor-endline", "local t = {}\nreturn {\n1\n}\n", "1,1,1,2,2,4,4,4,4"},
		{"H3-call-arg-sep-lines", "local function f() end\nf(\n1\n,\n2\n)\n", "1,1,2,4,6,2,6"},
		{"H4-table-list-sep-lines", "local t = {\n1\n,\n2\n}\n", "1,1,1,3,5,5,5"},
		{"H6-fieldsel-name-line", "local t = {}\nt = t\n.x\n", "1,1,1,3,3"},
		{"H7-method-self-name-line", "local o = {}\nfunction o:m() end\no\n:m(\n1\n)\n", "1,1,1,2,2,4,6,4,6"},
		{"H8-tbc-value-endline", "local s = {}\ndo\nlocal x <close> = s.g(\n1\n)\nend\n", "1,1,1,3,5,3,5,5,6"},
		{"H9-assign-eqline-newtable", "local a, b = {}, {}\na[\n1\n] =\n{2}\n", "1,1,1,1,1,4,4,5,5,5,5"},
		{"H10-paren-discharge-endline", "local t = {}\nlocal v = (t[\n1\n]\n)\n", "1,1,1,5,5"},
		{"H11-return-index-endline", "local t = {}\nreturn t\n[\n1\n]\n", "1,1,1,5,5,5"},
		// K family: multi-line long-string tokens (CLI-003 defect family,
		// 2026-12-20). The official lastline after luaX_next consumes a
		// token is the line its lexing COMPLETED on: read_long_string
		// advances ls->linenumber per embedded newline (inclinenumber,
		// llex.c), so a multi-line long string carries its END line into
		// every stamp that follows — the LOADK materialization, the
		// funcargs entry `line` capture (CALL fixline for the string
		// sugar), and the block-exit RETURN. Sequences extracted from
		// official `luac -l -p` (main chunk only).
		{"K1-loadk-string-endline", "local s = [[a\nb]]\n", "1,2,2"},
		{"K2-second-loadk-endline", "local s = 5\nlocal t = [[a\nb]]\n", "1,1,3,3"},
		{"K3-call-arg-string-endline", "local function f() end\nf([[a\nb]])\n", "1,1,2,3,2,3"},
		{"K4-constructor-string-endline", "local t = {}\nt = {[[a\nb]]}\n", "1,1,1,2,2,3,3,3,3"},
		{"K5-return-string-endline", "local t = {}\nreturn [[a\nb]]\n", "1,1,1,3,3,3"},
		{"K6-method-arg-string-endline", "local o = {}\nfunction o:m() end\no:m([[a\nb]])\n", "1,1,1,2,2,3,4,3,4"},
		{"K7-assign-string-endline", "local t = {}\nt[\n1\n] =\n[[a\nb]]\n", "1,1,1,6,6"},
		{"K8-leading-newline-endline", "local s = [[\na\nb]]\n", "1,3,3"},
		{"K9-level2-bracket-endline", "local s = [==[a\nb]==]\n", "1,2,2"},
		{"K10-following-statement-lines", "local s = [[a\nb]]\nlocal u = s\nprint(u)\n", "1,2,3,4,4,4,4"},
		{"K11-sugar-fixline-endline", "local function f() end\nf[[a\nb]]\n", "1,1,2,3,3,3"},
		{"K12-method-sugar-fixline-endline", "local o = {}\nfunction o:m() end\no:m[[a\nb]]\n", "1,1,1,2,2,3,4,4,4"},
		// Review wave 2 (PRJ-016, 2026-12-20): forlist explist attribution
		// (F2) + short-string line continuations (L1). K13 sequences from the
		// official `luac -l -l` of /tmp/fl.lua; K14 from /tmp/cont4.lua; K15
		// from /tmp/cont6.lua ('\' continuation and '\z' zap both advance
		// ls->linenumber, llex.c:406-407/415).
		{"K13-forlist-explist-endline", "for k,v in [[\na]] do break end\n", "1,2,2,2,2,2,2,2,2"},
		{"K14-continuation-endline", "local s = \"abc\\\ndef\"\n", "1,2,2"},
		{"K15-zap-continuation-endline", "local s = \"a\\z\n   b\"\n", "1,2,2"},
		// Regressions pinned alongside the K family: these already matched
		// before the end-line fix (single-line openers, or no long string
		// involved) and must stay byte-exact.
		{"KO-call-opener-nextline", "local function f() end\nf\n(1)\n", "1,1,2,3,3,3"},
		{"KM2-method-opener-nextline", "local o = {}\nfunction o:m() end\no:m\n(1)\n", "1,1,1,2,2,3,4,4,4"},
		{"KN-literal-nextline", "local x =\n1\n", "1,2,2"},
		{"KN2-recfield-lookahead", "local t = {\nx\n= 1\n}\n", "1,1,1,3,4"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, err := compileMainSource(t, tc.src)
			if err != nil {
				t.Fatalf("compile %q: %v", tc.src, err)
			}
			if got := mainLineSeq(p); got != tc.want {
				t.Errorf("line attribution mismatch\nsrc:  %q\ngot:  %s\nwant: %s", tc.src, got, tc.want)
			}
		})
	}
}
