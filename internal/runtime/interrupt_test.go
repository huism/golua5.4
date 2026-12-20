package runtime

import (
	"errors"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/value"
)

// CLI-001 / API-003 interrupt-mechanism battery (interrupt.go's
// CheckInterrupt guards; the official laction/lstop pair, lua.c:62-80 +
// 120-129): the sentinel's one-shot reset (lstop clears the hook before
// raising), the persistent-hook caliber (WithContext's poll keeps firing),
// and the interruptRaising suppression window — a persistent hook behind
// an armed errfunc would otherwise re-poll at the handler's native return
// (precallC, call.go:414) and recurse to the handler ceiling, replacing
// the handler's result with "error in error handling" against the
// documented replacement semantics.
//
// The decoration caliber (bare vs "src:line: ") is pinned at the VM level
// (internal/vm/interrupt_test.go), where real frames exist; these tests
// run on a frame-less state — the base sentinel — so every decoration
// channel yields "" and the messages stand bare (the official top-level
// golden's shape).

// TestCheckInterruptNoHook pins the default: no hook installed — the
// near-zero-overhead branch ADR-0010's budget table promises.
func TestCheckInterruptNoHook(t *testing.T) {
	L := NewState()
	for i := range 3 {
		if err := L.CheckInterrupt(); err != nil {
			t.Fatalf("poll %d with no hook: %v, want nil", i, err)
		}
	}
}

// TestCheckInterruptSentinelOneShot pins the official lstop caliber: the
// InterruptedError sentinel fires once and clears the cell (lstop resets
// the hook before raising, lua.c:123-124), so a script that catches the
// interruption continues running instead of re-firing at the next check
// (the CLI catch.lua shape). A hook installed after the fire still fires —
// the CAS clears only the fired sentinel, keeping a concurrently
// installed replacement (a second signal's install) intact.
func TestCheckInterruptSentinelOneShot(t *testing.T) {
	L := NewState()
	L.SetInterrupt(func() error { return InterruptedError{} })

	err := L.CheckInterrupt()
	if err == nil {
		t.Fatal("sentinel hook did not fire")
	}
	var lerr *Error
	if !errors.As(err, &lerr) {
		t.Fatalf("got %T, want *Error", err)
	}
	if got := lerr.Value.Str(); got != "interrupted!" {
		t.Errorf("message = %q, want the bare lstop message", got)
	}
	if !errors.Is(err, InterruptedError{}) {
		t.Errorf("errors.Is(InterruptedError) = false for %v", err)
	}

	// One-shot: the cell is clear — the next poll is nil even though the
	// interrupted run continues.
	if err2 := L.CheckInterrupt(); err2 != nil {
		t.Errorf("second poll after sentinel: %v, want nil (lstop reset)", err2)
	}

	// A replacement hook installed after the one-shot fire fires.
	L.SetInterrupt(func() error { return InterruptedError{} })
	if err3 := L.CheckInterrupt(); err3 == nil {
		t.Error("replacement hook after the one-shot fire did not fire")
	}
}

// TestCheckInterruptPersistent pins the context-cancellation caliber: a
// hook that is not the sentinel stays installed — every poll fires (the
// documented WithContext semantics: a script that catches the
// cancellation runs into it again). The cause chains through the boundary
// (errors.Is reaches the Go-level error) and the message stands bare on a
// frame-less state.
func TestCheckInterruptPersistent(t *testing.T) {
	L := NewState()
	canceled := errors.New("context canceled")
	L.SetInterrupt(func() error { return canceled })

	for i := range 3 {
		err := L.CheckInterrupt()
		if err == nil {
			t.Fatalf("poll %d: persistent hook did not fire", i)
		}
		if !errors.Is(err, canceled) {
			t.Errorf("poll %d: errors.Is(err, canceled) = false for %v", i, err)
		}
		var lerr *Error
		if !errors.As(err, &lerr) || lerr.Value.Str() != "context canceled" {
			t.Errorf("poll %d: error object = %v, want the bare message", i, err)
		}
	}
}

// TestCheckInterruptErrfuncSuppression pins the suppression window: a
// persistent hook behind an armed errfunc handler — the handler's native
// return polls the gate again (precallC). Without interruptRaising the
// nested poll re-fires and the handler recursion bounds out to "error in
// error handling" (the CLI SIGINT bug's shape, 2026-12-19); with it the
// handler runs and its single result replaces the error value — the
// documented replacement semantics (applyErrfunc <- luaG_errormsg). The
// persistent hook stays installed: the next poll fires the same way.
func TestCheckInterruptErrfuncSuppression(t *testing.T) {
	L := NewState()
	L.SetInterrupt(func() error { return errors.New("boom") })

	handler := WrapFunction(&Function{
		Native: func(L *State) (int, error) {
			if err := L.Push(value.Str("handled")); err != nil {
				return 0, err
			}
			return 1, nil
		},
	})
	if err := L.Push(handler); err != nil {
		t.Fatalf("push handler: %v", err)
	}
	L.SetErrfunc(L.Top() - 1)

	for i := range 2 {
		err := L.CheckInterrupt()
		if err == nil {
			t.Fatalf("poll %d: persistent hook did not fire", i)
		}
		msg := err.Error()
		if strings.Contains(msg, "error in error handling") ||
			strings.Contains(msg, "C stack overflow") {
			t.Fatalf("poll %d: handler nesting bounded out: %v", i, msg)
		}
		var lerr *Error
		if !errors.As(err, &lerr) || lerr.Value.Str() != "handled" {
			t.Fatalf("poll %d: replacement lost: %v (%T)", i, msg, err)
		}
	}
}

// TestCheckInterruptSentinelWithErrfunc pins the sentinel's interaction
// with the handler channel: the one-shot reset happens BEFORE the raise —
// the handler dispatch's nested poll sees the cleared cell (the
// suppression flag is the second guard) — the replacement wins and the
// cell stays clear afterwards.
func TestCheckInterruptSentinelWithErrfunc(t *testing.T) {
	L := NewState()
	handler := WrapFunction(&Function{
		Native: func(L *State) (int, error) {
			if err := L.Push(value.Str("handled")); err != nil {
				return 0, err
			}
			return 1, nil
		},
	})
	if err := L.Push(handler); err != nil {
		t.Fatalf("push handler: %v", err)
	}
	L.SetErrfunc(L.Top() - 1)

	L.SetInterrupt(func() error { return InterruptedError{} })
	err := L.CheckInterrupt()
	if err == nil {
		t.Fatal("sentinel hook did not fire")
	}
	var lerr *Error
	if !errors.As(err, &lerr) || lerr.Value.Str() != "handled" {
		t.Fatalf("replacement lost: %v (%T)", err, err)
	}
	// The reset already happened at the fire: the cell stays clear (no
	// re-fire for a catching script).
	if err2 := L.CheckInterrupt(); err2 != nil {
		t.Errorf("poll after sentinel+handler: %v, want nil (one-shot)", err2)
	}
}
