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
// Harness natives (print/error/pcall/xpcall) are test scaffolding
// mirroring the official builtins for the corpus shapes:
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
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golua54/internal/compiler"
	"golua54/internal/lexer"
	"golua54/internal/parser"
	"golua54/internal/runtime"
	"golua54/internal/table"
	"golua54/internal/value"
	"golua54/internal/vm"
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
				if got := out.String(); got != stdout.String() {
					t.Errorf("stdout = %q, want %q", got, stdout.String())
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

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// runErrScript compiles src as the main chunk named chunkName and executes
// it end-to-end (vm.PrecallLua + vm.Execute) inside a protection boundary
// with the harness env; print output goes to out. Returns the boundary
// error, if any.
func runErrScript(t *testing.T, chunkName, src string, out *bytes.Buffer) error {
	t.Helper()
	block, err := parser.Parse(lexer.NewString(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	main, err := compiler.New("@" + chunkName).CompileMain(block)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if len(main.Upvalues) != 1 || !main.Upvalues[0].InStack || main.Upvalues[0].Idx != 0 {
		t.Fatalf("main chunk upvalue set = %v, want the single _ENV (instack, idx 0)", main.Upvalues)
	}
	env := newErrEnv(t, out)
	envUp := runtime.NewClosedUpvalue(env.Wrap())
	fn := runtime.WrapFunction(&runtime.Function{
		Closure: &runtime.Closure{Proto: main, Upvalues: []*runtime.Upvalue{envUp}},
	})
	L := runtime.NewState()
	if err := L.Push(fn); err != nil {
		t.Fatalf("push closure: %v", err)
	}
	idx := L.Top() - 1
	return L.Pcall(func() error {
		ci, err := vm.PrecallLua(L, idx, 1)
		if err != nil {
			return err
		}
		return vm.Execute(L, ci)
	})
}

// newErrEnv builds the _ENV table with the harness natives.
func newErrEnv(t *testing.T, out *bytes.Buffer) *table.Table {
	t.Helper()
	env := table.New()
	setErrEnv(t, env, "print", printNative(out))
	setErrEnv(t, env, "error", errorNative)
	setErrEnv(t, env, "pcall", pcallNative)
	setErrEnv(t, env, "xpcall", xpcallNative)
	return env
}

func setErrEnv(t *testing.T, env *table.Table, name string, f runtime.NativeFunc) {
	t.Helper()
	if err := env.Set(value.Str(name), runtime.WrapFunction(&runtime.Function{Native: f})); err != nil {
		t.Fatalf("set env %s: %v", name, err)
	}
}

// printNative mirrors print (lbaselib.c: tostring rendering per value,
// tab-separated, newline-terminated). Reference kinds are refused loudly
// (corpus constraint — see file header).
func printNative(out *bytes.Buffer) runtime.NativeFunc {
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

// errorNative mirrors luaB_error (lbaselib.c:114-124): level = the second
// argument (default 1); a STRING object with level > 0 is prefixed with
// luaL_where(level) ("src:line: " of the frame that many levels above the
// error call — lauxlib.c:217-230); the object then throws via the raw
// lua_error channel (L.Raise — bare; the builtin decorates strings
// itself).
func errorNative(L *runtime.State) (int, error) {
	funcIdx := L.Ci().Func
	obj := L.Get(funcIdx + 1)
	level := int64(1)
	if L.Top() > funcIdx+2 {
		if lv := L.Get(funcIdx + 2); lv.IsNumber() {
			level = lv.Int()
		}
	}
	if obj.IsString() && level > 0 {
		obj = value.Str(L.Where(int(level)) + obj.Str())
	}
	return 0, L.Raise(obj)
}

// pcallNative mirrors luaB_pcall/finishpcall (lbaselib.c:462-483): the
// protected call runs through L.Call (nCcalls accounting per official
// ccall); a Lua error becomes false + error object; Go-level errors
// (never Lua values — pcall.go taxonomy) propagate.
func pcallNative(L *runtime.State) (int, error) {
	base := L.Ci().Func + 1 // f
	err := L.Pcall(func() error { return L.Call(base, runtime.MultRet) })
	if err != nil {
		return finishProtectedError(L, err)
	}
	return finishProtected(L, base)
}

// xpcallNative mirrors luaB_xpcall (lbaselib.c:487-501): the stack is
// rearranged to <f, err, true, f-copy> and the protected call runs on the
// COPY at the top — the handler stays below the call region, so the
// callee's frame registers can never overwrite it. (Calling f in place was
// diagnosed live as a runaway: f's R[0] clobbered the handler slot, the
// errfunc channel re-entered error(), and the nCcalls window forced
// "error in error handling".) The handler is installed as the errfunc for
// the duration of the protected call (the official luaD_pcall ef
// parameter, ldo.c:976-995); errors pass through it at their raise site
// (applyErrfunc <- luaG_errormsg) and its single result replaces the
// object. The official luaL_checktype on the handler is Phase 8 stdlib
// territory; the corpus always passes a function (documented
// simplification).
func xpcallNative(L *runtime.State) (int, error) {
	fIdx := L.Ci().Func + 1 // f
	hIdx := fIdx + 1        // handler (errfunc)
	// lua_pushboolean(1) + lua_pushvalue(1) + lua_rotate: the protected
	// call runs on the copy, leaving <f, handler, true, f-copy> laid out
	// so finishpcall can return [true, results...] by skipping 2.
	if err := L.Push(value.Bool(true)); err != nil {
		return 0, err
	}
	if err := L.Push(L.Get(fIdx)); err != nil {
		return 0, err
	}
	copyIdx := L.Top() - 1
	saved := L.ErrfuncSlot()
	L.SetErrfunc(hIdx)
	err := L.Pcall(func() error { return L.Call(copyIdx, runtime.MultRet) })
	L.SetErrfunc(saved)
	if err != nil {
		return finishProtectedError(L, err)
	}
	// finishpcall success path (lbaselib.c:462-476): return everything
	// above <f, handler> — [true, results...]; the 'true' already sits in
	// place at fIdx+2.
	return L.Top() - (fIdx + 2), nil
}

// finishProtectedError turns a boundary error into the false + object
// result pair (Lua error values only; Go-level errors propagate).
func finishProtectedError(L *runtime.State, err error) (int, error) {
	var e *runtime.Error
	if !errors.As(err, &e) {
		return 0, err // Go-level failure: propagate
	}
	if perr := L.Push(value.Bool(false)); perr != nil {
		return 0, perr
	}
	if perr := L.Push(e.Value); perr != nil {
		return 0, perr
	}
	return 2, nil
}

// finishProtected lays out the success results as [true, results...]
// (official luaB_pcall pushed 'true' before the call; finishpcall —
// lbaselib.c:462-483 — returns everything from the saved top onward).
func finishProtected(L *runtime.State, base int) (int, error) {
	nres := L.Top() - base // results sit at [base, Top)
	if err := L.Push(value.Bool(true)); err != nil {
		return 0, err
	}
	for i := L.Top() - 2; i >= base; i-- {
		L.Set(i+1, L.Get(i))
	}
	L.Set(base, value.Bool(true))
	return nres + 1, nil
}
