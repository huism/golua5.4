// Package compiler translates a parsed program (internal/ast) into Lua
// 5.4.9 bytecode prototypes (internal/bytecode), mirroring the official
// compiler pipeline: lparser.c (grammar-driven code generation), lcode.c
// (instruction emission, constant pool, jump patching), ldebug.h/lcode.c
// (line info) and lopcodes.h (instruction set).
//
// # Scope (CMP-003 — compiler core)
//
// This package currently provides the code-generation infrastructure the
// official compiler is built from:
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
//
// Expression code generation is CMP-004, statement code generation is
// CMP-005, closure/upvalue resolution is CMP-006 (docs/TASKS.md). Until
// those land, CompileMain accepts only an empty statement list and says so
// explicitly (CLAUDE.md §6/§10: unimplemented features must fail loudly,
// never fake success). goto/label code generation is Phase 5; break-label
// resolution lands with CMP-005 — leaveBlock marks both boundaries.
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

	"golua54/internal/ast"
	"golua54/internal/bytecode"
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
// the AST and has no token stream; the near-suffix wiring is a documented
// refinement point for CMP-004/005 (AST nodes carry positions). Until
// then Error renders the semantic-error family form "LINE: MSG" (which is
// also the official form for errors raised without a token, e.g.
// "C stack overflow").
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
// CMP-003 boundary: the statement list must be empty — statement and
// expression code generation land with CMP-004/CMP-005 (docs/TASKS.md).
// A non-empty list is an explicit error, not a fake success.
func (c *Compiler) CompileMain(block *ast.Block) (*bytecode.Proto, error) {
	main := &bytecode.Proto{SourceName: c.source}
	fs := c.openFunc(main, &BlockCnt{})
	c.setVararg(fs, 0) // main function is always declared vararg (lparser.c:1932)
	env := c.allocUpvalue()
	env.InStack = true // official env->instack = 1
	env.Idx = 0        // official env->idx = 0 (register 0 holds _ENV at runtime)
	env.Kind = VdkReg  // official env->kind = VDKREG
	env.Name = "_ENV"  // official ls->envn (LUA_ENVIRONNAME)
	// statlist(ls) + check(ls, TK_EOS): statement code generation is
	// CMP-004/CMP-005; until then any statement is a clear boundary error.
	if len(block.Stats) > 0 {
		c.fail("statement code generation not implemented (CMP-004/CMP-005)")
	}
	c.closeFunc()
	if c.err != nil {
		return nil, c.err
	}
	return main, nil
}
