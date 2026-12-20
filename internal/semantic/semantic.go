// Package semantic performs the Lua 5.4 compile-time semantic analysis
// that official lparser.c interleaves with parsing: lexical scopes and
// local-variable tracking (shadowing/lifetime), read-only (const/close)
// assignment checks, label and goto visibility, and the local-variable
// count limit.
//
// Staging (ADR-0011): the Analyzer is DRIVEN BY the parser (internal/parser
// imports this package), which calls it at the same points official Lua
// performs the checks and passes the current token position. Error line
// numbers therefore match official Lua exactly — the official messages
// report the current token's line at check time (a position a standalone
// AST walk cannot reconstruct; see ADR-0011).
//
// This package depends only on internal/ast (for the assignment-target
// expression shape); it does not import token, lexer or parser.
package semantic

import (
	"strconv"

	"github.com/huism/golua54/internal/ast"
)

// VarKind mirrors the official Vardesc kind (lparser.c VDKREG/VDKCONST/
// RDKTOCLOSE/RDKCTC). KindCTC (compile-time constant) is a compiler
// optimization and is never produced here.
type VarKind int

const (
	// KindReg is a regular local/upvalue (VDKREG).
	KindReg VarKind = iota
	// KindConst is a <const> local (VDKCONST).
	KindConst
	// KindClose is a <close> local (RDKTOCLOSE).
	KindClose
)

// Diagnostic is a semantic error. Near is empty for the official
// luaK_semerror family (no "near <token>" suffix); Line/Col are the
// position of the current token at check time, which the parser supplies.
type Diagnostic struct {
	Msg  string
	Near string
	Line int
	Col  int
}

// Sink receives the first Diagnostic the Analyzer reports. The parser
// supplies one that stores it as its sticky *parser.Error. A nil sink is
// allowed (tests may inspect Err instead).
type Sink func(Diagnostic)

// Pos is a source position supplied by the parser (the current token when
// a check fires). It mirrors ast.Pos.
type Pos struct {
	Line int
	Col  int
}

// maxVars is the official MAXVARS (lparser.c:35): the local-variable limit
// per function, enforced by new_localvar.
const maxVars = 200

// localVar is one active local/upvalue candidate.
type localVar struct {
	name string
	kind VarKind
}

// blockCnt mirrors the official BlockCnt (lparser.c enterblock/leaveblock).
type blockCnt struct {
	isloop     bool // a loop block: 'break' resolves here on LeaveBlock
	nactvar    int  // active-local count at block entry
	ndecl      int  // declared-local count at block entry (MAXVARS basis)
	firstlabel int  // label-list length at block entry (truncate point)
	firstgoto  int  // pending-goto count at block entry
}

// labelDesc mirrors the official Labeldesc (name + defining line + the
// nactvar used by the goto-scope check; bytecode patch fields are a
// compiler concern).
type labelDesc struct {
	name    string
	line    int
	nactvar int
}

// gotoDesc mirrors the official pending-goto entry.
type gotoDesc struct {
	name    string
	line    int
	nactvar int
}

// funcState is the per-function analysis state (official FuncState minus
// code generation). Functions own their locals, block stack and label/goto
// tables; the tables do not survive PopFunc.
type funcState struct {
	line    int // definition line; 0 for the main chunk ("main function")
	locals  []localVar
	nactvar int
	ndecl   int // declared-local count — official dyd->actvar.n basis; MAXVARS counts here (for-head hidden registers included)
	blocks  []blockCnt
	labels  []labelDesc
	gotos   []gotoDesc
}

// Analyzer performs semantic analysis, driven by the parser (ADR-0011).
// The first Diagnostic is sticky: later checks are no-ops, mirroring
// official Lua's single longjmp per compile.
type Analyzer struct {
	funcs []funcState
	sink  Sink
	diag  *Diagnostic // first reported Diagnostic (sticky)
}

// NewAnalyzer creates an Analyzer. sink receives the first Diagnostic and
// may be nil (inspect Err instead).
func NewAnalyzer(sink Sink) *Analyzer {
	return &Analyzer{sink: sink}
}

// cur returns the current function state. The parser pushes the main chunk
// before any other call, so this is never empty.
func (a *Analyzer) cur() *funcState {
	return &a.funcs[len(a.funcs)-1]
}

// Err returns the first reported Diagnostic, or nil.
func (a *Analyzer) Err() *Diagnostic { return a.diag }

// report records the first Diagnostic and notifies the sink.
func (a *Analyzer) report(msg, near string, pos Pos) {
	if a.diag != nil {
		return
	}
	a.diag = &Diagnostic{Msg: msg, Near: near, Line: pos.Line, Col: pos.Col}
	if a.sink != nil {
		a.sink(*a.diag)
	}
}

// PushFunc enters a new function state. line is the function's definition
// line (official fs->f->linedefined); 0 means the main chunk, whose limit
// messages say "main function" (official errorlimit).
func (a *Analyzer) PushFunc(line int) {
	a.funcs = append(a.funcs, funcState{line: line})
}

// PopFunc leaves the current function state (official close_func). The
// parser calls LeaveBlock for the function's outermost block first (which
// reports unresolved gotos); PopFunc then drops the state.
func (a *Analyzer) PopFunc() {
	a.funcs = a.funcs[:len(a.funcs)-1]
}

// EnterBlock pushes a block (official enterblock). isloop marks a loop
// block, where 'break' resolves on LeaveBlock.
func (a *Analyzer) EnterBlock(isloop bool) {
	f := a.cur()
	f.blocks = append(f.blocks, blockCnt{
		isloop:     isloop,
		nactvar:    f.nactvar,
		ndecl:      f.ndecl,
		firstlabel: len(f.labels),
		firstgoto:  len(f.gotos),
	})
}

// LeaveBlock pops the innermost block (official leaveblock):
//   - block locals go out of scope (nactvar restored to block entry);
//   - a loop block creates the "break" label, resolving pending breaks;
//   - labels defined inside the block are dropped (truncated to the entry
//     length);
//   - the function's outermost block reports any still-pending goto
//     (undefgoto). pos is the current token position (the official error
//     line for undefgoto).
func (a *Analyzer) LeaveBlock(pos Pos) {
	if a.diag != nil {
		return
	}
	f := a.cur()
	bl := f.blocks[len(f.blocks)-1]
	f.blocks = f.blocks[:len(f.blocks)-1]

	// removevars: nactvar restores to block entry; declarations pop in
	// step — official removevars (lparser.c:328-336) decrements
	// dyd->actvar.n by the popped count, and every declaration inside the
	// block was activated before exit, so the entry count is the exit
	// count. The ndecl mirror (MAXVARS basis) follows the same reset.
	f.nactvar = bl.nactvar
	f.ndecl = bl.ndecl
	// The entry array keeps its high-water length and a later declaration
	// overwrites the slot (newlocal places at actvar[nactvar++],
	// lparser.c:316). Truncating the mirror here keeps the [0, nactvar)
	// window authoritative: without it a stale entry of an ended block
	// shadows a same-name local declared in a later block (resolve /
	// CheckAssignTarget — files.lua:376) and the jumpscope name lookup
	// (solveGoto reads f.locals[gt.nactvar]).
	f.locals = f.locals[:bl.nactvar]

	if bl.isloop {
		// Resolve pending 'break's (official: createlabel("break", 0, 0)
		// when bl->isloop). last=false: the break label's nactvar is the
		// current count (= bl.nactvar after removevars), so a break never
		// trips the goto-scope check. gotoStart = bl.firstgoto: only breaks
		// added inside this loop block resolve here.
		a.createLabel("break", 0, false, bl.firstgoto, pos)
	}

	// Drop block-local labels (official truncates dyd->label to
	// bl->firstlabel).
	f.labels = f.labels[:bl.firstlabel]

	if len(f.blocks) == 0 {
		// The function's outermost block: a still-pending goto is
		// unresolvable (official leaveblock's bl->previous == NULL branch).
		if len(f.gotos) > 0 {
			a.undefgoto(f.gotos[0], pos)
		}
	} else {
		// Official movegotosout (lparser.c:628-639; leaveblock calls it
		// when bl->previous != NULL): the pending gotos recorded in the
		// nested block leave with it — each one's nactvar level drops to
		// the block-entry count. A goto that left a variable scope is then
		// checked at its label against the enclosing level, so
		// "do local x; goto L end / local y / ::L::" reports the official
		// jumpscope error instead of resolving silently (goto.lua:24-28).
		// The compiler's LabelDesc mirror does the same bookkeeping
		// including the Close flag (labels.go moveGotosOut); the semantic
		// analysis needs only the level for the jumpscope check.
		for i := bl.firstgoto; i < len(f.gotos); i++ {
			f.gotos[i].nactvar = bl.nactvar
		}
	}
}

// DeclareLocal declares one local variable (official new_localvar). It
// enforces MAXVARS (errorlimit: "too many local variables (limit is 200)
// in %s") against the DECLARED count (official dyd->actvar.n, which
// includes the for head's hidden registers — PRJ-017) and registers the
// variable in the active scope. pos is the position of the token the
// official check fires with current, and near is that token's rendered
// "near X" fragment — official errorlimit raises via luaX_syntaxerror, so
// unlike the luaK_semerror family the MAXVARS message CARRIES a near token.
// The parser supplies both from the current token at the declaration point.
func (a *Analyzer) DeclareLocal(name string, kind VarKind, pos Pos, near string) {
	if a.diag != nil {
		return
	}
	f := a.cur()
	if f.ndecl+1 > maxVars {
		a.report(limitMsg("local variables", maxVars, f.line), near, pos)
		return
	}
	f.ndecl++
	f.locals = append(f.locals, localVar{name: name, kind: kind})
	f.nactvar++
}

// DeclareForHead declares the for statement's hidden "(for state)"
// registers plus any head names the official parser declares before the
// head's keyword token, counting each toward MAXVARS exactly like
// DeclareLocal (new_localvar's checklimit, lparser.c:198-199). Official
// fornum (1574-1577) declares three hidden registers plus the control
// variable with '=' current; forlist (1601-1610) declares four hidden
// registers plus the index name and each extra name, each check with the
// token after the preceding name current. The declarations are NOT
// activated — the official activates them only in forbody via
// adjustlocalvars (311-321), after the bounds/explist — so head names stay
// unresolvable in their own bounds until ActivateForVar runs. pos/near
// are the official check point for the head's LAST declaration.
func (a *Analyzer) DeclareForHead(n int, pos Pos, near string) {
	if a.diag != nil {
		return
	}
	f := a.cur()
	for range n {
		if f.ndecl+1 > maxVars {
			a.report(limitMsg("local variables", maxVars, f.line), near, pos)
			return
		}
		f.ndecl++
	}
}

// ActivateForVar activates one already-declared for-head variable in the
// body scope (official adjustlocalvars, lparser.c:311-321: the declared
// slot moves to the active count and becomes resolvable). The register
// was counted toward MAXVARS at its declaration point; activation adds no
// check.
func (a *Analyzer) ActivateForVar(name string, kind VarKind) {
	if a.diag != nil {
		return
	}
	f := a.cur()
	f.locals = append(f.locals, localVar{name: name, kind: kind})
	f.nactvar++
}

// limitMsg builds the official errorlimit message:
// "too many %s (limit is %d) in %s", where %s is "main function" for the
// main chunk or "function at line %d" otherwise.
func limitMsg(what string, limit, line int) string {
	where := "main function"
	if line != 0 {
		where = "function at line " + strconv.Itoa(line)
	}
	return "too many " + what + " (limit is " + strconv.Itoa(limit) + ") in " + where
}

// resolve finds a name in the active scope chain. It searches the current
// function's locals innermost-out (official searchvar); if not found, it
// walks enclosing functions (official singlevaraux), so a const/close
// upvalue is still recognized as read-only. A name found in no function is
// a global (not read-only).
func (a *Analyzer) resolve(name string) (VarKind, bool) {
	for i := len(a.funcs) - 1; i >= 0; i-- {
		f := &a.funcs[i]
		for j := f.nactvar - 1; j >= 0; j-- {
			if f.locals[j].name == name {
				return f.locals[j].kind, true
			}
		}
	}
	return KindReg, false
}

// CheckAssignTarget reports an assignment to a read-only (const/close)
// variable (official check_readonly, called from restassign and funcstat).
// Only a bare name can be read-only: an indexed/selected target (t.x = 1)
// is official VINDEXED, which check_readonly never flags (the const protects
// the variable, not the table contents — verified). pos is the current
// token position at check time (the official error line).
func (a *Analyzer) CheckAssignTarget(target ast.Expr, pos Pos) {
	if a.diag != nil {
		return
	}
	name, ok := targetName(target)
	if !ok {
		return // indexed/selector target: never read-only
	}
	kind, found := a.resolve(name)
	if !found || kind == KindReg {
		return // global or regular local: assignable
	}
	a.report("attempt to assign to const variable '"+name+"'", "", pos)
}

// targetName extracts the name of a bare-name assignment target.
func targetName(e ast.Expr) (string, bool) {
	if n, ok := e.(*ast.NameExpr); ok {
		return n.Name, true
	}
	return "", false
}

// DefineLabel defines a label (official labelstat → checkrepeated +
// createlabel). openLine is the line of the opening '::'; pos is the
// current token AFTER the label (the official check fires there). last
// reports whether the label is the block's last statement (block_follow),
// which sets the label's nactvar to the block-entry count (official
// createlabel 'last').
func (a *Analyzer) DefineLabel(name string, openLine int, pos Pos, last bool) {
	if a.diag != nil {
		return
	}
	f := a.cur()
	if lb := a.findLabel(f, name); lb != nil {
		a.report("label '"+name+"' already defined on line "+
			strconv.Itoa(lb.line), "", pos)
		return
	}
	// gotoStart: only gotos pending since the current block was entered can
	// resolve to this label (official solvegotos scans from bl->firstgoto —
	// a label is not visible in enclosing blocks).
	gotoStart := 0
	if n := len(f.blocks); n > 0 {
		gotoStart = f.blocks[n-1].firstgoto
	}
	a.createLabel(name, openLine, last, gotoStart, pos)
}

// findLabel returns the visible label descriptor with this name, or nil
// (official findlabel: the current function's still-in-scope labels).
func (a *Analyzer) findLabel(f *funcState, name string) *labelDesc {
	for i := range f.labels {
		if f.labels[i].name == name {
			return &f.labels[i]
		}
	}
	return nil
}

// createLabel adds a label and resolves pending gotos to it (official
// createlabel + solvegotos). gotoStart bounds the resolution scan: only
// gotos pending since index gotoStart (the current block's firstgoto) may
// resolve to this label — a label is not visible in enclosing blocks
// (verified: an outer goto to an inner label is "no visible label"). pos is
// the current token position (used for a jumpscope error raised while
// resolving).
func (a *Analyzer) createLabel(name string, line int, last bool, gotoStart int, pos Pos) {
	f := a.cur()
	nactvar := f.nactvar
	if last && len(f.blocks) > 0 {
		nactvar = f.blocks[len(f.blocks)-1].nactvar
	}
	f.labels = append(f.labels, labelDesc{name: name, line: line, nactvar: nactvar})
	// Resolve pending gotos with this name at or after gotoStart.
	for i := gotoStart; i < len(f.gotos); i++ {
		if f.gotos[i].name != name {
			continue
		}
		if !a.solveGoto(i, pos) {
			return // jumpscope error aborted the analysis
		}
		// solveGoto removed entry i; the next pending goto shifted into i,
		// so do not advance.
		i--
	}
}

// solveGoto resolves pending goto i against the label just created
// (official solvegoto). It reports true if the goto was resolved (and
// removed), false if a jumpscope error aborted the analysis.
func (a *Analyzer) solveGoto(i int, pos Pos) bool {
	f := a.cur()
	gt := f.gotos[i]
	lb := f.labels[len(f.labels)-1] // the label createLabel just appended
	if gt.nactvar < lb.nactvar {
		// jumpscopeerror: "<goto %s> at line %d jumps into the scope of
		// local '%s'"; the local sits at slot gt.nactvar.
		varname := ""
		if gt.nactvar >= 0 && gt.nactvar < len(f.locals) {
			varname = f.locals[gt.nactvar].name
		}
		a.report("<goto "+gt.name+"> at line "+strconv.Itoa(gt.line)+
			" jumps into the scope of local '"+varname+"'", "", pos)
		return false
	}
	f.gotos = append(f.gotos[:i], f.gotos[i+1:]...) // resolved: remove
	return true
}

// AddGoto registers a 'goto NAME' (official gotostat). If a visible label
// with this name exists, the goto is a backward jump, resolved here without
// error (official gotostat patches backward jumps directly and does not
// scope-check them); otherwise it is pending, resolved when the label is
// defined or reported at function end.
func (a *Analyzer) AddGoto(name string, gotoLine int) {
	if a.diag != nil {
		return
	}
	f := a.cur()
	if a.findLabel(f, name) != nil {
		return // backward jump: resolved, no error
	}
	f.gotos = append(f.gotos, gotoDesc{name: name, line: gotoLine, nactvar: f.nactvar})
}

// AddBreak registers a 'break' (official breakstat). It is pending until an
// enclosing loop's LeaveBlock creates the "break" label; if no loop encloses
// it, the function's outermost LeaveBlock reports "break outside loop".
func (a *Analyzer) AddBreak(gotoLine int) {
	if a.diag != nil {
		return
	}
	f := a.cur()
	f.gotos = append(f.gotos, gotoDesc{name: "break", line: gotoLine, nactvar: f.nactvar})
}

// undefgoto reports an unresolvable goto/break (official undefgoto, from
// leaveblock at the function's outermost block). pos is the current token
// position (the official error line).
func (a *Analyzer) undefgoto(gt gotoDesc, pos Pos) {
	if gt.name == "break" {
		a.report("break outside loop at line "+strconv.Itoa(gt.line), "", pos)
		return
	}
	a.report("no visible label '"+gt.name+"' for <goto> at line "+strconv.Itoa(gt.line), "", pos)
}
