package compiler

import (
	"fmt"

	"github.com/huism/golua54/internal/bytecode"
)

// Label machinery (CMP-005) — official Labeldesc/Labellist and the
// label/goto bookkeeping of lparser.c (lines 505-694), re-derived from
// the fixed official sources (ADR-0001): the official uses ONE Labeldesc
// struct for both the label list (dyd->label) and the pending-goto list
// (dyd->gt); a 'break' statement is a goto to the synthetic "break"
// label that leaveBlock creates for every loop block (breakstat,
// lparser.c:1438-1442). golua54 walks the AST: labelstat/gotostat are
// implemented (CMP-007, statement.go) on top of this machinery, which is
// a faithful mirror of the official including the movegotosout/undefgoto
// end-of-block bookkeeping.
//
// The lists live on Compiler (official LexState.dyd is shared by every
// function of one chunk); FuncState.firstlabel (open_func, lparser.c:747)
// and BlockCnt.FirstLabel/FirstGoto (enterblock, lparser.c:645-646) are
// the scan/truncate marks the official records at function/block entry.

// LabelDesc describes one label or pending goto (official Labeldesc,
// lparser.c:44-50). Name is the label name (the official interned TString;
// Go strings compare equal). Pc is the jump instruction's position (for a
// goto) or the label position. Nactvar is the local-variable level at
// entry — the scope-jump guard (solvegoto). Close records that resolving
// this goto may need a CLOSE (upvalue capture in a left scope).
type LabelDesc struct {
	Name    string
	Pc      int
	Line    int
	Nactvar int
	Close   bool
}

// newLabelEntry appends a label/goto entry to list l with the current
// nactvar level and returns its index (official newlabelentry,
// lparser.c:565-576). The official grows a manual vector up to SHRT_MAX
// ("labels/gotos") — a limit golua54 does not need (Go slices grow); the
// entry fields mirror the official one-for-one.
func (c *Compiler) newLabelEntry(l *[]LabelDesc, name string, line, pc int) int {
	n := len(*l)
	*l = append(*l, LabelDesc{
		Name:    name,
		Line:    line,
		Nactvar: c.fs.nactvar,
		Close:   false,
		Pc:      pc,
	})
	return n
}

// newGotoEntry records a pending goto (official newgotoentry,
// lparser.c:579-581).
func (c *Compiler) newGotoEntry(name string, line, pc int) int {
	return c.newLabelEntry(&c.gts, name, line, pc)
}

// findLabel searches the labels of the current function (official
// findlabel, lparser.c:544-555): the scan starts at fs.firstlabel, so
// labels of enclosing functions are not visible. Returns nil when the
// label is not defined. Consumed by labelStat's checkrepeated (the
// official duplicate-label error, which internal/semantic also reports
// per ADR-0011) and by gotoStat's forward/backward dispatch (CMP-007).
func (c *Compiler) findLabel(name string) *LabelDesc {
	for i := c.fs.firstlabel; i < len(c.labels); i++ {
		if c.labels[i].Name == name {
			return &c.labels[i]
		}
	}
	return nil // label not found
}

// solveGoto resolves the pending goto at index g to label and removes it
// from the list (official solvegoto, lparser.c:527-541). A goto whose
// nactvar level is below the label's jumps into a local scope — the
// official jumpscopeerror; the semantic analysis rejects these programs
// first (ADR-0011), so this is the defensive backstop.
func (c *Compiler) solveGoto(g int, label *LabelDesc) {
	if c.err != nil {
		return // sentinel discipline
	}
	gt := &c.gts[g]
	if gt.Nactvar < label.Nactvar { // enter some scope?
		c.jumpScopeError(gt)
		return
	}
	c.patchList(c.fs, gt.Pc, label.Pc)
	// remove the goto from the pending list (official shift-down)
	copy(c.gts[g:], c.gts[g+1:])
	c.gts = c.gts[:len(c.gts)-1]
}

// jumpScopeError raises the official scope-jump error (official
// jumpscopeerror, lparser.c:511-518): the variable at the goto's recorded
// level names the scope being jumped into.
func (c *Compiler) jumpScopeError(gt *LabelDesc) {
	varname := c.actvar[c.fs.firstlocal+gt.Nactvar].Name
	c.fail(fmt.Sprintf("<goto %s> at line %d jumps into the scope of local '%s'",
		gt.Name, gt.Line, varname))
}

// solveGotos resolves every pending goto in the current block matching
// the label (official solvegotos, lparser.c:588-601): the scan starts at
// bl->firstgoto so gotos of enclosing blocks are untouched. Returns
// whether any resolved goto needs a CLOSE.
func (c *Compiler) solveGotos(label *LabelDesc) bool {
	needsclose := false
	i := c.fs.bl.FirstGoto
	for i < len(c.gts) {
		if c.err != nil {
			// Sentinel: solveGoto aborted (jumpscopeerror) without
			// removing the entry. The official jumpscopeerror is l_noret
			// (raises, never returns), so the scan must stop here too —
			// otherwise the same index is retried forever (CONF-001:
			// hang on "do local x; goto L end / local y / ::L::").
			return needsclose
		}
		if c.gts[i].Name == label.Name {
			needsclose = needsclose || c.gts[i].Close
			c.solveGoto(i, label) // removes index i from the list
		} else {
			i++
		}
	}
	return needsclose
}

// createLabel defines a new label at the current pc (official createlabel,
// lparser.c:609-624). 'last' tells whether the label is the last no-op
// statement of its block: the official then assumes the block's locals are
// already out of scope and records bl->nactvar instead of the current
// level (labelStat passes last = blockFollow(false); this is what makes a
// goto over a declaration legal when the label closes the block — e.g.
// "goto L; local x <close> = 1; ::L::"). Solves all pending gotos to the
// label; when any needs a CLOSE, the official emits CLOSE at the
// register-stack level and returns true.
func (c *Compiler) createLabel(name string, line int, last bool) bool {
	if c.err != nil {
		return false // sentinel discipline
	}
	fs := c.fs
	l := c.newLabelEntry(&c.labels, name, line, fs.getLabel())
	if last {
		// assume that locals are already out of scope
		c.labels[l].Nactvar = fs.bl.Nactvar
	}
	if c.solveGotos(&c.labels[l]) { // need close?
		c.codeABC(fs, bytecode.OpClose, fs.nvarStack(), 0, 0)
		return true
	}
	return false
}

// moveGotosOut adjusts the pending gotos recorded in block bl to the
// enclosing level (official movegotosout, lparser.c:629-640): a goto that
// leaves a variable scope may need a CLOSE when that scope captured
// upvalues, and its nactvar level moves out with the block.
func (c *Compiler) moveGotosOut(fs *FuncState, bl *BlockCnt) {
	for i := bl.FirstGoto; i < len(c.gts); i++ {
		gt := &c.gts[i]
		// leaving a variable scope?
		if fs.regLevel(gt.Nactvar) > fs.regLevel(bl.Nactvar) {
			gt.Close = gt.Close || bl.Upval // jump may need a close
		}
		gt.Nactvar = bl.Nactvar // update goto level
	}
}

// undefGoto raises the official undefined-goto error (official undefgoto,
// lparser.c:658-670). The "break" form fires when a break goto outlives
// every loop block — unreachable through the full pipeline (the semantic
// analysis rejects "break outside loop" first), and undefined gotos are
// likewise rejected there per ADR-0011; both are kept as the faithful
// backstop leaveBlock's outermost-block branch consumes.
func (c *Compiler) undefGoto(gt *LabelDesc) {
	if gt.Name == "break" {
		c.fail(fmt.Sprintf("break outside loop at line %d", gt.Line))
	} else {
		c.fail(fmt.Sprintf("no visible label '%s' for <goto> at line %d", gt.Name, gt.Line))
	}
}

// markToBeClosed marks the current block as holding a to-be-closed
// variable (official marktobeclosed, lparser.c:422-427): the block may
// need a CLOSE, the function may need close-on-return, and retstat's tail
// call promotion is suppressed inside (<close> scopes cannot tail call —
// lparser.c:1826). Two callers: the generic for calls this for its control
// variables (forlist, lparser.c:1615 — "last control var. must be closed";
// the tbc slot R[base+3] receives the iterator expression's 4th value,
// closed at runtime by OP_TFORPREP's newtbcupval — VM-008, internal/runtime/
// tbc.go), and localStat's
// checktoclose for an explicit <close> variable (CMP-008, lparser.c:
// 1719-1725/1767: OP_TBC at reglevel(toclose)).
func (c *Compiler) markToBeClosed(fs *FuncState) {
	bl := fs.bl
	bl.Upval = true
	bl.InsideTbc = true
	fs.needclose = true
}
