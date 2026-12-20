package differential

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// CLI-001 differential battery: cmd/lua against the official Lua 5.4.9
// interpreter over the option/script/stdin/library/REPL surface (the
// /tmp/cli001 sweep.sh case set, 2026-12-19). Both binaries run with
// argv[0]="lua" so the progname rendering matches directly; the inherent
// deviations are normalized (normCLI): the banner line (golua54's own
// text — a registered CLI-001 deviation) and heap addresses. Exit codes
// are compared as well.
//
// The official reference is skipped when absent (refLua's discipline);
// TestCLISmoke pins the core paths without it — its expectations are
// official captures (2026-12-19) verified byte-identical against cmd/lua.
// The SIGINT battery (cli_sigint_test.go) embeds the official goldens the
// same way.

// TestMain creates the CLI binary directory for the package run and
// removes it afterwards (the built interpreter is a build product — it
// never lands in the repo).
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "golua54-clidiff-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "cli differential: temp dir:", err)
		os.Exit(1)
	}
	cliBinDir = dir
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

var (
	cliBinDir  string // set by TestMain
	cliBuild   sync.Once
	cliBuildEr error
)

// cliExe is the built-binary file name: go build -o appends .exe on
// Windows, so the exec target must carry it there (CI windows run
// 50626493169: every CLI battery failed on ".../lua": executable file
// not found — the binary lands as lua.exe).
func cliExe(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// cliLuaBin builds cmd/lua (pure Go, CGO_ENABLED=0) once per test-binary
// run and returns its path.
func cliLuaBin(t *testing.T) string {
	t.Helper()
	cliBuild.Do(func() {
		repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
		if err != nil {
			cliBuildEr = err
			return
		}
		cmd := exec.Command("go", "build", "-o", filepath.Join(cliBinDir, cliExe("lua")), "./cmd/lua")
		cmd.Dir = repoRoot
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			cliBuildEr = fmt.Errorf("build cmd/lua: %v\n%s", err, out)
		}
	})
	if cliBuildEr != nil {
		t.Fatalf("cmd/lua build: %v", cliBuildEr)
	}
	return filepath.Join(cliBinDir, cliExe("lua"))
}

// --- fixture scripts (the sweep.sh set, embedded verbatim) -------------------

const (
	cliSLua    = "print(arg[0], arg[-1], arg[1], arg[2], #arg)\n"
	cliErrLua  = "error(\"boom\")\n"
	cliExitLua = "os.exit(3)\n"
	cliEmpty   = ""
	cliSynLua  = "print((\n"
	cliLexLua  = "print(\"abc" // unfinished string: the lexer-error decoration arm
	cliNoStd   = "print(\"x\", type(os))\n"
	cliArgShow = "for i = -2, 3 do\n  print(i, tostring(arg[i]))\nend\nprint(\"#arg\", #arg)\n"
	cliMod     = "return 42\n"
	cliChain4  = "xpcall(function() error(\"boom\") end, function(m)\n" +
		"  print(\"msg:\", m)\n" +
		"  for i = 1, 7 do\n" +
		"    local ok, res = pcall(function() return debug.getinfo(i, \"Sln\") end)\n" +
		"    if not ok then print(i, \"RAISE:\", tostring(res)) break end\n" +
		"    if res == nil then print(i, \"NIL\") break end\n" +
		"    print(i, res.short_src, res.what, tostring(res.name), res.currentline)\n" +
		"  end\n" +
		"end)\n"
	// The KI-026 CLI-001 recheck probes (2026-12-19): the msghandler's
	// luaL_traceback rendering — the "...	skipping N levels" truncation
	// (LEVELS1=10/LEVELS2=11, lauxlib.c:43-44 + 131-160), the upvalue
	// naming, and the istailcall "(...tail calls...)" mark — byte-identical
	// against the official capture.
	cliDeepTrace = "local function rec(n)\n" +
		"  if n == 0 then error(\"deep\") end\n" +
		"  return rec(n - 1) + 1\n" +
		"end\n" +
		"rec(30)\n"
	cliDeepTail = "local function rec(n)\n" +
		"  if n == 0 then error(\"deep\") end\n" +
		"  return rec(n - 1)\n" +
		"end\n" +
		"rec(30)\n"
)

// writeCLIFixture writes a fixture script into dir and returns its path.
func writeCLIFixture(t *testing.T, dir, name, src string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatalf("write fixture %s: %v", name, err)
	}
	return path
}

// fixtureDir writes the full fixture set into a fresh temp dir.
func fixtureDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeCLIFixture(t, dir, "s.lua", cliSLua)
	writeCLIFixture(t, dir, "err.lua", cliErrLua)
	writeCLIFixture(t, dir, "exit3.lua", cliExitLua)
	writeCLIFixture(t, dir, "empty.lua", cliEmpty)
	writeCLIFixture(t, dir, "syn.lua", cliSynLua)
	writeCLIFixture(t, dir, "lexerr.lua", cliLexLua)
	writeCLIFixture(t, dir, "nostd.lua", cliNoStd)
	writeCLIFixture(t, dir, "argshow.lua", cliArgShow)
	writeCLIFixture(t, dir, "mymod-ver.lua", cliMod)
	writeCLIFixture(t, dir, "chain4.lua", cliChain4)
	writeCLIFixture(t, dir, "deep_trace.lua", cliDeepTrace)
	writeCLIFixture(t, dir, "deep_tail.lua", cliDeepTail)
	return dir
}

// --- the runner + normalization ------------------------------------------------

// normCLI normalizes the inherent renderings both binaries produce: the
// banner line (each interpreter's own text) and heap addresses (table/
// userdata pointers — protoAddrAlt carries both calibers: glibc's
// "0x"+lowercase hex and the MSVC CRT's bare uppercase hex, hostadapt_test.go).
// Everything else must match byte for byte.
var (
	cliBannerRe = regexp.MustCompile(`(?m)^(?:Lua 5\.4\.9|golua54 0\.1\.0).*$`)
	cliPtrRe    = regexp.MustCompile(protoAddrAlt)
)

func normCLI(s string) string {
	// The host's text-mode line endings fold first (hostadapt_test.go:
	// the Windows CRT renders CRLF where the POSIX captures carry LF —
	// a host fact, not content).
	s = normalizeEOL(s)
	s = cliBannerRe.ReplaceAllString(s, "BANNER")
	return cliPtrRe.ReplaceAllString(s, "0xPTR")
}

// runCLI runs one interpreter binary in dir with argv[0]="lua" (both
// sides render the same progname) and stdin, returning the normalized
// stdout, stderr and exit code. root folds the interpreter's own
// executable-directory anchor (rewriteExeDir) BEFORE normCLI's pointer
// fold: the CLI binary directory's random temp suffix (MkdirTemp's digit
// run) matches the MSVC bare-hex arm of protoAddrAlt, so a pointer fold
// first would shred the very path the exe-dir rewrite must find (probe:
// l-missing's require-search renderings, 2026-12-21). An empty root
// skips the fold.
func runCLI(t *testing.T, bin, dir, root, stdin string, args ...string) (string, string, int) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Args = append([]string{"lua"}, args...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(stdin)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	rc := 0
	if err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			t.Fatalf("run %s %v: %v", bin, args, err)
		}
		rc = ee.ExitCode()
	}
	out, errOut := outBuf.String(), errBuf.String()
	if root != "" {
		out = rewriteExeDir(out, root)
		errOut = rewriteExeDir(errOut, root)
	}
	return normCLI(out), normCLI(errOut), rc
}

// cliCase is one differential case: args (relative to the fixture dir),
// stdin, and the shared-dir option.
type cliCase struct {
	name  string
	args  []string
	stdin string
}

// TestCLIDifferential sweeps the option/script/stdin/library/REPL surface
// against the official interpreter.
func TestCLIDifferential(t *testing.T) {
	ref := refLua(t)
	bin := cliLuaBin(t)
	// The require-search output carries each interpreter's own executable
	// directory (the official's LUA_EXEC_DIR anchor — loadlib.c setprogdir;
	// golua54's platform.ExpandExecDir mirrors it off the built CLI binary):
	// fold both anchors onto a shared token so the template shapes compare
	// (rewriteExeDir, hostadapt_test.go).
	refDir := filepath.Dir(ref)
	binDir := filepath.Dir(bin)

	cases := []cliCase{
		// --- option parsing / usage ---
		{name: "bad-option", args: []string{"-x"}},
		{name: "e-no-arg", args: []string{"-e"}},
		{name: "l-no-arg", args: []string{"-l"}},
		{name: "vi-extra-char", args: []string{"-vi"}},
		{name: "version", args: []string{"-v"}},
		{name: "dashdash-only", args: []string{"--"}},
		{name: "W-control", args: []string{"-W", "-e", `print("after-W")`}},
		{name: "E-ignore-env", args: []string{"-E", "-e",
			`print(os.getenv("HOME") and "env-visible" or "no-env")`}},

		// --- basic -e ---
		{name: "e-print", args: []string{"-e", `print("hello", 1+2)`}},
		{name: "e-multi", args: []string{"-e", "x=1", "-e", "print(x)"}},
		{name: "e-error", args: []string{"-e", `error("boom")`}},
		{name: "e-then-script", args: []string{"-e", `print("init-ran")`, "s.lua"}},

		// --- script execution ---
		{name: "script-simple", args: []string{"s.lua"}},
		{name: "script-args", args: []string{"s.lua", "a", "b", "c"}},
		{name: "script-error", args: []string{"err.lua"}},
		{name: "script-exit3", args: []string{"exit3.lua"}},
		{name: "script-empty", args: []string{"empty.lua"}},
		{name: "script-syntax", args: []string{"syn.lua"}},
		{name: "script-lexerr", args: []string{"lexerr.lua"}},
		{name: "script-missing", args: []string{"/nonexistent-lua-go-cli.lua"}},
		{name: "script-nostd", args: []string{"nostd.lua"}},

		// --- stdin script ---
		{name: "stdin-script-ok", args: []string{"-"}, stdin: cliSLua},
		{name: "stdin-script-err", args: []string{"-"}, stdin: cliErrLua},
		// no args at all: the official dofile(NULL) reads stdin (the
		// registered CLI-001 exit-code quirk rides along verbatim).
		{name: "stdin-via-dofile", stdin: cliErrLua},
		{name: "stdin-with-e", args: []string{"-e", `print("pre")`}, stdin: cliSLua},

		// --- libraries ---
		{name: "l-module", args: []string{"-l", "mymod-ver", "-e",
			`print(type(mymod), mymod.hi)`}},
		{name: "l-global-eq", args: []string{"-l", "g=mymod-ver", "-e",
			`print(type(g), g.hi)`}},
		{name: "l-missing", args: []string{"-l", "nosuchmod", "-e",
			`print("unreached")`}},
		{name: "l-with-script", args: []string{"-l", "mymod-ver", "s.lua"}},

		// --- combos ---
		{name: "i-with-script", args: []string{"s.lua", "-i"}},
		{name: "chain-debug", args: []string{"chain4.lua"}},
		{name: "deep-traceback", args: []string{"deep_trace.lua"}},
		{name: "deep-tail-call", args: []string{"deep_tail.lua"}},
		{name: "dashdash-script", args: []string{"--", "s.lua"}},
		{name: "arg-table", args: []string{"argshow.lua"}},
		{name: "arg-table-args", args: []string{"argshow.lua", "x", "y"}},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := fixtureDir(t)
			oOut, oErr, oRC := runCLI(t, ref, dir, refDir, c.stdin, c.args...)
			mOut, mErr, mRC := runCLI(t, bin, dir, binDir, c.stdin, c.args...)
			if oOut != mOut {
				t.Errorf("stdout mismatch\nofficial: %q\ngolua54:  %q", oOut, mOut)
			}
			if oErr != mErr {
				t.Errorf("stderr mismatch\nofficial: %q\ngolua54:  %q", oErr, mErr)
			}
			if oRC != mRC {
				t.Errorf("exit code: official %d, golua54 %d", oRC, mRC)
			}
		})
	}
}

// TestCLIREPLDifferential sweeps the interactive surface (-i) with
// piped-stdin scripts; the banner and pointer normalizations apply.
func TestCLIREPLDifferential(t *testing.T) {
	ref := refLua(t)
	bin := cliLuaBin(t)

	cases := []cliCase{
		{name: "repl-arith", args: []string{"-i"},
			stdin: "print(1+1)\nx = 5\nprint(x)\n"},
		{name: "repl-table", args: []string{"-i"},
			stdin: "print({})\nprint(type(print))\n"},
		{name: "repl-error", args: []string{"-i"},
			stdin: "error('boom')\nprint('after')\n"},
		{name: "repl-exit", args: []string{"-i"},
			stdin: "os.exit(7)\n"},
		{name: "repl-incomplete", args: []string{"-i"},
			stdin: "print((\n"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			oOut, oErr, oRC := runCLI(t, ref, dir, "", c.stdin, c.args...)
			mOut, mErr, mRC := runCLI(t, bin, dir, "", c.stdin, c.args...)
			if oOut != mOut {
				t.Errorf("stdout mismatch\nofficial: %q\ngolua54:  %q", oOut, mOut)
			}
			if oErr != mErr {
				t.Errorf("stderr mismatch\nofficial: %q\ngolua54:  %q", oErr, mErr)
			}
			if oRC != mRC {
				t.Errorf("exit code: official %d, golua54 %d", oRC, mRC)
			}
		})
	}
}

// --- the reference-free smoke battery ------------------------------------------

// TestCLISmoke exercises cmd/lua's core paths without the official
// reference (the differential batteries skip when it is absent). Every
// expectation is an official 5.4.9 capture (2026-12-19) verified
// byte-identical against cmd/lua with argv[0]="lua", under normCLI (the
// banner normalizes to BANNER — each interpreter prints its own text).
func TestCLISmoke(t *testing.T) {
	bin := cliLuaBin(t)
	dir := t.TempDir()
	writeCLIFixture(t, dir, "s.lua", cliSLua)
	writeCLIFixture(t, dir, "exit3.lua", cliExitLua)

	tests := []struct {
		name    string
		args    []string
		stdin   string
		wantOut string
		wantErr string
		wantRC  int
	}{
		{
			name: "e-print", args: []string{"-e", `print("hello", 1+2)`},
			wantOut: "hello\t3\n", wantRC: 0,
		},
		{
			name: "e-error", args: []string{"-e", `error("boom")`},
			wantErr: "lua: (command line):1: boom\nstack traceback:\n" +
				"\t[C]: in function 'error'\n" +
				"\t(command line):1: in main chunk\n\t[C]: in ?\n",
			wantRC: 1,
		},
		{
			name: "script-exit3", args: []string{"exit3.lua"},
			wantRC: 3,
		},
		{
			// arg[0] = the script name as given, arg[-1] = argv[0]
			// (the interpreter — "lua" under this runner), #arg counts
			// the script arguments.
			name: "script-args", args: []string{"s.lua", "a", "b", "c"},
			wantOut: "s.lua\tlua\ta\tb\t3\n", wantRC: 0,
		},
		{
			name: "noargs-stdin", stdin: "print(1+1)\n",
			wantOut: "2\n", wantRC: 0,
		},
		{
			name: "dash-stdin-err", args: []string{"-"}, stdin: "error(\"x\")\n",
			wantErr: "lua: stdin:1: x\nstack traceback:\n" +
				"\t[C]: in function 'error'\n" +
				"\tstdin:1: in main chunk\n\t[C]: in ?\n",
			wantRC: 1,
		},
		{
			// The banner normalizes to BANNER (each interpreter's own
			// text — a registered CLI-001 deviation); the pin is the
			// structure: -v prints exactly one banner line and exits 0.
			name: "version", args: []string{"-v"},
			wantOut: "BANNER\n",
			wantRC:  0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, errOut, rc := runCLI(t, bin, dir, "", tt.stdin, tt.args...)
			if out != tt.wantOut {
				t.Errorf("stdout = %q, want %q", out, tt.wantOut)
			}
			if errOut != tt.wantErr {
				t.Errorf("stderr = %q, want %q", errOut, tt.wantErr)
			}
			if rc != tt.wantRC {
				t.Errorf("exit code = %d, want %d", rc, tt.wantRC)
			}
		})
	}
}
