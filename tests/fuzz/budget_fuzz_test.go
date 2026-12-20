package fuzz

// FuzzBudget asserts the restricted-mode contract end-to-end (SEC-002,
// ADR-0010's validation row): under tight limits, ARBITRARY input must
//
//   - never panic — an unrecovered panic fails the fuzz target directly;
//   - always terminate — the instruction budget bounds the dispatch
//     countdown and every other ceiling is stateless (per construction /
//     per operation), so no input can spin the engine;
//   - fail only as a classified Lua error — a non-nil result from
//     DoString must be a *lua.Error (the ADR-0008 Lua-error category);
//     Go-level failures from the pure-library surface would be a bug.
//
// The seam opens only the pure libraries (_G, string, table, math,
// coroutine): the process surface (os/io) stays out of the fuzz target,
// and the host I/O sinks go to io.Discard so script print noise never
// pollutes the test output. The ceilings are deliberately tight enough
// that every runaway class fires within the budget (a bomb that would
// exhaust them dies as a classified error instead of hanging or growing
// the Go heap without bound).
//
// Mechanism-level pins live in internal/{runtime,vm,parser,lexer,loader,
// pattern,stdlib}; the public-surface battery in lua/limits_test.go. This
// target is the adversarial composition: arbitrary bytes through the
// whole pipeline under every ceiling at once.

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/huism/golua54/lua"
)

// budgetFuzzLimits is the tight-but-coherent ceiling set for the target:
// small enough that each runaway class fires inside an iteration, large
// enough that ordinary script machinery still runs (a ceiling that fires
// on every input would mask the shapes behind it).
func budgetFuzzLimits() lua.Limits {
	return lua.Limits{
		InstructionBudget: 200_000, // bounds every loop shape
		MaxStackSlots:     0,       // official default (the VM slot guard)
		MaxCCalls:         20,      // guards the Go-stack recursion
		MaxCoroutines:     2,
		MemoryBudget:      1 << 20, // 1 MiB cumulative
		MaxStringLen:      4096,
		MaxTableNodes:     1024,
		MaxChunkSize:      64 * 1024,
		MaxParseDepth:     16,
		PatternBudget:     1000,
	}
}

// budgetFuzzSeeds covers one machinery per seed (valid runs, ceiling
// firings through the public surface, malformed bytes, classified
// failures): the corpus starts adversarial, not minimal.
func budgetFuzzSeeds() [][]byte {
	return [][]byte{
		[]byte(`print("hello")`),
		[]byte(`local t = {} for i = 1, 50 do t[i] = i * 2 end print(#t)`),
		[]byte(`local t = {} for i = 1, 50 do t["k" .. i] = i end print(t.k50)`),
		[]byte(`print(string.rep("ab", 10))`),
		[]byte(`print(string.find(string.rep("a", 100), "a+"))`),
		[]byte(`print(string.gsub("hello world", "(%w+)%s*(%w+)", "%2 %1"))`),
		[]byte(`for k, v in string.gmatch("a1 b2 c3", "(%w)(%d)") do print(k, v) end`),
		[]byte(`local s = "" for i = 1, 20 do s = s .. "xy" end print(#s)`),
		[]byte(`local x = (((((1))))) print(x)`),
		[]byte(`print((1+2)*(3+4)/(5-6))`),
		[]byte(`local co = coroutine.create(function() coroutine.yield(1) end) print(coroutine.resume(co))`),
		[]byte(`print(2^63, 0/0, math.huge, math.floor(-3.7))`),
		[]byte(`if then end`),    // syntax error
		{0xff, 0xfe, 0x00, 0x7f}, // invalid bytes
		[]byte(`local s = "` + strings.Repeat("x", 200) + `" print(#s)`), // literal under the cap
		[]byte(`error("boom")`), // raise
		[]byte(`local t = setmetatable({}, {__index = function(self, k) return t[k] end}) print(t.x)`), // metatable recursion -> C-stack guard
		[]byte(`print(load("return 1")())`),                                                  // in-script load
		[]byte(`local s = "" for i = 1, 200 do s = s .. string.rep("x", 100) end print(#s)`), // concat bomb -> string ceiling
		[]byte(`for i = 1, 1000000 do end`),                                                  // spin -> instruction budget
		[]byte(`local t = {} for i = 1, 100000 do t[i] = i end print(#t)`),                   // memory bomb -> memory budget
	}
}

func FuzzBudget(f *testing.F) {
	for _, seed := range budgetFuzzSeeds() {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		s := lua.NewState(
			lua.WithLimits(budgetFuzzLimits()),
			lua.WithStdout(io.Discard),
			lua.WithStderr(io.Discard),
		)
		defer s.Close()
		if err := s.OpenLibs("_G", "string", "table", "math", "coroutine"); err != nil {
			t.Fatalf("OpenLibs: %v", err)
		}
		err := s.DoString(string(data))
		if err == nil {
			return // ran clean: the strongest outcome
		}
		var luaErr *lua.Error
		if !errors.As(err, &luaErr) {
			t.Fatalf("unclassified error (%T): %v\ninput: %s", err, err, preview(data))
		}
	})
}

// preview keeps the failure message actionable for huge inputs.
func preview(data []byte) string {
	const max = 120
	if len(data) <= max {
		return string(data)
	}
	return fmt.Sprintf("%s ... (%d bytes)", data[:max], len(data))
}
