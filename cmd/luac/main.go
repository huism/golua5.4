// Command luac is the official Lua 5.4.9 compiler front-end
// (src/luac.c of the reference tree): compiles Lua source files to
// bytecode chunks and lists their disassembly.
//
//   - doargs mirrors luac.c:76-122 verbatim: the option loop (-l counted
//     so -l -l selects the full listing, -o with its NULL/empty/"-x"
//     rejection and the bare "-" stdout sentinel, -p parse-only, -s
//     strip, -v counted, "--" skipping with the version compensation,
//     "-" stopping the option scan at stdin), the no-files quirk
//     (luac.c:111-115: listing/parse-only with no filenames substitutes
//     the default output name "luac.out" as the input — probed 2026-12-19:
//     "luac: cannot open luac.out: No such file or directory"), and the
//     version banner with its argc-1 exit shortcut (luac.c:116-120).
//   - pmain mirrors luac.c:168-194 without the C pcall wrapper: load
//     every input (stdin for "-", the official IS("-") arm at
//     luac.c:178), combine, list, dump — in that order.
//   - combine mirrors luac.c:143-160: n==1 returns the single proto;
//     n>1 wraps the protos as the children of a main chunk compiled from
//     n copies of the official FUNCTION placeholder "(function()end)();\n"
//     (luac.c:124) under the chunkname "=(luac)" (luac.c:151 — the '='
//     prefix renders the header "<(luac):0,0>" through PrintHeader's
//     prefix strip), forcing each child's upvalue 0 instack to 0 (the
//     wrapper's _ENV binding, luac.c:156). The placeholder's n anonymous
//     functions supply the child slots in place (sizep == n).
//   - The listing is bytecode.DisassembleListing (CMP-002's port of
//     PrintFunction; the debug sections print only for -l -l). The dump
//     is bytecode.Dump (BC-002's port of luaU_dump, strip-aware).
//
// Registered deviations (docs/KNOWN_ISSUES.md KI-044):
//   - The -v banner prints the golua54 identity line instead of the
//     official LUA_COPYRIGHT (lua.h — "Lua 5.4.9  Copyright (C)
//     1994-2026 Lua.org, PUC-Rio"); same caliber as cmd/lua's -v
//     (luac.c:118 prints the copyright, which is not ours to print).
//   - Listing addresses are not reproducible host pointers: the
//     disassembler's deterministic proto identity stands in for %p
//     (CMP-002/ADR-0007 caliber — the differential battery normalizes
//     both forms, tests/differential/luac_diff_test.go).
//   - A stdin read failure is a Go-level error (loader.LoadStdin's
//     registered pathological arm — the official's errfile("read")
//     needs a real file to name).
//   - The official fcloses stdout after a stdout dump (luac.c:191); the
//     port skips closing os.Stdout (fd 1 belongs to the host). A listing
//     write failure is ignored exactly as the official ignores its
//     unchecked printfs (luac.c:182 — only the dump checks ferror).
package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/loader"
	"github.com/huism/golua54/internal/platform"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
	"github.com/huism/golua54/lua"
)

const (
	progNameDefault = "luac"                 // PROGNAME (luac.c:31)
	functionChunk   = "(function()end)();\n" // FUNCTION (luac.c:124)
	combineChunkID  = "=(luac)"              // "(=" PROGNAME ")" (luac.c:151)
)

// outputDefault is the official OUTPUT (luac.c:32 — PROGNAME ".out"); a
// var because the output pointer initializes to it (luac.c:38).
var outputDefault = progNameDefault + ".out"

// goluaVersionBanner is the golua54 identity line printed by -v — the
// registered deviation of the official LUA_COPYRIGHT (cmd/lua carries
// the same caliber).
const goluaVersionBanner = "golua54 0.1.0  pure Go implementation of Lua 5.4.9"

// The official static state (luac.c:34-39): listing counts -l, dumping
// starts on, stripping off, output defaults to the OUTPUT file name
// (nil = stdout after "-o -"), progname starts at PROGNAME.
var (
	listing   int
	dumping   = true
	stripping bool
	output    *string = &outputDefault
	progName          = progNameDefault
)

// stdoutW/stderrW carry the host's text-mode rendering through
// platform.TextWriter: on Windows the MSVC CRT converts '\n' to "\r\n"
// on the text-mode stdio (empirical capture 2026-12-21, the MSVC-built
// official reference) — including luac's BINARY stdout dump ("-o -"),
// whose fwrite rides the text stream and gains '\r' bytes (the official
// quirk, mirrored verbatim per the project's port discipline; the
// differential's dump-artifact battery pins the byte identity). POSIX
// hosts: identity (the glibc text mode translates nothing).
var (
	stdoutW io.Writer = platform.TextWriter(os.Stdout)
	stderrW io.Writer = platform.TextWriter(os.Stderr)
)

func main() {
	// doargs writes the default output name into argv verbatim
	// (luac.c:114) — the official mutates the real argv; the port works
	// on a copy so os.Args stays intact.
	argv := append([]string(nil), os.Args...)
	i := doargs(argv)
	files := argv[i:] // official: argc-=i; argv+=i (luac.c:200)
	if len(files) <= 0 {
		usage("no input files given") // luac.c:201
	}
	// The official runs pmain through lua_pcall under a luaL_newstate
	// (luac.c:202-207 — a NULL state is fatal there; the Go state never
	// fails). The port calls pmain directly: the state exists for the
	// loader's compile surface, its globals table bound as the chunks'
	// _ENV. The standard libraries are never opened — luac compiles, it
	// does not execute.
	s := lua.NewState()
	pmain(s, files)
	s.Close() // lua_close (luac.c:208)
}

// doargs mirrors the official doargs (luac.c:76-122) and returns the
// index where the file arguments start. IS(s) is the official's
// strcmp(argv[i], s)==0 macro (luac.c:74).
func doargs(argv []string) int {
	version := 0
	if len(argv) > 0 && argv[0] != "" { // argv[0]!=NULL && *argv[0]!=0
		progName = argv[0]
	}
	i := 1
	for ; i < len(argv); i++ {
		a := argv[i]
		if len(a) == 0 || a[0] != '-' { // *argv[i]!='-': end of options; keep it
			break
		} else if a == "--" { // end of options; skip it
			i++
			if version != 0 {
				version++ // compensate the skipped "--" token (luac.c:88)
			}
			break
		} else if a == "-" { // end of options; use stdin
			break
		} else if a == "-l" { // list
			listing++
		} else if a == "-o" { // output file
			i++
			if i >= len(argv) { // output==NULL: the argument ran off argv
				usage("'-o' needs argument")
			}
			arg := argv[i]
			if arg == "" || (arg[0] == '-' && len(arg) > 1) {
				usage("'-o' needs argument") // *output==0 || '-x' with a tail
			}
			if arg == "-" { // IS("-"): the stdout sentinel
				output = nil
			} else {
				// The official stores the argv pointer (output=argv[++i]);
				// the port stores the string value. The only divergence
				// window is the no-files quirk below overwriting argv[i]
				// while output still points at it — and the quirk always
				// sets dumping=0, so the dump (output's only reader) is
				// skipped: the two forms are behaviorally identical.
				output = &arg
			}
		} else if a == "-p" { // parse only
			dumping = false
		} else if a == "-s" { // strip debug information
			stripping = true
		} else if a == "-v" { // show version
			version++
		} else { // unknown option
			usage(a)
		}
	}
	if i == len(argv) && (listing != 0 || !dumping) { // no filenames given
		dumping = false
		i--
		argv[i] = outputDefault // argv[--i]=Output (luac.c:114)
	}
	if version != 0 {
		fmt.Fprintln(stdoutW, goluaVersionBanner)
		if version == len(argv)-1 { // version==argc-1: the banner stands alone
			os.Exit(0)
		}
	}
	return i
}

// fatal mirrors the official fatal (luac.c:42-46).
func fatal(message string) {
	fmt.Fprintf(stderrW, "%s: %s\n", progName, message)
	os.Exit(1)
}

// cannot mirrors the official cannot (luac.c:48-52): "progname: cannot
// <what> <output>: <strerror>". The NULL output arm renders glibc's
// "(null)" — reachable only when a stdout dump fails (pathological).
func cannot(what string, err error) {
	name := "(null)"
	if output != nil {
		name = *output
	}
	fmt.Fprintf(stderrW, "%s: cannot %s %s: %s\n",
		progName, what, name, loader.StrError(err))
	os.Exit(1)
}

// usage mirrors the official usage (luac.c:54-72): an option-shaped
// message takes the "unrecognized option" prefix, anything else is
// printed bare; the option list names the default output file.
func usage(message string) {
	if strings.HasPrefix(message, "-") { // *message=='-'
		fmt.Fprintf(stderrW, "%s: unrecognized option '%s'\n", progName, message)
	} else {
		fmt.Fprintf(stderrW, "%s: %s\n", progName, message)
	}
	fmt.Fprintf(stderrW,
		"usage: %s [options] [filenames]\n"+
			"Available options are:\n"+
			"  -l       list (use -l -l for full listing)\n"+
			"  -o name  output to file 'name' (default is \"%s\")\n"+
			"  -p       parse only\n"+
			"  -s       strip debug information\n"+
			"  -v       show version information\n"+
			"  --       stop handling options\n"+
			"  -        stop handling options and process stdin\n",
		progName, outputDefault)
	os.Exit(1)
}

// pmain mirrors the official pmain (luac.c:168-194): load every input
// file, combine, list, dump — in that order. The official's C stack
// dance (lua_checkstack, the integer count and the lightuserdata argv
// under lua_pcall) has no Go counterpart: the file list is the argument.
func pmain(s *lua.State, files []string) {
	env := s.L.Globals().Wrap()
	protos := make([]*bytecode.Proto, len(files))
	for i, name := range files {
		protos[i] = loadProto(s.L, env, name)
	}
	f := combine(s.L, env, protos)
	if listing != 0 { // luaU_print(f, listing>1) — the printf failures are
		// unchecked in the official (luac.c:182); the port ignores them too.
		_ = bytecode.DisassembleListing(f, stdoutW, listing > 1)
	}
	if dumping {
		dumpProto(f)
	}
}

// loadProto mirrors the official per-file load (luac.c:176-180):
// luaL_loadfile over the name (NULL for the IS("-") stdin arm), fatal on
// the first load error — the lua_tostring caliber, which is the loader's
// error string (the "cannot open/read ..." errfile forms and the
// decorated syntax errors).
func loadProto(L *runtime.State, env value.Value, name string) *bytecode.Proto {
	var fn, errObj value.Value
	var goErr error
	if name == "-" { // IS("-"): stdin (luac.c:178)
		fn, errObj, goErr = loader.LoadStdin(L, loader.ModeNil, env)
	} else {
		fn, errObj, goErr = loader.LoadFile(L, name, loader.ModeNil, env)
	}
	if goErr != nil {
		// The stdin read failure — loader.LoadStdin's registered
		// pathological arm (no file behind it to name).
		fatal(goErr.Error())
	}
	if !errObj.IsNil() {
		fatal(errObj.Str()) // fatal(lua_tostring(L,-1))
	}
	return protoOf(fn)
}

// protoOf extracts the compiled prototype from a loaded chunk value —
// the official toproto (luac.c:141). Both loader paths wrap a
// *bytecode.Proto in a closure (compileText's main chunk / the
// undumper's main proto).
func protoOf(fn value.Value) *bytecode.Proto {
	f, ok := runtime.AsFunction(fn)
	if !ok || f.Closure == nil {
		fatal("internal: loaded chunk is not a function") // unreachable
	}
	p, ok := f.Closure.Proto.(*bytecode.Proto)
	if !ok {
		fatal("internal: loaded chunk proto type mismatch") // unreachable
	}
	return p
}

// combine mirrors the official combine (luac.c:143-160): a single proto
// is returned as-is; n>1 protos become the children of a main chunk
// compiled from n copies of the FUNCTION placeholder under the chunkname
// "=(luac)" — the placeholder's n anonymous functions supply the child
// slots in place, and each child's upvalue 0 instack is forced to 0
// (the wrapper's _ENV binding).
func combine(L *runtime.State, env value.Value, protos []*bytecode.Proto) *bytecode.Proto {
	if len(protos) == 1 {
		return protos[0]
	}
	src := strings.Repeat(functionChunk, len(protos))
	fn, errObj, goErr := loader.Load(L, src, combineChunkID, loader.ModeNil, env)
	if goErr != nil || !errObj.IsNil() {
		// FUNCTION is valid source under any chunkname — unreachable.
		fatal("internal: combine wrapper failed to load")
	}
	wrapper := protoOf(fn)
	if len(wrapper.P) != len(protos) {
		// The placeholder compiles one nested proto per copy — the
		// official's in-place f->p[i] writes assume exactly that
		// (luac.c:155); a mismatch would be a compiler defect.
		fatal("internal: combine wrapper proto count mismatch")
	}
	for i, p := range protos {
		wrapper.P[i] = p
		if len(p.Upvalues) > 0 { // the official's defensive reset (luac.c:156)
			p.Upvalues[0].InStack = false
		}
	}
	return wrapper
}

// dumpProto mirrors the official dump step (luac.c:183-192): stdout when
// the -o target was "-" (output==NULL), else the output file opened
// "wb". A writer failure maps to cannot("write") (the official's
// ferror check) and the file close to cannot("close") (fclose). The
// official also fcloses a stdout dump — the port skips closing os.Stdout
// (registered deviation: fd 1 belongs to the host).
func dumpProto(f *bytecode.Proto) {
	if output == nil { // stdout
		w := bytecode.Writer(func(data []byte) error {
			_, err := stdoutW.Write(data)
			return err
		})
		if err := bytecode.Dump(f, w, stripping); err != nil {
			cannot("write", err)
		}
		return
	}
	// CRT target arm (opentarget_windows.go — empirical, the MSVC-built
	// official 2026-12-21): the official's fopen(dir, "wb") fails at open
	// with EACCES 13 ("Permission denied"); Go's os.Create on a directory
	// succeeds and the write fails later (rendered EISDIR 21), so the arm
	// precedes the create. A read-only output needs none: CreateFile
	// denies GENERIC_WRITE there (win32 5 -> EACCES 13 through the
	// CrtErrno map — coincides with the official). Inert on POSIX.
	if en := platform.DirTargetErrno(); en != 0 {
		if st, serr := os.Stat(*output); serr == nil && st.IsDir() {
			cannot("open", syscall.Errno(en))
		}
	}
	fh, err := os.Create(*output)
	if err != nil {
		cannot("open", err) // fopen(output,"wb")==NULL (luac.c:185-186)
	}
	w := bytecode.Writer(func(data []byte) error {
		_, err := fh.Write(data)
		return err
	})
	if err := bytecode.Dump(f, w, stripping); err != nil {
		fh.Close()
		cannot("write", err)
	}
	if err := fh.Close(); err != nil {
		cannot("close", err)
	}
}
