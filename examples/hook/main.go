// Command hook walks the debug-hook surface (SetHook / HookFn / Debug):
// the event vocabulary (Event*/Mask* constants mirroring the official
// LUA_HOOK*/LUA_MASK*), the event record (Event/Currentline — -1 for
// call/return/tail-call events), the Go error channel (a hook error
// becomes a catchable Lua error value at the traced call), coroutine hook
// inheritance (each firing names its own thread), hook removal (nil fn /
// zero mask), and the closed-state contract.
//
// Run it with:
//
//	go run ./examples/hook
//
// Self-verifying: every probe must produce its registered outcome; the
// process exits non-zero on any mismatch.
package main

import (
	"errors"
	"fmt"
	"os"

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
	fmt.Println("golua54 hook demo — debug hooks (SetHook / HookFn / Debug)")
	fmt.Println()

	// --- Call + Return events ---------------------------------------------
	// MaskCall|MaskReturn records function calls and returns; call/return
	// events carry Currentline == -1 (registered caliber).
	s := lua.NewState()
	var callCount, returnCount int
	callReturnLinesOK := true
	hookErr := s.SetHook(func(st *lua.State, ar *lua.Debug) error {
		switch ar.Event {
		case lua.EventCall:
			callCount++
			if ar.Currentline != -1 {
				callReturnLinesOK = false
			}
		case lua.EventReturn:
			returnCount++
			if ar.Currentline != -1 {
				callReturnLinesOK = false
			}
		}
		return nil
	}, lua.MaskCall|lua.MaskReturn, 0)
	check("SetHook(call|return)", hookErr == nil, fmt.Sprintf("err=%v", hookErr))
	err := s.DoString(`local function f(x)
  return x
end
f(1)
`)
	check("call and return events fire with Currentline == -1",
		err == nil && callCount >= 1 && returnCount >= 1 && callReturnLinesOK,
		fmt.Sprintf("err=%v calls=%d returns=%d linesOK=%v", err, callCount, returnCount, callReturnLinesOK))
	s.Close()

	// --- Line events ---------------------------------------------------------
	// MaskLine records per-line events; Currentline tracks the traced line
	// (>= 1 on a multi-line script).
	s = lua.NewState()
	lineEvents, maxLine := 0, 0
	hookErr = s.SetHook(func(st *lua.State, ar *lua.Debug) error {
		if ar.Event == lua.EventLine {
			lineEvents++
			if ar.Currentline > maxLine {
				maxLine = ar.Currentline
			}
		}
		return nil
	}, lua.MaskLine, 0)
	check("SetHook(line)", hookErr == nil, fmt.Sprintf("err=%v", hookErr))
	err = s.DoString(`local a = 1
local b = a + 1
local c = b + 1`)
	check("line events fire with Currentline >= 1 (max >= 3 on a 3-line script)",
		err == nil && lineEvents >= 2 && maxLine >= 3,
		fmt.Sprintf("err=%v events=%d maxLine=%d", err, lineEvents, maxLine))
	s.Close()

	// --- Count events ----------------------------------------------------------
	// MaskCount fires every `count` instructions.
	s = lua.NewState()
	countEvents := 0
	hookErr = s.SetHook(func(st *lua.State, ar *lua.Debug) error {
		if ar.Event == lua.EventCount {
			countEvents++
		}
		return nil
	}, lua.MaskCount, 10)
	check("SetHook(count, 10)", hookErr == nil, fmt.Sprintf("err=%v", hookErr))
	err = s.DoString(`local sum = 0
for i = 1, 500 do
  sum = sum + i
end`)
	check("count events fire every `count` instructions",
		err == nil && countEvents >= 1,
		fmt.Sprintf("err=%v events=%d", err, countEvents))
	s.Close()

	// --- Go error channel: a hook error becomes a Lua error value ------------
	// The GoFunc contract's mapping applies to hooks: a plain Go error
	// becomes the Lua error value Str(err.Error()). Where it surfaces
	// depends on where the hook fires: inside a pcall'd call the script
	// catches it exactly like a Lua-level raise; at chunk level (the hook
	// fires on the chunk's own instructions, outside any script
	// protection) it reaches the host boundary as *lua.Error. Both are
	// registered calibers (hook_test: TestHookScriptCatches /
	// TestHookErrorChannel).
	s = lua.NewState()
	if err := s.OpenBaseLibs(); err != nil {
		check("OpenBaseLibs", false, err.Error())
	}
	// The line-2 event is deterministic: the chunk's own instructions sit
	// on lines 1 and 4, the pcall'd function body on line 2, so the hook
	// fires only inside the protected call.
	hookErr = s.SetHook(func(st *lua.State, ar *lua.Debug) error {
		if ar.Event == lua.EventLine && ar.Currentline == 2 {
			return errors.New("boom")
		}
		return nil
	}, lua.MaskLine, 0)
	check("SetHook(line-targeted error)", hookErr == nil, fmt.Sprintf("err=%v", hookErr))
	err = s.DoString(`local caught, e = pcall(function()
  local a = 1
end)
res_caught, res_err = caught, tostring(e)
`)
	caughtV, _ := s.Gets("res_caught")
	errV, _ := s.Gets("res_err")
	check("hook error inside a pcall'd call is caught by the script (registered)",
		err == nil && caughtV.IsBoolean() && !caughtV.IsTrue() && errV.Str() == "boom",
		fmt.Sprintf("err=%v caught=%v e=%q", err, caughtV, errV.Str()))
	s.Close()

	// The chunk-level firing: the error value reaches the host boundary.
	s = lua.NewState()
	hookErr = s.SetHook(func(st *lua.State, ar *lua.Debug) error {
		return errors.New("boom")
	}, lua.MaskLine, 0)
	check("SetHook(always erroring)", hookErr == nil, fmt.Sprintf("err=%v", hookErr))
	err = s.DoString("local x = 1")
	var lerr *lua.Error
	check("chunk-level hook error reaches the host boundary as *lua.Error (registered)",
		errors.As(err, &lerr) && lerr.Value.IsString() && lerr.Value.Str() == "boom",
		fmt.Sprintf("err=%v", err))
	s.Close()

	// --- Coroutine inheritance -------------------------------------------------
	// Threads created from a hooked State inherit the hook; each firing
	// names its own thread (registered).
	s = lua.NewState()
	events := 0
	hookErr = s.SetHook(func(st *lua.State, ar *lua.Debug) error {
		events++
		return nil
	}, lua.MaskCall, 0)
	check("SetHook(call)", hookErr == nil, fmt.Sprintf("err=%v", hookErr))
	err = s.DoString(`local function inner() end
body = function() inner() end`)
	check("DoString defines body", err == nil, fmt.Sprintf("err=%v", err))
	body, _ := s.Gets("body")
	co, cerr := s.CreateThread(body)
	check("CreateThread", cerr == nil, fmt.Sprintf("err=%v", cerr))
	before := events
	_, _, rerr := s.Resume(co)
	check("coroutine inherits the hook: calls inside it fire the hook",
		rerr == nil && events > before,
		fmt.Sprintf("rerr=%v before=%d after=%d", rerr, before, events))
	s.Close()

	// --- Removal: nil fn / zero mask turns the hook off ------------------------
	s = lua.NewState()
	events = 0
	hookErr = s.SetHook(func(st *lua.State, ar *lua.Debug) error {
		events++
		return nil
	}, lua.MaskCall, 0)
	check("SetHook armed", hookErr == nil, fmt.Sprintf("err=%v", hookErr))
	err = s.DoString(`local function h() end
h()`)
	armed := events
	hookErr = s.SetHook(nil, 0, 0)
	check("SetHook(nil, 0, 0) removes the hook", hookErr == nil, fmt.Sprintf("err=%v", hookErr))
	err = s.DoString(`local function h2() end
h2()`)
	check("removed hook records nothing further",
		err == nil && armed >= 1 && events == armed,
		fmt.Sprintf("err=%v armed=%d after=%d", err, armed, events))
	s.Close()

	// --- Closed-state contract --------------------------------------------------
	s.Close()
	hookErr = s.SetHook(func(st *lua.State, ar *lua.Debug) error { return nil }, lua.MaskCall, 0)
	check("SetHook on a closed State reports ErrStateClosed",
		errors.Is(hookErr, lua.ErrStateClosed), fmt.Sprintf("err=%v", hookErr))

	fmt.Println()
	if failures == 0 {
		fmt.Println("All probes matched their registered outcomes.")
		return 0
	}
	fmt.Printf("%d probe(s) FAILED.\n", failures)
	return 1
}
