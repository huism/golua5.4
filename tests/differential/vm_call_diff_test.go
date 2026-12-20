package differential

// VM-003 differential (task row docs/TASKS.md VM-003, acceptance "差分：
// 递归/尾调用/闭包程序 vs 官方"; the deferred execution differential noted
// in the CMP-005/CMP-006 rows): complete main-chunk programs — non-tail
// recursion, tail-call accumulators, mutual tail recursion, closure
// upvalues, vararg forwarding, numeric and generic for — compiled with the
// real compiler and executed END TO END through vm.PrecallLua +
// vm.Execute. These are the first end-to-end runs of a compiled main
// chunk: the chunk itself executes VARARGPREP, defines nested closures
// (CLOSURE), and runs OP_CALL/OP_TAILCALL/GETUPVAL/SETUPVAL/TFORCALL.
//
// Golden discipline: each program's expected output was produced by the
// official Lua 5.4.9 interpreter on 2026-12-14 (print(expr); outputs
// 3628800 / 6765 / 5000050000 / true / 4 / 123 / 5050 / 1275) and matches
// the hand derivation from the official sources. The golua54 side runs the
// same program with `return expr` instead of `print(expr)` and compares
// value.ToString of the chunk result against the official stdout line.
//
// Corpus constraints (documented boundaries): programs are global-free —
// no stdlib, no _ENV access (Phase 8) — so the main chunk's _ENV upvalue
// is supplied as an empty table and is never read; an accidental global
// reference would fail loudly (attempt to call/index a nil value) instead
// of passing silently. Results are scalars: print rendering of tables is
// address-based and not comparable.

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/compiler"
	"github.com/huism/golua54/internal/lexer"
	"github.com/huism/golua54/internal/parser"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
	"github.com/huism/golua54/internal/vm"
)

// callProgram is one corpus entry: the global-free statement body plus
// the final expression (printed officially, returned by the VM side).
type callProgram struct {
	name string
	body string
	expr string
}

var callPrograms = []callProgram{
	{"factorial-recursion",
		"local function fact(n) if n == 0 then return 1 end return n * fact(n - 1) end",
		"fact(10)"},
	{"fibonacci-recursion",
		"local function fib(n) if n < 2 then return n end return fib(n - 1) + fib(n - 2) end",
		"fib(20)"},
	{"tail-call-accumulator",
		"local function sum(n, acc) if n == 0 then return acc end return sum(n - 1, acc + n) end",
		"sum(100000, 0)"},
	{"mutual-tail-recursion",
		"local isOdd\n" +
			"local function isEven(n) if n == 0 then return true end return isOdd(n - 1) end\n" +
			"isOdd = function(n) if n == 0 then return false end return isEven(n - 1) end",
		"isEven(100000)"},
	{"closure-counter",
		"local function make() local x = 0 return function() x = x + 1 return x end end\n" +
			"local c = make()\n" +
			"c()\n" +
			"c()\n" +
			"c()",
		"c()"},
	{"vararg-forwarding",
		"local function h(a, b, c) return a * 100 + b * 10 + c end\n" +
			"local function g(...) return h(...) end",
		"g(1, 2, 3)"},
	{"numeric-for",
		"local s = 0\nfor i = 1, 100 do s = s + i end",
		"s"},
	{"generic-for-closure-iterator",
		"local function counter(limit)\n" +
			"  local i = 0\n" +
			"  return function() i = i + 1 if i <= limit then return i end end, nil, 0\n" +
			"end\n" +
			"local s = 0\nfor v in counter(50) do s = s + v end",
		"s"},
}

func TestVMCallDifferential(t *testing.T) {
	lua := refLua(t)
	for _, p := range callPrograms {
		t.Run(p.name, func(t *testing.T) {
			// Official side: the same program printing the result.
			dir := t.TempDir()
			script := filepath.Join(dir, "official.lua")
			src := p.body + "\nprint(" + p.expr + ")\n"
			if err := os.WriteFile(script, []byte(src), 0o644); err != nil {
				t.Fatalf("write official script: %v", err)
			}
			var stdout, stderr bytes.Buffer
			cmd := exec.Command(lua, script)
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			if err := cmd.Run(); err != nil {
				t.Fatalf("official run: %v\n%s", err, stderr.String())
			}
			want := strings.TrimSpace(stdout.String())

			// golua54 side: compile the program with `return expr` and
			// execute the main chunk end to end.
			got := runMainChunk(t, p.body+"\nreturn "+p.expr+"\n")
			if rendered := value.ToString(got); rendered != want {
				t.Errorf("program %s: got %q, want %q", p.name, rendered, want)
			}
		})
	}
}

// runMainChunk compiles a complete global-free main chunk and executes it
// end to end (the official lua_call shape: PrecallLua prepares the chunk
// frame — VARARGPREP included — and Execute runs it), returning the single
// value its trailing `return expr` produces.
func runMainChunk(t *testing.T, src string) value.Value {
	t.Helper()
	block, err := parser.Parse(lexer.NewString(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	main, err := compiler.New("@vmcall.lua").CompileMain(block)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if len(main.Upvalues) != 1 || !main.Upvalues[0].InStack || main.Upvalues[0].Idx != 0 {
		t.Fatalf("main chunk upvalue set = %v, want the single _ENV (instack, idx 0)",
			main.Upvalues)
	}
	// The main chunk always carries _ENV as upvalue 0 (CompileMain,
	// official mainfunc lparser.c:1925-1944). The corpus is global-free so
	// it is never read; an empty table keeps accidental global references
	// loud (GETTABUP yields nil -> "attempt to call a nil value").
	envUp := runtime.NewClosedUpvalue(table.New().Wrap())
	fn := runtime.WrapFunction(&runtime.Function{
		Closure: &runtime.Closure{Proto: main, Upvalues: []*runtime.Upvalue{envUp}},
	})
	L := runtime.NewState()
	if err := L.Push(fn); err != nil {
		t.Fatalf("push closure: %v", err)
	}
	idx := L.Top() - 1
	ci, err := vm.PrecallLua(L, idx, 1)
	if err != nil {
		t.Fatalf("precall: %v", err)
	}
	if err := vm.Execute(L, ci); err != nil {
		t.Fatalf("execute: %v", err)
	}
	// nresults=1: the chunk's RETURN moves the single result onto the
	// function slot (moveResults, ldo.c:459-504).
	return L.Get(idx)
}
