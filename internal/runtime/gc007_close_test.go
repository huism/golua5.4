package runtime

// GC-007 — state close (CloseState / freeAllObjects) unit tests.
//
// Golden discipline (CLAUDE.md §6): every expectation below traces to the
// official 5.4.9 C probe battery captured FIRST (/tmp/gc007/GOLDENS.txt,
// c01-c05, official liblua.a) — lua_close runs every pending finalizer even
// for objects never collected during normal GC (c01), in REVERSE registration
// order (c02), and a close with no finalizers is clean (c04). The engine
// mechanics are pinned here at the Go level because lua_close is NOT
// script-observable in the official either (no Lua function closes the state —
// the official suite exercises it only through the C API), exactly as GC-001's
// g01-g03 goldens were pinned at the Go level.
//
// The robust invariant across every test: freeAllObjects frees EVERY chained
// object but the main thread (deletelist(allgc, mainthread)), so the ledger
// returns to the main thread's own footprint and the allgc chain holds only the
// main thread — the golua54 mirror of the official gettotalbytes(g) ==
// sizeof(LG) assert (lgc.c / close_state). Since STD-006 the registry and
// global tables are ordinary allgc objects too, so close frees them with
// everything else; the surviving footprint is the main thread ALONE.

import (
	"testing"

	"github.com/huism/golua54/internal/gc"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// gc007Baseline returns the main thread's linked footprint — the ledger value
// freeAllObjects targets (it frees every chained object but the main thread,
// so the post-close ledger is exactly the main thread's own size; the ledger
// Total() is the sum of every linked object's Size, gc.go). It is deliberately
// NOT the NewState ledger total: since STD-006 NewState also chains the
// registry + global tables, but those are freed at close like any other object,
// so the post-close baseline is the main thread's size (the gettotalbytes ==
// sizeof(LG) mirror), not NewState's full accounting.
func gc007Baseline(L *State) int64 { return int64(L.mainthread.threadObj.GC.Size) }

// gc007AssertCleanTeardown pins the two end-state invariants every CloseState
// must reach: the ledger is back to baseline and the allgc chain holds ONLY the
// main thread (AllGC == the main thread's header, whose Next is nil).
func gc007AssertCleanTeardown(t *testing.T, L *State, base int64, label string) {
	t.Helper()
	g := L.GCGroup()
	if got := g.Ledger.Total(); got != base {
		t.Errorf("%s: ledger total = %d, want baseline %d (freeAllObjects must free every object but the main thread)", label, got, base)
	}
	mainHdr := &L.mainthread.threadObj.GC
	if g.AllGC != mainHdr {
		t.Errorf("%s: allgc head = %p, want the main-thread header %p (chain not reduced to the main thread)", label, g.AllGC, mainHdr)
	}
	if mainHdr.Next != nil {
		t.Error(label + ": main thread still has a successor (chain not clean)")
	}
	if !mainHdr.IsLinked() {
		t.Error(label + ": main thread unlinked (it must survive the teardown)")
	}
}

// --- c01: the finalizer fires at close -------------------------------------------------

func TestCloseStateRunsPendingFinalizer(t *testing.T) {
	L := NewState()
	base := gc007Baseline(L)
	count := 0
	// Register a finalizer on an UNROOTED table (gc006Finalizable leaves it
	// unrooted). No collection runs before Close — the object was never
	// collected during normal GC, yet close must still finalize it (c01: the
	// official callallpendingfinalizers runs EVERY pending finalizer).
	gc006Finalizable(t, L, gc006Counter(&count, nil, nil))

	L.CloseState()

	if count != 1 {
		t.Errorf("__gc fired %d times at close, want 1 (c01 golden: the finalizer fires even though the object was never collected)", count)
	}
	gc007AssertCleanTeardown(t, L, base, "c01")
}

// --- c02: finalization order at close = REVERSE of registration -------------------------

func TestCloseStateFinalizerOrderReverse(t *testing.T) {
	L := NewState()
	base := gc007Baseline(L)
	var log []string
	// Register a, b, c in that order. CheckFinalizer HEAD-inserts each, so
	// finobj = c -> b -> a; separateToBeFnz(true) tail-appends walking finobj
	// head-first, giving tobefnz = c -> b -> a; callallpendingfinalizers pops
	// the head, so the run order is c, b, a — the REVERSE of registration
	// (c02 golden: "c\nb\na").
	gc006Finalizable(t, L, gc006Logger(&log, "a"))
	gc006Finalizable(t, L, gc006Logger(&log, "b"))
	gc006Finalizable(t, L, gc006Logger(&log, "c"))

	L.CloseState()

	want := []string{"c", "b", "a"}
	if len(log) != len(want) {
		t.Fatalf("close ran %d finalizers, want %d (log=%v)", len(log), len(want), log)
	}
	for i := range want {
		if log[i] != want[i] {
			t.Errorf("finalizer order = %v, want %v (c02 golden: reverse of registration)", log, want)
			break
		}
	}
	gc007AssertCleanTeardown(t, L, base, "c02")
}

// --- c05: resurrection at close runs the finalizer once ---------------------------------

func TestCloseStateResurrectionRunsOnce(t *testing.T) {
	L := NewState()
	base := gc007Baseline(L)
	count := 0
	holder := table.New()
	L.JoinTable(holder)
	// __gc stores its argument (the resurrection shape, f04): the object is
	// marked by markbeingfnz and survives, but at CLOSE the teardown frees it
	// regardless — close runs the finalizer ONCE and does not re-finalize.
	gc006Finalizable(t, L, gc006Counter(&count, holder, nil))

	L.CloseState()

	if count != 1 {
		t.Errorf("__gc fired %d times at close, want 1 (c05: resurrection runs once, no re-finalization at teardown)", count)
	}
	gc007AssertCleanTeardown(t, L, base, "c05")
}

// --- f17 carried to close: an error in one finalizer does not stop the others ------------

func TestCloseStateErrorInFinalizerContinues(t *testing.T) {
	L := NewState()
	base := gc007Baseline(L)
	var msgs []string
	gc006WarnCollector(L, &msgs)
	count := 0
	// Three finalizers; the middle one errors. GCTM runs each under its own
	// protection boundary, so the error warns ("error in __gc") and the other
	// two still run (the f17 error-isolation, carried to the close path).
	gc006Finalizable(t, L, gc006Counter(&count, nil, nil))
	gc006Finalizable(t, L, gc006Counter(&count, nil, func() error { return &Error{Value: value.Str("mid")} }))
	gc006Finalizable(t, L, gc006Counter(&count, nil, nil))

	L.CloseState()

	if count != 2 {
		t.Errorf("__gc ran %d times at close, want 2 (the erroring middle finalizer must not stop the other two — f17 isolation carried to close)", count)
	}
	// The warning channel saw the five-part "error in __gc (mid)" emission.
	if len(msgs) == 0 {
		t.Error("no warning emitted for the erroring finalizer at close")
	}
	gc007AssertCleanTeardown(t, L, base, "f17-close")
}

// --- the ledger / chain teardown frees everything but the main thread ---------------------

func TestCloseStateFreesReachableAndUnreachable(t *testing.T) {
	L := NewState()
	base := gc007Baseline(L)
	// A REACHABLE table (rooted on the main stack) AND an UNREACHABLE one.
	// Unlike Collect (which frees only unreachable objects), freeAllObjects
	// frees EVERY object but the main thread — reachability is irrelevant at
	// teardown (the official deletelist walks allgc without marking).
	reach := table.New()
	L.JoinTable(reach)
	rv := reach.Wrap() // chained + accounted
	if err := L.Push(rv); err != nil {
		t.Fatalf("push reachable: %v", err)
	}
	unreach := table.New()
	L.JoinTable(unreach)
	uv := unreach.Wrap() // chained + accounted, unrooted

	L.CloseState()

	if rv.Object().GC.IsLinked() {
		t.Error("reachable table not freed at close (freeAllObjects frees regardless of reachability)")
	}
	if uv.Object().GC.IsLinked() {
		t.Error("unreachable table not freed at close")
	}
	gc007AssertCleanTeardown(t, L, base, "reachable+unreachable")
}

// --- GCSTPCLS is set for the close (no new finalizers can register) ----------------------

func TestCloseStateSetsGCSTPCLS(t *testing.T) {
	L := NewState()
	gc006Finalizable(t, L, gc006Counter(new(int), nil, nil))
	L.CloseState()
	// g->gcstp = GCSTPCLS (lgc.c:1517) "no extra finalizers after here": the
	// bit survives the teardown (GCTM restores oldStp = GCSTPCLS after each
	// call), so the CheckFinalizer gate stays closed.
	if L.GCGroup().GcStp&gc.GcStpCls == 0 {
		t.Errorf("GcStp = %d after close, want the GCSTPCLS bit (%d) set", L.GCGroup().GcStp, gc.GcStpCls)
	}
}

// --- COR-007 regression: a suspended coroutine's objects survive GC, freed at close --------

func TestCloseStateFreesSuspendedCoroutine(t *testing.T) {
	L := NewState()
	base := gc007Baseline(L)
	// COR-007 遗留「挂起协程持有对象 GC 存活（验证项 5）」: a coroutine holding
	// a value, rooted on the main stack, SURVIVES collection (traversethread
	// roots the coroutine stack). At close the whole group is torn down — the
	// coroutine and its held value are freed with everything else.
	co := NewThread(L)
	held := value.Str("held-value")
	if err := co.Push(held); err != nil {
		t.Fatalf("co.Push: %v", err)
	}
	if err := L.Push(NewThreadValue(co)); err != nil { // main roots the coroutine
		t.Fatalf("push thread: %v", err)
	}
	L.Collect() // verification item 5: the coroutine + held value survive
	if !co.threadObj.GC.IsLinked() {
		t.Fatal("reachable coroutine swept before close (must survive via the main stack root)")
	}
	if !held.Object().GC.IsLinked() {
		t.Fatal("held value swept before close (must survive via coroutine stack traversal)")
	}

	L.CloseState() // teardown: the coroutine goes with everything else

	if co.threadObj.GC.IsLinked() {
		t.Error("suspended coroutine not freed at close")
	}
	if held.Object().GC.IsLinked() {
		t.Error("coroutine-held value not freed at close")
	}
	gc007AssertCleanTeardown(t, L, base, "suspended-coroutine")
}

// --- CloseState on a coroutine redirects to the main thread (lua_close:426) ----------------

func TestCloseStateOnCoroutineRedirectsToMain(t *testing.T) {
	L := NewState()
	base := gc007Baseline(L)
	co := NewThread(L)
	if err := L.Push(NewThreadValue(co)); err != nil {
		t.Fatalf("push thread: %v", err)
	}
	// Close through the COROUTINE handle: lua_close redirects L =
	// G(L)->mainthread, so the whole group (main + coroutine) is torn down.
	co.CloseState()
	if co.mainthread != L {
		t.Fatal("test precondition: coroutine must share the main thread")
	}
	if co.threadObj.GC.IsLinked() {
		t.Error("coroutine not freed when closed through its own handle")
	}
	gc007AssertCleanTeardown(t, L, base, "redirect")
}

// --- the unwind resets ci / errfunc / top (close_state) -----------------------------------

func TestCloseStateUnwindsStack(t *testing.T) {
	L := NewState()
	// Put the state in a non-base condition: an extra frame, an error function,
	// and a raised top. closeState must unwind ci to the base sentinel, clear
	// errfunc, and empty the stack (top = 1) before freeing.
	L.frames = append(L.frames, &CallInfo{Func: 0, Top: 1 + MinStack, Status: CistC})
	L.ci = 1
	L.SetErrfunc(0)
	if err := L.Push(value.Int(42)); err != nil {
		t.Fatalf("push: %v", err)
	}
	if L.Top() < 2 || L.ci != 1 {
		t.Fatal("test precondition: state not in a non-base condition")
	}

	L.CloseState()

	if L.ci != 0 {
		t.Errorf("ci = %d after close, want 0 (L->ci = &L->base_ci unwind)", L.ci)
	}
	if L.errfunc != slotNone {
		t.Errorf("errfunc = %d after close, want slotNone (L->errfunc = 0)", L.errfunc)
	}
	if L.Top() != 1 {
		t.Errorf("top = %d after close, want 1 (L->top.p = L->stack.p + 1 empty the stack)", L.Top())
	}
	if len(L.frames) != 1 {
		t.Errorf("frames len = %d after close, want 1 (base sentinel only)", len(L.frames))
	}
}

// --- double close is safe (the second is a no-op: the chain already holds only main) -------

func TestCloseStateTwiceIsSafe(t *testing.T) {
	L := NewState()
	base := gc007Baseline(L)
	gc006Finalizable(t, L, gc006Counter(new(int), nil, nil))

	L.CloseState()
	first := L.GCGroup().Ledger.Total()
	// A second close: separateToBeFnz/callallpendingfinalizers find empty
	// lists, DeleteList stops immediately (allgc == mainthread == limit), and
	// the ledger is unchanged. The official leaves double lua_close undefined;
	// golua54 is a safe no-op (registered).
	L.CloseState()
	if got := L.GCGroup().Ledger.Total(); got != first {
		t.Errorf("ledger after 2nd close = %d, want %d (a second close must be a no-op)", got, first)
	}
	if first != base {
		t.Errorf("ledger after 1st close = %d, want baseline %d", first, base)
	}
	gc007AssertCleanTeardown(t, L, base, "double-close")
}

// --- close after many collect cycles returns to baseline (no accumulation) -----------------

func TestCloseStateAfterManyCycles(t *testing.T) {
	L := NewState()
	base := gc007Baseline(L)
	// Accumulate 1000 uncollected tables across several cycles, then close:
	// freeAllObjects frees everything the ledger ever accounted but the main
	// thread, so the total lands exactly on baseline (no drift, no leak).
	for range 5 {
		for range 200 {
			tb := table.New()
			L.JoinTable(tb)
			tb.Wrap() // chained + accounted, unrooted, never collected
		}
		L.Collect() // frees the unrooted tables of this round
	}
	// A final uncollected batch, then close.
	for range 50 {
		tb := table.New()
		L.JoinTable(tb)
		tb.Wrap()
	}
	L.CloseState()
	gc007AssertCleanTeardown(t, L, base, "many-cycles")
}
