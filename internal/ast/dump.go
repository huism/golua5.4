package ast

import (
	"strconv"
	"strings"
)

// Dump renders a node as a single-line S-expression. The output is fully
// deterministic for a given tree (no maps, fixed formatting, fixed
// escaping), which makes it usable as golden-test material: two parses of
// equivalent source produce byte-identical dumps.
//
// The dump records STRUCTURE only; source positions live in the nodes'
// Pos fields and are deliberately not part of the serialization (golden
// files must not depend on incidental column changes).
//
// Shape rules (needed to read a dump unambiguously):
//
//   - A node is "(tag child...)"; atoms such as (dots), (break),
//     (return), (var NAME [ATTR]), (param NAME), (name NAME), (label
//     NAME), (goto NAME) and operator symbols (+, //, and, not, ...)
//     never collide with expression or statement tags.
//   - Lists whose items mix shapes are wrapped: (lhs ...), (rhs ...),
//     (names ...), (exprs ...). Flat child lists are unambiguous by
//     construction (e.g. every child of (call ...) is an expression; an
//     (if ...) child can only be an elseif branch, a (block ...) child
//     only a then/else block).
//   - Optional slots are omitted when absent: IfStmt.ElseIf/Else,
//     ForNumStmt.Step (the default of 1 is resolved by later passes),
//     LocalAssignStmt values, ReturnStmt values, CallExpr args,
//     FuncExpr params.
//   - Dump is total over partially built trees: any nil slot (interface
//     or concrete pointer) renders as "(nil-node)" and is never
//     dereferenced. Well-formed trees never contain one.
//   - Strings are escaped with strconv.Quote; floats with
//     strconv.FormatFloat(v, 'g', -1, 64); integers with base 10.
func Dump(n Node) string {
	var b strings.Builder
	dump(&b, n)
	return b.String()
}

func dump(b *strings.Builder, n Node) {
	if n == nil {
		b.WriteString("(nil-node)")
		return
	}
	switch n := n.(type) {
	case *Block:
		dumpStats(b, "block", n.Stats)
	case *AssignStmt:
		b.WriteString("(assign ")
		dumpExprs(b, "lhs", n.Targets)
		b.WriteString(" ")
		dumpExprs(b, "rhs", n.Values)
		b.WriteString(")")
	case *LocalAssignStmt:
		// (local (var x) (var y const) expr...) — (var ...) atoms cannot
		// collide with expression tags, so the child list stays flat.
		b.WriteString("(local")
		for i := range n.Vars {
			b.WriteString(" ")
			dumpVar(b, &n.Vars[i])
		}
		for _, e := range n.Values {
			b.WriteString(" ")
			dump(b, e)
		}
		b.WriteString(")")
	case *LocalFuncStmt:
		b.WriteString("(localfunc ")
		dumpName(b, n.Name)
		b.WriteString(" ")
		dumpFunc(b, n.Func)
		b.WriteString(")")
	case *ExprStmt:
		dump1(b, "exprstmt", n.X)
	case *DoStmt:
		b.WriteString("(do ")
		dumpBlock(b, n.Body)
		b.WriteString(")")
	case *WhileStmt:
		b.WriteString("(while ")
		dump(b, n.Cond)
		b.WriteString(" ")
		dumpBlock(b, n.Body)
		b.WriteString(")")
	case *RepeatStmt:
		b.WriteString("(repeat ")
		dumpBlock(b, n.Body)
		b.WriteString(" ")
		dump(b, n.Cond)
		b.WriteString(")")
	case *ForNumStmt:
		b.WriteString("(fornum ")
		dumpName(b, n.Var)
		b.WriteString(" ")
		dump(b, n.Start)
		b.WriteString(" ")
		dump(b, n.Limit)
		if n.Step != nil {
			b.WriteString(" ")
			dump(b, n.Step)
		}
		b.WriteString(" ")
		dumpBlock(b, n.Body)
		b.WriteString(")")
	case *ForInStmt:
		b.WriteString("(forin ")
		dumpNames(b, n.Names)
		b.WriteString(" ")
		dumpExprs(b, "exprs", n.Explist)
		b.WriteString(" ")
		dumpBlock(b, n.Body)
		b.WriteString(")")
	case *IfStmt:
		// (if cond then [elseif] [else]): the elseif child carries the
		// (if ...) tag, block children are then/else — unambiguous.
		b.WriteString("(if ")
		dump(b, n.Cond)
		b.WriteString(" ")
		dumpBlock(b, n.Then)
		if n.ElseIf != nil {
			b.WriteString(" ")
			dump(b, n.ElseIf)
		}
		if n.Else != nil {
			b.WriteString(" ")
			dumpBlock(b, n.Else)
		}
		b.WriteString(")")
	case *FuncStmt:
		b.WriteString("(funcstmt ")
		dump(b, n.Target)
		if n.Method {
			b.WriteString(" (method)")
		}
		b.WriteString(" ")
		dumpFunc(b, n.Func)
		b.WriteString(")")
	case *LabelStmt:
		dumpNameAtom(b, "label", n.Name)
	case *GotoStmt:
		dumpNameAtom(b, "goto", n.Name)
	case *BreakStmt:
		b.WriteString("(break)")
	case *ReturnStmt:
		if len(n.Values) == 0 {
			b.WriteString("(return)")
			return
		}
		b.WriteString("(return")
		for _, e := range n.Values {
			b.WriteString(" ")
			dump(b, e)
		}
		b.WriteString(")")
	case *NilExpr:
		b.WriteString("(nil)")
	case *BoolExpr:
		if n.Value {
			b.WriteString("(true)")
		} else {
			b.WriteString("(false)")
		}
	case *IntExpr:
		b.WriteString("(int ")
		b.WriteString(strconv.FormatInt(n.Value, 10))
		b.WriteString(")")
	case *FloatExpr:
		b.WriteString("(float ")
		b.WriteString(strconv.FormatFloat(n.Value, 'g', -1, 64))
		b.WriteString(")")
	case *StringExpr:
		b.WriteString("(str ")
		b.WriteString(strconv.Quote(n.Value))
		b.WriteString(")")
	case *VarargExpr:
		b.WriteString("(vararg)")
	case *NameExpr:
		dumpNameAtom(b, "name", n.Name)
	case *ParenExpr:
		dump1(b, "paren", n.X)
	case *UnaryExpr:
		b.WriteString("(unop ")
		b.WriteString(n.Op.String())
		b.WriteString(" ")
		dump(b, n.X)
		b.WriteString(")")
	case *BinaryExpr:
		b.WriteString("(binop ")
		b.WriteString(n.Op.String())
		b.WriteString(" ")
		dump(b, n.L)
		b.WriteString(" ")
		dump(b, n.R)
		b.WriteString(")")
	case *IndexExpr:
		b.WriteString("(index ")
		dump(b, n.X)
		b.WriteString(" ")
		dump(b, n.Key)
		b.WriteString(")")
	case *SelectorExpr:
		b.WriteString("(sel ")
		dump(b, n.X)
		b.WriteString(" ")
		dumpName(b, n.Sel)
		b.WriteString(")")
	case *TableExpr:
		b.WriteString("(table")
		for i := range n.Fields {
			b.WriteString(" ")
			dump(b, &n.Fields[i])
		}
		b.WriteString(")")
	case *Field:
		if n.Key == nil {
			dump1(b, "field", n.Val)
			return
		}
		b.WriteString("(field ")
		dump(b, n.Key)
		b.WriteString(" ")
		dump(b, n.Val)
		b.WriteString(")")
	case *CallExpr:
		b.WriteString("(call ")
		dump(b, n.Fn)
		for _, a := range n.Args {
			b.WriteString(" ")
			dump(b, a)
		}
		b.WriteString(")")
	case *MethodCallExpr:
		b.WriteString("(mcall ")
		dump(b, n.Obj)
		b.WriteString(" ")
		dumpName(b, n.Name)
		for _, a := range n.Args {
			b.WriteString(" ")
			dump(b, a)
		}
		b.WriteString(")")
	case *FuncExpr:
		b.WriteString("(func")
		for _, p := range n.Params {
			b.WriteString(" ")
			dumpParam(b, p)
		}
		if n.VarParam {
			b.WriteString(" (dots)")
		}
		b.WriteString(" ")
		dumpBlock(b, n.Body)
		b.WriteString(")")
	case *Param:
		dumpNameAtom(b, "param", n.Name)
	default:
		b.WriteString("(unknown-node)")
	}
}

// dumpBlock renders a *Block child. The concrete-type nil check happens
// here, before the pointer is boxed into dump's Node parameter: a typed
// nil (*Block)(nil) is a NON-nil interface, so dump's entry check cannot
// see it and the *Block case would dereference nil.
func dumpBlock(b *strings.Builder, blk *Block) {
	if blk == nil {
		b.WriteString("(nil-node)")
		return
	}
	dumpStats(b, "block", blk.Stats)
}

// dumpFunc renders a *FuncExpr child (typed-nil rationale: dumpBlock).
func dumpFunc(b *strings.Builder, f *FuncExpr) {
	if f == nil {
		b.WriteString("(nil-node)")
		return
	}
	dump(b, f)
}

// dumpParam renders a *Param child (typed-nil rationale: dumpBlock).
func dumpParam(b *strings.Builder, p *Param) {
	if p == nil {
		b.WriteString("(nil-node)")
		return
	}
	dump(b, p)
}

// dumpVar renders a local-variable declaration: "(var NAME)" or
// "(var NAME ATTR)".
func dumpVar(b *strings.Builder, v *LocalVar) {
	b.WriteString("(var ")
	dumpName(b, v.Name)
	if v.Attr != AttrNone {
		b.WriteString(" ")
		dumpName(b, v.Attr.String())
	}
	b.WriteString(")")
}

// dumpStats renders "(tag stat stat ...)".
func dumpStats(b *strings.Builder, tag string, stats []Stmt) {
	b.WriteString("(")
	b.WriteString(tag)
	for _, s := range stats {
		b.WriteString(" ")
		dump(b, s)
	}
	b.WriteString(")")
}

// dumpNames renders "(names name name ...)" for for-in variable lists.
func dumpNames(b *strings.Builder, names []string) {
	b.WriteString("(names")
	for _, name := range names {
		b.WriteString(" ")
		dumpName(b, name)
	}
	b.WriteString(")")
}

// dumpExprs renders "(tag expr expr ...)" for expression slices that need
// a wrapper to stay unambiguous (lhs/rhs/names/exprs).
func dumpExprs(b *strings.Builder, tag string, exprs []Expr) {
	b.WriteString("(")
	b.WriteString(tag)
	for _, e := range exprs {
		b.WriteString(" ")
		dump(b, e)
	}
	b.WriteString(")")
}

// dump1 renders "(tag child)".
func dump1(b *strings.Builder, tag string, child Node) {
	b.WriteString("(")
	b.WriteString(tag)
	b.WriteString(" ")
	dump(b, child)
	b.WriteString(")")
}

// dumpNameAtom renders "(tag NAME)" with NAME as a bare atom (Lua names
// are [A-Za-z_][A-Za-z0-9_]* and need no escaping).
func dumpNameAtom(b *strings.Builder, tag, name string) {
	b.WriteString("(")
	b.WriteString(tag)
	b.WriteString(" ")
	dumpName(b, name)
	b.WriteString(")")
}

// dumpName writes a bare identifier atom.
func dumpName(b *strings.Builder, s string) {
	b.WriteString(s)
}
