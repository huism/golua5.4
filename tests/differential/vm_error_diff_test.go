package differential

// VM-004 differential (task line docs/TASKS.md VM-004, acceptance "差分：
// 错误消息全语料（p38/p39/p43 形态经真实 VM）"): the error-message corpus
// through the REAL compiler + VM against the official Lua 5.4.9
// interpreter — the "src:line: " decoration with real line numbers, the
// callerror varinfo suffixes (local/upvalue/field/global/for iterator),
// error-object pass-through, errfunc/xpcall shapes, the protected-call
// boundary, and the stack-overflow boundary.
//
// Golden discipline: every expected output comes from an official run
// (2026-12-14, /tmp/vm004 p50/p52 probe batches, re-verified live for the
// uncaught stderr shape) and matches the hand derivation from the cited
// official sources (ldebug.c decoration/callerror/errfunc chain, ldo.c
// seterrorobj/pcall/growstack, lbaselib.c lb_error/pcall/xpcall,
// lauxlib.c luaL_where/lualib_error).
//
// Harness natives (print/error/pcall/xpcall/type) are test scaffolding
// mirroring the official builtins for the corpus shapes; they live in the
// shared tests/harness package (VM-005) — the single source of truth also
// used by the e2e and program-differential corpora:
//   - error mirrors luaB_error (lbaselib.c:114-124): level = second
//     argument (default 1); STRING objects with level > 0 are prefixed
//     with luaL_where(level); the object then throws via the raw lua_error
//     channel (bare — the builtin decorates strings itself).
//   - pcall/xpcall mirror luaB_pcall/luaB_xpcall + finishpcall
//     (lbaselib.c:462-501): protected call through L.Call (nCcalls
//     accounting per official ccall); false + error object on failure,
//     true + results on success; xpcall installs the handler as the
//     errfunc for the duration of the protected call (luaD_pcall's ef
//     parameter, ldo.c:976-995).
//   - print mirrors print: tostring rendering per value, tab-separated.
//     Reference-kind values (table/function) are a corpus constraint —
//     the official rendering is address-based and not comparable, so the
//     native refuses them loudly instead of faking output.
//
// Corpus constraints: no string arithmetic (the official string-metatable
// arithmetic path is a Phase 8 boundary — KI-020); programs avoid stdlib
// beyond the harness natives; _ENV is supplied by the harness.

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huism/golua54/tests/harness"
)

// errProgram is one corpus entry.
type errProgram struct {
	name string
	src  string
}

// errPrograms mirrors the probed p50/p52 shapes; each program's official
// output was captured on 2026-12-14 (probe scripts /tmp/vm004/p50*.lua,
// p52*.lua) and re-derived from the official sources.
var errPrograms = []errProgram{
	{"error-default-level",
		"print(pcall(function() error(\"x\") end))\n"},
	{"error-levels-and-objects",
		"print(pcall(error, \"x\"))\n" +
			"print(pcall(error, \"x\", 0))\n" +
			"print(pcall(error, 42))\n" +
			"print(pcall(error, nil))\n" +
			"print(pcall(error, true))\n"},
	{"error-nested-frames",
		"local function g() error(\"deep\") end\n" +
			"local function f() g() end\n" +
			"print(pcall(f))\n"},
	{"error-level-two",
		"local function g() error(\"lv\", 2) end\n" +
			"local function f() g() end\n" +
			"print(pcall(f))\n"},
	{"call-local",
		"print(pcall(function()\n" +
			"  local f = 1\n" +
			"  return f()\n" +
			"end))\n"},
	{"call-upvalue",
		"local f = 1\n" +
			"local function h() return f() end\n" +
			"print(pcall(h))\n"},
	{"call-field",
		"local t = {}\n" +
			"print(pcall(function() t.nofunc() end))\n"},
	{"call-global",
		"print(pcall(function() return nosuchglobal() end))\n"},
	{"call-for-iterator",
		"print(pcall(function()\n" +
			"  for k in 5 do end\n" +
			"end))\n"},
	{"index-nil-local",
		"print(pcall(function()\n" +
			"  local t = nil\n" +
			"  return t.x\n" +
			"end))\n"},
	{"index-nil-set",
		"print(pcall(function()\n" +
			"  local t = nil\n" +
			"  t.x = 1\n" +
			"end))\n"},
	{"for-limit-step",
		"print(pcall(function() for i = 1, \"x\" do end end))\n" +
			"print(pcall(function() for i = 1, 10, 0 do end end))\n"},
	{"compare-concat",
		"print(pcall(function() return 1 < \"x\" end))\n" +
			"print(pcall(function() return 1 .. {} end))\n"},
	{"xpcall-handler",
		"print(xpcall(function() error(\"x\") end, function(e) return \"H:\" .. e end))\n" +
			"print(xpcall(function() error(\"x\") end, function(e) return e end))\n"},
	{"xpcall-handler-fail",
		"print(xpcall(function() error(\"x\") end, function() error(\"h\") end))\n"},
	{"nested-pcall",
		"print(pcall(function()\n" +
			"  return pcall(function()\n" +
			"    local u = nil\n" +
			"    return u + 1\n" +
			"  end)\n" +
			"end))\n"},
	{"tail-frame-reuse",
		"local function f(n)\n" +
			"  if n == 0 then\n" +
			"    local z = nil\n" +
			"    return z + 1\n" +
			"  end\n" +
			"  return f(n - 1)\n" +
			"end\n" +
			"print(pcall(f, 3))\n"},
	// Uncaught shapes: official exits 1 with "<binary>: <msg>" + traceback
	// on stderr; the first stderr line (minus the binary prefix) and the
	// exit class are compared against the golua54 boundary error.
	{"arith-nil-uncaught",
		"local t = nil\nprint(t + 1)\n"},
	{"stack-overflow-uncaught",
		"local function rec(n)\n" +
			"  return 1 + rec(n + 1)\n" +
			"end\n" +
			"rec(1)\n"},
}

// TestVMErrorDifferential runs the error corpus against both
// implementations: pcall-wrapped programs compare stdout line-for-line;
// uncaught programs compare the official's first stderr line (minus the
// interpreter's own "<binary>: " prefix — verified live 2026-12-14) and
// exit code against the golua54 boundary error value.
func TestVMErrorDifferential(t *testing.T) {
	lua := refLua(t)
	for _, p := range errPrograms {
		t.Run(p.name, func(t *testing.T) {
			// Official side: run the same source as a script file. The
			// command runs with the script's directory as the working
			// directory and a bare file name, so the official chunk name
			// ("name.lua") matches the golua54 side's "@name.lua" — the
			// decoration lines are part of the compared output.
			dir := t.TempDir()
			script := filepath.Join(dir, p.name+".lua")
			if err := os.WriteFile(script, []byte(p.src), 0o644); err != nil {
				t.Fatalf("write official script: %v", err)
			}
			var stdout, stderr bytes.Buffer
			cmd := exec.Command(lua, p.name+".lua")
			cmd.Dir = dir
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			runErr := cmd.Run()
			exitCode := 0
			switch e := runErr.(type) {
			case nil:
			case *exec.ExitError:
				exitCode = e.ExitCode()
			default:
				t.Fatalf("official run: %v\n%s", runErr, stderr.String())
			}

			// golua54 side: same source, chunk named after the script.
			var out bytes.Buffer
			gotErr := runErrScript(t, p.name+".lua", p.src, &out)

			if exitCode == 0 {
				if gotErr != nil {
					t.Fatalf("golua54 errored, official did not: %v", gotErr)
				}
				wantStr := normalizeEOL(stdout.String()) // CRT text-mode stdio
				if got := out.String(); got != wantStr {
					t.Errorf("stdout = %q, want %q", got, wantStr)
				}
				return
			}
			if gotErr == nil {
				t.Fatalf("official exited %d, golua54 did not error", exitCode)
			}
			wantMsg := firstLine(stderr.String())
			wantMsg = strings.TrimPrefix(wantMsg, lua+": ")
			if got := gotErr.Error(); got != wantMsg {
				t.Errorf("error = %q, want %q", got, wantMsg)
			}
		})
	}
}

// firstLine returns the first line of s. The host's text-mode line
// endings fold first (normalizeEOL, hostadapt_test.go): on Windows the
// official CLI's CRLF pairs carry the CRT's '\r', not content — a line
// split without folding would keep it and mismatch the LF side.
func firstLine(s string) string {
	s = normalizeEOL(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// runErrScript compiles src as the main chunk named chunkName and executes
// it end-to-end through the shared harness (tests/harness) inside a
// protection boundary; print output goes to out. Returns the boundary error,
// if any. Parse/compile/harness failures are test bugs (t.Fatalf), not Lua
// errors — the harness natives themselves are the single source of truth in
// tests/harness (VM-005), shared with the e2e and program-differential
// corpora.
func runErrScript(t *testing.T, chunkName, src string, out *bytes.Buffer) error {
	t.Helper()
	err := harness.Run(chunkName, src, out)
	if err != nil && !harness.IsLuaError(err) {
		t.Fatalf("compile/run infra error: %v", err)
	}
	return err
}
