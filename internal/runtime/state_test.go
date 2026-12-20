package runtime

import (
	"errors"
	"testing"

	"github.com/huism/golua54/internal/value"
)

// --- construction / base sentinel ------------------------------------------

func TestNewStateLayout(t *testing.T) {
	L := NewState()
	if got := len(L.stack); got != BasicStackSize {
		t.Errorf("initial stack size = %d, want %d", got, BasicStackSize)
	}
	if got := L.Top(); got != 1 {
		t.Errorf("initial top = %d, want 1 (past the base 'function' slot)", got)
	}
	if got := L.FrameCount(); got != 1 {
		t.Fatalf("initial frame count = %d, want 1 (base sentinel only)", got)
	}
	if L.Ci() != L.Frame(0) {
		t.Error("current frame must be the base sentinel at start")
	}
	base := L.Frame(0)
	if base.Func != 0 || base.Top != 1+MinStack {
		t.Errorf("base sentinel func/top = %d/%d, want 0/%d", base.Func, base.Top, 1+MinStack)
	}
	if !base.IsC() {
		t.Error("base sentinel must carry the CIST_C bit (official base_ci, lstate.c:194)")
	}
	if !L.Get(0).IsNil() {
		t.Error("base sentinel 'function' slot must hold nil")
	}
	if L.NCCalls() != 0 {
		t.Errorf("initial nCcalls = %d, want 0", L.NCCalls())
	}
	if L.ErrfuncSlot() != slotNone {
		t.Errorf("initial errfunc = %d, want slotNone", L.ErrfuncSlot())
	}
}

// --- stack basics ------------------------------------------------------------

func TestStackPushGetSet(t *testing.T) {
	L := NewState()
	vals := []value.Value{value.Int(1), value.Str("two"), value.Bool(true), value.Float(3.5)}
	if err := L.PushMany(vals); err != nil {
		t.Fatalf("PushMany: %v", err)
	}
	if got := L.Top(); got != 1+len(vals) {
		t.Errorf("top = %d, want %d", got, 1+len(vals))
	}
	for i, want := range vals {
		if got := L.Get(i + 1); !value.Equal(got, want) {
			t.Errorf("Get(%d) = %v, want %v", i+1, got, want)
		}
	}
	L.Set(2, value.Nil())
	if !L.Get(2).IsNil() {
		t.Error("Set did not take effect")
	}
}

func TestSetTopTruncateAndExtend(t *testing.T) {
	L := NewState()
	if err := L.PushMany([]value.Value{value.Int(1), value.Int(2), value.Int(3)}); err != nil {
		t.Fatal(err)
	}
	// Truncate: values above top are discarded, slots below keep content.
	if err := L.SetTop(2); err != nil {
		t.Fatalf("SetTop truncate: %v", err)
	}
	if got := L.Top(); got != 2 {
		t.Errorf("top after truncate = %d, want 2", got)
	}
	if !value.Equal(L.Get(1), value.Int(1)) {
		t.Error("truncation corrupted kept slot")
	}
	// Extend: new slots are nil.
	if err := L.SetTop(6); err != nil {
		t.Fatalf("SetTop extend: %v", err)
	}
	for i := 2; i < 6; i++ {
		if !L.Get(i).IsNil() {
			t.Errorf("extended slot %d = %v, want nil", i, L.Get(i))
		}
	}
	// Negative clamps to 0 (official lua_settop(n<0) → 0).
	if err := L.SetTop(-3); err != nil {
		t.Fatalf("SetTop negative: %v", err)
	}
	if got := L.Top(); got != 0 {
		t.Errorf("top after SetTop(-3) = %d, want 0", got)
	}
}

func TestStackGrowthDoubles(t *testing.T) {
	L := NewState()
	if len(L.stack) != BasicStackSize {
		t.Fatalf("precondition: stack = %d", len(L.stack))
	}
	// Fill the initial region, then force one growth.
	for i := 0; i < BasicStackSize-1; i++ { // slot 0 is the base func slot
		if err := L.Push(value.Int(int64(i))); err != nil {
			t.Fatalf("push %d: %v", i, err)
		}
	}
	if len(L.stack) != BasicStackSize {
		t.Fatalf("stack grew before needed: %d", len(L.stack))
	}
	if err := L.Push(value.Int(-1)); err != nil { // one past the end
		t.Fatalf("growth push: %v", err)
	}
	if want := 2 * BasicStackSize; len(L.stack) != want {
		t.Errorf("stack size after growth = %d, want %d (doubling)", len(L.stack), want)
	}
	// Content survives growth.
	for i := 0; i < BasicStackSize; i++ {
		want := int64(i - 1)
		if i == 0 {
			want = 0 // base func slot stays nil
			continue
		}
		if got := L.Get(i); got.Kind() != value.KindInt || got.Int() != want {
			t.Fatalf("slot %d = %v after growth, want %d", i, got, want)
		}
	}
}

func TestSetTopBeyondBudgetOverflows(t *testing.T) {
	L := NewState()
	err := L.SetTop(MaxStack + 1)
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("SetTop(MaxStack+1) err = %v, want *Error", err)
	}
	if got := e.Error(); got != "stack overflow" {
		t.Errorf("overflow message = %q, want %q", got, "stack overflow")
	}
	if len(L.stack) != ErrorStackSize {
		t.Errorf("stack resized to %d, want ErrorStackSize %d", len(L.stack), ErrorStackSize)
	}
}

// TestSetTopUnfilledRaw pins the raw top-set semantics (official
// 'L->top.p = n' assignments, e.g. OP_RETURN's 'L->top.p = ra + n',
// lvm.c:1741): extension does NOT nil-fill — slots the frame region left
// behind keep their contents (the official never initializes them; the VM's
// RETURN results live above top and must survive). Truncation, the negative
// clamp, and the bound-checked overflow match SetTop (state.go SetTop).
func TestSetTopUnfilledRaw(t *testing.T) {
	L := NewState()
	if err := L.PushMany([]value.Value{value.Int(1), value.Int(2)}); err != nil {
		t.Fatal(err)
	} // top=3, slots 1-2 hold 1,2
	// A stale value above top (reused-stack-region content).
	L.Set(4, value.Int(9))
	if err := L.SetTopUnfilled(5); err != nil {
		t.Fatalf("SetTopUnfilled extend: %v", err)
	}
	if got := L.Top(); got != 5 {
		t.Errorf("top = %d, want 5", got)
	}
	if !value.Equal(L.Get(4), value.Int(9)) {
		t.Errorf("slot 4 = %v, want the stale int 9 (SetTop would have nil-filled it)", L.Get(4))
	}
	if !value.Equal(L.Get(1), value.Int(1)) || !value.Equal(L.Get(2), value.Int(2)) {
		t.Error("extension corrupted kept slots")
	}
	// Truncation keeps contents below top.
	if err := L.SetTopUnfilled(2); err != nil {
		t.Fatalf("SetTopUnfilled truncate: %v", err)
	}
	if got := L.Top(); got != 2 {
		t.Errorf("top after truncate = %d, want 2", got)
	}
	if !value.Equal(L.Get(1), value.Int(1)) {
		t.Error("truncation corrupted kept slot")
	}
	// Negative clamps to 0, like SetTop.
	if err := L.SetTopUnfilled(-3); err != nil {
		t.Fatalf("SetTopUnfilled negative: %v", err)
	}
	if got := L.Top(); got != 0 {
		t.Errorf("top after SetTopUnfilled(-3) = %d, want 0", got)
	}
	// Beyond the budget: bound-checked like SetTop ("stack overflow").
	if err := L.SetTopUnfilled(MaxStack + 1); err == nil {
		t.Error("SetTopUnfilled(MaxStack+1) = nil, want overflow error")
	}
}

// TestStackOverflowBudget walks the stack to LUAI_MAXSTACK and verifies the
// official overflow sequence (ldo.c:268-300): "stack overflow" once the
// usable cap is exceeded, the stack resized to ERRORSTACKSIZE so the error
// message can still be built, and further growth raising "error in error
// handling". Allocation is ~32MB; the official build does the same.
func TestStackOverflowBudget(t *testing.T) {
	if testing.Short() {
		t.Skip("short: skips the 1M-slot budget walk")
	}
	L := NewState()
	// Fill to exactly MaxStack slots.
	for i := 1; i < MaxStack; i++ {
		if err := L.Push(value.Int(int64(i))); err != nil {
			t.Fatalf("push %d: %v", i, err)
		}
	}
	if got := L.Top(); got != MaxStack {
		t.Fatalf("top = %d, want %d", got, MaxStack)
	}
	// One past the cap: "stack overflow", stack moves to ErrorStackSize.
	err := L.Push(value.Int(-1))
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("overflow push err = %v, want *Error", err)
	}
	if got := e.Error(); got != "stack overflow" {
		t.Errorf("message = %q, want %q", got, "stack overflow")
	}
	if len(L.stack) != ErrorStackSize {
		t.Errorf("stack size = %d, want ErrorStackSize %d", len(L.stack), ErrorStackSize)
	}
	// The error margin accepts pushes (that is ERRORSTACKSIZE's purpose:
	// the official keeps building error messages there), but any further
	// growth while size > MaxStack is "error in error handling".
	for i := 0; i < ErrorStackSize-MaxStack; i++ {
		if err := L.Push(value.Int(0)); err != nil {
			t.Fatalf("margin push %d: %v", i, err)
		}
	}
	err = L.Push(value.Int(0))
	if !errors.As(err, &e) {
		t.Fatalf("growth-while-handling err = %v, want *Error", err)
	}
	if got := e.Error(); got != "error in error handling" {
		t.Errorf("message = %q, want %q", got, "error in error handling")
	}

	// Budget exhaustion at the cap: every growth path now reports
	// "error in error handling" (the official would have longjmp'd out of
	// the overflow already; golua54 keeps the explicit channel).
	if err := L.Pcall(func() error { return L.PushMany([]value.Value{value.Int(0)}) }); !errors.As(err, &e) {
		t.Fatalf("PushMany at cap err = %v, want *Error", err)
	} else if got := e.Error(); got != "error in error handling" {
		t.Errorf("PushMany message = %q", got)
	}
}

// TestCallAtStackBudgetCap verifies precallC's MinStack reservation fails
// cleanly at the stack budget cap: "error in error handling", boundary
// restored.
func TestCallAtStackBudgetCap(t *testing.T) {
	if testing.Short() {
		t.Skip("short: skips the 1M-slot budget walk")
	}
	L := NewState()
	// Place the callee first, then fill the stack to ErrorStackSize. The
	// transition push at MaxStack raises "stack overflow" and resizes to
	// ErrorStackSize (ldo.c:289-294); pushes after it use the margin.
	callee := pushNative(L, func(L *State) (int, error) { return 0, nil })
	for L.Top() < ErrorStackSize {
		if err := L.Push(value.Int(0)); err != nil {
			var e *Error
			if !errors.As(err, &e) || e.Error() != "stack overflow" {
				t.Fatalf("fill: %v", err)
			}
		}
	}
	var e *Error
	err := L.Pcall(func() error { return L.Call(callee, 0) })
	if !errors.As(err, &e) {
		t.Fatalf("Call at cap err = %v, want *Error", err)
	}
	if got := e.Error(); got != "error in error handling" {
		t.Errorf("message = %q, want %q", got, "error in error handling")
	}
	if got := L.NCCalls(); got != 0 {
		t.Errorf("nCcalls = %d, want 0", got)
	}
	if got := L.FrameCount(); got != 1 {
		t.Errorf("frames = %d, want 1", got)
	}
}

// TestApplyErrfuncPushAtCap verifies applyErrfunc's bound-checked pushes at
// the stack budget cap (the official assumes EXTRA_STACK there without a
// check; golua54 returns the growth error explicitly).
func TestApplyErrfuncPushAtCap(t *testing.T) {
	if testing.Short() {
		t.Skip("short: skips the 1M-slot budget walk")
	}
	L := NewState()
	handler := pushNative(L, func(L *State) (int, error) { return 0, nil })
	// Fill so exactly one slot is free: the handler push succeeds, the
	// error-object push fails. (The transition push at MaxStack raises
	// "stack overflow" and resizes to ErrorStackSize; see the note in
	// TestCallAtStackBudgetCap.) errfunc is set only after the fill: with
	// it set, the transition error would pass through the handler and
	// surface as the handler's result (faithful to luaG_errormsg, but it
	// would mask the overflow message this test needs to tolerate).
	for L.Top() < ErrorStackSize-1 {
		if err := L.Push(value.Int(0)); err != nil {
			var e *Error
			if !errors.As(err, &e) || e.Error() != "stack overflow" {
				t.Fatalf("fill: %v", err)
			}
		}
	}
	L.SetErrfunc(handler)
	var e *Error
	err := L.Pcall(func() error { return L.Raise(value.Str("orig")) })
	if !errors.As(err, &e) {
		t.Fatalf("Raise at cap err = %v, want *Error", err)
	}
	if got := e.Error(); got != "error in error handling" {
		t.Errorf("message = %q, want %q", got, "error in error handling")
	}
}

// --- frame chain ---------------------------------------------------------------

func TestFrameChainPushPop(t *testing.T) {
	L := NewState()
	base := L.Ci()
	f1 := &CallInfo{Func: 0, Top: 10}
	L.PushFrame(f1)
	if L.Ci() != f1 || f1.Prev != 0 {
		t.Errorf("frame 1: ci=%v prev=%d, want f1/0", L.Ci(), f1.Prev)
	}
	f2 := &CallInfo{Func: 5, Top: 20}
	L.PushFrame(f2)
	if L.Ci() != f2 || f2.Prev != 1 {
		t.Errorf("frame 2: ci=%v prev=%d, want f2/1", L.Ci(), f2.Prev)
	}
	if got := L.FrameCount(); got != 3 {
		t.Errorf("frame count = %d, want 3", got)
	}
	// Pop back to f1: the chain truncates, current returns to f1.
	L.PopFrameTo(f2.Prev)
	if L.Ci() != f1 {
		t.Error("after pop, current frame must be f1")
	}
	if got := L.FrameCount(); got != 2 {
		t.Errorf("frame count after pop = %d, want 2", got)
	}
	// Pop to base.
	L.PopFrameTo(base.Prev)
	if L.Ci() != base || L.FrameCount() != 1 {
		t.Errorf("after pop-to-base: ci=%v count=%d, want base/1", L.Ci(), L.FrameCount())
	}
	// Re-appending reuses the chain (official CI reuse): f1 is back.
	L.PushFrame(&CallInfo{Func: 1, Top: 3})
	if L.Ci().Func != 1 {
		t.Error("reused frame not current")
	}
}

func TestArgsView(t *testing.T) {
	L := NewState()
	// Simulate a frame whose func slot is 0 with two arguments above it.
	if err := L.PushMany([]value.Value{value.Int(10), value.Int(20)}); err != nil {
		t.Fatal(err)
	}
	L.PushFrame(&CallInfo{Func: 0, Top: L.Top() + MinStack})
	args := L.Args()
	if len(args) != 2 {
		t.Fatalf("Args len = %d, want 2", len(args))
	}
	if !value.Equal(args[0], value.Int(10)) || !value.Equal(args[1], value.Int(20)) {
		t.Errorf("Args = %v, want [10 20]", args)
	}
}

func TestPushManyGrowsAsNeeded(t *testing.T) {
	// A batch larger than the free region grows the stack (one check for
	// the whole batch) and keeps order.
	L := NewState()
	n := BasicStackSize + 10
	big := make([]value.Value, n)
	for i := range big {
		big[i] = value.Int(int64(i))
	}
	if err := L.PushMany(big); err != nil {
		t.Fatalf("PushMany: %v", err)
	}
	if got := L.Top(); got != 1+n {
		t.Errorf("top = %d, want %d", got, 1+n)
	}
	if len(L.stack) < 1+n {
		t.Errorf("stack size %d too small for top %d", len(L.stack), 1+n)
	}
	for i := 0; i < n; i++ {
		if got := L.Get(1 + i); got.Int() != int64(i) {
			t.Fatalf("slot %d = %v, want %d", 1+i, got, i)
		}
	}
}

func TestReallocStackShrinkPreservesPrefix(t *testing.T) {
	// golua54 never shrinks the stack at protection boundaries (documented
	// deviation from luaD_shrinkstack), but the realloc primitive supports
	// shrinking for later phases: the prefix must survive.
	L := NewState()
	if err := L.PushMany([]value.Value{value.Int(7), value.Int(8), value.Int(9)}); err != nil {
		t.Fatal(err)
	}
	if err := L.SetTop(BasicStackSize); err != nil { // force a growth first
		t.Fatal(err)
	}
	L.reallocStack(10)
	if got := len(L.stack); got != 10 {
		t.Errorf("stack size after shrink = %d, want 10", got)
	}
	if !value.Equal(L.Get(1), value.Int(7)) || !value.Equal(L.Get(2), value.Int(8)) {
		t.Error("shrink corrupted the kept prefix")
	}
}

func TestErrfuncAccessors(t *testing.T) {
	L := NewState()
	if err := L.Push(value.Int(1)); err != nil {
		t.Fatal(err)
	}
	idx := L.Top() - 1
	L.SetErrfunc(idx)
	if got := L.ErrfuncSlot(); got != idx {
		t.Errorf("ErrfuncSlot = %d, want %d", got, idx)
	}
	L.SetErrfunc(slotNone)
	if got := L.ErrfuncSlot(); got != slotNone {
		t.Errorf("ErrfuncSlot after clear = %d, want slotNone", got)
	}
}

// --- official index caliber (index2stack, lapi.c:93-107) ----------------------

// TestStackIndexCaliber pins the official index2stack caliber against the
// Lua 5.4.9 reference build (probe 2026-12-18):
//
//   - positive idx i addresses slot func+i, func being the frame's function
//     slot (o = ci->func.p + idx, lapi.c:95-98). At base level the function
//     slot is the nil 'function' placeholder stack_init lays down
//     (lstate.c:183-204: ci->func.p = top; top++), so index 1 is the FIRST
//     PUSHED VALUE; inside a C frame index 1 is the FIRST ARGUMENT
//     (func+1) — the same caliber stackArg uses.
//   - negative idx counts from the top: top+idx (lapi.c:104-106).
//
// Probe outcomes, verbatim: base [1,2,3] -> insert(1) gives get(1..3) =
// 3,1,2; remove(2) gives gettop 2 and get(1..2) = 3,2. Inside f(10,20)
// with 99 pushed: get(1)=10 get(2)=20 get(-1)=20 get(-2)=10; rotate(1,1)
// gives 99,10,20; insert(1) gives 20,99,10; remove(2) gives gettop 2 and
// get(1..2) = 20,10. Base rotate(-2,1) on [1,2,3] gives 1,3,2.
//
// golua54's index2stack once carried Func+i-1 — off by one against the
// official on the positive arm at both levels. It stayed latent in-tree
// because every existing caller (the debug library's re-orderings,
// STD-009) passes negative indices only.
func TestStackIndexCaliber(t *testing.T) {
	pushAll := func(t *testing.T, L *State, vs ...int64) {
		t.Helper()
		for _, v := range vs {
			if err := L.Push(value.Int(v)); err != nil {
				t.Fatal(err)
			}
		}
	}
	wantSlots := func(t *testing.T, L *State, base int, want ...int64) {
		t.Helper()
		for i, w := range want {
			if got := L.Get(base + i).Int(); got != w {
				t.Errorf("index %d = %d, want %d", i+1, got, w)
			}
		}
	}

	t.Run("base: index 1 is the first pushed value", func(t *testing.T) {
		L := NewState()
		pushAll(t, L, 1, 2, 3)
		if got := L.GetTop(); got != 3 {
			t.Fatalf("gettop = %d, want 3", got)
		}
		// Official lua_insert(L, 1): the top element moves to index 1.
		L.Insert(1)
		wantSlots(t, L, 1, 3, 1, 2)
		// Official lua_remove(L, 2): drops the element at index 2.
		L.Remove(2)
		if got := L.GetTop(); got != 2 {
			t.Errorf("after remove(2): gettop = %d, want 2", got)
		}
		wantSlots(t, L, 1, 3, 2)
	})

	t.Run("C frame: index 1 is the first argument", func(t *testing.T) {
		L := NewState()
		funcIdx := pushNative(L, func(L *State) (int, error) { return 0, nil })
		pushAll(t, L, 10, 20, 99)
		L.PushFrame(&CallInfo{Func: funcIdx, Top: L.Top() + MinStack, Status: CistC})
		// The probe entered f(10,20) and pushed 99 inside the frame; the
		// geometry is identical with the arguments pre-placed.
		wantSlots(t, L, funcIdx+1, 10, 20, 99)
		// Official lua_rotate(L, 1, 1): the top element moves to index 1.
		L.Rotate(1, 1)
		wantSlots(t, L, funcIdx+1, 99, 10, 20)
		// Official lua_insert(L, 1) on [99,10,20].
		L.Insert(1)
		wantSlots(t, L, funcIdx+1, 20, 99, 10)
		// Official lua_remove(L, 2) on [20,99,10].
		L.Remove(2)
		if got := L.GetTop(); got != 2 {
			t.Errorf("after remove(2): gettop = %d, want 2", got)
		}
		wantSlots(t, L, funcIdx+1, 20, 10)
	})

	t.Run("negative counts from the top", func(t *testing.T) {
		L := NewState()
		pushAll(t, L, 1, 2, 3)
		// Official lua_rotate(L, -2, 1): the segment [2,3] rotates.
		L.Rotate(-2, 1)
		wantSlots(t, L, 1, 1, 3, 2)
	})
}
