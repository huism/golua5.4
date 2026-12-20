package compiler

import (
	"github.com/huism/golua54/internal/ast"
	"github.com/huism/golua54/internal/bytecode"
)

// ---------------------------------------------------------------------------
// Function bodies (CMP-006): official body/parlist/codeclosure,
// lparser.c:722-726, 961-990, 993-1012.
// ---------------------------------------------------------------------------
//
// The official body() sequence is reproduced statement by statement:
//
//	new_fs.f = addprototype(ls);
//	new_fs.f->linedefined = line;
//	open_func(ls, &new_fs, &bl);
//	checknext(ls, '(');            // parser-level; the AST guarantees it
//	if (ismethod) {
//	  new_localvarliteral(ls, "self");
//	  adjustlocalvars(ls, 1);
//	}
//	parlist(ls);
//	checknext(ls, ')');            // parser-level
//	statlist(ls);
//	new_fs.f->lastlinedefined = ls->linenumber;
//	check_match(ls, TK_END, TK_FUNCTION, line);  // parser-level
//	codeclosure(ls, e);
//	close_func(ls);
//
// The '(' / ')' / END token handling lives in the parser (funcBody); the
// compiler consumes the AST node and stamps the two line numbers the
// parser derived for it (DefLine = body()'s 'line' argument, End = the
// 'end' token position = ls->linenumber at check_match(END)).

// compileBody generates one function prototype and its closure (official
// body, lparser.c:993-1012). The resulting CLOSURE descriptor lands in
// 'e' (VRELOC at the proto index within the PARENT function's proto list —
// official codeclosure emits in ls->fs->prev with Bx = fs->np - 1, the
// index addprototype just appended).
//
// ismethod marks the "function obj:name()" form: body() inserts the
// implicit 'self' local BEFORE parlist (lparser.c:1000-1002), so self
// takes ridx 0 and counts toward f->numparams.
func (c *Compiler) compileBody(e *ExpDesc, fe *ast.FuncExpr, ismethod bool) {
	if c.err != nil {
		return
	}
	newF := c.addProto()
	newF.Linedefined = fe.DefLine
	cx := len(c.fs.f.P) - 1 // proto index in the parent (official fs->np - 1)
	bl := &BlockCnt{}
	fs := c.openFunc(newF, bl)
	if ismethod {
		// official body(ismethod): new_localvarliteral("self") + adjustlocalvars(1)
		c.newLocalVar("self")
		c.adjustLocalVars(1)
	}
	c.parList(fs, fe)
	c.statList(fs, fe.Body.Stats) // official body(): statlist(ls) directly
	newF.Lastlinedefined = fe.End.Line
	// official: the CLOSURE (codeclosure) and the final return (close_func's
	// luaK_ret) are stamped with ls->lastline == the 'end' token's line —
	// verified against the reference listings (the multi-line probe's
	// CLOSURE carries the 'end' line). c.line is our ls->lastline (code.go).
	c.line = fe.End.Line
	c.codeClosure(fs, e, cx)
	c.closeFunc()
}

// parList handles the parameter list (official parlist, lparser.c:961-990):
// every parameter becomes a local variable; adjustlocalvars(nparams) gives
// them registers and debug info; f->numparams = fs->nactvar (self included
// for methods); a trailing '...' sets the vararg flag and emits VARARGPREP
// A=numparams (official setvararg, lparser.c:954-957); finally the parameter
// registers are reserved for expression temporaries.
func (c *Compiler) parList(fs *FuncState, fe *ast.FuncExpr) {
	if c.err != nil {
		return
	}
	for _, p := range fe.Params {
		c.newLocalVar(p.Name)
	}
	c.adjustLocalVars(len(fe.Params))
	fs.f.NumParams = fs.nactvar // official: f->numparams = fs->nactvar
	if fe.VarParam {
		// Official parlist consumes TK_DOTS (luaX_next → lastline = the
		// '...' line) BEFORE setvararg emits VARARGPREP — the entry opcode
		// stamps with that line (lparser.c parlist/setvararg; CLI-003
		// fn-method-vararg family). The guard keeps hand-built ASTs on the
		// inherited line.
		if fe.VarLine != 0 {
			c.line = fe.VarLine
		}
		c.setVararg(fs, fs.f.NumParams)
	}
	c.reserveregs(fs, fs.nactvar)
}

// codeClosure emits the closure instruction for a just-compiled body in the
// PARENT function (official codeclosure, lparser.c:722-726): CLOSURE A=0
// Bx=proto-index, fixed at the last register via exp2nextreg. The child
// FuncState is still open here (close_func runs after), so 'parent' is
// child.prev — exactly the official ls->fs->prev.
func (c *Compiler) codeClosure(child *FuncState, e *ExpDesc, protoIdx int) {
	parent := child.prev
	initExp(e, VReloc, c.codeABx(parent, bytecode.OpClosure, 0, protoIdx))
	c.exp2nextReg(parent, e) // fix it at the last register
}
