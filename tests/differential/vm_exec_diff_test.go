package differential

// VM-002 differential (task row docs/TASKS.md VM-002, acceptance "差分：
// 算术语料复用 value_diff 表达式经 VM 执行"): the value_diff corpus runs
// through the REAL VM — each expression is compiled into a nested function
// prototype and executed with vm.PrecallLua + vm.Execute — and the rendered
// result is compared against the official Lua 5.4.9 interpreter's
// print(expr) output, line by line.
//
// Execution shape: the main chunk is NOT executed (it opens with
// VARARGPREP, a VM-003 boundary, and carries the chunk's _ENV upvalue).
// Instead each expression is wrapped as
//
//	local f = function() return (expr) end
//
// and the nested prototype proto.P[0] — pure VM-002 opcodes (load /
// arithmetic / compare / return), zero parameters, zero upvalues for the
// global-free corpus — is wrapped in a runtime.Function closure and run
// directly. No CALL opcode is involved: PrecallLua + Execute invoke the
// closure itself (the same shape the internal/vm unit harness uses).
//
// Scope boundaries (documented, matching the task row):
//   - tonumber("...") lines are skipped: they reference the tonumber
//     global, which needs _ENV wiring (VM-005), GETTABUP against a live
//     environment and the stdlib (Phase 8). The function body would carry
//     an _ENV upvalue and the call would need OP_CALL — both out of scope
//     for VM-002. The conversion semantics themselves are covered by
//     TestValueDifferential (value.Str2Num) and the lexer/compiler tests.
//   - '!' error lines are skipped: their goldens are the *value.OpError
//     messages (TestValueDifferential pass 2) and the VM-level error text
//     with varinfo naming (internal/vm exec_varinfo_test.go, probe-
//     verified). A compiled-function context names registers differently
//     from a top-level print(expr) context, and VM error-decoration
//     wiring (the "src:line: " prefix through SavedPc) lands with VM-004.
//   - String concatenation (".."), table constructors and loops appear in
//     no corpus line; CONCAT/NEWTABLE execution is covered by the
//     internal/vm unit tests instead.
//
// The official side runs identically to TestValueDifferential pass 1: one
// script with print(expr) per line, compared against value.ToString of the
// VM result (the rendering was already verified against the official by
// TestValueDifferential; this test adds the opcode-execution layer).

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/compiler"
	"github.com/huism/golua54/internal/lexer"
	"github.com/huism/golua54/internal/parser"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
	"github.com/huism/golua54/internal/vm"
)

func TestVMExecDifferential(t *testing.T) {
	lua := refLua(t)
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata",
		"scripts", "value_diff", "exprs.txt"))
	if err != nil {
		t.Fatalf("read corpus: %v", err)
	}
	var exprs []string
	skipped := 0
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "!") || strings.HasPrefix(line, "tonumber(") {
			skipped++ // error cases and global references: see file doc
			continue
		}
		exprs = append(exprs, line)
	}
	if len(exprs) == 0 {
		t.Fatal("no expression cases in corpus")
	}
	t.Logf("%d expressions through the VM; %d skipped (error/global cases)",
		len(exprs), skipped)

	// Pass 1: all expressions in one script; official stdout must align.
	dir := t.TempDir()
	script := filepath.Join(dir, "exprs.lua")
	var buf bytes.Buffer
	for _, e := range exprs {
		fmt.Fprintf(&buf, "print(%s)\n", e)
	}
	if err := os.WriteFile(script, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write script: %v", err)
	}
	cmd := exec.Command(lua, script)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("official run failed (corpus expression errored?): %v\n%s", err, stderr.String())
	}
	stdoutStr := normalizeEOL(stdout.String()) // CRT text-mode stdio folds CRLF
	lines := strings.Split(strings.TrimRight(stdoutStr, "\n"), "\n")
	if len(lines) != len(exprs) {
		t.Fatalf("official produced %d lines for %d expressions:\n%s",
			len(lines), len(exprs), stdoutStr)
	}

	// Pass 2: the same expressions through compile + VM execution.
	for i, expr := range exprs {
		got, err := vmExecExpr(expr)
		if err != nil {
			t.Errorf("expr %q: VM execution error: %v", expr, err)
			continue
		}
		if want := lines[i]; value.ToString(got) != want {
			t.Errorf("expr %q: got %q, want %q", expr, value.ToString(got), want)
		}
	}
}

// vmExecExpr compiles "local f = function() return (expr) end", extracts
// the nested function prototype and executes it to completion through the
// VM, returning the single result value. The prototype must be global-free
// (zero upvalues) — a capture would need the CLOSURE/upvalue machinery
// (VM-003/VM-005), which this VM-002 differential deliberately does not
// use; the check fails loudly instead.
func vmExecExpr(expr string) (value.Value, error) {
	src := "local f = function() return (" + expr + ") end"
	block, err := parser.Parse(lexer.NewString(src))
	if err != nil {
		return value.Nil(), fmt.Errorf("parse: %w", err)
	}
	c := compiler.New("@vmexpr.lua")
	proto, err := c.CompileMain(block)
	if err != nil {
		return value.Nil(), fmt.Errorf("compile: %w", err)
	}
	if len(proto.P) != 1 {
		return value.Nil(), fmt.Errorf("expected 1 nested prototype, got %d", len(proto.P))
	}
	body := proto.P[0]
	if len(body.Upvalues) != 0 {
		return value.Nil(), fmt.Errorf("function body captures %d upvalue(s); "+
			"corpus expressions must be global-free for the VM-002 differential",
			len(body.Upvalues))
	}
	if body.NumParams != 0 || body.IsVararg != 0 {
		return value.Nil(), fmt.Errorf("function body is %d-param vararg=%d; want a plain 0-param function",
			body.NumParams, body.IsVararg)
	}
	L := runtime.NewState()
	fn := runtime.WrapFunction(&runtime.Function{
		Closure: &runtime.Closure{Proto: body, Upvalues: nil},
	})
	if err := L.Push(fn); err != nil {
		return value.Nil(), fmt.Errorf("push closure: %w", err)
	}
	idx := L.Top() - 1
	ci, err := vm.PrecallLua(L, idx, 1) // nresults = 1: single printed value
	if err != nil {
		return value.Nil(), fmt.Errorf("precall: %w", err)
	}
	if err := vm.Execute(L, ci); err != nil {
		return value.Nil(), fmt.Errorf("execute: %w", err)
	}
	// luaD_poscall with nresults=1 leaves the single result at the
	// function slot (moveResults, ldo.c:459-504).
	return L.Get(idx), nil
}
