package compiler

import (
	"fmt"

	"golua54/internal/bytecode"
	"golua54/internal/value"
)

// Official limit and sentinel constants.
const (
	maxVars  = 200 // MAXVARS (lparser.c:35)
	maxRegs  = 255 // MAXREGS (lcode.c:35)
	maxUpval = 255 // MAXUPVAL (lfunc.h:29)
	noJump   = -1  // NO_JUMP (lcode.h:20)
	noReg    = 255 // NO_REG = MAXARG_A (lopcodes.h:182)
)

// Variable kinds (official lparser.h:90-93).
const (
	VdkReg     = 0 // VDKREG — regular local variable (occupies a register)
	RdkConst   = 1 // RDKCONST — <const> read-only variable
	RdkToClose = 2 // RDKTOCLOSE — <close> to-be-closed variable
	RdkCtc     = 3 // RDKCTC — compile-time constant (const-folded local; no register, no debug info)
)

// Vardesc describes an active local variable (official Vardesc,
// lparser.h:96-108). The official is a union: register variables use
// Kind/Name/Ridx/Pidx; an RdkCtc variable stores its constant value in
// the union's k member (K here) and occupies no register.
type Vardesc struct {
	Kind int         // one of VdkReg/RdkConst/RdkToClose/RdkCtc
	Name string      // official TString *name
	Ridx int         // official lu_byte ridx: register holding the variable
	Pidx int         // official short pidx: index in the Proto's LocVars array
	K    value.Value // official union k: constant value when Kind == RdkCtc
}

// BlockCnt controls one lexical block (official BlockCnt, lparser.c:49-59).
//
// The official also records firstlabel/firstgoto (indices into the
// label/goto lists); those land with the label machinery (CMP-005 for
// break resolution, Phase 5 for goto/label) and are deliberately absent
// here rather than carried as dead fields.
type BlockCnt struct {
	Previous  *BlockCnt // chain (official struct BlockCnt *previous)
	Nactvar   int       // # active locals outside the block
	Upval     bool      // true if some variable in the block is an upvalue (CMP-006 sets it)
	IsLoop    bool      // true if the block is a loop
	InsideTbc bool      // true inside the scope of a to-be-closed variable (<close>, Phase 5)
}

// FuncState is the code-generation state of one function (official
// FuncState, lparser.h:145-163). The official keeps separate counters for
// pc/nk/np/nabslineinfo/ndebugvars; here they are derived from the Proto
// slice lengths and can never diverge from the arrays they index.
type FuncState struct {
	f            *bytecode.Proto // current function header (official Proto *f)
	prev         *FuncState      // enclosing function (official FuncState *prev)
	c            *Compiler       // shared chunk state (official ls->*)
	bl           *BlockCnt       // chain of current blocks (official BlockCnt *bl)
	lasttarget   int             // pc of the last jump-target mark (luaK_getlabel)
	previousline int             // last line saved in lineinfo (official fs->previousline)
	firstlocal   int             // index of this function's first local in Compiler.actvar
	nactvar      int             // number of active local variables
	freereg      int             // first free register (official lu_byte freereg)
	iwthabs      int             // instructions issued since last absolute line info
	needclose    bool            // function needs to close upvalues when returning (CMP-006 sets it)
}

// pc returns the next code position (official fs->pc == ncode).
func (fs *FuncState) pc() int { return len(fs.f.Code) }

// openFunc initializes a FuncState for a new function prototype (official
// open_func, lparser.c:727-750): linked list of funcstates, line/patch
// counters zeroed, maxstacksize seeded to 2 ("registers 0/1 are always
// valid"), and the outermost block entered.
func (c *Compiler) openFunc(f *bytecode.Proto, bl *BlockCnt) *FuncState {
	fs := &FuncState{
		f:            f,
		prev:         c.fs,
		c:            c,
		previousline: f.Linedefined,
		firstlocal:   len(c.actvar),
	}
	f.MaxStacksize = 2
	c.fs = fs
	fs.enterBlock(bl, false)
	return fs
}

// closeFunc finalizes the current function (official close_func,
// lparser.c:757-773): final return, block leave, luaK_finish post-pass.
// The official luaM_shrinkvector calls are no-ops in Go (slices).
func (c *Compiler) closeFunc() {
	fs := c.fs
	c.ret(fs, fs.nvarStack(), 0) // final return
	c.leaveBlock()
	// Official: lua_assert(fs->bl == NULL) — the block chain is fully closed.
	c.luaKFinish(fs)
	c.fs = fs.prev
}

// addProto appends a new empty prototype to the current function's P list
// and returns it (official addprototype, lparser.c:702-717). The caller
// (CMP-006's body) sets Linedefined/Lastlinedefined and opens the child
// FuncState on it.
func (c *Compiler) addProto() *bytecode.Proto {
	p := &bytecode.Proto{}
	f := c.fs.f
	f.P = append(f.P, p)
	return p
}

// enterBlock pushes a block onto the chain (official enterblock,
// lparser.c:642-652).
func (fs *FuncState) enterBlock(bl *BlockCnt, isLoop bool) {
	bl.IsLoop = isLoop
	bl.Nactvar = fs.nactvar
	bl.Upval = false
	bl.InsideTbc = fs.bl != nil && fs.bl.InsideTbc
	bl.Previous = fs.bl
	fs.bl = bl
	// Official: lua_assert(fs->freereg == luaY_nvarstack(fs)) — debug-only.
}

// leaveBlock pops the current block (official leaveblock, lparser.c:672-694).
//
// The faithful core runs here: block locals are removed (locvar endpcs
// stamped at the current pc), the register level resets to the level
// outside the block, and an upvalue-capturing block emits CLOSE at that
// level. Two official branches need machinery that does not exist yet and
// fail loudly instead of faking success (CLAUDE.md §6/§10):
//
//   - a loop block resolves pending 'break's through the label machinery
//     (createlabel) — CMP-005 (goto/label statements themselves are Phase 5);
//   - nested blocks move pending gotos out (movegotosout) / the outermost
//     block reports undefined gotos (undefgoto) — Phase 5 (no goto can
//     exist until then, so this branch is unreachable in CMP-003).
func (c *Compiler) leaveBlock() {
	fs := c.fs
	bl := fs.bl
	stklevel := fs.regLevel(bl.Nactvar) // level outside the block
	fs.removeVars(bl.Nactvar)           // remove block locals
	if bl.IsLoop {
		// Official: if (bl->isloop) hasclose = createlabel(ls, "break", 0, 0);
		c.fail("break label resolution not implemented (CMP-005; goto/label is Phase 5)")
		return
	}
	hasclose := false // official: set when the break label already existed
	if !hasclose && bl.Previous != nil && bl.Upval {
		c.codeABC(fs, bytecode.OpClose, stklevel, 0, 0)
	}
	fs.freereg = stklevel // free registers
	// Official: dyd->label.n = bl->firstlabel; fs->bl = bl->previous;
	// movegotosout / undefgoto — label machinery (CMP-005 / Phase 5).
	fs.bl = bl.Previous
}

// nvarStack returns the number of variables in the register stack
// (official luaY_nvarstack, lparser.c:243-245).
func (fs *FuncState) nvarStack() int { return fs.regLevel(fs.nactvar) }

// regLevel returns the register level for the given variable count
// (official reglevel, lparser.c:229-237): the register just above the
// topmost non-RdkCtc variable. RdkCtc (const-folded) variables occupy no
// register, so they are skipped.
func (fs *FuncState) regLevel(nvar int) int {
	for nvar--; nvar >= 0; nvar-- {
		vd := fs.localVar(nvar)
		if vd.Kind != RdkCtc {
			return vd.Ridx + 1
		}
	}
	return 0 // no variables in registers
}

// localVar returns the Vardesc of a function-relative local variable.
// (Official getlocalvardesc indexes the shared dyd->actvar array through
// fs->firstlocal.)
func (fs *FuncState) localVar(vidx int) *Vardesc {
	return &fs.c.actvar[fs.firstlocal+vidx]
}

// newLocalVar creates a new local variable with the given name and returns
// its function-relative index (official new_localvar, lparser.c:196-206).
// The variable is only registered here; its scope (register assignment +
// debug info) starts at adjustLocalVars.
//
// The MAXVARS check mirrors the official site. In the full pipeline
// internal/semantic already reports this error at the same check point
// (ADR-0011), so this is a defensive backstop — relevant because codegen
// counts hidden for-state registers the semantic analysis does not (KI-009).
func (c *Compiler) newLocalVar(name string) int {
	if c.err != nil {
		return -1
	}
	fs := c.fs
	c.checkLimit(len(c.actvar)+1-fs.firstlocal, maxVars, "local variables")
	c.actvar = append(c.actvar, Vardesc{Kind: VdkReg, Name: name})
	return len(c.actvar) - 1 - fs.firstlocal
}

// adjustLocalVars starts the scope for the last nvars created variables
// (official adjustlocalvars, lparser.c:309-320): each gets the next
// register (from the current register level) and a debug-info entry whose
// startpc is the current pc — for initialized locals the official
// localstat generates the value code first, so startpc lands after it
// (verified: the official listing's local startpc for `local a = 0.0` is
// the pc after the value's LOAD instruction).
func (c *Compiler) adjustLocalVars(nvars int) {
	fs := c.fs
	reglevel := fs.regLevel(fs.nactvar)
	for i := range nvars {
		vidx := fs.nactvar
		fs.nactvar++
		vd := fs.localVar(vidx)
		vd.Ridx = reglevel + i
		vd.Pidx = fs.registerLocalVar(vd.Name)
	}
}

// registerLocalVar adds a debug-information entry for a local variable
// (official registerlocalvar, lparser.c:175-188) and returns its index in
// the Proto's LocVars array.
func (fs *FuncState) registerLocalVar(name string) int {
	fs.f.LocVars = append(fs.f.LocVars, bytecode.LocVar{Name: name, StartPc: fs.pc()})
	return len(fs.f.LocVars) - 1
}

// removeVars closes the scope of all variables down to 'tolevel' (official
// removevars, lparser.c:326-334): each closed variable's locvar entry gets
// endpc = current pc. RdkCtc variables have no debug info (skipped).
func (fs *FuncState) removeVars(tolevel int) {
	for fs.nactvar > tolevel {
		fs.nactvar--
		if v := fs.localDebugInfo(fs.nactvar); v != nil {
			v.EndPc = fs.pc()
		}
	}
}

// localDebugInfo returns the locvar entry for a local variable, or nil for
// RdkCtc — compile-time constants carry no debug info (official
// localdebuginfo, lparser.c:251-260).
func (fs *FuncState) localDebugInfo(vidx int) *bytecode.LocVar {
	vd := fs.localVar(vidx)
	if vd.Kind == RdkCtc {
		return nil
	}
	return &fs.f.LocVars[vd.Pidx]
}

// allocUpvalue adds a new upvalue slot to the current function and returns
// it (official allocupvalue, lparser.c:352-362), enforcing MAXUPVAL=255.
// Returns nil after an error is latched — callers must check c.err before
// using the result (sentinel discipline, see package doc).
func (c *Compiler) allocUpvalue() *bytecode.Upvaldesc {
	if c.err != nil {
		return nil
	}
	fs := c.fs
	c.checkLimit(len(fs.f.Upvalues)+1, maxUpval, "upvalues")
	fs.f.Upvalues = append(fs.f.Upvalues, bytecode.Upvaldesc{})
	return &fs.f.Upvalues[len(fs.f.Upvalues)-1]
}

// setVararg marks the function vararg and emits the entry VARARGPREP
// (official setvararg, lparser.c:954-957): A = number of fixed parameters
// (the VM uses it to adjust the vararg frame — ldo.c).
func (c *Compiler) setVararg(fs *FuncState, nparams int) {
	fs.f.IsVararg = 1
	c.codeABC(fs, bytecode.OpVarargprep, nparams, 0, 0)
}

// checkLimit raises the official errorlimit message when v > l
// (official checklimit, lparser.c:87-89).
func (c *Compiler) checkLimit(v, l int, what string) {
	if v > l {
		c.errorLimit(l, what)
	}
}

// errorLimit builds "too many <what> (limit is <limit>) in <where>", where
// <where> is "main function" for the main chunk or "function at line %d"
// otherwise (official errorlimit, lparser.c:74-85).
func (c *Compiler) errorLimit(limit int, what string) {
	line := c.fs.f.Linedefined
	where := "main function"
	if line != 0 {
		where = fmt.Sprintf("function at line %d", line)
	}
	c.fail(fmt.Sprintf("too many %s (limit is %d) in %s", what, limit, where))
}
