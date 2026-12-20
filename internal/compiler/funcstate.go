package compiler

import (
	"fmt"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/value"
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
// FirstLabel/FirstGoto record where this block's labels/pending gotos
// start in the shared lists (enterblock, lparser.c:645-646) — leaveBlock
// truncates the label list back to FirstLabel, and solvegotos/movegotosout
// scan only from FirstGoto so outer-block entries stay untouched.
type BlockCnt struct {
	Previous   *BlockCnt // chain (official struct BlockCnt *previous)
	Nactvar    int       // # active locals outside the block
	Upval      bool      // true if some variable in the block is an upvalue (CMP-006 sets it)
	IsLoop     bool      // true if the block is a loop
	InsideTbc  bool      // true inside the scope of a to-be-closed variable (<close> — CMP-008 localStat; generic for — CMP-005 forList)
	FirstLabel int       // index into Compiler.labels where this block's labels start
	FirstGoto  int       // index into Compiler.gts where this block's pending gotos start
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
	firstlabel   int             // index into Compiler.labels where this function's labels start (open_func)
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
		firstlabel:   len(c.labels), // official: fs->firstlabel = dyd->label.n (lparser.c:747)
	}
	f.MaxStacksize = 2
	f.SourceName = c.source // official open_func: f->source = ls->source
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
// lparser.c:640-650). The official enter/leavelevel pair at each
// statement is a C-stack recursion guard (luaE_enterCstack/leaveCstack);
// the Go compiler has no C stack to guard, so it is intentionally absent
// here (statement.go documents the omission).
func (fs *FuncState) enterBlock(bl *BlockCnt, isLoop bool) {
	bl.IsLoop = isLoop
	bl.Nactvar = fs.nactvar
	bl.FirstLabel = len(fs.c.labels) // official bl->firstlabel = dyd->label.n
	bl.FirstGoto = len(fs.c.gts)     // official bl->firstgoto = dyd->gt.n
	bl.Upval = false
	bl.InsideTbc = fs.bl != nil && fs.bl.InsideTbc
	bl.Previous = fs.bl
	fs.bl = bl
	// Official: lua_assert(fs->freereg == luaY_nvarstack(fs)) — debug-only.
}

// leaveBlock pops the current block (official leaveblock, lparser.c:672-694).
//
// The faithful sequence: block locals are removed (locvar endpcs stamped
// at the current pc); a loop block resolves pending 'break's through
// createlabel (the official "break" label is synthetic — breakstat just
// records a goto, lparser.c:1438-1442); an upvalue-capturing block whose
// break label did not already need a close emits CLOSE at the level
// outside the block; the register level and the label list truncate back
// to the block's entry; nested blocks move pending gotos out, and the
// outermost block reports undefined gotos (undefgoto — unreachable
// through the full pipeline because the semantic analysis rejects
// "break outside loop" first; kept faithful for the CMP-007 label/
// goto implementation's backstop path).
func (c *Compiler) leaveBlock() {
	fs := c.fs
	bl := fs.bl
	stklevel := fs.regLevel(bl.Nactvar) // level outside the block
	nactvarIn := fs.nactvar             // block-local count, for the truncation below
	fs.removeVars(bl.Nactvar)           // remove block locals
	hasclose := false
	if bl.IsLoop { // has to fix pending breaks?
		hasclose = c.createLabel("break", 0, false)
	}
	if !hasclose && bl.Previous != nil && bl.Upval { // still need a 'close'?
		c.codeABC(fs, bytecode.OpClose, stklevel, 0, 0)
	}
	fs.freereg = stklevel               // free registers
	c.labels = c.labels[:bl.FirstLabel] // remove local labels (official dyd->label.n)
	fs.bl = bl.Previous                 // current block now is previous one
	if bl.Previous != nil {             // was it a nested block?
		c.moveGotosOut(fs, bl) // update pending gotos to enclosing block
	} else {
		if bl.FirstGoto < len(c.gts) { // still pending gotos?
			c.undefGoto(&c.gts[bl.FirstGoto]) // error
		}
	}
	// Official removevars truncates the shared actvar array (lparser.c:329:
	// dyd->actvar.n -= (fs->nactvar - tolevel)), restoring the invariant
	// actvar.n == firstlocal + nactvar that new_localvar's append index and
	// MAXVARS check rely on. The official truncates BEFORE movegotosout,
	// which then reads the removed variables' (still-allocated in C) ridx
	// values to decide the close bit; the Go slice shrink must wait until
	// those reads are done, so the truncation lands here — the last point
	// where it is observationally identical to the official order.
	fs.c.actvar = fs.c.actvar[:len(fs.c.actvar)-(nactvarIn-bl.Nactvar)]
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
	c.checkLimit(fs, len(c.actvar)+1-fs.firstlocal, maxVars, "local variables")
	if c.err != nil {
		// Official checklimit longjmps before growvector/append
		// (lparser.c:198-202): once the limit fires the variable is never
		// registered. Appending anyway would desync actvar from the
		// callers' variable counts and let later index consumers run wild
		// (review F1, 2026-12-20: actvar[-1] panic / enclosing-scope
		// Vardesc clobber on multi-variable local lists).
		return -1
	}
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
	if c.err != nil {
		// Defensive net for the index consumers below: with a sticky error
		// the official longjmps before adjustlocalvars ever runs (and a
		// desynced actvar would index out of range here — review F1).
		return
	}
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
// removevars, lparser.c:326-334): the shared actvar array is truncated back
// (official: dyd->actvar.n -= (fs->nactvar - tolevel)) — without it a later
// newLocalVar would append past stale entries while adjustLocalVars indexes
// by nactvar, desynchronizing the two views of the same variable; then each
// closed variable's locvar entry gets endpc = current pc. RdkCtc variables
// have no debug info (skipped).
// The official also truncates the shared actvar array here (lparser.c:329);
// leaveBlock performs that truncation instead (after movegotosout has read
// the removed entries — see its comment).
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

// allocUpvalue adds a new upvalue slot to the given function and returns
// it (official allocupvalue, lparser.c:352-362), enforcing MAXUPVAL=255.
// 'fs' is the function the slot belongs to — NOT necessarily c.fs: while a
// nested body is open, singleVarAux creates upvalues at intermediate levels
// (newupvalue's fs argument), and the official allocates on exactly that
// level. Returns nil after an error is latched — callers must check c.err
// before using the result (sentinel discipline, see package doc).
func (c *Compiler) allocUpvalue(fs *FuncState) *bytecode.Upvaldesc {
	if c.err != nil {
		return nil
	}
	c.checkLimit(fs, len(fs.f.Upvalues)+1, maxUpval, "upvalues")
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
// (official checklimit, lparser.c:87-89). 'fs' is the function the limit
// is reported for (official errorlimit reads fs->f->linedefined).
func (c *Compiler) checkLimit(fs *FuncState, v, l int, what string) {
	if v > l {
		c.errorLimit(fs, l, what)
	}
}

// errorLimit builds "too many <what> (limit is <limit>) in <where>", where
// <where> is "main function" for the main chunk or "function at line %d"
// otherwise (official errorlimit, lparser.c:74-85).
func (c *Compiler) errorLimit(fs *FuncState, limit int, what string) {
	line := fs.f.Linedefined
	where := "main function"
	if line != 0 {
		where = fmt.Sprintf("function at line %d", line)
	}
	c.fail(fmt.Sprintf("too many %s (limit is %d) in %s", what, limit, where))
}
