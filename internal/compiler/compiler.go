// Package compiler translates a parsed program (internal/ast) into Lua
// 5.4.9 bytecode prototypes (internal/bytecode), mirroring the official
// compiler pipeline: lparser.c (grammar-driven code generation), lcode.c
// (instruction emission, constant pool, jump patching), ldebug.h/lcode.c
// (line info) and lopcodes.h (instruction set).
//
// # Scope (CMP-003 compiler core · CMP-004 expressions · CMP-005 statements
// · CMP-006 function bodies · CMP-007 goto/label · CMP-008 <close> codegen)
//
// This package provides the code-generation infrastructure the official
// compiler is built from:
//
//   - FuncState: per-function state with the official register allocation
//     (local slots below nactvar, expression temporaries above, the
//     maxstacksize budget and the MAXREGS=255 check — lparser.c/lcode.c).
//   - Constant pool: addk deduplication with the official shared scanner
//     table semantics (stale cross-function indices detected by a
//     tag+value check; integral-float keys separated from integer keys).
//   - Jump backpatching: patch lists chained through the JMP sJ field
//     (getjump/fixjump/concat/patchlistaux/patchtestreg — lcode.c), the
//     Go equivalent of the official patchlistaux machinery. (The TASKS
//     row's "jmpgap" is a Lua 5.1-era name; 5.4 replaced it with the
//     patchlist mechanism plus the lasttarget basic-block mark.)
//   - Line info: the official savelineinfo/removelastlineinfo rules
//     (relative deltas, ABSLINEINFO anchors at LIMLINEDIFF/MAXIWTHABS).
//   - Proto tree: main-chunk entry (VARARGPREP + _ENV upvalue + final
//     return) and the open/close scaffolding nested function bodies hang
//     from; plus the luaK_finish post-pass (RETURN0/1 → RETURN promotion,
//     vararg C field, needclose k bit, JMP chain resolution).
//   - Statements (CMP-005): the official statement grammar of lparser.c —
//     assignments (restassign recursion with the multi-assignment
//     rotation, check_conflict, adjust_assign), local declarations (with
//     the <const> compile-time-constant fold and the <close> to-be-closed
//     marking of CMP-008: the duplicate check backstop, toclose
//     bookkeeping and checktoclose's OP_TBC emission), if/while/repeat/do
//     with jump backpatching and the block-level break label machinery,
//     numeric for (FORPREP/FORLOOP over the hidden "(for state)"
//     registers) and generic for (TFORPREP/TFORCALL/TFORLOOP over the
//     hidden state registers including the tbc slot R[base+3]), return
//     (with the official tail-call promotion, suppressed inside <close>
//     scopes — lparser.c:1826) and local function scaffolding.
//   - Labels/goto (CMP-007, labels.go + statement.go): the official
//     Labeldesc list / pending-goto list machinery (newlabelentry/
//     findlabel/solvegoto/createlabel/movegotosout/undefgoto) consumed by
//     the labelstat/gotostat statements and by break resolution.
//
// As of CMP-008 no Phase 5 compiler boundary remains: every construct of
// the Lua 5.4 grammar that the parser accepts compiles, and the boundaries
// that existed (function bodies → CMP-006, goto/label → CMP-007, <close>
// codegen → CMP-008) fail loudly if they ever regress (CLAUDE.md §6/§10 —
// never fake success; see TestCompileMainRemainingBoundaries). <close>
// EXECUTION (OP_TBC / OP_CLOSE / RETURN k=1 runtime semantics, the tbclist
// and __close dispatch) landed in VM-008 (internal/vm + internal/runtime/
// tbc.go, 2026-12-14).
//
// # Error model
//
// The official compiler aborts through a single longjmp per chunk: the
// first syntax/semantic error wins and nothing after it runs. golua54
// mirrors this with a sticky first error on Compiler (the same pattern
// internal/parser uses): every entry point checks c.err, and results
// returned after an error (pc positions, constant indices) are sentinels
// that must not be consumed — exactly like the parser's stale-token
// discipline. Error messages follow the official wording; the official
// luaX_syntaxerror "near <token>" suffix is refined when CMP-004/005 wire
// AST positions (see Error).
//
// # Verification
//
// Goldens are observed through the CMP-002 disassembler
// (bytecode.DisassembleString) and cross-checked against the official
// `luac -l -l` output (tests/differential/compiler_diff_test.go and the
// probe records in docs/PROGRESS.md). Nothing is ported: structures and
// rules are re-derived from the fixed official sources (ADR-0001/ADR-0007).
package compiler

import (
	"fmt"

	"github.com/huism/golua54/internal/ast"
	"github.com/huism/golua54/internal/bytecode"
)

// Error is a compile-time (code-generation) error.
//
// Msg is the official message text ("control structure too long",
// "function or expression needs too many registers", "too many local
// variables (limit is 200) in main function", ...). Line is the source
// line at detection time (official luaX_syntaxerror reports
// ls->linenumber — the current lexer line; here the compiler's current
// line).
//
// The official renders code-generation errors with a "near <token>"
// suffix (the token current at the error site). golua54's compiler walks
// the AST and has no token stream; the line carried is the AST node's
// position (documented refinement, same family as the near-suffix —
// see funcstate.go's errorLimit and statement.go's line handling). Error
// renders the semantic-error family form "LINE: MSG" (which is also the
// official form for errors raised without a token, e.g. "C stack
// overflow").
type Error struct {
	Msg  string
	Line int
}

// Error implements the error interface.
func (e *Error) Error() string {
	return fmt.Sprintf("%d: %s", e.Line, e.Msg)
}

// Compiler holds the state shared by every function of one chunk — the
// official LexState code-generation fields: the constant cache table
// (ls->h, shared so that entering or leaving functions can make cached
// indices stale — addk revalidates), the active-local-variable array
// (dyd->actvar, indexed per function through FuncState.firstlocal), the
// current line (ls->lastline) and the sticky first error.
type Compiler struct {
	source string           // official ls->source (chunk name, '@'/'=' prefix convention)
	kmap   map[constKey]int // official ls->h constant cache: key -> index in the current function's K
	actvar []Vardesc        // official dyd->actvar (all functions share one array)
	labels []LabelDesc      // official dyd->label (one list for the whole chunk; per-function via fs.firstlabel)
	gts    []LabelDesc      // official dyd->gt (pending gotos; per-block via BlockCnt.FirstGoto)
	line   int              // official ls->lastline ("line of last token consumed")
	fs     *FuncState       // current function (official ls->fs); nil when no function is open
	err    error            // sticky first error (official single longjmp per parse)
}

// New creates a compiler for a chunk with the given source name. The
// initial line is 1, mirroring luaX_setinput (llex.c:176: ls->lastline = 1).
func New(source string) *Compiler {
	return &Compiler{
		source: source,
		kmap:   make(map[constKey]int),
		line:   1,
	}
}

// fail records msg as the chunk's first error (official luaX_syntaxerror /
// luaK_semerror: the first error wins; later calls are no-ops).
func (c *Compiler) fail(msg string) {
	if c.err == nil {
		c.err = &Error{Msg: msg, Line: c.line}
	}
}

// CompileMain compiles the main chunk and returns its prototype.
//
// The main function is always a vararg function with a single _ENV
// upvalue (official mainfunc, lparser.c:1925-1944): open_func, setvararg
// (VARARGPREP A=numparams=0), the _ENV upvalue (instack, idx 0), the
// statement list, then close_func (final return + luaK_finish).
//
// Statement code generation is wired in (CMP-005), function bodies
// (CMP-006), goto/label (CMP-007) and <close> codegen (CMP-008); as of
// CMP-008 no compiler-side Phase 5 boundary remains — see the package
// scope above.
func (c *Compiler) CompileMain(block *ast.Block) (*bytecode.Proto, error) {
	main := &bytecode.Proto{SourceName: c.source}
	fs := c.openFunc(main, &BlockCnt{})
	c.setVararg(fs, 0) // main function is always declared vararg (lparser.c:1932)
	env := c.allocUpvalue(fs)
	env.InStack = true          // official env->instack = 1
	env.Idx = 0                 // official env->idx = 0 (register 0 holds _ENV at runtime)
	env.Kind = VdkReg           // official env->kind = VDKREG
	env.Name = "_ENV"           // official ls->envn (LUA_ENVIRONNAME)
	c.statList(fs, block.Stats) // official statlist(ls) (CMP-005); the
	// official check(ls, TK_EOS) is the parser's job and already ran.
	// Official close_func stamps the final RETURN with ls->lastline —
	// the chunk's last consumed token (lparser.c:757-760 + lcode.c:389;
	// probe db.lua:124: a chunk ending on 'end' carries RETURN [end's
	// line]; llex.c:176 seeds line 1 for an empty chunk).
	c.line = block.LastLine
	c.closeFunc()
	if c.err != nil {
		return nil, c.err
	}
	return main, nil
}
