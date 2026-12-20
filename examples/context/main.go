// Command context walks the WithContext cancellation surface (API-003,
// ADR-0010): the unbound default (context.Background), cancellation
// aborting a running chunk with the context error reachable through
// errors.Is, the deadline flavor, the non-blocking polling caliber (VM
// instruction boundaries plus native-call returns — no goroutine is
// spawned or killed), the native boundary (Go-side work inside a GoFunc
// runs to completion; the cancellation lands at the native-call return),
// coroutine suspension across cancellation (ADR-0005), and composition
// with the budget machinery.
//
// Run it with:
//
//	go run ./examples/context
//
// Self-verifying: every probe must produce its registered outcome; the
// process exits non-zero on any mismatch.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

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
	fmt.Println("golua54 context demo — cancellation semantics (WithContext)")
	fmt.Println()

	// --- Unbound default: context.Background ------------------------------
	s := lua.NewState()
	check("unbound State reports context.Background",
		s.Context() == context.Background(), "unexpected context")
	s.Close()

	// --- Cancellation during execution ------------------------------------
	// The poll happens at VM instruction boundaries: the infinite loop dies
	// within one dispatch of the cancel, and the Go-level error reaches
	// through errors.Is (registered caliber).
	ctx, cancel := context.WithCancel(context.Background())
	s = lua.NewState(lua.WithContext(ctx))
	go func() {
		time.Sleep(30 * time.Millisecond)
		cancel()
	}()
	err := s.DoString("while true do end")
	check("cancel during execution aborts the chunk with context.Canceled",
		errors.Is(err, context.Canceled), fmt.Sprintf("err=%v", err))
	cancel() // idempotent
	s.Close()

	// --- The deadline flavor -------------------------------------------------
	ctx, cancel = context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	s = lua.NewState(lua.WithContext(ctx))
	err = s.DoString("while true do end")
	check("deadline expiry aborts with context.DeadlineExceeded",
		errors.Is(err, context.DeadlineExceeded), fmt.Sprintf("err=%v", err))
	s.Close()

	// --- Pre-cancelled context: a new chunk dies at entry --------------------
	ctx, cancel = context.WithCancel(context.Background())
	cancel()
	s = lua.NewState(lua.WithContext(ctx))
	err = s.DoString("x = 1")
	check("pre-cancelled context: a new chunk dies at the first boundary",
		errors.Is(err, context.Canceled), fmt.Sprintf("err=%v", err))
	s.Close()

	// --- The native boundary: Go-side work runs to completion ---------------
	// The polling caliber is non-blocking and goroutine-free: the GoFunc's
	// sleep is NOT interrupted; the cancellation lands at the native-call
	// return (registered boundary).
	ctx, cancel = context.WithCancel(context.Background())
	s = lua.NewState(lua.WithContext(ctx))
	goSlowDone := false
	if err := s.Register("go_slow", func(st *lua.State, _ ...lua.Value) ([]lua.Value, error) {
		time.Sleep(60 * time.Millisecond)
		goSlowDone = true
		return []lua.Value{lua.Int(41)}, nil
	}); err != nil {
		check("Register(go_slow)", false, err.Error())
	}
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()
	err = s.DoString("x = go_slow()")
	check("native boundary: Go-side work completes; cancellation lands at return",
		errors.Is(err, context.Canceled) && goSlowDone,
		fmt.Sprintf("err=%v goSlowDone=%v", err, goSlowDone))
	cancel()
	s.Close()

	// --- Coroutine suspension across cancellation ---------------------------
	// The coroutine yields; the context is cancelled while it is suspended;
	// resuming reports the cancellation (the VM state survives suspension —
	// ADR-0005).
	ctx, cancel = context.WithCancel(context.Background())
	s = lua.NewState(lua.WithContext(ctx))
	if err := s.OpenLibs(); err != nil {
		check("OpenLibs", false, err.Error())
	}
	if err := s.DoString("function f() coroutine.yield(1) end"); err != nil {
		check("DoString defines f", false, err.Error())
	}
	f, _ := s.Gets("f")
	co, cerr := s.CreateThread(f)
	check("CreateThread", cerr == nil, fmt.Sprintf("err=%v", cerr))
	vals, status, rerr := s.Resume(co)
	check("Resume yields the registered value (StatusYield)",
		rerr == nil && status == lua.StatusYield && len(vals) == 1 && vals[0].Int() == 1,
		fmt.Sprintf("vals=%v status=%v err=%v", vals, status, rerr))
	cancel()
	_, _, rerr = s.Resume(co)
	check("cancel while suspended: resume reports context.Canceled",
		errors.Is(rerr, context.Canceled), fmt.Sprintf("err=%v", rerr))
	s.Close()

	// --- Composition with the budget machinery -----------------------------
	// Cancellation and resource budgets compose: a live context plus finite
	// work succeeds; the budgets are orthogonal (registered).
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	s = lua.NewState(lua.WithContext(ctx),
		lua.WithLimits(lua.Limits{InstructionBudget: 200000}))
	err = s.DoString("for i = 1, 5000 do end")
	check("live context + budget compose: finite work succeeds", err == nil, fmt.Sprintf("err=%v", err))
	s.Close()

	fmt.Println()
	if failures == 0 {
		fmt.Println("All probes matched their registered outcomes.")
		return 0
	}
	fmt.Printf("%d probe(s) FAILED.\n", failures)
	return 1
}
