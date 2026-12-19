// Package ast defines the abstract syntax tree for Lua 5.4 source text.
//
// The node set mirrors the grammar implemented by the official Lua 5.4.9
// parser (src/lparser.c); every construct below was verified against the
// reference implementation (grammar comments in lparser.c plus reference
// probes) during Phase 2 of the project. The package has NO dependencies
// outside the Go standard library (docs/architecture/overview.md: the ast
// package must not import upper layers), so source positions are defined
// here instead of reusing internal/token's position type; the parser maps
// token positions onto ast.Pos.
//
// Conventions:
//
//   - Every node carries a Pos field as its first field, holding a source
//     position (1-based line and column) — see the Pos conventions below
//     for which token each kind of node records.
//   - Statements and expressions are distinguished by the Stmt and Expr
//     interfaces; both embed the Node marker interface. The marker methods
//     are unexported so that only this package can define nodes, which
//     keeps Walk and Dump exhaustive.
//   - Nodes are plain structs with exported fields; the parser fills them
//     and later passes (semantic analysis, compiler) read them. Nothing in
//     this package mutates a tree after construction.
//
// Grammar notes (verified against the official parser and reference):
//
//   - The empty statement ";" produces no node: the official parser skips
//     it without generating code, so the parser skips it as well.
//   - Local variable attributes (<const>, <close>) are PER NAME and apply
//     only to entries of a local statement (lparser.c localstat:
//     "LOCAL NAME ATTRIB { ',' NAME ATTRIB } ['=' explist]"). Local
//     functions, loop variables (numeric and generic) and parameters never
//     carry attributes (verified: reference rejects them).
//   - A local statement may omit its "= explist" part ("local x" declares
//     an uninitialized, nil-valued local; verified OK).
//   - Function definition statements keep the source shape
//     ("function a.b.c:m() end"); the implicit "self" parameter of methods
//     and the desugaring into an assignment are the compiler's job
//     (official body()/funcstat()).
//   - Call argument sugar — f"str" and f{...} — is desugared by the parser
//     into ordinary CallExpr argument lists (official funcargs()); the AST
//     does not record the sugar form.
//   - "return" must be the last statement of a block and "break" only
//     appears inside loops; both restrictions are enforced by the parser
//     (and semantic analysis), not by node shape.
//   - Chained assignment ("a = b = 1") is invalid in Lua 5.4 (verified);
//     AssignStmt holds one target list and one value list.
//
// Pos conventions (which token each node records):
//
//   - Statements: the introducing keyword token; AssignStmt and ExprStmt
//     record the leftmost token captured at the start of the statement
//     (their leftmost expression is not necessarily the Pos).
//   - Expressions: the token introducing the node — '(' for ParenExpr and
//     '(' / STRING / '{' for CallExpr (CallExpr.Pos is the '(' of a paren
//     argument list, the string literal of f"str", or the '{' of f{...}),
//     ':' for MethodCallExpr, '.' for SelectorExpr, '[' for IndexExpr,
//     '{' for TableExpr, the field's leftmost token for Field, and the
//     'function' keyword for FuncExpr. Literals and NameExpr record their
//     own token.
//   - UnaryExpr and BinaryExpr record the OPERATOR token, not the first
//     operand: official luaK_prefix/luaK_posfix attribute the operator
//     line, and diagnostic line numbers follow it.
//   - Block: the first statement's Pos; an empty block records the
//     enclosing construct's position (do/while/repeat/for/if/function
//     keyword), and the main chunk the zero Pos{}.
package ast

// Pos is a source position: a 1-based line and a 1-based byte column.
// It mirrors the position information carried by internal/token tokens;
// the parser converts between the two.
type Pos struct {
	Line int
	Col  int
}

// Node is the marker interface implemented by every AST node. Use the
// concrete node types (or the Expr/Stmt interfaces) to inspect a tree.
type Node interface {
	astNode()
}

// Expr is the interface implemented by expression nodes.
type Expr interface {
	Node
	exprNode()
}

// Stmt is the interface implemented by statement nodes.
type Stmt interface {
	Node
	stmtNode()
}

// Attr is a local-variable attribute (<const> / <close>). Attributes only
// occur on LocalVar entries of a local statement; no other Lua construct
// accepts them.
type Attr int

const (
	// AttrNone is the absence of an attribute (a regular local variable).
	AttrNone Attr = iota
	// AttrConst is <const>: the variable may not be assigned after its
	// initializing declaration (enforced by semantic analysis).
	AttrConst
	// AttrClose is <close>: the variable is closed (its __close
	// metamethod invoked) when it goes out of scope.
	AttrClose
)

// String returns the attribute name as written in source ("const",
// "close") or "" for AttrNone.
func (a Attr) String() string {
	switch a {
	case AttrNone:
		return ""
	case AttrConst:
		return "const"
	case AttrClose:
		return "close"
	default:
		return "Attr(?)"
	}
}

// UnaryOp is a unary operator. The official parser maps these to OPR_NOT,
// OPR_UNM, OPR_LEN and OPR_BXOR (lparser.c subexpr/unary handling).
type UnaryOp int

const (
	OpNot   UnaryOp = iota // not
	OpMinus                // -   (arithmetic negation, OPR_UNM)
	OpLen                  // #
	OpBNot                 // ~   (bitwise negation, OPR_BXOR)
)

// String returns the operator as written in source.
func (op UnaryOp) String() string {
	switch op {
	case OpNot:
		return "not"
	case OpMinus:
		return "-"
	case OpLen:
		return "#"
	case OpBNot:
		return "~"
	default:
		return "UnaryOp(?)"
	}
}

// BinaryOp is a binary operator, including the short-circuit and/or.
// String returns the operator exactly as written in Lua source, which
// makes Dump output readable and stable.
type BinaryOp int

const (
	OpAdd    BinaryOp = iota // +
	OpSub                    // -
	OpMul                    // *
	OpDiv                    // /
	OpIDiv                   // //
	OpMod                    // %
	OpPow                    // ^   (right associative)
	OpConcat                 // ..  (right associative)
	OpShl                    // <<
	OpShr                    // >>
	OpBand                   // &
	OpBor                    // |
	OpBXor                   // ~
	OpEq                     // ==
	OpNe                     // ~=
	OpLt                     // <
	OpLe                     // <=
	OpGt                     // >
	OpGe                     // >=
	OpAnd                    // and (short-circuit)
	OpOr                     // or  (short-circuit)
)

// String returns the operator as written in source.
func (op BinaryOp) String() string {
	switch op {
	case OpAdd:
		return "+"
	case OpSub:
		return "-"
	case OpMul:
		return "*"
	case OpDiv:
		return "/"
	case OpIDiv:
		return "//"
	case OpMod:
		return "%"
	case OpPow:
		return "^"
	case OpConcat:
		return ".."
	case OpShl:
		return "<<"
	case OpShr:
		return ">>"
	case OpBand:
		return "&"
	case OpBor:
		return "|"
	case OpBXor:
		return "~"
	case OpEq:
		return "=="
	case OpNe:
		return "~="
	case OpLt:
		return "<"
	case OpLe:
		return "<="
	case OpGt:
		return ">"
	case OpGe:
		return ">="
	case OpAnd:
		return "and"
	case OpOr:
		return "or"
	default:
		return "BinaryOp(?)"
	}
}

// ---------------------------------------------------------------------------
// Blocks
// ---------------------------------------------------------------------------

// Block is a sequence of statements. The main chunk of a source file and
// the bodies of all compound statements are blocks. Blocks have no
// delimiters of their own in Lua source.
type Block struct {
	Pos   Pos    // position of the first statement (or enclosing construct)
	Stats []Stmt // statements in source order; never nil after parsing
	// LastLine is the line of the block's last consumed token — the
	// official ls->lastline at block end (luaX_next records it before
	// the lookahead advances, llex.c:565-573). The main chunk's final
	// RETURN is stamped with it (close_func's luaK_ret → savelineinfo
	// with ls->lastline, lparser.c:757-760 + lcode.c:389; probe
	// db.lua:124: a chunk ending on 'end' carries RETURN [end-line]).
	// An empty chunk keeps the official initialization value 1
	// (llex.c:176). Nested blocks leave it unused: function bodies
	// stamp their close via FuncExpr.End, and the compiler's per-node
	// c.line tracking covers the rest.
	LastLine int
}

func (*Block) astNode() {}

// ---------------------------------------------------------------------------
// Expressions
// ---------------------------------------------------------------------------

// NilExpr is the literal nil.
type NilExpr struct {
	Pos Pos
}

// BoolExpr is the literal true or false.
type BoolExpr struct {
	Pos   Pos
	Value bool
}

// IntExpr is an integer numeral literal. The value is the converted
// number; the source text (including form: decimal, hexadecimal, leading
// zeros) is not retained — the lexer's Raw field carries it if a later
// pass needs it.
type IntExpr struct {
	Pos   Pos
	Value int64
}

// FloatExpr is a floating-point numeral literal (decimal or hexadecimal
// float). Out-of-range exponents follow the saturating semantics pinned by
// internal/lexer (see docs/KNOWN_ISSUES.md KI-005).
type FloatExpr struct {
	Pos   Pos
	Value float64
}

// StringExpr is a string literal. Value holds the DECODED byte sequence
// (escapes resolved, long-string line breaks normalized), exactly as the
// lexer produced it; Lua strings are byte sequences, not rune sequences.
type StringExpr struct {
	Pos   Pos
	Value string
}

// VarargExpr is the "..." expression inside a vararg function.
type VarargExpr struct {
	Pos Pos
}

// NameExpr is a variable reference by name.
type NameExpr struct {
	Pos  Pos
	Name string
}

// ParenExpr is a parenthesized expression. The parentheses are pure syntax
// in Lua (they do not change value semantics), but the node is retained so
// the tree keeps the source shape; passes that do not care may ignore it.
type ParenExpr struct {
	Pos Pos
	X   Expr
}

// UnaryExpr is a unary operation: not, - , # or ~ applied to X.
type UnaryExpr struct {
	Pos Pos
	Op  UnaryOp
	X   Expr
}

// BinaryExpr is a binary operation. Precedence and associativity are the
// parser's responsibility (official lparser.c subexpr); the tree built here
// must already reflect them: for "a + b * c" the multiplication is the
// right child of the addition; "^" and ".." are right associative.
type BinaryExpr struct {
	Pos Pos
	Op  BinaryOp
	L   Expr
	R   Expr
}

// IndexExpr is an indexing expression: X[Key]. It is both an expression
// and a valid assignment target (lvalue).
type IndexExpr struct {
	Pos Pos
	X   Expr
	Key Expr
}

// SelectorExpr is a field selection: X.Sel. It is both an expression and a
// valid assignment target (lvalue).
type SelectorExpr struct {
	Pos Pos
	X   Expr
	Sel string
}

// Field is one field of a table constructor. Key == nil marks a positional
// (array) field; otherwise the field is Key = Val (both "[exp] = exp" and
// "name = exp" source forms — the parser turns the latter into a
// StringExpr key).
type Field struct {
	Pos Pos
	Key Expr // nil for positional fields
	Val Expr
}

func (*Field) astNode() {}

// TableExpr is a table constructor: { Field, ... }.
type TableExpr struct {
	Pos    Pos
	Fields []Field
}

// CallExpr is a function call: Fn(Args...). Argument sugar (f"str",
// f{...}) is desugared by the parser into ordinary argument lists.
type CallExpr struct {
	Pos  Pos
	Fn   Expr
	Args []Expr
}

// MethodCallExpr is a method call: Obj:Name(Args...). The official parser
// desugars it by passing Obj as the first argument (luaK_self); the tree
// keeps the source shape and the compiler performs the desugaring.
type MethodCallExpr struct {
	Pos  Pos
	Obj  Expr
	Name string
	Args []Expr
}

// Param is one named parameter of a function. Parameters may repeat names
// (the official parser does not reject duplicates); the semantic analysis
// defines the resulting shadowing.
type Param struct {
	Pos  Pos
	Name string
}

func (*Param) astNode() {}

// FuncExpr is a function expression: function(Params) Body end. VarParam
// records a trailing "..." in the parameter list. Methods created by
// "function obj:name()" carry their implicit self parameter at the
// semantic/compiler level, not here (official body(ismethod)).
//
// DefLine and End carry the two line numbers official body() derives from
// the token stream (lparser.c:993-1012): DefLine is body()'s 'line'
// argument (funcstat: the FUNCTION keyword's line; localfunc: the token
// after the name; anonymous: the token after 'function') and becomes the
// compiled Proto's linedefined; End is the position of the 'end' token —
// official lastlinedefined = ls->linenumber at check_match(END), and the
// CLOSURE and the final return are stamped with that line too.
type FuncExpr struct {
	Pos      Pos
	DefLine  int
	End      Pos
	Params   []*Param
	VarParam bool
	Body     *Block
}

// Marker methods use pointer receivers exclusively: nodes always circulate
// as pointers (*NameExpr, *BinaryExpr, ...), matching the go/ast convention
// and keeping Walk/Dump type switches exact. Expr embeds Node, so every
// expression carries both markers.
func (*NilExpr) exprNode()        {}
func (*BoolExpr) exprNode()       {}
func (*IntExpr) exprNode()        {}
func (*FloatExpr) exprNode()      {}
func (*StringExpr) exprNode()     {}
func (*VarargExpr) exprNode()     {}
func (*NameExpr) exprNode()       {}
func (*ParenExpr) exprNode()      {}
func (*UnaryExpr) exprNode()      {}
func (*BinaryExpr) exprNode()     {}
func (*IndexExpr) exprNode()      {}
func (*SelectorExpr) exprNode()   {}
func (*TableExpr) exprNode()      {}
func (*CallExpr) exprNode()       {}
func (*MethodCallExpr) exprNode() {}
func (*FuncExpr) exprNode()       {}

func (*NilExpr) astNode()        {}
func (*BoolExpr) astNode()       {}
func (*IntExpr) astNode()        {}
func (*FloatExpr) astNode()      {}
func (*StringExpr) astNode()     {}
func (*VarargExpr) astNode()     {}
func (*NameExpr) astNode()       {}
func (*ParenExpr) astNode()      {}
func (*UnaryExpr) astNode()      {}
func (*BinaryExpr) astNode()     {}
func (*IndexExpr) astNode()      {}
func (*SelectorExpr) astNode()   {}
func (*TableExpr) astNode()      {}
func (*CallExpr) astNode()       {}
func (*MethodCallExpr) astNode() {}
func (*FuncExpr) astNode()       {}

// ---------------------------------------------------------------------------
// Statements
// ---------------------------------------------------------------------------

// AssignStmt is "Targets = Values". The parser guarantees every target is
// an lvalue (NameExpr, IndexExpr or SelectorExpr) and that the statement
// is not chained (Lua 5.4 has no chained assignment). Values shorter than
// Targets are padded with nil at evaluation time; the counts here are the
// source counts.
type AssignStmt struct {
	Pos     Pos
	Targets []Expr
	Values  []Expr
}

// LocalVar is one declared variable of a local statement, with its
// per-name attribute (lparser.c localstat grammar).
type LocalVar struct {
	Pos  Pos
	Name string
	Attr Attr
}

// LocalAssignStmt is "Vars [= Values]". An empty Values declares
// uninitialized (nil-valued) locals, which is valid Lua 5.4 (verified
// against the reference). At most one Var may carry AttrClose (enforced by
// semantic analysis: "multiple to-be-closed variables in local list").
type LocalAssignStmt struct {
	Pos    Pos
	Vars   []LocalVar
	Values []Expr // empty => declaration without initialization
}

// LocalFuncStmt is "local function Name Func". Local functions carry no
// attribute (verified: the reference rejects "local function f <const>").
// Recursion (the name being in scope inside the body) is a semantic/
// compiler concern.
type LocalFuncStmt struct {
	Pos  Pos
	Name string
	Func *FuncExpr
}

// ExprStmt is an expression evaluated for effect. The parser restricts X
// to call expressions (CallExpr or MethodCallExpr): any other bare
// expression statement is a syntax error in Lua 5.4 (verified:
// "unexpected symbol").
type ExprStmt struct {
	Pos Pos
	X   Expr
}

// DoStmt is "do Body end".
type DoStmt struct {
	Pos  Pos
	Body *Block
	// EndLine is the line of the 'end' token. Official do-stat's
	// check_match(TK_END) consumes 'end' before returning (lparser.c
	// statement TK_DO case), so ls->lastline is that line for whatever
	// emits next — an enclosing loop's back jump attributes to it (probe
	// G: a 'while true do do a=1 end end' back jump carries [do-end
	// line], not [inner statement line]). Same mechanism as IfStmt.EndLine.
	EndLine int
}

// WhileStmt is "while Cond do Body end".
type WhileStmt struct {
	Pos  Pos
	Cond Expr
	Body *Block
	// EndLine is the line of the 'end' token. Official whilestat consumes
	// it (check_match, lparser.c:1483) BEFORE leaveblock runs, so the
	// loop-scope CLOSE leaveblock may emit (the synthetic "break" label's
	// goto-close or an upvalue-capturing block) is stamped with ls->lastline
	// == that line (lcode.c:389 savelineinfo; probe db.lua:183 — a loop
	// whose body locals become upvalues).
	EndLine int
}

// RepeatStmt is "repeat Body until Cond". The condition is evaluated in
// the scope of the body's locals (a Lua 5.4 scoping rule the semantic
// analysis must honor).
type RepeatStmt struct {
	Pos  Pos
	Body *Block
	Cond Expr
}

// ForNumStmt is "for Var = Start, Limit [, Step] do Body end". A nil Step
// means the default step of 1 (the official parser substitutes 1; the AST
// keeps the source shape and later passes resolve the default). The loop
// variable is a fresh local per iteration; it carries no attribute.
type ForNumStmt struct {
	Pos   Pos
	Var   string
	Start Expr
	Limit Expr
	Step  Expr // nil => default 1
	Body  *Block
	// DoLine is the line of the 'do' token: official forbody consumes it
	// (checknext, lparser.c:1537) immediately before emitting FORPREP, so
	// FORPREP is stamped with ls->lastline == that line (lcode.c:389).
	// Multi-line headers ('for'/'=' expressions and 'do' on different
	// lines) make this differ from Pos's line.
	DoLine int
	// EndLine is the line of the 'end' token: official forstat consumes it
	// (check_match, lparser.c:1635) before leaveblock, so the loop-scope
	// CLOSE it may emit is stamped with that line (same mechanism as
	// WhileStmt.EndLine).
	EndLine int
}

// ForInStmt is "for Names in Explist do Body end". Loop variables carry no
// attribute (verified). The implicit iterator/state/control locals and any
// to-be-closed handling are compiler concerns.
type ForInStmt struct {
	Pos     Pos
	Names   []string
	Explist []Expr
	Body    *Block
	// ExplistLine is the source line of the FIRST token following 'in' —
	// what the official forlist captures as `line = ls->linenumber` right
	// after consuming 'in' (lparser.c:1611-1612): the line the lexer
	// reached while reading the next token, i.e. the iterator expression's
	// first token (not necessarily Pos's line — the head may span lines).
	// forbody attributes TFORCALL (generic for only) and TFORLOOP to it
	// via luaK_fixline (lparser.c:1561-1566), so a runtime error at the
	// iterator call reports that line (errors.lua lineerror, CONF-001/B2).
	ExplistLine int
	// DoLine is the line of the 'do' token (TFORPREP is stamped with it —
	// official forbody consumes 'do' right before emitting the prep opcode;
	// same mechanism as ForNumStmt.DoLine).
	DoLine int
	// EndLine is the line of the 'end' token (the loop-scope CLOSE leaveblock
	// emits is stamped with it — same mechanism as ForNumStmt.EndLine).
	EndLine int
}

// IfStmt is "if Cond then Then {elseif ...} [else Else] end". An elseif
// branch is represented by chaining another IfStmt through ElseIf, which
// keeps each branch's source position.
type IfStmt struct {
	Pos    Pos
	Cond   Expr
	Then   *Block
	ElseIf *IfStmt // nil when absent
	Else   *Block  // nil when absent
	// ThenLine is the line of the THEN token closing the condition. The
	// official stamps the condition-test jump with ls->lastline == that
	// line: test_then_block's checknext(TK_THEN) consumes THEN before
	// luaK_goiftrue/goiffalse emit (lparser.c:1639-1674 + lcode.c:389;
	// probe db.lua:124 — a condition ending on one line with 'then' on
	// the next carries TEST/JMP [then-line]). Each ELSEIF branch records
	// its own THEN line.
	ThenLine int
	// EndLine is the line of the 'end' token closing the OUTERMOST if.
	// Official ifstat's check_match(TK_END) consumes 'end' before
	// returning, so ls->lastline is that line for whatever emits next
	// (lparser.c ifstat + lcode.c:389). An enclosing loop's back jump or
	// a following statement that rides lastline (rather than its own
	// token) therefore attributes to the if's 'end' line — probe F: a
	// 'while true do if x then a=1 end end' back jump carries [if-end
	// line], not [inner statement line]. Only the outermost node carries
	// it; ELSEIF branches share the single 'end' and never set it.
	EndLine int
}

// FuncStmt is "function Target Func", covering all funcname forms
// (lparser.c funcname: Name {'.' Name} [':' Name]):
//
//   - "function f() end"        -> Target = *NameExpr,  Method = false
//   - "function a.b() end"      -> Target = *SelectorExpr{X: a, Sel: b},
//     Method = false
//   - "function a:b() end"      -> Target = *SelectorExpr{X: a, Sel: b},
//     Method = true (implicit self)
//
// The official parser desugars the whole form into an assignment of the
// function to Target (luaK_storevar); the tree keeps the source shape.
type FuncStmt struct {
	Pos    Pos
	Target Expr
	Method bool
	Func   *FuncExpr
}

// LabelStmt is "::Name::".
type LabelStmt struct {
	Pos  Pos
	Name string
	// Last reports whether the label is its block's last statement (the
	// parser's blockFollow — official block_follow(ls, 0) at createlabel,
	// lparser.c:788-796/1459-1467): the label's nactvar then records the
	// block-entry count ("assume that locals are already out of scope",
	// lparser.c:617-619), which is what lets a forward goto jump over a
	// local declaration to a block-final label. The official greedy skip
	// of following ';'/::' no-op statements is omitted (KI-008).
	Last bool
}

// GotoStmt is "goto Name". Forward and backward jumps within the same
// scope are both valid; the visibility restrictions (no jump into a
// block, etc.) are enforced by semantic analysis (lparser.c gotostat).
type GotoStmt struct {
	Pos  Pos
	Name string
}

// BreakStmt is "break". It only appears inside a loop; the parser and
// semantic analysis enforce that (verified: "break outside loop").
type BreakStmt struct {
	Pos Pos
}

// ReturnStmt is "return [Values]". An empty Values is a bare return. The
// parser enforces that return is the last statement of its block
// (verified: statements after it are rejected).
type ReturnStmt struct {
	Pos    Pos
	Values []Expr // empty => bare return
}

// Stmt embeds Node, so every statement carries both markers.
func (*AssignStmt) stmtNode()      {}
func (*LocalAssignStmt) stmtNode() {}
func (*LocalFuncStmt) stmtNode()   {}
func (*ExprStmt) stmtNode()        {}
func (*DoStmt) stmtNode()          {}
func (*WhileStmt) stmtNode()       {}
func (*RepeatStmt) stmtNode()      {}
func (*ForNumStmt) stmtNode()      {}
func (*ForInStmt) stmtNode()       {}
func (*IfStmt) stmtNode()          {}
func (*FuncStmt) stmtNode()        {}
func (*LabelStmt) stmtNode()       {}
func (*GotoStmt) stmtNode()        {}
func (*BreakStmt) stmtNode()       {}
func (*ReturnStmt) stmtNode()      {}

func (*AssignStmt) astNode()      {}
func (*LocalAssignStmt) astNode() {}
func (*LocalFuncStmt) astNode()   {}
func (*ExprStmt) astNode()        {}
func (*DoStmt) astNode()          {}
func (*WhileStmt) astNode()       {}
func (*RepeatStmt) astNode()      {}
func (*ForNumStmt) astNode()      {}
func (*ForInStmt) astNode()       {}
func (*IfStmt) astNode()          {}
func (*FuncStmt) astNode()        {}
func (*LabelStmt) astNode()       {}
func (*GotoStmt) astNode()        {}
func (*BreakStmt) astNode()       {}
func (*ReturnStmt) astNode()      {}
