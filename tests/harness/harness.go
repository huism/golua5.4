// Package harness is the shared support package for the end-to-end Lua
// program tests (VM-005): a test _ENV — the State's global table (STD-006) —
// built from the REAL base library (STD-001 — base.OpenBase, the
// luaopen_base surface: assert, collectgarbage, dofile, getmetatable, ipairs,
// loadfile, load, next, pairs, rawequal, rawlen, rawget, rawset, select,
// setmetatable, tonumber, type, _G, _VERSION), the REAL package library
// (STD-006 — pkglib.NewLib, the luaopen_package surface plus require), the
// remaining harness fixtures (print/tostring/error/pcall/xpcall — the
// STD-001 deferrals, reasons in the base package doc), the real coroutine
// library (COR-006), the real string library (STD-002 — strlib.NewLib,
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
//     Still absent: warn (warnf protocol). Generic-for programs hand-build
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
//   - print only receives scalar values (nil/bool/number/string); reference
//     kinds (table/function) have address-based official rendering that is
//     not comparable, so printNative refuses them loudly instead of faking
//     output.
package harness

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"

	"golua54/internal/compiler"
	"golua54/internal/lexer"
	"golua54/internal/parser"
	"golua54/internal/runtime"
	"golua54/internal/stdlib/base"
	"golua54/internal/stdlib/coroutine"
	dbglib "golua54/internal/stdlib/debug"
	iolib "golua54/internal/stdlib/io"
	mathlib "golua54/internal/stdlib/math"
	oslib "golua54/internal/stdlib/os"
	pkglib "golua54/internal/stdlib/package"
	strlib "golua54/internal/stdlib/string"
	tblib "golua54/internal/stdlib/table"
	utf8lib "golua54/internal/stdlib/utf8"
	"golua54/internal/table"
	"golua54/internal/token"
	"golua54/internal/value"
	// The harness runs Lua programs, so the VM must be linked: its init
	// registers the frame-prep/execute/namer seams that runtime.Call and
	// runtime.Precall dispatch through (vm/wire.go). The chunk call itself
	// travels the runtime seams (runChunk's runner -> L.Call), not the vm
	// API directly.
	_ "golua54/internal/vm"
)

// Run compiles src as the main chunk named chunkName (official chunk-name
// convention "@<name>", so error decoration renders "<name>:<line>: ") and
// executes it end-to-end inside a protection boundary with a fresh harness
// env. The chunk runs inside a runner native mirroring the official
// interpreter's pmain C frame (lua.c:634-676, invoked via lua_pcall at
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
	// main chunk from inside its C main body 'pmain' (lua.c:634-676), which
	// main() invokes through lua_pcall (lua.c:682). pmain's C frame is
	// therefore the bottom frame visible to Lua code: debug.traceback renders
	// it "\t[C]: in ?" (funcinfo's C arm — source "=[C]", ldebug.c:260-266),
	// and level-counting queries (debug.getinfo levels, luaL_where) count it.
	// The harness plays the host, so it reproduces that structure: a runner
	// native (the pmain mirror) receives the chunk closure as its single
	// argument and executes it through the ordinary call path — the official
	// docall -> lua_pcall -> ccall(inc=1) (ldo.c:654-674), yieldable exactly
	// like the official main-chunk execution (nCCalls 2 during the chunk, the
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
// registers the luaopen_base globals), the REAL package library (STD-006 —
// pkglib.NewLib registers the luaopen_package surface and require), then the
// remaining fixtures (print/tostring/error/pcall/xpcall — the STD-001
// deferrals; see the base package doc), the real coroutine library (COR-006),
// the real string library (STD-002 — strlib.NewLib registers the
// luaopen_string surface; the State L carries the string type's default
// metatable slot the createmetatable mirror installs, lstrlib.c:1851-1863),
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
	// assert, collectgarbage, dofile, getmetatable, ipairs, loadfile, load,
	// next, pairs, rawequal, rawlen, rawget, rawset, select, setmetatable,
	// tonumber, type, _G, _VERSION.
	if err := base.OpenBase(env); err != nil {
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
	set := func(name string, f runtime.NativeFunc) error {
		return env.Set(value.Str(name), runtime.WrapFunction(&runtime.Function{Native: f}))
	}
	// Remaining fixtures — the STD-001 deferrals (base package doc):
	// print/tostring need the host output channel / reference-kind
	// rendering; error/pcall/xpcall are complete fixtures awaiting the move.
	if err := set("print", PrintNative(out)); err != nil {
		return nil, fmt.Errorf("harness: set print: %w", err)
	}
	if err := set("tostring", ToStringNative); err != nil {
		return nil, fmt.Errorf("harness: set tostring: %w", err)
	}
	if err := set("error", ErrorNative); err != nil {
		return nil, fmt.Errorf("harness: set error: %w", err)
	}
	if err := set("pcall", PcallNative); err != nil {
		return nil, fmt.Errorf("harness: set pcall: %w", err)
	}
	if err := set("xpcall", XcallNative); err != nil {
		return nil, fmt.Errorf("harness: set xpcall: %w", err)
	}
	// COR-006: the coroutine library — the REAL internal/stdlib/coroutine
	// mirror of lcorolib.c (NewLib = the luaopen_coroutine surface), not a
	// fixture. Phase 8 wires it into the standard-library loader
	// (require'coroutine'); the harness registers the table directly so
	// corpus/probe programs can use coroutine.* end-to-end.
	lib, err := coroutine.NewLib()
	if err != nil {
		return nil, fmt.Errorf("harness: coroutine library: %w", err)
	}
	if err := env.Set(value.Str("coroutine"), lib); err != nil {
		return nil, fmt.Errorf("harness: set coroutine: %w", err)
	}
	// STD-002: the string library — the REAL internal/stdlib/string mirror
	// of lstrlib.c (NewLib = the luaopen_string surface: the function table
	// plus createmetatable's string metatable — the arithmetic natives +
	// __index chain, lstrlib.c:1851-1863; KI-020 closed: method sugar,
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
	tlib, err := tblib.NewLib()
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
	ulib, err := utf8lib.NewLib()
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
	// (lauxlib.c:79-100) scans this table to name frames — without the _G entry a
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

// PrintNative mirrors print (lbaselib.c luaB_print): each argument rendered
// by tostring (value.ToString), tab-separated, newline-terminated. The
// output is appended to out. Reference kinds are refused loudly (corpus
// constraint — see the package doc).
func PrintNative(out *bytes.Buffer) runtime.NativeFunc {
	return func(L *runtime.State) (int, error) {
		var b strings.Builder
		funcIdx := L.Ci().Func
		for i := funcIdx + 1; i < L.Top(); i++ {
			if i > funcIdx+1 {
				b.WriteByte('\t')
			}
			v := L.Get(i)
			switch v.Kind() {
			case value.KindNil, value.KindBool, value.KindInt, value.KindFloat, value.KindString:
				b.WriteString(value.ToString(v))
			default:
				return 0, fmt.Errorf("harness print: %s value (arg %d) is not comparable (corpus constraint)",
					v.TypeName(), i-funcIdx-1)
			}
		}
		b.WriteByte('\n')
		out.WriteString(b.String())
		return 0, nil
	}
}

// ToStringNative mirrors luaB_tostring (lbaselib.c:499-503, via
// luaL_tolstring, lauxlib.c) for the scalar kinds: the rendering equals
// print's (value.ToString). Reference kinds take the official's __tostring
// metamethod arm (STD-007 B: luaL_tolstring calls the metamethod when the
// value's metatable carries one — the rendering is program-defined, so the
// io probes normalize it with gsub and stay comparable). The address-based
// DEFAULT rendering ("table: 0x..." / "userdata: 0x...") stays refused
// loudly (corpus constraint — same policy as PrintNative): a value without
// a usable __tostring still errors rather than faking output.
func ToStringNative(L *runtime.State) (int, error) {
	funcIdx := L.Ci().Func
	if L.Top() <= funcIdx+1 {
		return 0, fmt.Errorf("harness tostring: missing arg 1 (corpus constraint)")
	}
	v := L.Get(funcIdx + 1)
	switch v.Kind() {
	case value.KindNil, value.KindBool, value.KindInt, value.KindFloat, value.KindString:
		if err := L.Push(value.Str(value.ToString(v))); err != nil {
			return 0, err
		}
		return 1, nil
	case value.KindTable, value.KindUserdata:
		if mm, ok := tostringMetamethod(v); ok {
			return callTostring(L, funcIdx+1, mm)
		}
	}
	return 0, fmt.Errorf("harness tostring: %s value (arg 1) is not comparable (corpus constraint)",
		v.TypeName())
}

// tostringMetamethod resolves the value's __tostring — the official's
// luaL_getmetafield(L, idx, "__tostring") + function check (lauxlib.c,
// luaL_tolstring): the metatable's __tostring field when it holds a
// function, else absent (the default-refusal path).
func tostringMetamethod(v value.Value) (value.Value, bool) {
	var mt *table.Table
	switch v.Kind() {
	case value.KindTable:
		if t, ok := table.AsTable(v); ok {
			mt = t.Metatable()
		}
	case value.KindUserdata:
		mt = runtime.UserdataMetatable(v)
	}
	if mt == nil {
		return value.Nil(), false
	}
	mm := mt.Get(value.Str("__tostring"))
	if _, ok := runtime.AsFunction(mm); !ok {
		return value.Nil(), false
	}
	return mm, true
}

// callTostring calls the __tostring metamethod with the value at valueIdx
// (the official luaL_tolstring's lua_call(L, 1, 1) — callnoyield per TD-002);
// the result must be a string (the official's invalid-result arm), and is
// left on top for the caller's result count.
func callTostring(L *runtime.State, valueIdx int, mm value.Value) (int, error) {
	if err := L.Push(mm); err != nil { // the function (Call's funcIdx slot)
		return 0, err
	}
	if err := L.Push(L.Get(valueIdx)); err != nil { // the argument
		return 0, err
	}
	funcIdx := L.Top() - 2
	if err := L.CallNoYield(funcIdx, 1); err != nil {
		return 0, err
	}
	res := L.Get(L.Top() - 1)
	if !res.IsString() {
		return 0, fmt.Errorf("harness tostring: __tostring must return a string (corpus constraint)")
	}
	return 1, nil
}

// ErrorNative mirrors luaB_error (lbaselib.c:114-124) with the complete
// official level semantics (VM-009):
//
//   - level = luaL_optinteger(L, 2, 1) (lauxlib.c:455-458 ->
//     luaL_checkinteger:445-453 -> lua_tointegerx -> luaV_tointeger
//     lvm.c:155-161: string values convert via l_strton -> luaO_str2num,
//     floats need an exact integer representation within int64). Missing
//     or nil -> 1; a number WITHOUT an integer representation (2.7, inf,
//     nan, "2.7", overflow) -> the interror message (lauxlib.c:436-442)
//     "number has no integer representation"; a non-number ("abc", true,
//     table, function) -> tag_error (lauxlib.c:208-211) "number expected,
//     got <type>". Both raise through luaL_argerror (lauxlib.c:176) +
//     luaL_error (lauxlib.c:235) as a LUA error whose object carries the
//     luaL_where(L, 1) decoration of the frame that called error ("" when
//     that frame has no line info — probe e04/e07/e08/e09).
//   - The level is read BEFORE the object (luaB_error order): error({},
//     "abc") raises the bad-argument error, not the raw table.
//   - The funcname in "bad argument #2 to 'error' (...)" is the literal
//     'error': the official derives it from lua_getinfo "n" with a
//     pushglobalfuncname fallback (probe e07 — a local alias still reports
//     'error' because the global binding is found by identity). The corpus
//     calls the registered global; the full name-derivation machinery is
//     funcnamefromcode territory (documented simplification).
//   - lua_settop(L, 1): a MISSING arg 1 is nil-filled — the object is nil,
//     never stale stack content (probe: pcall(error) -> false, nil).
//   - a STRING object with level > 0 is prefixed with luaL_where(level)
//     (lauxlib.c:217-228: "src:line: " of the frame that many levels above
//     the error call; C frames, the base sentinel, out-of-range levels and
//     frames without line info yield ""); level <= 0 or a non-string
//     object throws bare (L.Raise — the official lua_error channel).
func ErrorNative(L *runtime.State) (int, error) {
	funcIdx := L.Ci().Func
	level, badArg := errorLevel(L, funcIdx)
	if badArg != "" {
		// luaL_error (lauxlib.c:235-243): luaL_where(L, 1) prefixes the
		// message — level 1 from error's own frame = the caller of error.
		msg := L.Where(1) + "bad argument #2 to 'error' (" + badArg + ")"
		return 0, L.Raise(value.Str(msg))
	}
	var obj value.Value
	if L.Top() > funcIdx+1 {
		obj = L.Get(funcIdx + 1)
	} else {
		obj = value.Nil() // lua_settop(L, 1) nil-fill
	}
	if obj.IsString() && level > 0 {
		obj = value.Str(L.Where(int(level)) + obj.Str())
	}
	return 0, L.Raise(obj)
}

// errorLevel mirrors the official error-level coercion chain (see
// ErrorNative). It returns the level and a non-empty bad-argument reason
// ("" = accepted). The coercion is tri-state per the official: an integer
// result (accepted), a number without an integer representation (interror
// first branch), or a non-number (tag_error).
func errorLevel(L *runtime.State, funcIdx int) (level int64, reason string) {
	if L.Top() <= funcIdx+2 {
		return 1, "" // luaL_opt: missing arg -> default 1
	}
	v := L.Get(funcIdx + 2)
	if v.IsNil() {
		return 1, "" // lua_isnoneornil -> default
	}
	switch v.Kind() {
	case value.KindInt:
		return v.Int(), ""
	case value.KindFloat:
		// lua_isnumber(float) is true, so interror's first branch always
		// applies: the only question is the integer representation.
		if i, ok := floatToInt(v.Float()); ok {
			return i, ""
		}
		return 0, "number has no integer representation"
	case value.KindString:
		// lua_tointegerx string path: l_strton -> luaO_str2num (integer
		// path first, then float) — golua54's lexer port of the same.
		kind, i, f, ok := lexer.NumberFromString(v.Str())
		if !ok {
			return 0, "number expected, got " + v.TypeName() // not a number
		}
		if kind == token.Int {
			return i, ""
		}
		if j, ok := floatToInt(f); ok {
			return j, ""
		}
		return 0, "number has no integer representation"
	}
	return 0, "number expected, got " + v.TypeName()
}

// floatToInt mirrors luaV_flttointeger's strict conversion (the
// lua_tointegerx path): a float converts only when it has an exact integer
// representation within lua_Integer (int64) range — probes e08/e11 pin
// 2.0/-2.0/-2^63/MaxInt64 accepted and 2.7/2^63/inf/nan rejected.
func floatToInt(f float64) (int64, bool) {
	if math.IsNaN(f) || math.IsInf(f, 0) || f != math.Trunc(f) {
		return 0, false
	}
	if f >= -9223372036854775808.0 && f < 9223372036854775808.0 {
		return int64(f), true
	}
	return 0, false
}

// finishPcall is the official finishpcall continuation (lbaselib.c:462-470),
// registered as the PcallK continuation of both protected calls. Both push
// 'true' before the call, so on a completed call it returns everything on the
// stack minus 'extra' values below the results; on an error status it returns
// false + the error object (pushvalue(-2) — the object PcallK's seterrorobj
// equivalent placed at funcIdx, now two slots below top after pushing false).
// On LUA_YIELD (a yield crossing the boundary) it returns the yielded values
// — finishCcall's k-branch invokes it exactly then (ldo.c:744).
func finishPcall(L *runtime.State, status runtime.ThreadStatus, ctx runtime.KContext) (int, error) {
	if status != runtime.StatusOK && status != runtime.StatusYield {
		if err := L.Push(value.Bool(false)); err != nil {
			return 0, err
		}
		if err := L.Push(L.Get(L.Top() - 2)); err != nil {
			return 0, err
		}
		return 2, nil
	}
	return L.GetTop() - int(ctx), nil
}

// PcallNative mirrors luaB_pcall (lbaselib.c:472-483): checkany(1); push true;
// lua_insert(L, 1) -> <true, f, args...>; lua_pcallk(func, MULTRET, 0, 0,
// finishpcall); return finishpcall(L, status, 0). lua_insert(L, 1) is
// frame-relative — index 1 = ci->func+1 (index2stack, lapi.c:95-108) — so
// 'true' lands directly below f. The yield-crossing protection runs through
// L.PcallK (lapi.c:1043-1082): path 1 (main thread, non-yieldable) protects
// with no continuation; path 2 (coroutine) registers finishPcall as the C
// continuation so a yield crossing pcall unwinds via unroll + precover and
// re-enters finishPcall on resume (COR-003). Go-level errors (never Lua
// values — pcall.go taxonomy) propagate.
func PcallNative(L *runtime.State) (int, error) {
	base0 := L.Ci().Func + 1 // f slot
	if err := L.Push(value.Bool(true)); err != nil {
		return 0, err
	}
	// lua_insert(L, 1): move f (and everything above it) up one slot, 'true'
	// into index 1 (frame-relative). Descending copy avoids clobbering.
	for i := L.Top() - 1; i >= base0; i-- {
		L.Set(i+1, L.Get(i))
	}
	L.Set(base0, value.Bool(true))
	funcIdx := base0 + 1 // f's new position
	st, err := L.PcallK(funcIdx, runtime.MultRet, runtime.SlotNone, 0, finishPcall)
	if err != nil {
		return 0, err // Go failure or path-2 Lua error: propagate (precover above)
	}
	return finishPcall(L, st, 0)
}

// XcallNative mirrors luaB_xpcall (lbaselib.c:487-501): n=gettop;
// checktype(2,FUNCTION); push true; pushvalue(1) (f-copy); lua_rotate(L, 3, 2)
// -> <f, err, true, f-copy, args...>; lua_pcallk(f-copy, MULTRET, 2, 2,
// finishpcall); return finishpcall(L, status, 2). The protected call runs on
// the COPY — the handler stays below the call region, so the callee's frame
// registers can never overwrite it (calling f in place was diagnosed live as
// a runaway: f's R[0] clobbered the handler slot). The official lua_rotate
// moves true/f-copy BELOW the function's arguments so f receives them as
// arguments; the previous layout (<f, err, args, true, f-copy>) gave nargs=0
// and dropped xpcall's arguments (discovered in COR-003). golua54 has no
// Rotate primitive, so the left-rotation by 2 is done manually. The handler
// is installed as the errfunc for the duration of the protected call (the
// official lua_pcallk ef parameter, lapi.c:1055-1073); errors pass through it
// at their raise site (applyErrfunc <- luaG_errormsg) and its single result
// replaces the object. The official luaL_checktype on the handler is Phase 8
// stdlib territory; the corpus always passes a function (documented
// simplification).
func XcallNative(L *runtime.State) (int, error) {
	fIdx := L.Ci().Func + 1 // f
	hIdx := fIdx + 1        // handler (errfunc)
	if err := L.Push(value.Bool(true)); err != nil {
		return 0, err
	}
	if err := L.Push(L.Get(fIdx)); err != nil {
		return 0, err
	}
	// lua_rotate(L, 3, 2) (lapi.c): index 3 = ci->func+3 = the first argument
	// (index2stack, lapi.c:95-108); rotate the segment [args..., true, f-copy]
	// left by 2 -> [true, f-copy, args...]. Manual left-rotation: save the two
	// moved values, shift the args down by 2 (descending so no slot is read
	// after being overwritten), place true/f-copy at the segment head.
	segStart := L.Ci().Func + 3
	k := L.Top() - segStart - 2 // argument count (between segStart and 'true')
	eTrue := L.Get(segStart + k)
	eFcopy := L.Get(segStart + k + 1)
	for i := k - 1; i >= 0; i-- {
		L.Set(segStart+2+i, L.Get(segStart+i))
	}
	L.Set(segStart, eTrue)
	L.Set(segStart+1, eFcopy)
	copyIdx := segStart + 1 // f-copy: the call runs on it
	st, err := L.PcallK(copyIdx, runtime.MultRet, hIdx, 2, finishPcall)
	if err != nil {
		return 0, err // Go failure or path-2 Lua error: propagate (precover above)
	}
	return finishPcall(L, st, 2)
}
