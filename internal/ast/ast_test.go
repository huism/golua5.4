package ast

import (
	"math"
	"reflect"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// Construction helpers (test-only): nodes are plain structs; the parser
// (PAR-002) will fill them from source. Positions here are placeholders —
// Dump does not record positions, and Walk-order tests do not depend on
// them.
// ---------------------------------------------------------------------------

func pos(line, col int) Pos { return Pos{Line: line, Col: col} }

func nameE(s string) *NameExpr    { return &NameExpr{Pos: pos(1, 1), Name: s} }
func intE(v int64) *IntExpr       { return &IntExpr{Pos: pos(1, 1), Value: v} }
func floatE(v float64) *FloatExpr { return &FloatExpr{Pos: pos(1, 1), Value: v} }
func strE(s string) *StringExpr   { return &StringExpr{Pos: pos(1, 1), Value: s} }
func boolE(v bool) *BoolExpr      { return &BoolExpr{Pos: pos(1, 1), Value: v} }
func blk(stats ...Stmt) *Block    { return &Block{Pos: pos(1, 1), Stats: stats} }
func callE(fn Expr, args ...Expr) *CallExpr {
	return &CallExpr{Pos: pos(1, 1), Fn: fn, Args: args}
}

// stmtE wraps a call in the only expression-statement form Lua 5.4
// allows (bare expressions are not statements — verified against the
// reference).
func stmtE(x Expr) *ExprStmt { return &ExprStmt{Pos: pos(1, 1), X: x} }
func paramE(s string) *Param { return &Param{Pos: pos(1, 1), Name: s} }

// label returns a short, stable identifier for a node type ("NameExpr",
// "DoStmt", ...), used to assert walk order.
func label(n Node) string {
	return strings.TrimPrefix(reflect.TypeOf(n).String(), "*ast.")
}

// collector records the labels of visited nodes.
type collector struct {
	seen []string
}

func (c *collector) Visit(n Node) { c.seen = append(c.seen, label(n)) }

func (c *collector) String() string { return strings.Join(c.seen, " ") }

// ---------------------------------------------------------------------------
// Operator / attribute strings
// ---------------------------------------------------------------------------

func TestOperatorStrings(t *testing.T) {
	unary := []struct {
		op   UnaryOp
		want string
	}{
		{OpNot, "not"}, {OpMinus, "-"}, {OpLen, "#"}, {OpBNot, "~"},
		{UnaryOp(99), "UnaryOp(?)"},
	}
	for _, tt := range unary {
		if got := tt.op.String(); got != tt.want {
			t.Errorf("UnaryOp(%d).String() = %q, want %q", tt.op, got, tt.want)
		}
	}
	binary := []struct {
		op   BinaryOp
		want string
	}{
		{OpAdd, "+"}, {OpSub, "-"}, {OpMul, "*"}, {OpDiv, "/"},
		{OpIDiv, "//"}, {OpMod, "%"}, {OpPow, "^"}, {OpConcat, ".."},
		{OpShl, "<<"}, {OpShr, ">>"}, {OpBand, "&"}, {OpBor, "|"},
		{OpBXor, "~"}, {OpEq, "=="}, {OpNe, "~="}, {OpLt, "<"},
		{OpLe, "<="}, {OpGt, ">"}, {OpGe, ">="}, {OpAnd, "and"},
		{OpOr, "or"}, {BinaryOp(99), "BinaryOp(?)"},
	}
	for _, tt := range binary {
		if got := tt.op.String(); got != tt.want {
			t.Errorf("BinaryOp(%d).String() = %q, want %q", tt.op, got, tt.want)
		}
	}
	attrs := []struct {
		attr Attr
		want string
	}{
		{AttrNone, ""}, {AttrConst, "const"}, {AttrClose, "close"},
		{Attr(99), "Attr(?)"},
	}
	for _, tt := range attrs {
		if got := tt.attr.String(); got != tt.want {
			t.Errorf("Attr(%d).String() = %q, want %q", tt.attr, got, tt.want)
		}
	}
}

// ---------------------------------------------------------------------------
// Walk
// ---------------------------------------------------------------------------

// TestWalkPreOrder visits a tree containing every node type at least once
// and asserts the exact pre-order sequence (source order among siblings).
func TestWalkPreOrder(t *testing.T) {
	// A tree exercising every node kind:
	//   do
	//     local x <const> = 1, y = "s"
	//     local function f(a, ...) return ... end
	//     function t.m:b(1) end
	//     t.f = {1, k = 2, [3] = x}
	//     o:m(2)
	//     if x then x() elseif y then y() else z() end
	//     while x do repeat ::l:: goto l until y end
	//     for i = 1, 2, 3 do end
	//     for k, v in f(x) do break end
	//     x = a.b[c]
	//     return
	tree := blk(
		&DoStmt{Pos: pos(1, 1), Body: blk(
			&LocalAssignStmt{Pos: pos(2, 3),
				Vars:   []LocalVar{{Pos: pos(2, 9), Name: "x", Attr: AttrConst}, {Pos: pos(2, 20), Name: "y"}},
				Values: []Expr{intE(1), strE("s")}},
			&LocalFuncStmt{Pos: pos(3, 3), Name: "f",
				Func: &FuncExpr{Pos: pos(3, 17),
					Params:   []*Param{paramE("a")},
					VarParam: true,
					Body:     blk(&ReturnStmt{Pos: pos(3, 30), Values: []Expr{&VarargExpr{Pos: pos(3, 38)}}})}},
			&FuncStmt{Pos: pos(4, 3), Method: true,
				Target: &SelectorExpr{Pos: pos(4, 12), X: nameE("t"), Sel: "m"},
				Func:   &FuncExpr{Pos: pos(4, 15), Params: []*Param{paramE("b")}, Body: blk()}},
			&AssignStmt{Pos: pos(5, 3),
				Targets: []Expr{&SelectorExpr{Pos: pos(5, 3), X: nameE("t"), Sel: "f"}},
				Values: []Expr{&TableExpr{Pos: pos(5, 9), Fields: []Field{
					{Pos: pos(5, 10), Val: intE(1)},
					{Pos: pos(5, 13), Key: strE("k"), Val: intE(2)},
					{Pos: pos(5, 19), Key: intE(3), Val: nameE("x")},
				}}}},
			&ExprStmt{Pos: pos(6, 3), X: &MethodCallExpr{Pos: pos(6, 3), Obj: nameE("o"), Name: "m", Args: []Expr{intE(2)}}},
			&IfStmt{Pos: pos(7, 3), Cond: nameE("x"), Then: blk(stmtE(callE(nameE("x")))),
				ElseIf: &IfStmt{Pos: pos(7, 14), Cond: nameE("y"), Then: blk(stmtE(callE(nameE("y")))),
					Else: blk(stmtE(callE(nameE("z"))))}},
			&WhileStmt{Pos: pos(8, 3), Cond: nameE("x"), Body: blk(
				&RepeatStmt{Pos: pos(8, 15), Cond: nameE("y"), Body: blk(
					&LabelStmt{Pos: pos(8, 23), Name: "l"},
					&GotoStmt{Pos: pos(8, 28), Name: "l"})})},
			&ForNumStmt{Pos: pos(9, 3), Var: "i", Start: intE(1), Limit: intE(2), Step: intE(3), Body: blk()},
			&ForInStmt{Pos: pos(10, 3), Names: []string{"k", "v"}, Explist: []Expr{callE(nameE("f"), nameE("x"))},
				Body: blk(&BreakStmt{Pos: pos(10, 20)})},
			&AssignStmt{Pos: pos(11, 3),
				Targets: []Expr{&SelectorExpr{Pos: pos(11, 3), X: nameE("x"), Sel: "dummy"}},
				Values:  []Expr{&IndexExpr{Pos: pos(11, 9), X: &SelectorExpr{Pos: pos(11, 9), X: nameE("a"), Sel: "b"}, Key: nameE("c")}}},
			&ReturnStmt{Pos: pos(12, 3)},
		)},
	)

	c := &collector{}
	Walk(tree, c)
	want := strings.Join([]string{
		// block > do > block
		"Block", "DoStmt", "Block",
		// local assign (values only; LocalVar entries are not walked)
		"LocalAssignStmt", "IntExpr", "StringExpr",
		// local function: func > param, body > return > vararg
		"LocalFuncStmt", "FuncExpr", "Param", "Block", "ReturnStmt", "VarargExpr",
		// funcstmt: target(sel > name), func > param, body
		"FuncStmt", "SelectorExpr", "NameExpr", "FuncExpr", "Param", "Block",
		// assign: target(sel > name), value(table > field(int) field(str int) field(int name))
		"AssignStmt", "SelectorExpr", "NameExpr", "TableExpr",
		"Field", "IntExpr",
		"Field", "StringExpr", "IntExpr",
		"Field", "IntExpr", "NameExpr",
		// exprstmt > mcall > obj-name, arg-int
		"ExprStmt", "MethodCallExpr", "NameExpr", "IntExpr",
		// if: cond, then > block > exprstmt > call > name;
		// elseif: cond, then, else
		"IfStmt", "NameExpr", "Block", "ExprStmt", "CallExpr", "NameExpr",
		"IfStmt", "NameExpr", "Block", "ExprStmt", "CallExpr", "NameExpr", "Block", "ExprStmt", "CallExpr", "NameExpr",
		// while: cond, body > block > repeat: body > block > label, goto
		"WhileStmt", "NameExpr", "Block", "RepeatStmt", "Block", "LabelStmt", "GotoStmt", "NameExpr",
		// fornum: start, limit, step, body
		"ForNumStmt", "IntExpr", "IntExpr", "IntExpr", "Block",
		// forin: exprs > call > fn-name, arg-name; body > block > break
		"ForInStmt", "CallExpr", "NameExpr", "NameExpr", "Block", "BreakStmt",
		// assign: target(sel name), value(index > sel(name b) > name c)
		"AssignStmt", "SelectorExpr", "NameExpr", "IndexExpr", "SelectorExpr", "NameExpr", "NameExpr",
		// return (bare)
		"ReturnStmt",
	}, " ")
	if c.String() != want {
		t.Errorf("walk order:\n got: %s\nwant: %s", c.String(), want)
	}
}

// pruner visits everything but does not descend into nodes labeled stopAt.
type pruner struct {
	collector
	stopAt string
}

func (p *pruner) Inspect(n Node) bool { return label(n) != p.stopAt }

func TestWalkInspectorPrunes(t *testing.T) {
	tree := blk(
		&AssignStmt{Pos: pos(1, 1), Targets: []Expr{nameE("x")}, Values: []Expr{intE(1)}},
		&ExprStmt{Pos: pos(2, 1), X: callE(nameE("f"), intE(2))},
	)
	// Pruning at the ExprStmt label visits the ExprStmt itself but skips
	// its subtree (the call and its arguments).
	p := &pruner{stopAt: "ExprStmt"}
	Walk(tree, p)
	want := "Block AssignStmt NameExpr IntExpr ExprStmt"
	if p.String() != want {
		t.Errorf("pruned walk:\n got: %s\nwant: %s", p.String(), want)
	}
}

func TestWalkNilAndOptionalSlots(t *testing.T) {
	c := &collector{}
	Walk(nil, c) // no-op
	if len(c.seen) != 0 {
		t.Errorf("Walk(nil) visited %v", c.seen)
	}
	// Optional slots: IfStmt without elseif/else, ForNumStmt without step,
	// positional Field without key, LocalAssignStmt without values.
	tree := blk(
		&IfStmt{Pos: pos(1, 1), Cond: nameE("a"), Then: blk()},
		&ForNumStmt{Pos: pos(2, 1), Var: "i", Start: intE(1), Limit: intE(2), Body: blk()},
		&AssignStmt{Pos: pos(3, 1),
			Targets: []Expr{&TableExpr{Pos: pos(3, 5), Fields: []Field{{Pos: pos(3, 6), Val: intE(1)}}}},
			Values:  []Expr{intE(9)}},
		&LocalAssignStmt{Pos: pos(4, 1), Vars: []LocalVar{{Pos: pos(4, 7), Name: "x"}}},
	)
	Walk(tree, c)
	want := "Block IfStmt NameExpr Block ForNumStmt IntExpr IntExpr Block " +
		"AssignStmt TableExpr Field IntExpr IntExpr LocalAssignStmt"
	if c.String() != want {
		t.Errorf("optional-slot walk:\n got: %s\nwant: %s", c.String(), want)
	}
}

// ---------------------------------------------------------------------------
// Dump
// ---------------------------------------------------------------------------

func TestDumpGoldens(t *testing.T) {
	tests := []struct {
		name string
		node Node
		want string
	}{
		// --- blocks and simple statements ---
		{"empty-block", blk(), "(block)"},
		{"assign-single",
			&AssignStmt{Pos: pos(1, 1), Targets: []Expr{nameE("x")}, Values: []Expr{intE(1)}},
			"(assign (lhs (name x)) (rhs (int 1)))"},
		{"assign-multi",
			&AssignStmt{Pos: pos(1, 1),
				Targets: []Expr{nameE("a"), nameE("b")},
				Values:  []Expr{callE(nameE("f"))}},
			"(assign (lhs (name a) (name b)) (rhs (call (name f))))"},
		{"local-no-values",
			&LocalAssignStmt{Pos: pos(1, 1), Vars: []LocalVar{{Pos: pos(1, 7), Name: "x"}}},
			"(local (var x))"},
		{"local-attrs",
			&LocalAssignStmt{Pos: pos(1, 1),
				Vars: []LocalVar{
					{Pos: pos(1, 7), Name: "x", Attr: AttrClose},
					{Pos: pos(1, 20), Name: "y", Attr: AttrConst}},
				Values: []Expr{intE(1), intE(2)}},
			"(local (var x close) (var y const) (int 1) (int 2))"},
		{"exprstmt-call",
			&ExprStmt{Pos: pos(1, 1), X: callE(nameE("print"), strE("hi"))},
			"(exprstmt (call (name print) (str \"hi\")))"},
		{"do", &DoStmt{Pos: pos(1, 1), Body: blk(&BreakStmt{Pos: pos(1, 6)})},
			"(do (block (break)))"},
		{"while",
			&WhileStmt{Pos: pos(1, 1), Cond: boolE(true), Body: blk()},
			"(while (true) (block))"},
		{"repeat",
			&RepeatStmt{Pos: pos(1, 1), Body: blk(), Cond: nameE("x")},
			"(repeat (block) (name x))"},
		{"fornum-no-step",
			&ForNumStmt{Pos: pos(1, 1), Var: "i", Start: intE(1), Limit: intE(10), Body: blk()},
			"(fornum i (int 1) (int 10) (block))"},
		{"fornum-step",
			&ForNumStmt{Pos: pos(1, 1), Var: "i", Start: intE(1), Limit: intE(10), Step: intE(2), Body: blk()},
			"(fornum i (int 1) (int 10) (int 2) (block))"},
		{"forin",
			&ForInStmt{Pos: pos(1, 1), Names: []string{"k", "v"},
				Explist: []Expr{callE(nameE("pairs"), nameE("t"))}, Body: blk()},
			"(forin (names k v) (exprs (call (name pairs) (name t))) (block))"},
		{"if-minimal",
			&IfStmt{Pos: pos(1, 1), Cond: nameE("a"), Then: blk()},
			"(if (name a) (block))"},
		{"if-elseif-else",
			&IfStmt{Pos: pos(1, 1), Cond: nameE("a"), Then: blk(stmtE(callE(nameE("b")))),
				ElseIf: &IfStmt{Pos: pos(1, 12), Cond: nameE("c"), Then: blk(stmtE(callE(nameE("d")))),
					Else: blk(stmtE(callE(nameE("e"))))}},
			"(if (name a) (block (exprstmt (call (name b)))) " +
				"(if (name c) (block (exprstmt (call (name d)))) (block (exprstmt (call (name e))))))"},
		{"funcstmt-name",
			&FuncStmt{Pos: pos(1, 1), Target: nameE("f"),
				Func: &FuncExpr{Pos: pos(1, 12), Body: blk()}},
			"(funcstmt (name f) (func (block)))"},
		{"funcstmt-dot",
			&FuncStmt{Pos: pos(1, 1),
				Target: &SelectorExpr{Pos: pos(1, 10), X: nameE("t"), Sel: "a"},
				Func:   &FuncExpr{Pos: pos(1, 13), Body: blk()}},
			"(funcstmt (sel (name t) a) (func (block)))"},
		{"funcstmt-method",
			&FuncStmt{Pos: pos(1, 1), Method: true,
				Target: &SelectorExpr{Pos: pos(1, 10), X: nameE("t"), Sel: "m"},
				Func:   &FuncExpr{Pos: pos(1, 13), Body: blk()}},
			"(funcstmt (sel (name t) m) (method) (func (block)))"},
		{"label-goto",
			blk(&LabelStmt{Pos: pos(1, 1), Name: "l"}, &GotoStmt{Pos: pos(2, 1), Name: "l"}),
			"(block (label l) (goto l))"},
		{"return-bare", &ReturnStmt{Pos: pos(1, 1)}, "(return)"},
		{"return-values",
			&ReturnStmt{Pos: pos(1, 1), Values: []Expr{intE(1), callE(nameE("f"))}},
			"(return (int 1) (call (name f)))"},

		// --- expressions ---
		{"literals",
			blk(&ExprStmt{Pos: pos(1, 1), X: &NilExpr{Pos: pos(1, 1)}},
				&ExprStmt{Pos: pos(2, 1), X: boolE(false)},
				&ExprStmt{Pos: pos(3, 1), X: floatE(1.5)},
				&ExprStmt{Pos: pos(4, 1), X: strE("a\"b\nc")},
				&ExprStmt{Pos: pos(5, 1), X: &VarargExpr{Pos: pos(5, 1)}}),
			"(block (exprstmt (nil)) (exprstmt (false)) (exprstmt (float 1.5)) " +
				"(exprstmt (str \"a\\\"b\\nc\")) (exprstmt (vararg)))"},
		{"float-inf", &ExprStmt{Pos: pos(1, 1), X: floatE(math.Inf(1))},
			"(exprstmt (float +Inf))"},
		{"paren",
			&ExprStmt{Pos: pos(1, 1), X: &ParenExpr{Pos: pos(1, 1), X: nameE("x")}},
			"(exprstmt (paren (name x)))"},
		{"unops",
			blk(&ExprStmt{Pos: pos(1, 1), X: &UnaryExpr{Pos: pos(1, 1), Op: OpNot, X: boolE(true)}},
				&ExprStmt{Pos: pos(2, 1), X: &UnaryExpr{Pos: pos(2, 1), Op: OpMinus, X: nameE("x")}},
				&ExprStmt{Pos: pos(3, 1), X: &UnaryExpr{Pos: pos(3, 1), Op: OpLen, X: nameE("t")}},
				&ExprStmt{Pos: pos(4, 1), X: &UnaryExpr{Pos: pos(4, 1), Op: OpBNot, X: intE(1)}}),
			"(block (exprstmt (unop not (true))) (exprstmt (unop - (name x))) " +
				"(exprstmt (unop # (name t))) (exprstmt (unop ~ (int 1))))"},
		{"binop-precedence",
			// a + b * c  =>  (binop + a (binop * b c))
			&ExprStmt{Pos: pos(1, 1),
				X: &BinaryExpr{Pos: pos(1, 1), Op: OpAdd,
					L: nameE("a"),
					R: &BinaryExpr{Pos: pos(1, 5), Op: OpMul, L: nameE("b"), R: nameE("c")}}},
			"(exprstmt (binop + (name a) (binop * (name b) (name c))))"},
		{"unm-pow",
			// -x^2  =>  (- is applied to (x^2)): ^ binds tighter than unary
			&ExprStmt{Pos: pos(1, 1),
				X: &UnaryExpr{Pos: pos(1, 1), Op: OpMinus,
					X: &BinaryExpr{Pos: pos(1, 2), Op: OpPow, L: nameE("x"), R: intE(2)}}},
			"(exprstmt (unop - (binop ^ (name x) (int 2))))"},
		{"concat-right-assoc",
			// a..b..c => (binop .. a (binop .. b c))
			&ExprStmt{Pos: pos(1, 1),
				X: &BinaryExpr{Pos: pos(1, 1), Op: OpConcat,
					L: nameE("a"),
					R: &BinaryExpr{Pos: pos(1, 3), Op: OpConcat, L: nameE("b"), R: nameE("c")}}},
			"(exprstmt (binop .. (name a) (binop .. (name b) (name c))))"},
		{"index-selector",
			&ExprStmt{Pos: pos(1, 1),
				X: &IndexExpr{Pos: pos(1, 1),
					X:   &SelectorExpr{Pos: pos(1, 1), X: nameE("t"), Sel: "f"},
					Key: intE(1)}},
			"(exprstmt (index (sel (name t) f) (int 1)))"},
		{"table-fields",
			&ExprStmt{Pos: pos(1, 1),
				X: &TableExpr{Pos: pos(1, 1), Fields: []Field{
					{Pos: pos(1, 2), Val: intE(1)},
					{Pos: pos(1, 5), Key: strE("k"), Val: intE(2)},
					{Pos: pos(1, 11), Key: intE(3), Val: nameE("x")},
				}}},
			"(exprstmt (table (field (int 1)) (field (str \"k\") (int 2)) (field (int 3) (name x))))"},
		{"empty-table",
			&ExprStmt{Pos: pos(1, 1), X: &TableExpr{Pos: pos(1, 1)}},
			"(exprstmt (table))"},
		{"call-no-args",
			&ExprStmt{Pos: pos(1, 1), X: callE(nameE("f"))},
			"(exprstmt (call (name f)))"},
		{"mcall",
			&ExprStmt{Pos: pos(1, 1),
				X: &MethodCallExpr{Pos: pos(1, 1), Obj: nameE("o"), Name: "m", Args: []Expr{intE(1)}}},
			"(exprstmt (mcall (name o) m (int 1)))"},
		{"chained-call",
			// f():g()
			&ExprStmt{Pos: pos(1, 1),
				X: &MethodCallExpr{Pos: pos(1, 3),
					Obj:  callE(nameE("f")),
					Name: "g"}},
			"(exprstmt (mcall (call (name f)) g))"},
		{"func-no-params",
			&ExprStmt{Pos: pos(1, 1),
				X: &FuncExpr{Pos: pos(1, 1),
					Body: blk(&ReturnStmt{Pos: pos(2, 1), Values: []Expr{intE(1)}})}},
			"(exprstmt (func (block (return (int 1)))))"},
		{"func-params-dots",
			&ExprStmt{Pos: pos(1, 1),
				X: &FuncExpr{Pos: pos(1, 1),
					Params:   []*Param{paramE("a"), paramE("b")},
					VarParam: true,
					Body:     blk()}},
			"(exprstmt (func (param a) (param b) (dots) (block)))"},
		{"func-no-params-no-dots",
			&ExprStmt{Pos: pos(1, 1),
				X: &FuncExpr{Pos: pos(1, 1), Body: blk()}},
			"(exprstmt (func (block)))"},
		{"localfunc",
			&LocalFuncStmt{Pos: pos(1, 1), Name: "f",
				Func: &FuncExpr{Pos: pos(1, 18), Params: []*Param{paramE("x")}, Body: blk()}},
			"(localfunc f (func (param x) (block)))"},

		// --- degenerate inputs ---
		{"nil-node", nil, "(nil-node)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Dump(tt.node); got != tt.want {
				t.Errorf("Dump:\n got: %s\nwant: %s", got, tt.want)
			}
		})
	}
}

func TestDumpDeterminism(t *testing.T) {
	tree := blk(
		&AssignStmt{Pos: pos(1, 1), Targets: []Expr{nameE("x")}, Values: []Expr{floatE(1.5)}},
		&ForInStmt{Pos: pos(2, 1), Names: []string{"k"}, Explist: []Expr{callE(nameE("f"))}, Body: blk()},
	)
	a, b := Dump(tree), Dump(tree)
	if a != b {
		t.Errorf("Dump not deterministic:\n %q\n %q", a, b)
	}
	// Two independently built equivalent trees dump identically.
	c := blk(&AssignStmt{Pos: pos(9, 9), Targets: []Expr{nameE("x")}, Values: []Expr{floatE(1.5)}})
	if Dump(c) != Dump(blk(&AssignStmt{Pos: pos(1, 1), Targets: []Expr{nameE("x")}, Values: []Expr{floatE(1.5)}})) {
		t.Error("equivalent trees with different positions dumped differently")
	}
}

// fakeNode exercises Dump's default branch (unreachable from well-formed
// trees; only this in-package test can build a foreign node).
type fakeNode struct{}

func (*fakeNode) astNode() {}

func TestDumpUnknownNode(t *testing.T) {
	if got := Dump(&fakeNode{}); got != "(unknown-node)" {
		t.Errorf("Dump(unknown) = %q", got)
	}
}

// TestNilTolerance verifies Walk and Dump are total over partially built
// trees: nil slots (interface fields, concrete-pointer fields, slice
// entries) are skipped or rendered as (nil-node), never dereferenced.
// This pins the typed-nil handling documented on Walk and Dump.
func TestNilTolerance(t *testing.T) {
	trees := []Node{
		&DoStmt{},                     // nil Body
		&WhileStmt{},                  // nil Cond, nil Body
		&RepeatStmt{},                 // nil Body, nil Cond
		&IfStmt{Cond: nameE("a")},     // nil Then/ElseIf/Else
		&ForNumStmt{Var: "i"},         // nil Start/Limit/Step/Body
		&ForInStmt{},                  // nil Names/Explist/Body
		&LocalFuncStmt{Name: "f"},     // nil Func
		&FuncStmt{Target: nameE("f")}, // nil Func
		&FuncExpr{Params: []*Param{nil, paramE("x")}}, // nil param entry, nil Body
		&ExprStmt{},        // nil X
		&AssignStmt{},      // nil target/value slices
		&LocalAssignStmt{}, // nil Vars/Values
		&ReturnStmt{},      // bare return
		&CallExpr{Fn: nameE("f"), Args: []Expr{nil}}, // nil arg entry
		&MethodCallExpr{Obj: nameE("o")},             // nil Args
		&ParenExpr{},                                 // nil X
		&UnaryExpr{Op: OpNot},                        // nil X
		&BinaryExpr{Op: OpAdd},                       // nil L/R
		&IndexExpr{},                                 // nil X/Key
		&SelectorExpr{X: nameE("t")},                 // empty Sel
		&TableExpr{Fields: []Field{{Val: nil}}},      // positional field, nil Val
	}
	for _, tree := range trees {
		c := &collector{}
		Walk(tree, c) // must not panic
		Dump(tree)    // must not panic
	}
	// Spot-check renderings.
	goldens := []struct {
		node Node
		want string
	}{
		{&DoStmt{}, "(do (nil-node))"},
		{&IfStmt{Cond: nameE("a")}, "(if (name a) (nil-node))"},
		{&ExprStmt{}, "(exprstmt (nil-node))"},
		{&ReturnStmt{}, "(return)"},
		{&LocalAssignStmt{}, "(local)"},
		{&AssignStmt{}, "(assign (lhs) (rhs))"},
		{&TableExpr{Fields: []Field{{Val: nil}}}, "(table (field (nil-node)))"},
		{&FuncExpr{Params: []*Param{nil}}, "(func (nil-node) (nil-node))"},
	}
	for _, g := range goldens {
		if got := Dump(g.node); got != g.want {
			t.Errorf("Dump(%T) = %q, want %q", g.node, got, g.want)
		}
	}
	// Walk visits exactly the non-nil slots of a partial tree.
	c := &collector{}
	Walk(&IfStmt{Cond: nameE("a")}, c)
	if got, want := c.String(), "IfStmt NameExpr"; got != want {
		t.Errorf("partial IfStmt walk = %q, want %q", got, want)
	}
}
