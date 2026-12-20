package lua

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/huism/golua54/internal/runtime"
)

// SEC-001 restricted-mode battery (limits.go, ADR-0010's budget table):
// the script-level caliber of the four SEC-001 budgets — trigger /
// no-trigger / boundary / message — plus the malicious-script integration
// (infinite loop, deep recursion, coroutine bomb all terminate with an
// error inside their budgets), the WithContext interaction (the
// ADR-0010 pair: context deadline + instruction-count cooperative
// cancellation), and the default-mode regression. The mechanism-level
// pins (countdown boundary, persistence, slot transitions, the cap
// scaling) live in internal/runtime/budget_test.go; the VM gate placement
// in internal/vm.

// newLimited builds a state with the libs open (scripts need coroutine
// and collectgarbage) under the given limits.
func newLimited(t *testing.T, limits Limits) *State {
	t.Helper()
	s := NewState(WithLimits(limits))
	t.Cleanup(s.Close)
	if err := s.OpenLibs(); err != nil {
		t.Fatalf("OpenLibs: %v", err)
	}
	return s
}

// globalString reads a string global the script recorded into.
func globalString(t *testing.T, s *State, name string) string {
	t.Helper()
	v, err := s.Gets(name)
	if err != nil {
		t.Fatalf("Gets(%s): %v", name, err)
	}
	if v.IsNil() {
		t.Fatalf("global %s was not set", name)
	}
	return v.Str()
}

// TestInstructionBudgetNotTriggered pins the no-trigger side: a budget
// above the workload lets the script complete (the gate polls every
// dispatch; the countdown never reaches zero).
func TestInstructionBudgetNotTriggered(t *testing.T) {
	s := newLimited(t, Limits{InstructionBudget: 1 << 20})
	if err := s.DoString(`
		local s = 0
		for i = 1, 1000 do s = s + i end
		result = s
	`); err != nil {
		t.Fatalf("script within budget: %v", err)
	}
	if got := globalString(t, s, "result"); got != "500500" {
		t.Errorf("result = %q, want 500500", got)
	}
}

// TestInstructionBudgetFiresInfiniteLoop is the malicious-script
// integration: an unbounded loop terminates with the registered budget
// error inside the budget — never a hang. The message is golua54's own
// (the official has no budget machinery); the decoration rides the
// official chunk:line caliber.
func TestInstructionBudgetFiresInfiniteLoop(t *testing.T) {
	s := newLimited(t, Limits{InstructionBudget: 500})
	err := s.DoString(`while true do end`)
	if err == nil {
		t.Fatal("the infinite loop ran past its instruction budget")
	}
	if !strings.Contains(err.Error(), "instruction budget exhausted") {
		t.Errorf("error = %q, want the budget message", err.Error())
	}
	// The typed cause reaches the host through the ADR-0008 channel.
	var be *runtime.BudgetError
	if !errors.As(err, &be) {
		t.Fatalf("got %T, want a *BudgetError cause", err)
	}
	if be.Kind != runtime.BudgetInstruction || be.Limit != 500 {
		t.Errorf("kind = %d, limit = %d, want BudgetInstruction/500", be.Kind, be.Limit)
	}
}

// TestInstructionBudgetBoundary pins the exact semantics at the script
// level: the budget lets exactly its count of dispatches through — a
// script whose dispatch count is known stays under it, and the same
// script with the budget cut below the count fires. (The dispatch count
// of this script is measured, not assumed: the "under" leg uses a budget
// of 400 for a ~200-dispatch loop, the "over" leg 50.)
func TestInstructionBudgetBoundary(t *testing.T) {
	const loop = `
		local s = 0
		for i = 1, 10 do s = s + i end
		result = s
	`
	t.Run("generous completes", func(t *testing.T) {
		s := newLimited(t, Limits{InstructionBudget: 400})
		if err := s.DoString(loop); err != nil {
			t.Fatalf("%v", err)
		}
		if got := globalString(t, s, "result"); got != "55" {
			t.Errorf("result = %q, want 55", got)
		}
	})
	t.Run("tiny fires", func(t *testing.T) {
		s := newLimited(t, Limits{InstructionBudget: 20})
		err := s.DoString(loop)
		if err == nil || !strings.Contains(err.Error(), "instruction budget exhausted") {
			t.Errorf("err = %v, want the budget error", err)
		}
	})
}

// TestInstructionBudgetPersistentCatch pins the enforcement semantics:
// the exhaustion error is catchable with pcall but PERSISTENT — the
// script that swallows it still dies at its next instruction, so the
// budget cannot be bypassed by catching (the one-shot caliber belongs to
// the InterruptedError sentinel, not to budgets).
func TestInstructionBudgetPersistentCatch(t *testing.T) {
	s := newLimited(t, Limits{InstructionBudget: 500})
	err := s.DoString(`
		local ok, msg = pcall(function() while true do end end)
		result = tostring(ok)
	`)
	if err == nil {
		t.Fatal("the script survived its exhausted budget — the re-fire did not happen")
	}
	if !strings.Contains(err.Error(), "instruction budget exhausted") {
		t.Errorf("error = %q, want the budget re-fire to own the run", err.Error())
	}
}

// TestInstructionBudgetGroupShared pins the group caliber at the script
// level: the countdown is the group's shared pool — work inside a resumed
// coroutine spends its creator's budget and the exhaustion surfaces
// there. (The cell-sharing identity is pinned at the runtime level.)
func TestInstructionBudgetGroupShared(t *testing.T) {
	s := newLimited(t, Limits{InstructionBudget: 300})
	err := s.DoString(`
		local co = coroutine.create(function()
			local acc = 0
			for i = 1, 500 do acc = acc + i end
			return acc
		end)
		coroutine.resume(co)
		result = "done"
	`)
	if err == nil || !strings.Contains(err.Error(), "instruction budget exhausted") {
		t.Errorf("err = %v, want the budget to fire on the coroutine's work", err)
	}
}

// TestContextDeadlineAbort pins the execution-time budget: a context
// deadline aborts the run at the next instruction-boundary poll, and the
// context error reaches the host through the cause channel
// (errors.Is). The polling is cooperative — no goroutine is killed.
func TestContextDeadlineAbort(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	s := NewState(WithContext(ctx))
	t.Cleanup(s.Close)
	if err := s.OpenLibs(); err != nil {
		t.Fatalf("OpenLibs: %v", err)
	}
	err := s.DoString(`local i = 0 while true do i = i + 1 end`)
	if err == nil {
		t.Fatal("the deadline did not abort the run")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("errors.Is(DeadlineExceeded) = false, err = %v", err)
	}
	if !strings.Contains(err.Error(), "context deadline exceeded") {
		t.Errorf("error = %q, want the context error text", err.Error())
	}
}

// TestLimitsWithContextCombo pins the ADR-0010 combination: the
// cancellation hook and the budget cell are separate seams polled at the
// same gates — whichever exhaustion comes first owns the run.
func TestLimitsWithContextCombo(t *testing.T) {
	t.Run("budget fires before the deadline", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		s := NewState(WithContext(ctx), WithLimits(Limits{InstructionBudget: 300}))
		t.Cleanup(s.Close)
		if err := s.OpenLibs(); err != nil {
			t.Fatalf("OpenLibs: %v", err)
		}
		err := s.DoString(`while true do end`)
		if err == nil {
			t.Fatal("neither seam fired")
		}
		var be *runtime.BudgetError
		if !errors.As(err, &be) {
			t.Errorf("err = %v, want the budget error (it comes first)", err)
		}
	})
	t.Run("deadline fires before the budget", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		s := NewState(WithContext(ctx), WithLimits(Limits{InstructionBudget: 1 << 40}))
		t.Cleanup(s.Close)
		if err := s.OpenLibs(); err != nil {
			t.Fatalf("OpenLibs: %v", err)
		}
		err := s.DoString(`local i = 0 while true do i = i + 1 end`)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("err = %v, want the deadline error (it comes first)", err)
		}
	})
}

// TestStackSlotsOverflow is the malicious-script integration for the
// stack cap: deep recursion terminates with the official "stack overflow"
// inside the configured cap — the message and decoration caliber are the
// official's (LUAI_MAXSTACK only changes value, not semantics).
func TestStackSlotsOverflow(t *testing.T) {
	s := newLimited(t, Limits{MaxStackSlots: 100})
	err := s.DoString(`
		local function rec(n)
			if n == 0 then return 0 end
			return rec(n - 1) + 1
		end
		result = rec(100000)
	`)
	if err == nil || !strings.Contains(err.Error(), "stack overflow") {
		t.Errorf("err = %v, want the official stack overflow", err)
	}
}

// TestStackSlotsWithinCap pins the no-trigger side: a modest recursion
// stays within a generous configured cap.
func TestStackSlotsWithinCap(t *testing.T) {
	s := newLimited(t, Limits{MaxStackSlots: 10000})
	if err := s.DoString(`
		local function rec(n)
			if n == 0 then return 0 end
			return rec(n - 1) + 1
		end
		result = rec(100)
	`); err != nil {
		t.Fatalf("recursion within cap: %v", err)
	}
	if got := globalString(t, s, "result"); got != "100" {
		t.Errorf("result = %q, want 100", got)
	}
}

// TestCCallsOverflow pins the C-call cap: the nested resume chain (the
// COR-007 n03 geometry — each level inherits the creator's masked depth)
// terminates with the official "C stack overflow" inside the configured
// cap. The error rides the chain's "return the failure value" shape: the
// outermost resume reports ok=true carrying the overflow message (the
// inner levels return it up as a value), so the assertion pins the
// message, not the flag.
func TestCCallsOverflow(t *testing.T) {
	s := newLimited(t, Limits{MaxCCalls: 3})
	err := s.DoString(`
		local N = 10
		local cos = {}
		for i = 1, N do
			cos[i] = coroutine.create(function(idx)
				if idx == N then return "end" end
				local ok, v = coroutine.resume(cos[idx + 1], idx + 1)
				if not ok then return v end
				return v
			end)
		end
		local ok, v = coroutine.resume(cos[1], 1)
		result = tostring(ok) .. "|" .. tostring(v)
	`)
	if err != nil {
		t.Fatalf("the chain script itself failed: %v", err)
	}
	got := globalString(t, s, "result")
	if !strings.Contains(got, "C stack overflow") {
		t.Errorf("result = %q, want the C stack overflow message", got)
	}
}

// TestCoroutinesCap pins the live-coroutine budget at every slot-release
// transition: the cap gates creation catchably; the slot frees on normal
// completion, error death, close, and GC reclamation (the official
// reclaims unanchored threads — the g03 golden — and the sweep releases
// their slots).
func TestCoroutinesCap(t *testing.T) {
	t.Run("cap gates creation catchably", func(t *testing.T) {
		s := newLimited(t, Limits{MaxCoroutines: 2})
		if err := s.DoString(`
			local f = function() end
			local c1 = coroutine.create(f)
			local c2 = coroutine.create(f)
			local ok, err = pcall(coroutine.create, f)
			result = tostring(ok) .. "|" .. tostring(err)
		`); err != nil {
			t.Fatalf("%v", err)
		}
		got := globalString(t, s, "result")
		if !strings.HasPrefix(got, "false|") {
			t.Errorf("result = %q, want the caught cap error", got)
		}
		if !strings.Contains(got, "too many active coroutines") {
			t.Errorf("result = %q, want the cap message", got)
		}
	})
	t.Run("completion frees the slot", func(t *testing.T) {
		s := newLimited(t, Limits{MaxCoroutines: 2})
		if err := s.DoString(`
			local c1 = coroutine.create(function() return 1 end)
			local c2 = coroutine.create(function() return 2 end)
			coroutine.resume(c1)
			local c3 = coroutine.create(function() return 3 end)
			result = "ok"
		`); err != nil {
			t.Fatalf("the freed slot did not admit the third coroutine: %v", err)
		}
		if got := globalString(t, s, "result"); got != "ok" {
			t.Errorf("result = %q", got)
		}
	})
	t.Run("error death frees the slot", func(t *testing.T) {
		s := newLimited(t, Limits{MaxCoroutines: 2})
		if err := s.DoString(`
			local c1 = coroutine.create(function() error("boom") end)
			local c2 = coroutine.create(function() return 2 end)
			coroutine.resume(c1)
			local c3 = coroutine.create(function() return 3 end)
			result = "ok"
		`); err != nil {
			t.Fatalf("the dead coroutine's slot did not free: %v", err)
		}
	})
	t.Run("close frees the slot", func(t *testing.T) {
		s := newLimited(t, Limits{MaxCoroutines: 2})
		if err := s.DoString(`
			local c1 = coroutine.create(function() coroutine.yield() end)
			local c2 = coroutine.create(function() return 2 end)
			coroutine.resume(c1)
			coroutine.close(c1)
			local c3 = coroutine.create(function() return 3 end)
			result = "ok"
		`); err != nil {
			t.Fatalf("the closed coroutine's slot did not free: %v", err)
		}
	})
	t.Run("GC reclamation frees the slot", func(t *testing.T) {
		s := newLimited(t, Limits{MaxCoroutines: 1})
		if err := s.DoString(`
			local f = function() end
			coroutine.create(f)
			collectgarbage("collect")
			local ok = pcall(coroutine.create, f)
			result = tostring(ok)
		`); err != nil {
			t.Fatalf("%v", err)
		}
		if got := globalString(t, s, "result"); got != "true" {
			t.Errorf("result = %q, want the reclaimed slot admitted the new coroutine", got)
		}
	})
	t.Run("host CreateThread is gated", func(t *testing.T) {
		s := newLimited(t, Limits{MaxCoroutines: 1})
		if err := s.DoString(`body = function() end`); err != nil {
			t.Fatal(err)
		}
		f, err := s.Gets("body")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.CreateThread(f); err != nil {
			t.Fatalf("the first CreateThread: %v", err)
		}
		// The first thread stays anchored (CreateThread pushes the thread
		// value on the stack), so its slot cannot be GC-reclaimed away.
		_, err = s.CreateThread(f)
		if err == nil {
			t.Fatal("the second CreateThread escaped the cap")
		}
		if !strings.Contains(err.Error(), "too many active coroutines") {
			t.Errorf("err = %q, want the cap message", err.Error())
		}
	})
}

// TestCoroutinesBomb pins the ADR-0010 combination story: the cap gates
// creation, not the loop around it — a script that pcall-wraps the
// creation in a tight loop catches the error and retries forever unless
// the instruction budget bounds the spinning.
func TestCoroutinesBomb(t *testing.T) {
	s := newLimited(t, Limits{MaxCoroutines: 2, InstructionBudget: 20000})
	err := s.DoString(`
		local f = function() end
		local c1 = coroutine.create(f)
		local c2 = coroutine.create(f)
		while true do
			pcall(coroutine.create, f)
		end
	`)
	if err == nil || !strings.Contains(err.Error(), "instruction budget exhausted") {
		t.Errorf("err = %v, want the instruction budget to terminate the spinning bomb", err)
	}
}

// TestWithLimitsNegativePanics pins the programmer-error contract at the
// option surface: every negative field panics at NewState (the option
// cannot return an error).
func TestWithLimitsNegativePanics(t *testing.T) {
	cases := []struct {
		name   string
		limits Limits
	}{
		{"instruction budget", Limits{InstructionBudget: -1}},
		{"stack slots", Limits{MaxStackSlots: -1}},
		{"stack slots below minimum", Limits{MaxStackSlots: 1}},
		{"c calls", Limits{MaxCCalls: -1}},
		{"coroutines", Limits{MaxCoroutines: -1}},
		{"memory budget", Limits{MemoryBudget: -1}},
		{"string length", Limits{MaxStringLen: -1}},
		{"table nodes", Limits{MaxTableNodes: -1}},
		{"chunk size", Limits{MaxChunkSize: -1}},
		{"parse depth", Limits{MaxParseDepth: -1}},
		{"pattern budget", Limits{PatternBudget: -1}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Error("the negative limit did not panic")
				}
			}()
			s := NewState(WithLimits(c.limits))
			s.Close()
		})
	}
}

// TestDefaultModeUnaffected is the default-mode regression: without
// WithLimits the state runs exactly like the official-compatible default
// (the budget gates are idle nil checks — the near-zero-overhead promise;
// the benchmark record lives in tests/benchmark).
func TestDefaultModeUnaffected(t *testing.T) {
	s := NewState()
	t.Cleanup(s.Close)
	if err := s.OpenLibs(); err != nil {
		t.Fatalf("OpenLibs: %v", err)
	}
	if err := s.DoString(`
		local t = {}
		for i = 1, 100 do t[i] = i * 2 end
		local s = 0
		for i = 1, 100 do s = s + t[i] end
		result = s
	`); err != nil {
		t.Fatalf("%v", err)
	}
	if got := globalString(t, s, "result"); got != "10100" {
		t.Errorf("result = %q, want 10100", got)
	}
}

// --- SEC-002 resource-budget battery (limits.go, ADR-0010's budget table
// second row) ------------------------------------------------------------
//
// The malicious-script integration: every script is a runaway class the
// matching ceiling must stop — allocation growth, string construction,
// table capacity, parser nesting, pattern complexity, chunk size — and the
// battery pins the registered message through the public surface plus the
// combination story and the default-mode regression (the same script shapes
// complete unbounded without WithLimits). The mechanism-level pins live in
// internal/runtime/budget_sec002_test.go; the boundary placement in
// internal/{parser,lexer,loader,vm,stdlib,pattern}.

// TestMemoryBudgetStopsAllocationBomb: dense-array growth charges the
// logical delta at every growFor — a 1M-slot fill under a 1 MiB ceiling
// dies partway (the counter never decreases; catching cannot restore).
func TestMemoryBudgetStopsAllocationBomb(t *testing.T) {
	s := newLimited(t, Limits{MemoryBudget: 1 << 20})
	err := s.DoString(`
		local t = {}
		for i = 1, 1000000 do t[i] = i end
	`)
	if err == nil {
		t.Fatal("the 1M-slot fill ran past a 1 MiB memory budget")
	}
	if !strings.Contains(err.Error(), "memory budget exhausted") {
		t.Errorf("error = %q, want the registered memory wording", err.Error())
	}
}

// TestStringBudgetStopsConcatBomb: the VM concat gate runs before the
// join — the accumulating result crosses the ceiling and aborts (the
// per-call rep under the same ceiling passes: the ceiling is stateless).
func TestStringBudgetStopsConcatBomb(t *testing.T) {
	s := newLimited(t, Limits{MaxStringLen: 4096})
	err := s.DoString(`
		local s = ""
		for i = 1, 100000 do s = s .. string.rep("x", 100) end
	`)
	if err == nil {
		t.Fatal("the concat bomb ran past a 4096-byte string ceiling")
	}
	if !strings.Contains(err.Error(), "string length budget exhausted") {
		t.Errorf("error = %q, want the registered string wording", err.Error())
	}
}

// TestStringBudgetStopsHugeLiteral: the lexer-side ceiling fires at the
// string token's completion — the source literal never becomes a token.
func TestStringBudgetStopsHugeLiteral(t *testing.T) {
	s := newLimited(t, Limits{MaxStringLen: 100})
	src := `local s = "` + strings.Repeat("x", 5000) + `"`
	err := s.DoString(src)
	if err == nil {
		t.Fatal("the 5000-byte literal passed a 100-byte string ceiling")
	}
	if !strings.Contains(err.Error(), "string length budget exhausted") {
		t.Errorf("error = %q, want the registered string wording", err.Error())
	}
}

// TestTableNodesBudgetStopsHashBomb: string keys never array — every
// append counts against the node ceiling before the mutation, and the
// rejection leaves the table as it was.
func TestTableNodesBudgetStopsHashBomb(t *testing.T) {
	s := newLimited(t, Limits{MaxTableNodes: 100})
	err := s.DoString(`
		local t = {}
		for i = 1, 100000 do t["k" .. i] = i end
	`)
	if err == nil {
		t.Fatal("the 100k-key hash fill ran past a 100-node ceiling")
	}
	if !strings.Contains(err.Error(), "table capacity budget exhausted") {
		t.Errorf("error = %q, want the registered table wording", err.Error())
	}
}

// TestParseDepthBudgetStopsDeepNesting: the configured ceiling reports
// the registered wording (the official default would say "C stack
// overflow" — a non-default limit is the golua54 extension).
func TestParseDepthBudgetStopsDeepNesting(t *testing.T) {
	s := newLimited(t, Limits{MaxParseDepth: 32})
	src := "local x = " + strings.Repeat("(", 500) + "1" + strings.Repeat(")", 500)
	err := s.DoString(src)
	if err == nil {
		t.Fatal("the 500-deep nesting passed a 32-level parse ceiling")
	}
	if !strings.Contains(err.Error(), "parse depth budget exhausted") {
		t.Errorf("error = %q, want the registered parse-depth wording", err.Error())
	}
}

// TestPatternBudgetStopsComplexPattern: the "a+" expansion scans the
// subject one step per character — the budget of 100 fires mid-scan
// through the library's error channel.
func TestPatternBudgetStopsComplexPattern(t *testing.T) {
	s := newLimited(t, Limits{PatternBudget: 100})
	err := s.DoString(`
		local big = string.rep("a", 100000)
		string.find(big, "a+")
	`)
	if err == nil {
		t.Fatal("the 100k-subject pattern scan ran past a 100-step budget")
	}
	if !strings.Contains(err.Error(), "pattern complexity budget exhausted") {
		t.Errorf("error = %q, want the registered pattern wording", err.Error())
	}
}

// TestChunkBudgetStopsHugeSource: the load-entry ceiling rejects the
// collected source before any dispatch (the official load shape: nil +
// message — DoString surfaces it as the load error).
func TestChunkBudgetStopsHugeSource(t *testing.T) {
	s := newLimited(t, Limits{MaxChunkSize: 1000})
	src := strings.Repeat("-- pad\n", 500) + "return 1" // ~5.5 KB
	err := s.DoString(src)
	if err == nil {
		t.Fatal("the 5.5 KB source passed a 1000-byte chunk ceiling")
	}
	if !strings.Contains(err.Error(), "chunk size budget exhausted") {
		t.Errorf("error = %q, want the registered chunk wording", err.Error())
	}
}

// TestLimitsCombination pins the ADR-0010 combination story: the whole
// family installs at once and the ONE tight ceiling is what fires — the
// generous siblings stay idle (the script's source, nesting, string and
// memory footprints all sit under their ceilings; the pattern scan does
// not under its 100).
func TestLimitsCombination(t *testing.T) {
	s := newLimited(t, Limits{
		InstructionBudget: 1 << 20,
		MemoryBudget:      1 << 20,
		MaxStringLen:      1 << 20,
		MaxTableNodes:     1 << 16,
		MaxChunkSize:      1 << 16,
		MaxParseDepth:     64,
		PatternBudget:     100,
	})
	err := s.DoString(`
		local big = string.rep("a", 50000)
		string.find(big, "a+")
	`)
	if err == nil {
		t.Fatal("the combination let the pattern scan run past its budget")
	}
	if !strings.Contains(err.Error(), "pattern complexity budget exhausted") {
		t.Errorf("error = %q, want the pattern wording (the only tight ceiling)", err.Error())
	}
}

// TestSEC002DefaultModeUnbounded is the SEC-002 default-mode regression:
// the same runaway shapes (table growth, pattern scan, string
// construction, parse nesting) complete without WithLimits — the gates
// are idle (the near-zero-overhead promise).
func TestSEC002DefaultModeUnbounded(t *testing.T) {
	s := NewState()
	t.Cleanup(s.Close)
	if err := s.OpenLibs(); err != nil {
		t.Fatalf("OpenLibs: %v", err)
	}
	if err := s.DoString(`
		local t = {}
		for i = 1, 10000 do t["k" .. i] = i end
		local big = string.rep("a", 10000)
		string.find(big, "a+")
		local s = ""
		for i = 1, 100 do s = s .. "xy" end
		local x = (((1)))
		result = #s + #big + t["k10000"]
	`); err != nil {
		t.Fatalf("default-mode script: %v", err)
	}
	if got := globalString(t, s, "result"); got != "20200" {
		t.Errorf("result = %q, want 20200 (200 + 10000 + 10000)", got)
	}
}
