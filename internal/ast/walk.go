package ast

// Visitor is called once per node during Walk, in pre-order (a node is
// visited before its children). Children are visited in source order.
type Visitor interface {
	Visit(Node)
}

// Inspector extends Visitor with the ability to prune the walk: when
// Inspect returns false for a node, Walk does not descend into that
// node's children (the node itself was still visited).
type Inspector interface {
	Visitor
	// Inspect reports whether Walk should descend into node's children.
	Inspect(Node) bool
}

// Walk traverses node in pre-order, calling v.Visit for every node. If v
// also implements Inspector, v.Inspect(node) is consulted after Visit and
// a false result prunes the subtree.
//
// Walk is total over partially built trees: nil slots are skipped, never
// visited and never dereferenced. Two nil forms exist and both are
// handled, but by different mechanisms:
//
//   - Interface fields (Expr/Stmt such as IfStmt.Cond) hold either a
//     concrete node or untyped nil; walkNode's `child == nil` catches
//     those.
//   - Concrete-pointer fields (*Block, *IfStmt, *FuncExpr) boxed into a
//     Node argument become typed nils — a non-nil interface holding a nil
//     pointer — which no in-function `== nil` check can see. Those slots
//     are therefore guarded at the call site, where the comparison runs
//     on the concrete type before boxing (`if n.Then != nil { ... }`).
//
// Children are visited in source order. Walk is the traversal for tooling
// and tests; semantic analysis and the compiler build their own passes over
// the tree and do not use it.
func Walk(node Node, v Visitor) {
	if node == nil {
		return
	}
	v.Visit(node)
	if inv, ok := v.(Inspector); ok && !inv.Inspect(node) {
		return
	}
	switch n := node.(type) {
	case *Block:
		for _, s := range n.Stats {
			walkNode(v, s)
		}
	case *AssignStmt:
		walkExprs(v, n.Targets)
		walkExprs(v, n.Values)
	case *LocalAssignStmt:
		// LocalVar entries are not Nodes (they are names with attributes);
		// only the value expressions are walked.
		walkExprs(v, n.Values)
	case *LocalFuncStmt:
		if n.Func != nil {
			Walk(n.Func, v)
		}
	case *ExprStmt:
		walkNode(v, n.X)
	case *DoStmt:
		if n.Body != nil {
			Walk(n.Body, v)
		}
	case *WhileStmt:
		walkNode(v, n.Cond)
		if n.Body != nil {
			Walk(n.Body, v)
		}
	case *RepeatStmt:
		if n.Body != nil {
			Walk(n.Body, v)
		}
		walkNode(v, n.Cond)
	case *ForNumStmt:
		walkNode(v, n.Start)
		walkNode(v, n.Limit)
		walkNode(v, n.Step) // optional: nil => default step 1
		if n.Body != nil {
			Walk(n.Body, v)
		}
	case *ForInStmt:
		walkExprs(v, n.Explist)
		if n.Body != nil {
			Walk(n.Body, v)
		}
	case *IfStmt:
		walkNode(v, n.Cond)
		if n.Then != nil {
			Walk(n.Then, v)
		}
		if n.ElseIf != nil {
			Walk(n.ElseIf, v)
		}
		if n.Else != nil {
			Walk(n.Else, v)
		}
	case *FuncStmt:
		walkNode(v, n.Target)
		if n.Func != nil {
			Walk(n.Func, v)
		}
	case *LabelStmt, *GotoStmt, *BreakStmt:
		// leaves
	case *ReturnStmt:
		walkExprs(v, n.Values)
	case *NilExpr, *BoolExpr, *IntExpr, *FloatExpr, *StringExpr,
		*VarargExpr, *NameExpr:
		// leaves
	case *ParenExpr:
		walkNode(v, n.X)
	case *UnaryExpr:
		walkNode(v, n.X)
	case *BinaryExpr:
		walkNode(v, n.L)
		walkNode(v, n.R)
	case *IndexExpr:
		walkNode(v, n.X)
		walkNode(v, n.Key)
	case *SelectorExpr:
		walkNode(v, n.X)
	case *TableExpr:
		for i := range n.Fields {
			// &n.Fields[i] is never nil; walkNode still guards the
			// positional Field.Key slot (untyped nil interface).
			Walk(&n.Fields[i], v)
		}
	case *Field:
		walkNode(v, n.Key) // optional: nil => positional field
		walkNode(v, n.Val)
	case *CallExpr:
		walkNode(v, n.Fn)
		walkExprs(v, n.Args)
	case *MethodCallExpr:
		walkNode(v, n.Obj)
		walkExprs(v, n.Args)
	case *FuncExpr:
		for _, p := range n.Params {
			if p != nil {
				Walk(p, v)
			}
		}
		if n.Body != nil {
			Walk(n.Body, v)
		}
	case *Param:
		// leaf
	}
}

// walkNode walks an interface-typed child (Expr/Stmt fields) unless it is
// untyped nil. Concrete-pointer fields are guarded at their call sites —
// see the Walk doc comment.
func walkNode(v Visitor, child Node) {
	if child == nil {
		return
	}
	Walk(child, v)
}

// walkExprs walks a non-nil expression slice, skipping nil entries.
func walkExprs(v Visitor, exprs []Expr) {
	for _, e := range exprs {
		if e == nil {
			continue
		}
		Walk(e, v)
	}
}
