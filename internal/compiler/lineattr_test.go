package compiler

import (
	"strconv"
	"strings"
	"testing"

	"golua54/internal/bytecode"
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
