package runtime

import (
	"errors"
	"testing"

	"github.com/huism/golua54/internal/gc"
	"github.com/huism/golua54/internal/value"
)

// Stack-shrink regressions (CONF-001/B2, resolving the former KI-017
// deviation): the official restores the stack size after an overflow error
// at the protection boundaries (luaD_shrinkstack, ldo.c:989/710) and at
// the GC atomic phase (lgc.c:648), so a repeated deep recursion overflows
// again instead of tripping growStack's already-handling arm ("error in
// error handling"). The official gate is errors.lua:504-506 ("repeated
// stack overflows (to check stack recovery)"); TestBoundaryOverflowRecovers
// below pins it at unit level.

// --- stackInUse (ldo.c:302-314) ---------------------------------------------

func TestStackInUseMirrorsOfficial(t *testing.T) {
	L := NewState()
	// Fresh geometry: top = 1, base sentinel Top = 1+MinStack (the
	// stack_init mirror, state.go NewState) — the official's one-based
	// count (lim - L->stack.p + 1) over max(top, live frames' tops).
	if got := L.stackInUse(); got != 2+MinStack {
		t.Errorf("stackInUse = %d, want %d (sentinel Top + 1)", got, 2+MinStack)
	}
	// The walk covers the ci->previous chain from L.ci down: a frame ABOVE
	// L.ci (an unwound region the boundary restore has not truncated yet)
	// is dead and never counted.
	L.frames = append(L.frames, &CallInfo{Func: 1, Top: 500})
	if got := L.stackInUse(); got != 2+MinStack {
		t.Errorf("dead frame counted: stackInUse = %d, want %d", got, 2+MinStack)
	}
	// A LIVE frame's top counts once it is at or below L.ci.
	L.ci = 1
	if got := L.stackInUse(); got != 501 {
		t.Errorf("live frame top ignored: stackInUse = %d, want 501", got)
	}
	// The LUA_MINSTACK floor (ldo.c:311-312).
	L.ci = 0
	L.top = 0
	L.frames[0].Top = 0
	if got := L.stackInUse(); got != MinStack {
		t.Errorf("stackInUse = %d, want the MinStack floor %d", got, MinStack)
	}
}

// --- shrinkStack rules (ldo.c:324-341) --------------------------------------

func TestShrinkStackRules(t *testing.T) {
	// The rules are ratios of the thread's cap, so a scaled cap exercises
	// every arm without 1M-slot allocations; the real-scale walk is
	// TestBoundaryOverflowRecovers below. Integer division mirrors the
	// official (LUAI_MAXSTACK / 3 and / 2 on int).
	cases := []struct {
		name     string
		maxStack int
		top      int
		frameTop int // live base sentinel Top
		deadTop  int // frame above L.ci: never counted (0 = none)
		stackLen int
		wantLen  int
	}{
		// inuse = max(10,10)+1 = 11, floored to MinStack = 20 <= cap/3
		// (33): maxSize = inuse*3 = 60; len 200 > 60 and inuse <= cap/2
		// -> nsize = inuse*2 = 40.
		{"small inuse (MinStack floor), oversized stack", 100, 10, 10, 0, 200, 40},
		// len == maxSize: the shrink needs len STRICTLY greater (ldo.c:333).
		{"len at maxSize: no shrink", 100, 10, 10, 0, 60, 60},
		// inuse = 41 > cap/3: maxSize = cap = 100; len 150 > 100, inuse <=
		// cap/2 -> nsize = 82.
		{"inuse past cap/3: cap-bounded max", 100, 40, 40, 0, 150, 82},
		// inuse = 61 > cap/2: nsize = cap = 100.
		{"inuse past cap/2: nsize = cap", 100, 60, 60, 0, 120, 100},
		// inuse > cap (overflow scale): "currently handling a stack
		// overflow" -> the stack is left alone (ldo.c:333).
		{"inuse past cap: overflow scale keeps stack", 100, 150, 150, 0, 200, 200},
		// The dead frame above L.ci never feeds inuse (same floored
		// geometry as the first case).
		{"dead frame above ci not counted", 100, 10, 10, 5000, 200, 40},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			L := NewState()
			L.maxStack = c.maxStack
			L.top = c.top
			L.frames[0].Top = c.frameTop
			if c.deadTop > 0 {
				L.frames = append(L.frames, &CallInfo{Func: 1, Top: c.deadTop})
				// L.ci stays 0: the dead frame sits above the walk bound.
			}
			L.reallocStack(c.stackLen)
			L.shrinkStack()
			if got := len(L.stack); got != c.wantLen {
				t.Errorf("stack size = %d, want %d", got, c.wantLen)
			}
			// The shrink never cuts below the live geometry.
			if L.top > len(L.stack) {
				t.Errorf("top %d above the shrunk stack %d", L.top, len(L.stack))
			}
		})
	}
}

// --- boundary recovery, real scale (errors.lua:504-506 gate) -----------------

func TestBoundaryOverflowRecovers(t *testing.T) {
	if testing.Short() {
		t.Skip("short: skips the 1M-slot budget walk")
	}
	L := NewState()
	overflow := func() error {
		for i := 0; ; i++ {
			if err := L.Push(value.Int(int64(i))); err != nil {
				return err
			}
		}
	}
	// The post-boundary geometry is fixed: top restored to the entry top
	// (1), base sentinel Top = 1+MinStack -> inuse = 2+MinStack <= cap/2
	// -> nsize = 2*inuse (ldo.c:336).
	wantLen := 2 * (2 + MinStack)
	// First overflow: the official message, and the boundary shrinks the
	// ErrorStackSize stack back down (luaD_shrinkstack, ldo.c:990).
	err := L.Pcall(overflow)
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("first overflow err = %v, want *Error", err)
	}
	if got := e.Error(); got != "stack overflow" {
		t.Errorf("first overflow message = %q, want %q", got, "stack overflow")
	}
	if got := len(L.stack); got != wantLen {
		t.Errorf("stack after first boundary = %d, want %d (inuse*2)", got, wantLen)
	}
	// Second overflow recovers the same way — WITHOUT the boundary shrink
	// the ErrorStackSize stack would still be > cap and growStack's
	// already-handling arm would answer "error in error handling" instead
	// (the pre-KI-017-resolution failure this test pins).
	err = L.Pcall(overflow)
	if !errors.As(err, &e) {
		t.Fatalf("second overflow err = %v, want *Error", err)
	}
	if got := e.Error(); got != "stack overflow" {
		t.Errorf("second overflow message = %q, want %q (stack recovery)", got, "stack overflow")
	}
	if got := len(L.stack); got != wantLen {
		t.Errorf("stack after second boundary = %d, want %d", got, wantLen)
	}
}

// --- GC site (lgc.c:648) ------------------------------------------------------

func TestGcSiteShrink(t *testing.T) {
	// traverseThread's atomic-phase arm shrinks an oversized stack like the
	// official ("do not change stack in emergency cycle", lgc.c:647-648):
	// fresh geometry inuse = 2+MinStack = 22 -> maxSize = 66 -> a 1000-slot
	// stack shrinks to 44.
	L := NewState()
	g := L.gc
	L.reallocStack(1000)
	g.GcState = gc.GCSatomic
	L.traverseThread(L)
	if got := len(L.stack); got != 2*(2+MinStack) {
		t.Errorf("stack after atomic traverseThread = %d, want %d", got, 2*(2+MinStack))
	}
	// The emergency cycle leaves the stack alone.
	L.reallocStack(1000)
	g.GcEmergency = true
	L.traverseThread(L)
	if got := len(L.stack); got != 1000 {
		t.Errorf("emergency traverseThread changed the stack: %d, want 1000", got)
	}
}

// --- finishpcallk arms (ldo.c:705-712) -----------------------------------------

func TestFinishpcallkShrinkArms(t *testing.T) {
	// The official shrink sits in the ERROR arm only (ldo.c:710): a yield
	// interruption (RecvErr == nil, ldo.c:703-704) keeps the stack.
	// Error arm: the hand-built frame's top (2+MinStack) makes inuse
	// 3+MinStack = 23 -> maxSize = 69 -> a 1000-slot stack shrinks to 46.
	L := NewThread(NewState())
	L.Push(value.Nil()) // slot 1 (FuncIdx target)
	L.reallocStack(1000)
	ci := &CallInfo{
		Func: 1, Top: 2 + MinStack, Prev: 0,
		Status: CistC | CistYpcall, FuncIdx: 1, OldErrfunc: SlotNone,
		RecvErr: &Error{Value: value.Str("boom")},
	}
	L.PushFrame(ci)
	if _, err := L.finishpcallk(ci); err != nil {
		t.Fatalf("finishpcallk err = %v, want nil", err)
	}
	if got := len(L.stack); got != 2*(3+MinStack) {
		t.Errorf("error-arm stack = %d, want %d (inuse*2)", got, 2*(3+MinStack))
	}
	// Yield arm: no stack change.
	L2 := NewThread(NewState())
	L2.Push(value.Nil())
	L2.reallocStack(1000)
	ci2 := &CallInfo{
		Func: 1, Top: 2 + MinStack, Prev: 0,
		Status: CistC | CistYpcall, FuncIdx: 1, OldErrfunc: SlotNone,
	}
	L2.PushFrame(ci2)
	if _, err := L2.finishpcallk(ci2); err != nil {
		t.Fatalf("finishpcallk yield err = %v, want nil", err)
	}
	if got := len(L2.stack); got != 1000 {
		t.Errorf("yield-arm stack = %d, want 1000 (the yield arm does not shrink)", got)
	}
}
