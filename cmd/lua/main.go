// Command lua is the golua54 command-line interpreter: a verbatim port of
// the official Lua 5.4.9 stand-alone interpreter (src/lua.c of the
// reference tree — docs/compatibility/upstream.md), running on the golua54
// register VM through the public embedding API (the lua package) and the
// runtime seams the C original uses directly (the errfunc channel, the
// interrupt cell, the loader, the stack geometry).
//
// Port caliber (docs/TASKS.md CLI-001):
//
//   - Structure mirrors lua.c verbatim: main stops the GC, calls the
//     anonymous pmain native under a protected call, reports and maps the
//     exit code; pmain walks collectargs -> usage/version -> LUA_NOENV ->
//     openlibs -> arg table -> GC restart+generation -> LUA_INIT ->
//     runargs -> script -> REPL, in the official order.
//   - The pmain frame is an anonymous native frame (runtime.WrapFunction,
//     the lua_pushcfunction caliber), so the msghandler traceback ends
//     with "[C]: in ?" exactly like the official: luaD_pcall does not
//     reset L->ci, the main chunk stacks on pmain's C frame.
//   - SIGINT maps to docall's setsignal pair (lua.c:160/162) through the
//     signal.go window: the first signal installs the InterruptedError
//     sentinel (the official lstop hook caliber, lua.c:63-67), a second
//     falls through to the Go runtime default disposition (the official
//     SIG_DFL mirror).
//   - The official reads argc/argv from pmain's stack arguments
//     (lua.c:627-628); the Go port's closure captures os.Args — the
//     frame geometry the traceback shape depends on is identical.
//   - Stack geometry inside the pmain frame uses the runtime seams (the
//     official's C frame caliber: GetTop/index2stack are frame-relative,
//     lua.c/lapi.c). The public stack layer's base-level embedder caliber
//     (SetTop/Pop's idx+1 form) does not apply inside a C frame; docall,
//     lPrint and the REPL work at the runtime seam instead.
//
// Registered deviations (docs/KNOWN_ISSUES.md, CLI-001):
//
//   - The -v banner prints the golua54 identity line instead of the
//     official LUA_COPYRIGHT (lua.c:169) — the PUC-Rio copyright is
//     not ours to print (CLAUDE.md §5/§8). The official string:
//     "Lua 5.4.9  Copyright (C) 1994-2026 Lua.org, PUC-Rio".
//   - luaL_checkversion (lua.c:632) is skipped: golua54 is the
//     single-version 5.4.9 implementation, the check's only job.
//   - lua_stdin_is_tty (lua.c:406-431) is the pure-Go ModeCharDevice
//     probe (internal/platform.IsTTY), not isatty(0).
//   - A Go-level failure inside pmain (no official counterpart — the C
//     original has no error channel outside lua_error) reports through
//     l_message and exits 1.
//
// The official's own inconsistencies port verbatim, not "fixed": the
// stdin-script branch (lua.c:659-665) does not check dofile's status — a
// stdin script error still exits 0 — while the '-' script path
// (handle_script, lua.c:257-268) checks it and exits 1 (probed against
// the reference build, 2026-12-19).
package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/huism/golua54/internal/loader"
	"github.com/huism/golua54/internal/platform"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/stdlib/debug"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
	"github.com/huism/golua54/lua"
)

// progname and prognameNull mirror the official static progname
// (lua.c:37, default LUA_PROGNAME "lua", lua.c:24-26) and doREPL's
// progname = NULL caliber (lua.c:605-606): l_message prefixes "%s: "
// only while progname is non-NULL. collectargs overwrites progname from
// argv[0] when it is non-empty (lua.c:290-291).
var (
	progname     = "lua"
	prognameNull bool
)

// main mirrors the official main (lua.c:671-687): create the state, stop
// the GC while building it, call pmain under a protected call, read the
// result back, report, close, and map (result && status == LUA_OK) to
// the exit code.
func main() {
	// The official's stdio are text-mode FILE* on the process fds: the
	// State's standard channels ride the platform conversion wrappers
	// (Windows: the CRT folds "\r\n" on input and renders "\n" -> "\r\n"
	// on output — probes tw1/ps7/ps8 2026-12-21; POSIX identity). The
	// child spawns (os.execute/io.popen) inherit the raw process handles
	// and are unaffected.
	s := lua.NewState(
		lua.WithStdin(platform.TextReader(os.Stdin)),
		lua.WithStdout(platform.TextWriter(os.Stdout)),
		lua.WithStderr(platform.TextWriter(os.Stderr)),
	)
	code := runCLI(s)
	s.Close() // lua_close (lua.c:685) — before the exit
	os.Exit(code)
}

// runCLI is the official main's body on a golua54 state.
func runCLI(s *lua.State) int {
	L := s.L
	// Official: lua_gc(L, LUA_GCSTOP) (lua.c:678). golua54's NewGroup
	// starts stopped (GcStpGc — the construction-phase caliber); the
	// explicit stop mirrors the official and is a no-op.
	if _, err := L.GC(runtime.GCStop); err != nil {
		lMessage(s, err.Error())
		return 1
	}
	// The official pushes pmain + argc + argv and calls
	// lua_pcall(L, 2, 1, 0) (lua.c:679-682). The pmain frame must stay
	// anonymous (the traceback "[C]: in ?" caliber); the Go port's
	// Native closure captures os.Args instead of the stack arguments.
	funcIdx := L.Top() // the base-frame 'function' placeholder sits at slot 0
	if err := L.Push(runtime.WrapFunction(&runtime.Function{Native: pmainNative(s)})); err != nil {
		lMessage(s, err.Error())
		return 1
	}
	st, err := L.PcallK(funcIdx, 1, -1, 0, nil) // lua_pcall(L, 0, 1, 0); -1 = no errfunc
	if err != nil {
		// A Go-level failure — no official counterpart (registered
		// deviation): report and fail.
		lMessage(s, err.Error())
		return 1
	}
	// result = lua_toboolean(L, -1) (lua.c:683) — pmain's single result.
	result := false
	if top := L.Top(); top > funcIdx {
		result = L.Get(top - 1).IsTrue()
	}
	report(s, st)
	if result && st == runtime.StatusOK {
		return 0
	}
	return 1
}

// pmainNative mirrors the official pmain (lua.c:626-668). The state
// closure carries the public handles (OpenLibs, the channels); the VM
// state comes through the Native signature.
func pmainNative(s *lua.State) runtime.NativeFunc {
	return func(L *runtime.State) (int, error) {
		argv := os.Args
		argc := len(argv)
		args, script := collectargs(argv)
		optlim := argc // first argv not an option
		if script > 0 {
			optlim = script
		}
		// luaL_checkversion (lua.c:632): skipped — registered deviation.
		if args == hasError { // bad arg?
			printUsage(s, argv[script]) // 'script' has index of bad arg
			return 0, nil
		}
		if args&hasSandbox != 0 { // option '--sandbox'? (SEC-003)
			// The restricted mode installs BEFORE the libraries open
			// (OpenLibs consults the trim policy for the stub tables)
			// and before any user code — the ApplyLimits/
			// ApplyCapabilities contract. The main() state was built
			// before argv parsing (the official's pmain-on-stack shape),
			// so the policy installs through the runtime seams here.
			applySandbox(L)
		}
		if args&hasV != 0 { // option '-v'? (lua.c:637-638)
			printVersion(s)
		}
		if args&hasNoEnv != 0 { // option '-E'? (lua.c:639-642)
			// Signal for libraries to ignore env vars — the package
			// library's noenv probe reads it (the loadlib.c:276-282
			// mirror, package.go).
			_ = L.Registry().Set(value.Str("LUA_NOENV"), value.Bool(true))
		}
		if err := s.OpenLibs(); err != nil { // luaL_openlibs (lua.c:643)
			return 0, err
		}
		createargtable(s, argv, argc, script)
		if _, err := L.GC(runtime.GCRestart); err != nil { // lua.c:645
			return 0, err
		}
		if _, err := L.GC(runtime.GCGen, 0, 0); err != nil { // lua.c:646
			return 0, err
		}
		if args&hasNoEnv == 0 { // no option '-E'? (lua.c:647-650)
			st, err := handleLUAInit(s)
			if err != nil {
				return 0, err
			}
			if st != runtime.StatusOK {
				return 0, nil // error running LUA_INIT
			}
		}
		if ok, err := runargs(s, argv, optlim); err != nil { // lua.c:651-652
			return 0, err
		} else if !ok {
			return 0, nil // something failed
		}
		if script > 0 { // execute main script (lua.c:653-656)
			st, err := handleScript(s, argv, script)
			if err != nil {
				return 0, err
			}
			if st != runtime.StatusOK {
				return 0, nil // interrupt in case of error
			}
		}
		if args&hasI != 0 { // -i option? (lua.c:657-658)
			if err := doREPL(s); err != nil {
				return 0, err
			}
		} else if script < 1 && args&(hasStat|hasV) == 0 { // no active option?
			if platform.IsTTY(os.Stdin) { // running in interactive mode?
				printVersion(s)
				if err := doREPL(s); err != nil {
					return 0, err
				}
			} else if _, err := dofile(s, ""); err != nil {
				// Executes stdin as a file (lua.c:664). The official does
				// NOT check dofile's status here — a stdin script error
				// still exits 0 (probe 2026-12-19: "error" on stdin ->
				// rc 0) while the '-' path exits 1. Ported verbatim.
				return 0, err
			}
		}
		_ = L.Push(value.Bool(true)) // signal no errors (lua.c:666-667)
		return 1, nil
	}
}

// Option mask bits (lua.c:272-276): has_error 1, has_i 2, has_v 4,
// has_e 8, has_E 16.
const (
	hasError   = 1  // bad option
	hasI       = 2  // -i
	hasV       = 4  // -v
	hasStat    = 8  // -e (the official has_e)
	hasNoEnv   = 16 // -E (the official has_E)
	hasSandbox = 32 // --sandbox (SEC-003 golua54 extension — not official)
)

// collectargs mirrors the official (lua.c:286-341). It returns the option
// mask and the 'first' index: the bad argument's index when hasError is
// set, -1 when there is no program name (Go's os.Args always carries
// one), 0 when there is no script name, else the script name's index.
func collectargs(argv []string) (args int, first int) {
	if len(argv) == 0 {
		return 0, -1 // official: argv[0] == NULL (lua.c:293-295)
	}
	if argv[0] != "" { // not empty? (lua.c:290-292)
		progname = argv[0]
	}
	for i := 1; i < len(argv); i++ {
		first = i
		a := argv[i]
		if len(a) == 0 || a[0] != '-' { // not an option? (lua.c:298-300)
			return args, first // stop handling options
		}
		if len(a) == 1 {
			// Bare "-": the script "name" is '-' (lua.c:308-309 — the
			// official's argv[i][1] == '\0' arm).
			return args, first
		}
		switch a[1] {
		case '-': // "--" (lua.c:302-307); golua54's "--sandbox" (SEC-003)
			if a == "--sandbox" {
				// The restricted-mode option (ADR-0010's "--sandbox-
				// class option", named in SEC-003). Not official: the
				// usage block stays verbatim official (the extension is
				// registered in SECURITY.md), and any other "--xxx"
				// keeps the official rejection below.
				args |= hasSandbox
				continue
			}
			if len(a) > 2 { // extra characters after '--'?
				return hasError, first
			}
			// If there is a script name, it comes after '--'
			if i+1 < len(argv) {
				first = i + 1
			} else {
				first = 0
			}
			return args, first
		case 'E':
			if len(a) > 2 { // extra characters?
				return hasError, first
			}
			args |= hasNoEnv
		case 'W':
			if len(a) > 2 {
				return hasError, first
			}
			// The official carries no mask bit for -W: it only affects
			// runargs (lua.c:315-318).
		case 'i':
			args |= hasI // (-i implies -v) /* fallthrough */
			fallthrough
		case 'v':
			if len(a) > 2 {
				return hasError, first
			}
			args |= hasV
		case 'e':
			args |= hasStat // /* fallthrough */
			fallthrough
		case 'l': // both options need an argument (lua.c:328-333)
			if len(a) == 2 { // no concatenated argument?
				i++ // try next 'argv'
				if i >= len(argv) || (len(argv[i]) > 0 && argv[i][0] == '-') {
					return hasError, first // no next argument or another option
				}
			}
		default:
			return hasError, first // invalid option (lua.c:335-336)
		}
	}
	first = 0 // no script name (lua.c:339-340)
	return args, first
}

// printUsage mirrors the official (lua.c:83-103): the "%s: " program
// prefix, the bad-option line ('%s' needs argument for -e/-l,
// unrecognized option otherwise) and the fixed usage block. The usage
// text is verbatim official — the option table is the CLI contract; only
// the program name is golua54's. The golua54 "--sandbox" extension
// (SEC-003) is deliberately NOT listed here (the diff tests pin this
// block byte-exact against the official): it is registered in
// SECURITY.md and docs/compatibility/security.md instead.
func printUsage(s *lua.State, badoption string) {
	w := s.L.Stderr()
	if !prognameNull {
		fmt.Fprint(w, progname+": ")
	}
	if len(badoption) > 1 && (badoption[1] == 'e' || badoption[1] == 'l') {
		fmt.Fprintf(w, "'%s' needs argument\n", badoption)
	} else {
		fmt.Fprintf(w, "unrecognized option '%s'\n", badoption)
	}
	fmt.Fprintf(w, `usage: %s [options] [script [args]]
Available options are:
  -e stat   execute string 'stat'
  -i        enter interactive mode after executing 'script'
  -l mod    require library 'mod' into global 'mod'
  -l g=mod  require library 'mod' into global 'g'
  -v        show version information
  -E        ignore environment variables
  -W        turn warnings on
  --        stop handling options
  -         stop handling options and execute stdin
`, progname)
}

// goluaVersionBanner is the golua54 identity line printed by -v and the
// interactive-mode banner. Registered deviation: the official prints
// LUA_COPYRIGHT (lua.c:169) — "Lua 5.4.9  Copyright (C) 1994-2026
// Lua.org, PUC-Rio" — and that copyright is not ours to print
// (CLAUDE.md §5/§8; docs/KNOWN_ISSUES.md CLI-001).
const goluaVersionBanner = "golua54 0.1.0  pure Go implementation of Lua 5.4.9"

// printVersion mirrors the official (lua.c:168-171): the banner plus
// lua_writeline's newline (Go's os.Stdout is unbuffered — the official
// fflush has no counterpart).
func printVersion(s *lua.State) {
	fmt.Fprintln(s.L.Stdout(), goluaVersionBanner)
}

// lMessage mirrors the official (lua.c:110-113): the optional "%s: "
// program-name prefix, then the message line. doREPL's NULL caliber
// (lua.c:605-606) suppresses the prefix inside interactive mode.
func lMessage(s *lua.State, msg string) {
	w := s.L.Stderr()
	if !prognameNull {
		fmt.Fprint(w, progname+": ")
	}
	fmt.Fprintln(w, msg)
}

// report mirrors the official (lua.c:120-129): a non-OK status prints
// the top-of-stack error object — lua_tostring's string/number arms, the
// official's NULL placeholder otherwise — and pops it.
func report(s *lua.State, status runtime.ThreadStatus) runtime.ThreadStatus {
	if status != runtime.StatusOK {
		msg := "(error message not a string)"
		if top := s.L.Top(); top > 0 {
			switch v := s.L.Get(top - 1); v.Kind() {
			case value.KindString:
				msg = v.Str()
			case value.KindInt, value.KindFloat:
				msg = value.NumberToString(v)
			}
			s.L.Pop(1) // remove message
		}
		lMessage(s, msg)
	}
	return status
}

// newMsghandler builds the official msghandler (lua.c:135-147) — the
// message function docall installs under every chunk call. The official
// is an anonymous lua_pushcfunction; the WrapFunction native is the same
// caliber (the traceback renders it "[C]: in ?").
func newMsghandler() *runtime.Function {
	return &runtime.Function{Native: func(L *runtime.State) (int, error) {
		// The error object is the handler's single argument: applyErrfunc
		// pushes handler + object and calls (error.go's errfunc channel,
		// the luaG_errormsg mirror, ldebug.c:835-845).
		obj := value.Nil()
		if ci := L.Ci(); ci.Func+1 < L.Top() {
			obj = L.Get(ci.Func + 1)
		}
		var msg string
		if obj.Kind() == value.KindString {
			msg = obj.Str() // lua_tostring(1) non-NULL (lua.c:136)
		} else {
			// luaL_callmeta(L, 1, "__tostring") with the official's strict
			// string gate (lua.c:138-139: lua_type(-1) == LUA_TSTRING — a
			// number result does NOT pass here, unlike tostring()'s
			// lua_isstring arm).
			res, ok, err := callMetaString(L, obj, "__tostring")
			if err != nil {
				// A handler-internal raise propagates like the official's
				// (its recursion stays bounded by MaxCCalls —
				// applyErrfunc's doc, probe p43).
				return 0, err
			}
			if ok {
				// That is the message (lua.c:140) — returned alone, no
				// traceback.
				_ = L.Push(res)
				return 1, nil
			}
			msg = fmt.Sprintf("(error object is a %s value)", obj.TypeName())
		}
		tb, err := debuglib.TracebackString(L, 1)
		if err != nil {
			return 0, err
		}
		// luaL_traceback(L, L, msg, 1) (lua.c:145): msg, newline, then
		// the "stack traceback:" block — level 1 skips the handler's own
		// frame exactly as the official's getstack walk does.
		_ = L.Push(value.Str(msg + "\n" + tb))
		return 1, nil // return the traceback (lua.c:146)
	}}
}

// callMetaString runs the official luaL_callmeta (lauxlib.c:889-896) for
// one event: the RAW metamethod lookup (luaL_getmetafield ->
// luaT_gettmbyobj, ltm.c:71-84 — table/userdata/string metatables, no
// __metatable protection), then the call of whatever the field holds
// with the object as the single argument (the official does NOT
// type-check the field: a non-function raises inside, and the official's
// handler-internal-error recursion applies). ok reports the official's
// callmeta success (the field present — non-NIL); res is the single
// result, popped off the stack.
func callMetaString(L *runtime.State, obj value.Value, event string) (res value.Value, ok bool, err error) {
	mm := metaField(L, obj, event)
	if mm.Kind() == value.KindNil {
		return value.Nil(), false, nil // getmetafield == LUA_TNIL -> 0
	}
	mmSlot := L.Top()
	if err := L.Push(mm); err != nil {
		return value.Nil(), false, err
	}
	if err := L.Push(obj); err != nil { // the 'self' argument
		return value.Nil(), false, err
	}
	// lua_call(L, 1, 1): the metamethod at mmSlot, one argument.
	if err := L.Call(mmSlot, 1); err != nil {
		return value.Nil(), false, err
	}
	// The single result sits at the call's function slot (the Call
	// convention — applyErrfunc's handler-result read).
	res = L.Get(mmSlot)
	L.Pop(1)
	return res, true, nil
}

// metaField mirrors render.go's raw lua_getmetafield resolution
// (lauxlib.c:873-886 over luaT_gettmbyobj, ltm.c:71-84): the metatable's
// event field for tables (per-object), userdata (per-object slot) and
// strings (the string library's default). golua54 installs no other
// type-global metatables — the official's G->mt slots for those kinds
// carry no producer either, so the nil answer is observably identical
// (the GetMetatable caliber, lua/userdata.go).
func metaField(L *runtime.State, v value.Value, event string) value.Value {
	var mt *table.Table
	switch v.Kind() {
	case value.KindTable:
		if t, ok := table.AsTable(v); ok {
			mt = t.Metatable()
		}
	case value.KindUserdata:
		mt = runtime.UserdataMetatable(v)
	case value.KindString:
		mt = L.StringMetatable()
	}
	if mt == nil {
		return value.Nil()
	}
	return mt.Get(value.Str(event)) // lua_rawget — table.Get is the raw path
}

// docall mirrors the official (lua.c:154-165): the protected-call
// channel every chunk runs through — msghandler inserted under the
// function and args, the SIGINT window, the protected call, the handler
// removed. Index arithmetic: the official's base (lua.c:156) is the
// function's frame-relative index; inside the pmain frame the runtime's
// index2stack maps it to the function's absolute slot (Index2Stack+1),
// with the handler one slot below.
func docall(s *lua.State, narg, nres int) (runtime.ThreadStatus, error) {
	L := s.L
	base := s.Top() - narg // function index (lua.c:156); s.Top() = lua_gettop
	if err := L.Push(runtime.WrapFunction(newMsghandler())); err != nil {
		// The official assumes the EXTRA_STACK margin (lstate.c:188);
		// golua54's Push is bound-checked.
		return 0, err
	}
	L.Insert(base)                                          // lua_insert(L, base) (lua.c:158) — official index
	funcIdx := L.Index2Stack(base) + 1                      // the function's absolute slot
	errfuncSlot := L.Index2Stack(base)                      // msghandler's absolute slot
	stop := installInterrupt(s)                             // setsignal(SIGINT, laction) (lua.c:160)
	st, err := L.PcallK(funcIdx, nres, errfuncSlot, 0, nil) // lua_pcall (lua.c:161)
	stop()                                                  // setsignal(SIGINT, SIG_DFL) (lua.c:162)
	L.Remove(base)                                          // lua_remove(L, base) (lua.c:163) — drop msghandler
	return st, err
}

// dochunk mirrors the official (lua.c:196-199): run the loaded chunk
// through docall and report; a load failure reports the error object
// directly. The Go port takes the loader's three-way result instead of
// the official's load status.
func dochunk(s *lua.State, chunk, errObj value.Value, goErr error) (runtime.ThreadStatus, error) {
	if goErr != nil {
		return 0, goErr
	}
	status := runtime.StatusOK
	if chunk.IsNil() {
		// The load failed: the official leaves the error object on top
		// and report prints it. The status granularity (ERRSYNTAX vs
		// ERRFILE) is unobservable in lua.c's control flow — report and
		// pmain only test != OK — so one non-OK status covers both arms.
		_ = s.L.Push(errObj)
		status = runtime.StatusErrSyntax
	} else {
		_ = s.L.Push(chunk)
		var err error
		status, err = docall(s, 0, 0)
		if err != nil {
			return 0, err
		}
	}
	return report(s, status), nil
}

// dofile mirrors the official (lua.c:202-204): luaL_loadfile over
// dochunk. The name "" is the official's NULL — stdin with the "=stdin"
// chunkname and comment skipping (loader.LoadStdin).
func dofile(s *lua.State, name string) (runtime.ThreadStatus, error) {
	chunk, errObj, goErr := loadScript(s, name)
	return dochunk(s, chunk, errObj, goErr)
}

// dostring mirrors the official (lua.c:207-209): luaL_loadbuffer over
// dochunk, chunkname verbatim ("=(command line)", "=LUA_INIT...").
func dostring(s *lua.State, src, name string) (runtime.ThreadStatus, error) {
	chunk, errObj, goErr := loader.Load(s.L, src, name, loader.ModeNil, s.L.Globals().Wrap())
	return dochunk(s, chunk, errObj, goErr)
}

// loadScript is the official luaL_loadfile step: the empty name is the
// official NULL (stdin), else a file load ("@name" chunkname, BOM and
// shebang skipping — the loader's caliber).
func loadScript(s *lua.State, name string) (value.Value, value.Value, error) {
	env := s.L.Globals().Wrap()
	if name == "" {
		return loader.LoadStdin(s.L, loader.ModeNil, env)
	}
	return loader.LoadFile(s.L, name, loader.ModeNil, env)
}

// dolibrary mirrors the official (lua.c:217-238): 'globname[=modname]'
// runs globname = require(modname). Without an explicit '=' the global
// name cuts at the first '-' AFTER the require succeeds (the probe G1
// caliber: the require receives the full "name-ver", the global drops
// the suffix); with '=' the global name ends at the '=' before the call.
func dolibrary(s *lua.State, globname string) (runtime.ThreadStatus, error) {
	L := s.L
	suffixCut := -1
	var modname string
	if eq := strings.IndexByte(globname, '='); eq >= 0 {
		// The official cuts in place (*modname = '\0', lua.c:226).
		modname = globname[eq+1:]
		globname = globname[:eq]
	} else {
		modname = globname
		// The official looks for the version mark (LUA_IGMARK '-',
		// lua.c:223) — the cut lands after the require.
		suffixCut = strings.IndexByte(modname, '-')
	}
	if err := L.Push(L.Globals().Get(value.Str("require"))); err != nil {
		return 0, err
	}
	if err := L.Push(value.Str(modname)); err != nil {
		return 0, err
	}
	st, err := docall(s, 1, 1) // call 'require(modname)' (lua.c:231)
	if err != nil {
		return 0, err
	}
	if st == runtime.StatusOK {
		if suffixCut >= 0 {
			globname = globname[:suffixCut] // remove suffix from global name
		}
		// lua_setglobal(L, globname) (lua.c:235) — the result pops.
		v := L.Get(L.Top() - 1)
		_ = L.Globals().Set(value.Str(globname), v)
		L.Pop(1)
	}
	return report(s, st), nil
}

// createargtable mirrors the official (lua.c:184-193): the 'arg' table
// holding every argv entry, aligned so index 0 carries argv[script]. The
// official pre-sizes through lua_createtable(narg, script+1); golua54's
// table.New starts empty — a capacity hint with no observable difference.
func createargtable(s *lua.State, argv []string, argc, script int) {
	tbl := table.New()
	for i := 0; i < argc; i++ {
		// lua_rawseti(L, -2, i - script) (lua.c:190).
		_ = tbl.Set(value.Int(int64(i-script)), value.Str(argv[i]))
	}
	// lua_setglobal(L, "arg") — no stack residue in the Go port.
	_ = s.L.Globals().Set(value.Str("arg"), tbl.Wrap())
}

// pushargs mirrors the official (lua.c:244-254): push the 'arg' table's
// contents 1..#arg onto the stack and drop the table. The official
// lua_getglobal PUSHES the table (lua.c:246) and the final
// lua_remove(L, -i) drops it from under the pushed contents — the Go
// port keeps the table on the stack across the loop for the same shape
// (reading the table's length through the pushed value, the official's
// luaL_len(L, -1) caliber).
func pushargs(s *lua.State) (int, error) {
	L := s.L
	// lua_getglobal(L, "arg") (lua.c:246) — the table lands on top.
	if err := L.Push(L.Globals().Get(value.Str("arg"))); err != nil {
		return 0, err
	}
	tbl, ok := table.AsTable(L.Get(L.Top() - 1))
	if !ok {
		// Official: luaL_error "'arg' is not a table" (lua.c:247). At
		// this point the chain is the pmain C frame only, so luaL_where
		// yields "" (bare message); the longjmp-equivalent is the Go
		// error return, which report/main print and exit 1 on.
		return 0, L.Raise(value.Str("'arg' is not a table"))
	}
	n := int(tbl.Len()) // luaL_len(L, -1) (lua.c:248)
	// The official checkstack(n+3, "too many arguments to script")
	// (lua.c:249): golua54's Push is bound-checked; overflow reports its
	// own "stack overflow" (a documented edge — the official's message
	// differs at the million-argument scale).
	for i := 1; i <= n; i++ {
		if err := L.Push(tbl.Get(value.Int(int64(i)))); err != nil { // lua_rawgeti (lua.c:251)
			return 0, err
		}
	}
	L.Remove(-(n + 1)) // lua_remove(L, -i) — drop the table (lua.c:252)
	return n, nil
}

// handleScript mirrors the official (lua.c:257-268): load the script
// file (the bare "-" without a preceding "--" is stdin), push the script
// arguments and docall them.
func handleScript(s *lua.State, argv []string, script int) (runtime.ThreadStatus, error) {
	L := s.L
	fname := argv[script]
	if fname == "-" && argv[script-1] != "--" {
		fname = "" // stdin (the official's NULL)
	}
	chunk, errObj, goErr := loadScript(s, fname)
	if goErr != nil {
		return 0, goErr
	}
	status := runtime.StatusOK
	if chunk.IsNil() {
		_ = L.Push(errObj) // the load error reports through report
		status = runtime.StatusErrSyntax
	} else {
		// The official luaL_loadfile leaves the chunk on top (lua.c:262)
		// and pushargs/docall run over [chunk, args...]: base = gettop -
		// narg lands on the chunk itself.
		if err := L.Push(chunk); err != nil {
			return 0, err
		}
		n, err := pushargs(s) // push arguments to script (lua.c:264)
		if err != nil {
			// The official's luaL_error longjmps past report to main —
			// the Go error return lands at the same place (exit 1).
			return 0, err
		}
		status, err = docall(s, n, runtime.MultRet)
		if err != nil {
			return 0, err
		}
	}
	return report(s, status), nil
}

// runargs mirrors the official (lua.c:349-372): processes 'e' and 'l',
// which involve running Lua code, and 'W', which affects the state. The
// bool is the official's return (0 on failure); the Go error is the
// registered Go-level channel.
func runargs(s *lua.State, argv []string, n int) (bool, error) {
	for i := 1; i < n; i++ {
		option := argv[i][1] // argv[i][0] == '-' — checked by collectargs
		switch option {
		case 'e', 'l':
			{
				extra := argv[i][2:] // both options need an argument
				if len(extra) == 0 {
					i++ // the official's argv[++i] — collectargs proved it exists
					extra = argv[i]
				}
				var st runtime.ThreadStatus
				var err error
				if option == 'e' {
					st, err = dostring(s, extra, "=(command line)")
				} else {
					st, err = dolibrary(s, extra)
				}
				if err != nil {
					return false, err
				}
				if st != runtime.StatusOK {
					return false, nil
				}
			}
		case 'W':
			// lua_warning(L, "@on", 0) (lua.c:367): the control message
			// installs the warn-on handler and is dropped
			// (lauxlib.c:1079-1089 mirror, gcfin.go).
			s.L.Warn("@on", false)
		}
	}
	return true, nil
}

// handleLUAInit mirrors the official (lua.c:375-387): LUA_INIT_5_4 first,
// then LUA_INIT; '@' prefix runs a file, else the string. The official
// distinguishes an unset variable (getenv NULL) from an empty one —
// os.LookupEnv carries that distinction.
func handleLUAInit(s *lua.State) (runtime.ThreadStatus, error) {
	name := "=LUA_INIT_5_4" // "=" LUA_INITVARVERSION (lua.h)
	init, ok := os.LookupEnv(name[1:])
	if !ok {
		name = "=LUA_INIT"
		init, ok = os.LookupEnv(name[1:])
	}
	if !ok {
		return runtime.StatusOK, nil
	}
	if strings.HasPrefix(init, "@") {
		return dofile(s, init[1:]) // '@' prefix: dofile(init+1) (lua.c:384)
	}
	return dostring(s, init, name)
}
