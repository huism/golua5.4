// Command limits walks the restricted-mode resource budgets (SEC-001/
// SEC-002, ADR-0010): the WithLimits option surface and each budget's
// registered caliber — exhaustion messages, the persistence rule (pcall
// catches the error but does not restore capacity; a fresh State is the
// recovery), per-construction ceilings with their exemptions (string
// length, table nodes), the coroutine creation gate with slot release,
// load-entry ceilings (chunk size, parse depth), the pattern operation
// budget with its plain-find exemption, the C-call and stack-slot
// ceilings, the negative-field programmer panic, and the default-mode
// contrast (zero limits = official compatibility mode, no budget
// machinery).
//
// Run it with:
//
//	go run ./examples/limits
//
// Self-verifying: every probe must produce its registered outcome; the
// process exits non-zero on any mismatch.
package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/huism/golua54/lua"
)

var failures int

// check reports one probe's outcome (the examples' shared harness shape).
func check(probe string, ok bool, detail string) {
	if ok {
		fmt.Printf("  [ok]   %s\n", probe)
		return
	}
	failures++
	fmt.Printf("  [FAIL] %s (%s)\n", probe, detail)
}

func main() {
	if demo() != 0 {
		os.Exit(1)
	}
}

func demo() int {
	fmt.Println("golua54 limits demo — restricted-mode resource budgets (WithLimits)")
	fmt.Println()

	// --- InstructionBudget: the exhaustion message ----------------------
	// The budget counts VM instruction dispatches; exhaustion fires the
	// registered message at the next check point.
	s := lua.NewState(lua.WithLimits(lua.Limits{InstructionBudget: 20000}))
	err := s.DoString(`local i = 0
while true do
  i = i + 1
end`)
	check("instruction budget exhaustion carries the registered message",
		err != nil && strings.Contains(err.Error(), "instruction budget exhausted"),
		fmt.Sprintf("err=%v", err))
	s.Close()

	// Persistence: the error is catchable with pcall, but catching it does
	// NOT restore execution capacity — the script dies at its next
	// instruction (registered caliber).
	s = lua.NewState(lua.WithLimits(lua.Limits{InstructionBudget: 20000}))
	if err := s.OpenBaseLibs(); err != nil {
		check("OpenBaseLibs", false, err.Error())
	}
	err = s.DoString(`local ok, e = pcall(function()
  local i = 0
  while true do
    i = i + 1
  end
end)
res_after_pcall = ok -- re-fires at the next instruction
`)
	check("exhausted budget is persistent: swallowing via pcall still dies",
		err != nil && strings.Contains(err.Error(), "instruction budget exhausted"),
		fmt.Sprintf("err=%v", err))
	s.Close()

	// Recovery: a fresh State mints a fresh countdown.
	s = lua.NewState(lua.WithLimits(lua.Limits{InstructionBudget: 200000}))
	err = s.DoString("for i = 1, 5000 do end")
	check("a fresh State restores execution capacity", err == nil, fmt.Sprintf("err=%v", err))
	s.Close()

	// --- MemoryBudget: cumulative allocation accounting ------------------
	// Table-growth deltas are charged eagerly; a growing array part crosses
	// the budget and aborts the run with the registered message.
	s = lua.NewState(lua.WithLimits(lua.Limits{MemoryBudget: 100000}))
	err = s.DoString(`local t = {}
for i = 1, 20000 do
  t[i] = i
end`)
	check("memory budget exhaustion carries the registered message",
		err != nil && strings.Contains(err.Error(), "memory budget exhausted"),
		fmt.Sprintf("err=%v", err))
	s.Close()

	// --- MaxStringLen: per-construction ceiling + exemptions -------------
	s = lua.NewState(lua.WithLimits(lua.Limits{MaxStringLen: 100}))
	if err := s.OpenLibs("string"); err != nil {
		check(`OpenLibs("string")`, false, err.Error())
	}
	err = s.DoString(`local at_cap = string.rep("x", 100)`)
	check("string construction exactly at the ceiling succeeds", err == nil, fmt.Sprintf("err=%v", err))
	err = s.DoString(`local over = string.rep("x", 101)`)
	check("string construction past the ceiling carries the registered message",
		err != nil && strings.Contains(err.Error(), "string length budget exhausted"),
		fmt.Sprintf("err=%v", err))
	// Exemption: a sub slice of an already-bounded subject cannot outgrow
	// the ceiling that bounded it (registered).
	err = s.DoString(`local part = string.sub(string.rep("x", 100), 1, 50)`)
	check("string.sub of a bounded subject is exempt (registered)", err == nil, fmt.Sprintf("err=%v", err))
	s.Close()

	// --- MaxTableNodes: the growth gate leaves the table intact ----------
	// The cap is per-table; the base library's own tables stay far below
	// it, so opening the base at 1000 nodes is safe.
	s = lua.NewState(lua.WithLimits(lua.Limits{MaxTableNodes: 1000}))
	if err := s.OpenBaseLibs(); err != nil {
		check("OpenBaseLibs", false, err.Error())
	}
	err = s.DoString(`local t = {}
local caught, e = pcall(function()
  for i = 1, 3000 do
    t[i] = i
  end
end)
res_caught, res_err, res_len = caught, tostring(e), #t
`)
	caughtV, _ := s.Gets("res_caught")
	errV, _ := s.Gets("res_err")
	lenV, _ := s.Gets("res_len")
	check("table node cap fires catchably and leaves the table intact",
		err == nil && caughtV.IsBoolean() && !caughtV.IsTrue() &&
			strings.Contains(errV.Str(), "table capacity budget exhausted") &&
			lenV.IsInteger() && lenV.Int() > 0 && lenV.Int() <= 1000,
		fmt.Sprintf("err=%v caught=%v e=%q len=%v", err, caughtV, errV.Str(), lenV))
	s.Close()

	// --- MaxCoroutines: the creation gate + slot release ------------------
	s = lua.NewState(lua.WithLimits(lua.Limits{MaxCoroutines: 2}))
	if err := s.OpenLibs(); err != nil {
		check("OpenLibs", false, err.Error())
	}
	err = s.DoString(`local f = function() end
local co1 = coroutine.create(f)
local co2 = coroutine.create(f)          -- two live = at the cap
local cap_caught, cap_err = pcall(coroutine.create, f)
coroutine.resume(co1)                    -- co1 finishes -> its slot frees
local after_ok = pcall(coroutine.create, f)
res_cap_caught, res_cap_err, res_after_ok = cap_caught, tostring(cap_err), after_ok
`)
	caughtV, _ = s.Gets("res_cap_caught")
	errV, _ = s.Gets("res_cap_err")
	afterV, _ := s.Gets("res_after_ok")
	check("coroutine creation at the cap carries the registered message",
		err == nil && caughtV.IsBoolean() && !caughtV.IsTrue() &&
			strings.Contains(errV.Str(), "too many active coroutines"),
		fmt.Sprintf("err=%v caught=%v e=%q", err, caughtV, errV.Str()))
	check("a finished coroutine frees its creation slot",
		err == nil && afterV.IsBoolean() && afterV.IsTrue(),
		fmt.Sprintf("err=%v after=%v", err, afterV))
	s.Close()

	// --- MaxChunkSize: load-entry ceiling, official nil + message shape ---
	// Never a Go-level failure: the chunk comes back nil and the registered
	// message rides the host-boundary error.
	s = lua.NewState(lua.WithLimits(lua.Limits{MaxChunkSize: 50}))
	chunk, err := s.LoadString(strings.Repeat("-- pad\n", 10)) // 70 bytes > 50
	check("chunk size ceiling returns the official nil + message shape",
		chunk.IsNil() && err != nil && strings.Contains(err.Error(), "chunk size budget exhausted"),
		fmt.Sprintf("chunk=%v err=%v", chunk.Type(), err))
	s.Close()

	// --- MaxParseDepth ------------------------------------------------------
	s = lua.NewState(lua.WithLimits(lua.Limits{MaxParseDepth: 5}))
	_, err = s.LoadString(strings.Repeat("(", 10) + "1" + strings.Repeat(")", 10))
	check("configured parse depth carries the registered bare message",
		err != nil && strings.Contains(err.Error(), "parse depth budget exhausted"),
		fmt.Sprintf("err=%v", err))
	s.Close()

	// --- PatternBudget: whole-operation ceiling + plain-find exemption ----
	s = lua.NewState(lua.WithLimits(lua.Limits{PatternBudget: 2000}))
	if err := s.OpenLibs("string"); err != nil {
		check(`OpenLibs("string")`, false, err.Error())
	}
	err = s.DoString(`local r = string.find(string.rep("a", 3000), "a+a+x")`)
	check("pattern complexity ceiling carries the registered message",
		err != nil && strings.Contains(err.Error(), "pattern complexity budget exhausted"),
		fmt.Sprintf("err=%v", err))
	// The plain-find fast path runs no matcher and is exempt (registered).
	err = s.DoString(`local r = string.find(string.rep("a", 3000), "zzz", 1, true)`)
	check("plain-find literal search is exempt (registered)", err == nil, fmt.Sprintf("err=%v", err))
	s.Close()

	// --- MaxCCalls: the native<->Lua recursion ceiling ---------------------
	// go_step re-enters lua_step from Go; the nested non-yieldable call
	// chain hits the official C stack overflow message.
	s = lua.NewState(lua.WithLimits(lua.Limits{MaxCCalls: 10}))
	regErr := s.Register("go_step", func(st *lua.State, _ ...lua.Value) ([]lua.Value, error) {
		return st.Call("lua_step")
	})
	check("Register(go_step)", regErr == nil, fmt.Sprintf("err=%v", regErr))
	err = s.DoString(`function lua_step()
  return go_step()
end
lua_step()
`)
	check("C-call ceiling fires the official overflow message",
		err != nil && strings.Contains(err.Error(), "C stack overflow"),
		fmt.Sprintf("err=%v", err))
	s.Close()

	// --- MaxStackSlots: deep Lua recursion ----------------------------------
	s = lua.NewState(lua.WithLimits(lua.Limits{MaxStackSlots: 200}))
	err = s.DoString(`local function deep(n)
  if n == 0 then return 0 end
  return 1 + deep(n - 1)
end
deep(5000)
`)
	check("stack slot ceiling fires the official stack overflow message",
		err != nil && strings.Contains(err.Error(), "stack overflow"),
		fmt.Sprintf("err=%v", err))
	s.Close()

	// --- Negative fields panic at NewState (programmer error) ---------------
	panicked := false
	func() {
		defer func() {
			if recover() != nil {
				panicked = true
			}
		}()
		_ = lua.NewState(lua.WithLimits(lua.Limits{InstructionBudget: -1}))
	}()
	check("negative budget field panics at NewState (registered)", panicked, "NewState did not panic")

	// --- Default-mode contrast: zero limits = official compatibility -------
	s = lua.NewState()
	err = s.DoString("for i = 1, 300000 do end")
	check("default mode (zero limits) runs the loop unbounded", err == nil, fmt.Sprintf("err=%v", err))
	s.Close()

	fmt.Println()
	if failures == 0 {
		fmt.Println("All probes matched their registered outcomes.")
		return 0
	}
	fmt.Printf("%d probe(s) FAILED.\n", failures)
	return 1
}
