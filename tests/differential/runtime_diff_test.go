package differential

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// TestRuntimeDifferential compares golua54's runtime foundation
// (internal/runtime, Phase 3, ADR-0008) against the official Lua 5.4.9
// interpreter over the corpus testdata/scripts/runtime_diff/ops.txt:
//
//   - the corpus is a sequence of call/error operations. The same sequence
//     is (a) compiled into one Lua script that prints exactly one
//     "LABEL\tvalue" line per operation and run by the official
//     interpreter, and (b) executed against internal/runtime by the Go
//     harness. The lines are compared verbatim.
//   - Phase 3 has no VM, so Lua-side constructs are mirrored by their
//     runtime primitives: pcall(f) ↔ Pcall+Call, error(msg) ↔ Raise,
//     xpcall(f, h) ↔ SetErrfunc+Raise, and Lua frames by synthetic
//     frames (closure + fake prototype) carrying the same source name and
//     line the generated script uses. Frame layouts are mirrored exactly
//     (the harness counts frames the way the generated script's do), so
//     position prefixes must match line for line.
//   - STACKOVF: the official side overflows inside a Lua frame and the
//     decoration is part of the message; the Go side decorates its bare
//     "stack overflow" through an equivalent synthetic frame, so both
//     sides print the identical decorated message (no stripping).
//
// Scope: the Phase 3 runtime contract only — call machinery, error values,
// protection boundaries, the errfunc mechanism, Where/addInfo/chunkID
// decoration, and the stack/C-call budgets. __call metamethods, Lua-frame
// execution and the standard library belong to later phases.
func TestRuntimeDifferential(t *testing.T) {
	lua := refLua(t)
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata",
		"scripts", "runtime_diff", "ops.txt"))
	if err != nil {
		t.Fatalf("read corpus: %v", err)
	}
	ops := parseRuntimeOps(t, string(data))
	if len(ops) == 0 {
		t.Fatal("no operations in corpus")
	}

	// Official side: compile the sequence into one Lua script. The script
	// path is the official's chunk source name (file chunks carry it
	// verbatim after the internal '@' prefix), which the Go side mirrors
	// through synthetic prototypes.
	dir := t.TempDir()
	script := filepath.Join(dir, "runtime_diff.lua")
	lines := make([]int, len(ops)) // per-op decoration line (0 = none)
	src := generateRuntimeScript(ops, lines)
	if err := os.WriteFile(script, []byte(src), 0o644); err != nil {
		t.Fatalf("write script: %v", err)
	}
	cmd := exec.Command(lua, script)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("official run failed: %v\n%s", err, stderr.String())
	}
	officialLines := splitOutputLines(stdout.String())

	// golua54 side: execute the same sequence.
	ourLines := runRuntimeOurs(t, ops, script, lines)

	if len(officialLines) != len(ourLines) {
		t.Fatalf("line count: official %d, ours %d", len(officialLines), len(ourLines))
	}
	for i := range officialLines {
		if officialLines[i] != ourLines[i] {
			t.Errorf("line %d (%s):\n official: %q\n ours:     %q",
				i, ops[i].label(), officialLines[i], ourLines[i])
		}
	}
}

// --- corpus parsing ---------------------------------------------------------

type runtimeOp struct {
	kind string
	args []string
}

func (op runtimeOp) label() string {
	return op.kind + strings.Join(op.args, "=")
}

func parseRuntimeOps(t *testing.T, data string) []runtimeOp {
	t.Helper()
	var ops []runtimeOp
	for n, line := range strings.Split(data, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, "\t")
		kind := fields[0]
		switch kind {
		case "CALLERR", "CALLERRLUA", "RAISESTR", "RAISEOBJ", "XPCALL",
			"CDEPTH", "WHERE", "CHUNKID", "STACKOVF":
		default:
			t.Fatalf("corpus line %d: unknown op %q", n+1, kind)
		}
		args := fields[1:]
		// Per-op arity validation: a corpus typo must fail loudly.
		switch kind {
		case "CALLERR", "CALLERRLUA":
			if len(args) != 1 {
				t.Fatalf("corpus line %d: %s takes 1 arg", n+1, kind)
			}
			switch args[0] {
			case "nil", "boolean", "number", "string", "table":
			default:
				t.Fatalf("corpus line %d: bad kind %q", n+1, args[0])
			}
		case "RAISESTR":
			if len(args) != 1 || strings.ContainsAny(args[0], "\t\n\"\\") {
				t.Fatalf("corpus line %d: RAISESTR msg must be one plain field", n+1)
			}
		case "RAISEOBJ":
			if len(args) != 1 {
				t.Fatalf("corpus line %d: RAISEOBJ takes 1 arg", n+1)
			}
			switch args[0] {
			case "table", "number", "nil":
			default:
				t.Fatalf("corpus line %d: bad object kind %q", n+1, args[0])
			}
		case "XPCALL":
			if len(args) != 1 {
				t.Fatalf("corpus line %d: XPCALL takes 1 arg", n+1)
			}
			switch args[0] {
			case "pass", "replace", "handlererr":
			default:
				t.Fatalf("corpus line %d: bad case %q", n+1, args[0])
			}
		case "CDEPTH":
			if len(args) != 1 {
				t.Fatalf("corpus line %d: CDEPTH takes 1 arg", n+1)
			}
			if _, err := strconv.Atoi(args[0]); err != nil {
				t.Fatalf("corpus line %d: bad depth %q", n+1, args[0])
			}
		case "WHERE":
			if len(args) != 1 {
				t.Fatalf("corpus line %d: WHERE takes 1 arg", n+1)
			}
			if _, err := strconv.Atoi(args[0]); err != nil {
				t.Fatalf("corpus line %d: bad level %q", n+1, args[0])
			}
		case "CHUNKID":
			if len(args) == 0 {
				t.Fatalf("corpus line %d: CHUNKID takes a sub-kind", n+1)
			}
			switch args[0] {
			case "EQSHORT", "ATSHORT", "PLAINSHORT":
				if len(args) != 1 {
					t.Fatalf("corpus line %d: %s takes no args", n+1, args[0])
				}
			case "EQLONG", "ATLONG":
				if len(args) != 3 {
					t.Fatalf("corpus line %d: %s takes <char> <n>", n+1, args[0])
				}
				if len(args[1]) != 1 {
					t.Fatalf("corpus line %d: %s char must be one byte", n+1, args[0])
				}
				if _, err := strconv.Atoi(args[2]); err != nil {
					t.Fatalf("corpus line %d: bad n", n+1)
				}
			case "PLAINLONG":
				if len(args) != 4 {
					t.Fatalf("corpus line %d: PLAINLONG takes <char> <n> <tail>", n+1)
				}
				if len(args[1]) != 1 {
					t.Fatalf("corpus line %d: PLAINLONG char must be one byte", n+1)
				}
				if _, err := strconv.Atoi(args[2]); err != nil {
					t.Fatalf("corpus line %d: bad n", n+1)
				}
				if strings.ContainsAny(args[3], "\"\\\n\t") {
					t.Fatalf("corpus line %d: PLAINLONG tail must be a plain token", n+1)
				}
			default:
				t.Fatalf("corpus line %d: bad CHUNKID sub-kind %q", n+1, args[0])
			}
		case "STACKOVF":
			if len(args) != 0 {
				t.Fatalf("corpus line %d: STACKOVF takes no args", n+1)
			}
		}
		ops = append(ops, runtimeOp{kind: kind, args: args})
	}
	return ops
}

// --- official script generation ----------------------------------------------

// generateRuntimeScript compiles the operation sequence into one Lua script.
// lines[i] receives the source line the official error decoration resolves
// to for op i (0 when the op has no decoration): the line of the erroring
// call for CALLERRLUA/STACKOVF, the line of the whole pcall block for
// WHERE. The Go harness builds synthetic frames with those exact lines.
func generateRuntimeScript(ops []runtimeOp, lines []int) string {
	var b strings.Builder
	b.WriteString("-- generated by tests/differential/runtime_diff_test.go; do not edit\n")
	line := 2 // line 1 is the header comment
	emit := func(format string, args ...any) {
		fmt.Fprintf(&b, format, args...)
		b.WriteString("\n")
		line++
	}
	for i, op := range ops {
		switch op.kind {
		case "CALLERR":
			lit := runtimeLiteral(op.args[0])
			emit("print(\"CALLERR_%d\\t\" .. select(2, pcall(%s)))", i, lit)
		case "CALLERRLUA":
			lit := runtimeLiteral(op.args[0])
			emit("local function f%d()", i)
			emit("  return (%s)()", lit)
			lines[i] = line - 1 // the erroring line
			emit("end")
			emit("print(\"CALLERRLUA_%d\\t\" .. select(2, pcall(f%d)))", i, i)
		case "RAISESTR":
			emit("print(\"RAISESTR_%d\\t\" .. select(2, pcall(error, \"%s\")))", i, op.args[0])
		case "RAISEOBJ":
			switch op.args[0] {
			case "table":
				emit("local t%d = {}", i)
				emit("local ok%d, e%d = pcall(error, t%d)", i, i, i)
				emit("print(\"RAISEOBJ_%d\\t\" .. tostring(ok%d) .. \"\\t\" .. type(e%d) .. \"\\t\" .. tostring(e%d == t%d))", i, i, i, i, i)
			case "number":
				emit("local ok%d, e%d = pcall(error, 42)", i, i)
				emit("print(\"RAISEOBJ_%d\\t\" .. tostring(ok%d) .. \"\\t\" .. type(e%d) .. \"\\t\" .. tostring(e%d == 42))", i, i, i, i)
			case "nil":
				emit("local ok%d, e%d = pcall(error)", i, i)
				emit("print(\"RAISEOBJ_%d\\t\" .. tostring(ok%d) .. \"\\t\" .. type(e%d) .. \"\\t\" .. tostring(e%d == nil))", i, i, i, i)
			}
		case "XPCALL":
			var handler, body string
			switch op.args[0] {
			case "pass":
				body = `function() error("a") end`
				handler = `function(e) return e end`
			case "replace":
				body = `function() error("a") end`
				handler = `function(e) return "H:" .. tostring(e) end`
			case "handlererr":
				body = `function() error("b") end`
				handler = `function(e) error("handler-failed") end`
			}
			emit("print(\"XPCALL_%d\\t\" .. select(2, xpcall(%s, %s)))", i, body, handler)
			lines[i] = line - 1 // the error("a"/"b") line (decorates the object)
		case "CDEPTH":
			n := op.args[0]
			emit("local function f%d(depth)", i)
			emit("  if depth == 0 then return \"ok\" end")
			emit("  -- r is the inner result or the caught error message;")
			emit("  -- propagating it keeps the overflow message observable.")
			emit("  local ok, r = pcall(f%d, depth - 1)", i)
			emit("  return r")
			emit("end")
			emit("print(\"CDEPTH_%s_%d\\t\" .. tostring(select(2, pcall(f%d, %s))))", n, i, i, n)
		case "WHERE":
			lvl := op.args[0]
			emit("print(\"WHERE_%d\\t\" .. select(2, pcall(function() error(\"y\", %s) end)))", i, lvl)
			lines[i] = line - 1 // the pcall/error line (main chunk + anon frame)
		case "CHUNKID":
			spec, loadCall := runtimeChunkIDSource(op.args)
			_ = spec
			emit("local f%d = assert(%s)", i, loadCall)
			emit("print(\"CHUNKID_%d\\t\" .. select(2, pcall(f%d)))", i, i)
		case "STACKOVF":
			emit("local function f%d()", i)
			emit("  return 1 + f%d()", i) // non-tail: real stack growth (TCO would spin)
			lines[i] = line - 1           // the recursion line = decoration line
			emit("end")
			emit("print(\"STACKOVF_%d\\t\" .. select(2, pcall(f%d)))", i, i)
		}
	}
	return b.String()
}

// runtimeLiteral maps a corpus kind to its Lua expression.
func runtimeLiteral(kind string) string {
	switch kind {
	case "nil":
		return "nil"
	case "boolean":
		return "true"
	case "number":
		return "1"
	case "string":
		return "\"s\""
	case "table":
		return "{}"
	}
	panic("runtimeLiteral: " + kind)
}

// runtimeChunkIDSource maps a CHUNKID sub-kind to the raw chunk-name spec
// (the Go side's prototype source) and the load() call for the official
// side. The spec is what luaO_chunkid receives verbatim.
func runtimeChunkIDSource(args []string) (spec, loadCall string) {
	rep := func(c string, n int) string { return fmt.Sprintf("string.rep(%q, %d)", c, n) }
	char, n := "", 0
	if len(args) > 1 {
		char = args[1]
	}
	if len(args) > 2 {
		n, _ = strconv.Atoi(args[2])
	}
	switch args[0] {
	case "EQSHORT":
		return "=short", `load("error('boom')", "=short")`
	case "EQLONG":
		return "=" + strings.Repeat(char, n),
			fmt.Sprintf(`load("error('boom')", "=" .. %s)`, rep(char, n))
	case "ATSHORT":
		return "@/some/path.lua", `load("error('boom')", "@/some/path.lua")`
	case "ATLONG":
		return "@" + strings.Repeat(char, n),
			fmt.Sprintf(`load("error('boom')", "@" .. %s)`, rep(char, n))
	case "PLAINSHORT":
		// load without a chunk name: the source is the body itself.
		return "error('boom')", `load("error('boom')")`
	case "PLAINLONG":
		// The tail goes inside the "\n..." literal verbatim; the corpus
		// parser rejects quotes/backslashes in it.
		tail := args[3]
		return strings.Repeat(char, n) + "\n" + tail,
			fmt.Sprintf(`load("error('boom')", %s .. "\n%s")`, rep(char, n), tail)
	}
	panic("runtimeChunkIDSource: " + args[0])
}

// --- golua54 side ---------------------------------------------------------------

// fakeProto is the test ProtoInfo: fixed source and line for every pc.
type fakeProto struct {
	src  string
	line int
}

func (p *fakeProto) Source() string    { return p.src }
func (p *fakeProto) SourceNil() bool   { return false }
func (p *fakeProto) LineAt(pc int) int { return p.line }

// STD-009 ProtoInfo extensions: inert defaults (the differential fixtures
// never arm hooks).
func (p *fakeProto) SizeCode() int                   { return 1 }
func (p *fakeProto) ParamCount() int                 { return 0 }
func (p *fakeProto) HasVararg() bool                 { return false }
func (p *fakeProto) NumUpvalues() int                { return 0 }
func (p *fakeProto) UpvalueName(n int) string        { return "" }
func (p *fakeProto) FirstLineDefined() int           { return 0 }
func (p *fakeProto) LastLineDefined() int            { return 0 }
func (p *fakeProto) LocalVars() []runtime.LocVarInfo { return nil }

// runRuntimeOurs executes the corpus against internal/runtime and returns
// one "LABEL\tvalue" line per operation, mirroring the generated script.
// scriptPath is the official chunk source name; lines[i] carries the
// decoration line for op i (see generateRuntimeScript).
func runRuntimeOurs(t *testing.T, ops []runtimeOp, scriptPath string, lines []int) []string {
	t.Helper()
	var out []string
	for i, op := range ops {
		out = append(out, fmt.Sprintf("%s\t%s", opLabel(i, op), runRuntimeOp(t, op, scriptPath, lines[i])))
	}
	return out
}

func opLabel(i int, op runtimeOp) string {
	// Labels must match the generated script exactly; the CDEPTH label
	// also carries the depth (see generateRuntimeScript).
	if op.kind == "CDEPTH" {
		return "CDEPTH_" + op.args[0] + "_" + strconv.Itoa(i)
	}
	return op.kind + "_" + strconv.Itoa(i)
}

func runRuntimeOp(t *testing.T, op runtimeOp, scriptPath string, line int) string {
	t.Helper()
	switch op.kind {
	case "CALLERR":
		return callRuntimeError(t, op.args[0], scriptPath, 0)
	case "CALLERRLUA":
		return callRuntimeError(t, op.args[0], scriptPath, line)
	case "RAISESTR":
		L := runtime.NewState()
		err := L.Pcall(func() error { return L.Raise(value.Str(op.args[0])) })
		return luaMsg(t, err)
	case "RAISEOBJ":
		return raiseObjectRuntime(t, op.args[0])
	case "XPCALL":
		return xpcallRuntime(t, op.args[0], scriptPath, line)
	case "CDEPTH":
		n, _ := strconv.Atoi(op.args[0])
		return cdepthRuntime(t, n)
	case "WHERE":
		lvl, _ := strconv.Atoi(op.args[0])
		return whereRuntime(t, scriptPath, line, lvl)
	case "CHUNKID":
		spec, _ := runtimeChunkIDSource(op.args)
		return chunkIDRuntime(t, spec)
	case "STACKOVF":
		return stackOverflowRuntime(t, scriptPath, line)
	}
	t.Fatalf("unhandled op %q", op.kind)
	return ""
}

// callRuntimeError performs the call-error scenario: a non-function value
// at the top level (line 0 → bare, base C-frame context) or inside a
// synthetic Lua frame at the given line (decorated, mirroring the
// generated script's function frame).
func callRuntimeError(t *testing.T, kind, scriptPath string, line int) string {
	t.Helper()
	L := runtime.NewState()
	var v value.Value
	switch kind {
	case "nil":
		v = value.Nil()
	case "boolean":
		v = value.Bool(true)
	case "number":
		v = value.Int(1)
	case "string":
		v = value.Str("s")
	case "table":
		v = value.Ref(value.NewRefObject(value.KindTable, nil))
	default:
		t.Fatalf("bad kind %q", kind)
	}
	if err := L.Push(v); err != nil {
		t.Fatal(err)
	}
	idx := L.Top() - 1
	if line > 0 {
		pushRuntimeLuaFrame(L, "@"+scriptPath, line)
	}
	err := L.Pcall(func() error { return L.Call(idx, 0) })
	return luaMsg(t, err)
}

// pushRuntimeLuaFrame pushes a synthetic Lua frame: the closure value with
// a fake prototype (source + fixed line) and a frame carrying it. Status 0
// marks a Lua frame (the official isLua test, lstate.h:236). The frame
// chain API (PushFrame) is the same primitive the Phase 4 VM drives.
func pushRuntimeLuaFrame(L *runtime.State, src string, line int) {
	fn := runtime.WrapFunction(&runtime.Function{
		Closure: &runtime.Closure{Proto: &fakeProto{src: src, line: line}},
	})
	if err := L.Push(fn); err != nil {
		panic(err)
	}
	L.PushFrame(&runtime.CallInfo{Func: L.Top() - 1, Top: L.Top() + runtime.MinStack})
}

// pushRuntimeCFrame pushes a synthetic C frame (a no-op native function),
// mirroring the official C frames in the walk (pcall, error).
func pushRuntimeCFrame(L *runtime.State) {
	fn := runtime.WrapFunction(&runtime.Function{
		Native: func(L *runtime.State) (int, error) { return 0, nil },
	})
	if err := L.Push(fn); err != nil {
		panic(err)
	}
	L.PushFrame(&runtime.CallInfo{Func: L.Top() - 1, Top: L.Top() + runtime.MinStack, Status: runtime.CistC})
}

func luaMsg(t *testing.T, err error) string {
	t.Helper()
	var e *runtime.Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v (%T), want *runtime.Error", err, err)
	}
	return e.Error()
}

func raiseObjectRuntime(t *testing.T, kind string) string {
	t.Helper()
	L := runtime.NewState()
	var (
		v        value.Value
		typename string
		identity bool
	)
	switch kind {
	case "table":
		obj := value.Ref(value.NewRefObject(value.KindTable, nil))
		v = obj
		typename = "table"
	case "number":
		v = value.Int(42)
		typename = "number"
	case "nil":
		v = value.Nil()
		typename = "nil"
	}
	err := L.Pcall(func() error { return L.Raise(v) })
	var e *runtime.Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v, want *runtime.Error", err)
	}
	identity = value.Equal(e.Value, v)
	return fmt.Sprintf("false\t%s\t%t", typename, identity)
}

func xpcallRuntime(t *testing.T, which, scriptPath string, line int) string {
	t.Helper()
	L := runtime.NewState()
	// The official's f is a Lua function calling error(msg): the error
	// object is the DECORATED string (luaB_error concatenates
	// luaL_where(level=1) + msg, resolving the erroring Lua frame). Mirror:
	// a synthetic Lua frame at the generated script's line resolves
	// Where(0) to the same "src:line: " prefix.
	pushRuntimeLuaFrame(L, "@"+scriptPath, line)
	orig := "a"
	if which == "handlererr" {
		orig = "b"
	}
	errObj := value.Str(L.Where(0) + orig)

	var handler runtime.NativeFunc
	switch which {
	case "pass":
		// return e — the handler's result is the error object itself.
		handler = func(L *runtime.State) (int, error) {
			if err := L.Push(L.Get(L.Ci().Func + 1)); err != nil {
				return 0, err
			}
			return 1, nil
		}
	case "replace":
		// return "H:" .. tostring(e)
		handler = func(L *runtime.State) (int, error) {
			arg := L.Get(L.Ci().Func + 1)
			if err := L.Push(value.Str("H:" + arg.Str())); err != nil {
				return 0, err
			}
			return 1, nil
		}
	case "handlererr":
		// error("handler-failed") — the recursion ends in
		// "error in error handling" (bounded by MaxCCalls).
		handler = func(L *runtime.State) (int, error) {
			return 0, L.Raise(value.Str("handler-failed"))
		}
	}
	if err := L.Push(runtime.WrapFunction(&runtime.Function{Native: handler})); err != nil {
		t.Fatal(err)
	}
	L.SetErrfunc(L.Top() - 1)
	err := L.Pcall(func() error { return L.Raise(errObj) })
	return luaMsg(t, err)
}

// cdepthRuntime mirrors the generated nested-pcall recursion with native
// self-calls: depth 0 yields "ok"; a caught error yields its message as a
// normal result (the official's inner pcall catches and returns r).
func cdepthRuntime(t *testing.T, n int) string {
	t.Helper()
	L := runtime.NewState()
	var rec runtime.NativeFunc
	rec = func(L *runtime.State) (int, error) {
		depth := int(L.Args()[0].Int())
		if depth == 0 {
			if err := L.Push(value.Str("ok")); err != nil {
				return 0, err
			}
			return 1, nil
		}
		self := L.Ci().Func
		callee := L.Top()
		if err := L.Push(L.Get(self)); err != nil {
			return 0, err
		}
		if err := L.Push(value.Int(int64(depth - 1))); err != nil {
			return 0, err
		}
		if err := L.Call(callee, 1); err != nil {
			var e *runtime.Error
			if errors.As(err, &e) {
				// The official's inner pcall caught the error and
				// returned the message as a value; mirror that.
				if perr := L.Push(e.Value); perr != nil {
					return 0, perr
				}
				return 1, nil
			}
			return 0, err
		}
		// Success: the inner result sits at the callee slot (Call's
		// moveresults put it there); forward it as this frame's result.
		return 1, nil
	}
	if err := L.Push(runtime.WrapFunction(&runtime.Function{Native: rec})); err != nil {
		t.Fatal(err)
	}
	fnIdx := L.Top() - 1
	if err := L.Push(value.Int(int64(n))); err != nil {
		t.Fatal(err)
	}
	var result string
	err := L.Pcall(func() error {
		if cerr := L.Call(fnIdx, 1); cerr != nil {
			return cerr
		}
		result = L.Get(fnIdx).Str()
		return nil
	})
	if err != nil {
		t.Fatalf("cdepth %d: %v", n, err)
	}
	return result
}

// whereRuntime mirrors error("y", level) from the generated script's frame
// layout: base | main chunk (Lua, line L) | pcall (C) | anon function
// (Lua, line L) | error (C, current). The decoration is concatenated with
// the message the way luaB_error does.
func whereRuntime(t *testing.T, scriptPath string, line, level int) string {
	t.Helper()
	L := runtime.NewState()
	src := "@" + scriptPath
	pushRuntimeLuaFrame(L, src, line) // main chunk
	pushRuntimeCFrame(L)              // pcall C frame
	pushRuntimeLuaFrame(L, src, line) // anon function
	pushRuntimeCFrame(L)              // error C frame (current)
	// luaB_error: level 0 (and non-string values) skip decoration.
	if level == 0 {
		return "y"
	}
	return L.Where(level) + "y"
}

func chunkIDRuntime(t *testing.T, spec string) string {
	t.Helper()
	L := runtime.NewState()
	pushRuntimeLuaFrame(L, spec, 1) // the loaded chunk errors at its line 1
	// The official decorates through luaB_error: luaL_where(level) then
	// concat — the same addInfo path Where exposes (the error's own C
	// frame is not part of the walk target here: Where(0) resolves the
	// chunk frame directly, matching the official level-1 resolution).
	return L.Where(0) + "boom"
}

func stackOverflowRuntime(t *testing.T, scriptPath string, line int) string {
	t.Helper()
	L := runtime.NewState()
	// Mirror the official's Lua-frame decoration: the overflow is raised
	// from growstack while the (synthetic) erroring frame is a Lua frame
	// at the recursion's line.
	pushRuntimeLuaFrame(L, "@"+scriptPath, line)
	// Fill to the usable cap, then one push past it: the transition push
	// raises the decorated "stack overflow" (ldo.c:289-294).
	for L.Top() < runtime.MaxStack {
		if err := L.Push(value.Int(0)); err != nil {
			t.Fatalf("fill: %v", err)
		}
	}
	err := L.Push(value.Int(0))
	return luaMsg(t, err)
}
