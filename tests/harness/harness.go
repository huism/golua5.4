// Package harness is the shared support package for the end-to-end Lua
// program tests (VM-005): a test _ENV — the State's global table (STD-006) —
// built from the REAL base library (STD-001 — base.OpenBase, the complete
// luaopen_base surface: assert, collectgarbage, dofile, error, getmetatable,
// ipairs, loadfile, load, next, pairs, pcall, print, warn, rawequal,
// rawlen, rawget, rawset, select, setmetatable, tonumber, tostring, type,
// xpcall, _G, _VERSION), the REAL package library (STD-006 — pkglib.NewLib,
// the luaopen_package surface plus require), the real coroutine library
// (COR-006), the real string library (STD-002 — strlib.NewLib,
// the luaopen_string surface plus createmetatable's string metatable),
// the real table library (STD-003 — tblib.NewLib, the luaopen_table
// surface), the real math library (STD-004 — mathlib.NewLib, the
// luaopen_math surface), the real utf8 library (STD-005 — utf8lib.NewLib,
// the luaopen_utf8 surface), and a compile+execute helper that runs a program
// through the REAL compiler and VM end-to-end inside a protection boundary.
//
// The natives are test scaffolding, not production code: they exist so the
// corpus programs (which may only use the harness natives — no stdlib
// beyond them, per the corpus constraints) run identically under golua54
// and the official interpreter. Each native cites the official source it
// mirrors. The single source of truth for the program corpus and its
// official-derived goldens is corpus.go in this package; both
// tests/integration/e2e_test.go (fixed goldens, self-contained) and
// tests/differential/vm_prog_diff_test.go (live official comparison)
// iterate over it.
//
// Corpus constraints (documented here so every consumer sees them):
//   - The corpus was authored against the fixture surface and uses none of
//     the base-library globals. Since STD-001 (2026-12-15) the
//     setmetatable/type/collectgarbage the corpus needs are the REAL
//     base-library mirrors, and pairs/next/select/raw*/assert/tonumber/
//     getmetatable are available through base.OpenBase. The string
//     library (STD-002, 2026-12-16), the table library (STD-003,
//     2026-12-16), the math library (STD-004, 2026-12-16) and the utf8
//     library (STD-005, 2026-12-16) are registered as real mirrors too. ipairs landed with base.OpenBase
//     as well (2026-12-16 — the STD-003 C-API seams expose the
//     metamethod-aware get the iterator needs; registration follow-up
//     closed, not a mechanism gap). The loaders (load/loadfile/dofile) and
//     the package library (require + the package table) landed with STD-006
//     (2026-12-17); the program _ENV is now the State's global table itself.
//     The STD-001 closure (2026-12-18) completed the base_funcs surface:
//     error/pcall/xpcall/print/tostring/warn are the real library mirrors
//     now (the harness fixtures are gone). Generic-for programs hand-build
//     their iterator closures.
//   - String arithmetic and getmetatable(string) are the official shapes
//     since STD-002 (KI-020 closed): the string metatable carries the
//     eight arithmetic natives + the __index library chain, and numeric
//     strings coerce in arithmetic. Before STD-002 this was a registered
//     fidelity gap (Phase 8 boundary) — corpus programs authored in that
//     window avoid the shapes; newer batteries may use them.
//   - <close> IS supported (CMP-008 codegen + VM-008 execution) and covered
//     by the p39-p63 corpus batch. goto/label IS supported (CMP-007) and
//     covered by the p19-p30 corpus batch.
//   - print is the REAL base mirror since the STD-001 closure (2026-12-18):
//     streaming writes to the State's stdout channel, full luaL_tolstring
//     rendering per argument. Corpus programs still print only scalar
//     values: reference kinds render address-based ("%s: 0x...") and the
//     absolute pointer values are not comparable across implementations
//     (the cg06 count caliber), so goldens would encode machine-specific
//     addresses.
package harness

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/huism/golua54/internal/compiler"
	"github.com/huism/golua54/internal/lexer"
	"github.com/huism/golua54/internal/parser"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/stdlib/base"
	"github.com/huism/golua54/internal/stdlib/coroutine"
	dbglib "github.com/huism/golua54/internal/stdlib/debug"
	iolib "github.com/huism/golua54/internal/stdlib/io"
	mathlib "github.com/huism/golua54/internal/stdlib/math"
	oslib "github.com/huism/golua54/internal/stdlib/os"
	pkglib "github.com/huism/golua54/internal/stdlib/package"
	strlib "github.com/huism/golua54/internal/stdlib/string"
	tblib "github.com/huism/golua54/internal/stdlib/table"
	utf8lib "github.com/huism/golua54/internal/stdlib/utf8"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
	// The harness runs Lua programs, so the VM must be linked: its init
	// registers the frame-prep/execute/namer seams that runtime.Call and
	// runtime.Precall dispatch through (vm/wire.go). The chunk call itself
	// travels the runtime seams (runChunk's runner -> L.Call), not the vm
	// API directly.
	_ "github.com/huism/golua54/internal/vm"
)

// Run compiles src as the main chunk named chunkName (official chunk-name
// convention "@<name>", so error decoration renders "<name>:<line>: ") and
// executes it end-to-end inside a protection boundary with a fresh harness
// env. The chunk runs inside a runner native mirroring the official
// interpreter's pmain C frame (lua.c:626-668, invoked via lua_pcall at
// lua.c:682) — the bottom frame visible to Lua code, which debug.traceback
// renders "\t[C]: in ?" (see runChunk). print output is appended to out.
//
// The returned error is the protection-boundary error: a *runtime.Error for
// Lua errors (callers distinguish with errors.As), or nil on success.
// Parse/compile failures are returned as plain errors (not *runtime.Error),
// so callers can tell a malformed corpus program from a Lua-level error.
func Run(chunkName, src string, out *bytes.Buffer) error {
	return runChunk(chunkName, src, nil, out)
}

// RunWithStdin is Run with stdin injection: the io library's standard input
// handle wraps L.Stdin() (resolved at access time through the Stream.host
// closure), and the differential probes (i12-style) feed it. A nil stdin keeps
// NewEnv's safe empty default (a clean EOF — a program that reads stdin without
// injection gets nil, never the test process's stdin).
func RunWithStdin(chunkName, src string, stdin io.Reader, out *bytes.Buffer) error {
	return runChunk(chunkName, src, stdin, out)
}

func runChunk(chunkName, src string, stdin io.Reader, out *bytes.Buffer) error {
	block, err := parser.Parse(lexer.NewString(src))
	if err != nil {
		return fmt.Errorf("harness: parse %s: %w", chunkName, err)
	}
	main, err := compiler.New("@" + chunkName).CompileMain(block)
	if err != nil {
		return fmt.Errorf("harness: compile %s: %w", chunkName, err)
	}
	// The main chunk captures exactly one upvalue: the _ENV supplied as an
	// instack upvalue at index 0 (the harness pushes the closure with the
	// env as its single stack slot).
	if len(main.Upvalues) != 1 || !main.Upvalues[0].InStack || main.Upvalues[0].Idx != 0 {
		return fmt.Errorf("harness: main chunk upvalue set = %v, want the single _ENV (instack, idx 0)", main.Upvalues)
	}
	// STD-002: the State is created BEFORE the env — the string library's
	// createmetatable installs the string type's default metatable on it
	// (NewLib(L), lstrlib.c:1868-1872).
	L := runtime.NewState()
	// Host lifecycle (the official mirror): lua.exe closes the state at
	// exit, and lua_close's finalizer pass (GCSTPCLS + freeAllObjects,
	// lgc.c:1515) runs every pending __gc — the io library's file-close
	// finalizer included. The harness plays the host, so each Run closes
	// its state: without this, a probe that leaves a handle unanchored
	// (the official i13 fixture does; so does an io.input rebind) keeps
	// the file open until the Go GC collects it, and Windows temp-dir
	// cleanup fails on the live handle (interop ground truth 2026-12-20;
	// POSIX tolerates unlinking open files, which hid this).
	defer L.CloseState()
	env, err := NewEnv(out, L)
	if err != nil {
		return err
	}
	if stdin != nil {
		// STD-007: override the safe empty-stdin default NewEnv installed.
		L.SetStreams(stdin, out, out)
	}
	envUp := runtime.NewClosedUpvalue(env.Wrap())
	fn := runtime.WrapFunction(&runtime.Function{
		Closure: &runtime.Closure{Proto: main, Upvalues: []*runtime.Upvalue{envUp}},
	})
	// STD-009 host fidelity (lua.c): the official interpreter executes the
	// main chunk from inside its C main body 'pmain' (lua.c:626-668), which
	// main() invokes through lua_pcall (lua.c:682). pmain's C frame is
	// therefore the bottom frame visible to Lua code: debug.traceback renders
	// it "\t[C]: in ?" (funcinfo's C arm — source "=[C]", ldebug.c:260-266),
	// and level-counting queries (debug.getinfo levels, luaL_where) count it.
	// The harness plays the host, so it reproduces that structure: a runner
	// native (the pmain mirror) receives the chunk closure as its single
	// argument and executes it through the ordinary call path — the official
	// docall -> lua_pcall -> f_call -> luaD_callnoyield -> ccall(inc=nyci)
	// (lapi.c:1036-1039; ldo.c:680-682 -> 654-666), yieldable exactly like
	// the official main-chunk execution (nCCalls 2 during the chunk, the
	// same as the official pmain + docall pair).
	runner := runtime.WrapFunction(&runtime.Function{Native: func(L *runtime.State) (int, error) {
		return 0, L.Call(L.Ci().Func+1, runtime.MultRet)
	}})
	if err := L.Push(runner); err != nil {
		return fmt.Errorf("harness: push runner: %w", err)
	}
	if err := L.Push(fn); err != nil {
		return fmt.Errorf("harness: push closure: %w", err)
	}
	runnerIdx := L.Top() - 2
	return L.Pcall(func() error {
		return L.Call(runnerIdx, 0)
	})
}

// IsLuaError reports whether err is a Lua-level boundary error (a
// *runtime.Error) rather than a harness/compile/Go-level failure.
func IsLuaError(err error) bool {
	var luaErr *runtime.Error
	return errors.As(err, &luaErr)
}

// LuaError extracts the Lua boundary error from err (nil if err is not a
// Lua error).
func LuaError(err error) *runtime.Error {
	var luaErr *runtime.Error
	if errors.As(err, &luaErr) {
		return luaErr
	}
	return nil
}

// NewEnv builds the program _ENV: the State's GLOBAL table (STD-006 — the
// official main chunk's _ENV is the global table reached through the
// registry), populated with the REAL base library (STD-001 — base.OpenBase
// registers the complete luaopen_base surface, base_funcs[] order), the REAL
// package library (STD-006 — pkglib.NewLib registers the luaopen_package
// surface and require), the real coroutine library (COR-006),
// the real string library (STD-002 — strlib.NewLib registers the
// luaopen_string surface; the State L carries the string type's default
// metatable slot the createmetatable mirror installs, lstrlib.c:1851-1862),
// the real table library (STD-003 — tblib.NewLib registers the luaopen_table
// surface, ltablib.c:404-415; its natives read the string metatable slot at
// call time, so it follows the string library), the real math library
// (STD-004 — mathlib.NewLib registers the luaopen_math surface,
// lmathlib.c:782-800; like the string library it takes the State, which
// seeds the xoshiro256** RNG) and the real utf8 library (STD-005 —
// utf8lib.NewLib registers the luaopen_utf8 surface, lutf8lib.c:287-292;
// state-free like the table library).
//
// Context note on collectgarbage (GC-003, now registered through OpenBase):
// the official CLI starts GENERATIONAL (lua.c:645-646 GCRESTART+GCGEN)
// while golua54 runs incremental — probe programs that assert mode names
// need an explicit collectgarbage("incremental") prefix (probe cg05 pinned
// the CLI-side alternation for the Phase 10 registration).
func NewEnv(out *bytes.Buffer, L *runtime.State) (*table.Table, error) {
	// STD-006: the program _ENV is the State's GLOBAL table (the registry's
	// LUA_RIDX_GLOBALS slot), not a fresh table.New() — the official main
	// chunk's _ENV IS the global table (lua_pushglobaltable in luaopen_base /
	// luaopen_package, lbaselib.c:539 / loadlib.c:752), and the package
	// library registers require on it. Wrap is idempotent (runtime.initRegistry
	// already wrapped it once for the registry slot), so the chunk's single
	// _ENV upvalue binds this same table.
	env := L.Globals()
	// STD-001: the real base library (luaopen_base, lbaselib.c:537-548) —
	// the complete base_funcs surface: assert, collectgarbage, dofile,
	// error, getmetatable, ipairs, loadfile, load, next, pairs, pcall,
	// print, warn, rawequal, rawlen, rawget, rawset, select, setmetatable,
	// tonumber, tostring, type, xpcall, _G, _VERSION.
	if err := base.OpenBase(L, env); err != nil {
		return nil, fmt.Errorf("harness: base library: %w", err)
	}
	// STD-006: the package library — the REAL internal/stdlib/package mirror of
	// loadlib.c (pkglib.NewLib = the luaopen_package surface: the package table
	// with loadlib/searchpath/searchers/path/cpath/config/loaded/preload, plus
	// require registered on the global table — the official luaL_setfuncs on
	// lua_pushglobaltable, loadlib.c:752-754). Registered right after base,
	// matching the official openlibs order (linit.c:42-44: base, package).
	plib, err := pkglib.NewLib(L)
	if err != nil {
		return nil, fmt.Errorf("harness: package library: %w", err)
	}
	if err := env.Set(value.Str("package"), plib); err != nil {
		return nil, fmt.Errorf("harness: set package: %w", err)
	}
	// STD-001 closure (2026-12-18): the print/tostring/error/pcall/xpcall
	// fixtures are gone — the complete base_funcs surface registered through
	// base.OpenBase above carries them (render.go/protect.go). print writes
	// through the State's stdout channel, which the stream wiring below
	// routes to this env's output buffer.
	// COR-006: the coroutine library — the REAL internal/stdlib/coroutine
	// mirror of lcorolib.c (NewLib = the luaopen_coroutine surface), not a
	// fixture. Phase 8 wires it into the standard-library loader
	// (require'coroutine'); the harness registers the table directly so
	// corpus/probe programs can use coroutine.* end-to-end.
	lib, err := coroutine.NewLib(L)
	if err != nil {
		return nil, fmt.Errorf("harness: coroutine library: %w", err)
	}
	if err := env.Set(value.Str("coroutine"), lib); err != nil {
		return nil, fmt.Errorf("harness: set coroutine: %w", err)
	}
	// STD-002: the string library — the REAL internal/stdlib/string mirror
	// of lstrlib.c (NewLib = the luaopen_string surface: the function table
	// plus createmetatable's string metatable — the arithmetic natives +
	// __index chain, lstrlib.c:1851-1862; KI-020 closed: method sugar,
	// numeric-string arithmetic coercion and getmetatable(string) all
	// dispatch through it).
	slib, err := strlib.NewLib(L)
	if err != nil {
		return nil, fmt.Errorf("harness: string library: %w", err)
	}
	if err := env.Set(value.Str("string"), slib); err != nil {
		return nil, fmt.Errorf("harness: set string: %w", err)
	}
	// STD-003: the table library — the REAL internal/stdlib/table mirror
	// of ltablib.c (NewLib = the luaopen_table surface: concat, insert,
	// pack, unpack, remove, move, sort in the official tab_funcs[] order).
	// Registration order matters only for the string metatable slot the
	// natives read at CALL time (checktab's string arm — L.StringMetatable),
	// so the table library follows the string library here.
	tlib, err := tblib.NewLib(L)
	if err != nil {
		return nil, fmt.Errorf("harness: table library: %w", err)
	}
	if err := env.Set(value.Str("table"), tlib); err != nil {
		return nil, fmt.Errorf("harness: set table: %w", err)
	}
	// STD-004: the math library — the REAL internal/stdlib/math mirror of
	// lmathlib.c (NewLib = the luaopen_math surface: the 21 core + 8
	// LUA_COMPAT_5_3 functions in the official mathlib[] order, the
	// pi/huge/maxinteger/mininteger constants, and the xoshiro256** RNG
	// random/randomseed). Like the string library it takes the State (L
	// seeds the RNG from time + the State address); the RanState is captured
	// by the random/randomseed closures (a registered deviation — see the
	// math package doc).
	mlib, err := mathlib.NewLib(L)
	if err != nil {
		return nil, fmt.Errorf("harness: math library: %w", err)
	}
	if err := env.Set(value.Str("math"), mlib); err != nil {
		return nil, fmt.Errorf("harness: set math: %w", err)
	}
	// STD-005: the utf8 library — the REAL internal/stdlib/utf8 mirror of
	// lutf8lib.c (NewLib = the luaopen_utf8 surface: offset/codepoint/char/
	// len/codes in the official funcs[] order plus the charpattern constant;
	// state-free like the table library). Registered after math, matching
	// the official openlibs order (linit.c:42-54).
	ulib, err := utf8lib.NewLib(L)
	if err != nil {
		return nil, fmt.Errorf("harness: utf8 library: %w", err)
	}
	if err := env.Set(value.Str("utf8"), ulib); err != nil {
		return nil, fmt.Errorf("harness: set utf8: %w", err)
	}
	// STD-007: the io library — the REAL internal/stdlib/io mirror of liolib.c
	// (NewLib = the luaopen_io surface: the io table in iolib[] order + the
	// FILE* metatable family + the three standard handles). The official
	// openlibs order puts io between table and os (linit.c:47); the harness
	// registers it last because the existing string/table order deviation
	// (documented above) is load-bearing for the string metatable slot, and io
	// has no such dependency (it reads the registry at call time).
	//
	// Stream wiring: the io library's standard handles wrap the State's
	// stdin/stdout/stderr slots (resolved at access time). stdout/stderr route
	// to the test's output buffer — the same channel print writes to, so
	// ordering is preserved; stdin defaults to an empty reader (a clean EOF —
	// a safe default; tests that feed stdin use RunWithStdin, which overrides
	// it after NewEnv).
	L.SetStreams(strings.NewReader(""), out, out)
	lib, err = iolib.NewLib(L)
	if err != nil {
		return nil, fmt.Errorf("harness: io library: %w", err)
	}
	if err := env.Set(value.Str("io"), lib); err != nil {
		return nil, fmt.Errorf("harness: set io: %w", err)
	}
	// STD-008: the os library — the REAL internal/stdlib/os mirror of loslib.c
	// (NewLib = the luaopen_os surface: the os table in syslib[] order —
	// clock/date/difftime/execute/exit/getenv/remove/rename/setlocale/time/
	// tmpname). The official openlibs order puts os right after io (linit.c:47);
	// it is state-free (no metatable family, no registry slots), so it registers
	// after io with no ordering dependency.
	oslibVal, err := oslib.NewLib(L)
	if err != nil {
		return nil, fmt.Errorf("harness: os library: %w", err)
	}
	if err := env.Set(value.Str("os"), oslibVal); err != nil {
		return nil, fmt.Errorf("harness: set os: %w", err)
	}
	// STD-009: the debug library — the REAL internal/stdlib/debug mirror of
	// ldblib.c (NewLib = the luaopen_debug surface: the debug table in dblib[]
	// order — debug/getuservalue/gethook/getinfo/getlocal/getregistry/
	// getmetatable/getupvalue/upvaluejoin/upvalueid/setuservalue/sethook/
	// setlocal/setmetatable/setupvalue/traceback/setcstacklimit). The official
	// openlibs order puts debug last (linit.c:52); it reads the registry at call
	// time (the HOOKKEY hook table, package.loaded for traceback naming), so it
	// registers after os with no ordering dependency.
	dbglibVal, err := dbglib.NewLib(L)
	if err != nil {
		return nil, fmt.Errorf("harness: debug library: %w", err)
	}
	if err := env.Set(value.Str("debug"), dbglibVal); err != nil {
		return nil, fmt.Errorf("harness: set debug: %w", err)
	}
	// STD-009 host fidelity (linit.c:41-57 + lauxlib.c:996-1013): the official
	// luaL_openlibs "requires" every loaded library through luaL_requiref, which
	// registers LOADED[modname] = module table alongside setting the global. The
	// harness registers the same library set as globals, so it mirrors the LOADED
	// half here: package.loaded gets _G (luaopen_base returns the global table,
	// lbaselib.c:537-548) plus every library table. Two observable consequences,
	// both matching the official: debug.traceback's pushglobalfuncname
	// (lauxlib.c:79-98) scans this table to name frames — without the _G entry a
	// library C frame renders "in ?" where the official renders
	// "in function '<name>'" — and require of a library name short-circuits to
	// the registered table instead of searching for a file (ll_require,
	// loadlib.c:648-654).
	if plibTable, ok := table.AsTable(env.Get(value.Str("package"))); ok {
		if loaded, ok := table.AsTable(plibTable.Get(value.Str("loaded"))); ok {
			if err := loaded.Set(value.Str("_G"), env.Get(value.Str("_G"))); err != nil {
				return nil, fmt.Errorf("harness: loaded _G: %w", err)
			}
			for _, name := range []string{"package", "coroutine", "table", "io",
				"os", "string", "math", "utf8", "debug"} {
				if lv := env.Get(value.Str(name)); lv.IsTrue() {
					if err := loaded.Set(value.Str(name), lv); err != nil {
						return nil, fmt.Errorf("harness: loaded %s: %w", name, err)
					}
				}
			}
		}
	}
	return env, nil
}

// YieldNative is the luaB_yield mirror (lcorolib.c:112-114): nresults is the
// native's argument count (the relative lua_gettop), k = NULL. A TEST FIXTURE
// for the direct-Resume geometry: NewCoroutine exposes it as the bare "yield"
// global (no coroutine library in that env). The library mirror landed with
// COR-006 (stdlib/coroutine.YieldNative, registered as coroutine.yield); this
// fixture stays for the pre-library tests and suspends the running coroutine
// through runtime.Yield.
func YieldNative(L *runtime.State) (int, error) {
	return 0, L.Yield(L.GetTop())
}

// NewCoroutine compiles src as a coroutine body named chunkName over a fresh
// harness env extended with yield, pushes the closure onto a new coroutine
// (the resume geometry: the body function is the single pushed value), and
// returns the coroutine ready for Resume. The caller drives Resume directly to
// exercise a yield crossing a protected call (COR-003) — the create+resume
// shape of the official probes, which is what carries the suspension status
// (coroutine.wrap drops it; see auxwrap).
//
// This mirrors Run's compile step (the same main-chunk over-_ENV contract) but
// targets a coroutine instead of the main thread, so the body's pcall/xpcall
// take lua_pcallk path 2 (yieldable) and a yield inside them travels the
// continuation machinery.
func NewCoroutine(chunkName, src string, out *bytes.Buffer) (*runtime.State, error) {
	block, err := parser.Parse(lexer.NewString(src))
	if err != nil {
		return nil, fmt.Errorf("harness: parse %s: %w", chunkName, err)
	}
	main, err := compiler.New("@" + chunkName).CompileMain(block)
	if err != nil {
		return nil, fmt.Errorf("harness: compile %s: %w", chunkName, err)
	}
	if len(main.Upvalues) != 1 || !main.Upvalues[0].InStack || main.Upvalues[0].Idx != 0 {
		return nil, fmt.Errorf("harness: main chunk upvalue set = %v, want the single _ENV (instack, idx 0)", main.Upvalues)
	}
	// STD-002: the parent State owns the env's string metatable slot. The
	// topology is unchanged from before commit B — the parent is a fresh
	// state, so the coroutine still gets its own group — but the slot is
	// now on the SHARED parent group the coroutine inherits (the official
	// lua_newthread inherits the creator's G, lstate.c:293-317), so string
	// method sugar and arithmetic coercion work inside coroutines too.
	parent := runtime.NewState()
	env, err := NewEnv(out, parent)
	if err != nil {
		return nil, err
	}
	if err := env.Set(value.Str("yield"), runtime.WrapFunction(&runtime.Function{Native: YieldNative})); err != nil {
		return nil, fmt.Errorf("harness: set yield: %w", err)
	}
	envUp := runtime.NewClosedUpvalue(env.Wrap())
	fn := runtime.WrapFunction(&runtime.Function{
		Closure: &runtime.Closure{Proto: main, Upvalues: []*runtime.Upvalue{envUp}},
	})
	co := runtime.NewThread(parent)
	if err := co.Push(fn); err != nil {
		return nil, fmt.Errorf("harness: push body: %w", err)
	}
	return co, nil
}
