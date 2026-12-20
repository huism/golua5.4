package runtime

import (
	"testing"

	"github.com/huism/golua54/internal/value"
)

// COR-001 — coroutine state model and thread object.
//
// Ground truth for every expectation below (verified 2026-12-14 against the
// official 5.4.9 reference build, ~/code/lua-ref):
//
//   - Source: stack_init (lstate.c:185-205), lua_newthread (lstate.c:293-
//     317), preinit_thread (lstate.c:254-268), luaE_resetthread (lstate.c:
//     330-347), lua_closethread (lstate.c:350-357), auxstatus + COS enum +
//     statname (lcorolib.c:117-146), lua_gettop (lapi.c:176-178),
//     lua_getstack (ldebug.c:163-177), resume_error (ldo.c:795-801),
//     lua_resume status checks (ldo.c:861-893), ccall inc semantics (ldo.c:
//     654-668), nyci/getCcalls/isyieldable (lstate.h:104-117), luaE_checkcstack
//     (lstate.c:170-175), status codes (lua.h:48-54, LUA_ERRFILE lauxlib.h:27).
//   - Probes (/tmp/cor001, official 5.4.9 binaries + liblua.a, 2026-12-14):
//     C-level geometry (cprobe3): fresh coroutine gettop=1 hasframe=0;
//     completion with 0/1/3 results -> gettop=0 after the auxresume result
//     xmove in ALL cases; yield -> status=LUA_YIELD hasframe=1. Status
//     strings (s01.lua): fresh -> "suspended"; completed (any result count)
//     -> "dead"; dead resume with 0 or 1 args -> "cannot resume dead
//     coroutine"; self-observed -> "running" (L==co branch).
//
// The key unlock (resolves the source-trace contradiction recorded in
// docs/TASKS.md «Phase 6»): lua_gettop is RELATIVE — top - (ci->func + 1)
// (lapi.c:176-178), not top - stack. A fresh coroutine therefore reports
// gettop=1 ([nil@0, f@1], top=2, base func=stack+0), a completed one
// gettop=0 (results moved onto the function slot, then xmove'd away by
// auxresume), which is exactly auxstatus's dead discriminator
// (lcorolib.c:139) and lua_resume's dead check "top - (func+1) == nargs"
// (ldo.c:868, the "no function?" comment).

// --- thread object layout (lua_newthread, lstate.c:293-317) -----------------

func TestNewThreadLayout(t *testing.T) {
	main := NewState()
	co := NewThread(main)

	if co == main {
		t.Fatal("NewThread must return an independent State")
	}
	// Independent stack with the stack_init size (lstate.c:187).
	if len(co.stack) != BasicStackSize {
		t.Errorf("stack size = %d, want %d", len(co.stack), BasicStackSize)
	}
	if &co.stack[0] == &main.stack[0] {
		t.Error("threads must not share a stack")
	}
	// Base sentinel: identical layout to the main thread's (stack_init is
	// shared by lua_newstate and lua_newthread).
	base := co.Frame(0)
	if base.Func != 0 || base.Top != 1+MinStack || base.Status != CistC {
		t.Errorf("base sentinel = {Func:%d Top:%d Status:%#x}, want {0 %d %#x}",
			base.Func, base.Top, base.Status, 1+MinStack, CistC)
	}
	if !co.Get(0).IsNil() {
		t.Error("slot 0 ('function' entry) must be nil after stack_init")
	}
	if co.Top() != 1 {
		t.Errorf("top = %d, want 1 (stack_init: top++ past the nil entry)", co.Top())
	}
	if co.ci != 0 {
		t.Errorf("ci = %d, want 0 (base sentinel)", co.ci)
	}
	// preinit_thread (lstate.c:254-268): status LUA_OK, nCcalls 0.
	if co.status != StatusOK {
		t.Errorf("status = %d, want StatusOK", co.status)
	}
	if co.nCCalls != 0 {
		t.Errorf("nCCalls = %d, want 0", co.nCCalls)
	}
	if len(co.openupvals) != 0 || len(co.tbcList) != 0 {
		t.Error("fresh thread must have no open upvalues or tbc entries")
	}
	if co.ErrfuncSlot() != slotNone {
		t.Errorf("errfunc = %d, want slotNone", co.ErrfuncSlot())
	}
	// Main-thread link: G(L1)->mainthread == G(L)->mainthread (the official
	// shares one global_State; golua54 carries the pointer per thread).
	if co.mainthread != main.mainthread {
		t.Error("NewThread must inherit the creator's mainthread link")
	}
	if !main.IsMain() {
		t.Error("main thread must report IsMain (L == G(L)->mainthread)")
	}
	if co.IsMain() {
		t.Error("coroutine must not report IsMain")
	}
	// State machine inputs on the fresh geometry (probe: "fresh: suspended").
	if co.HasFrames() {
		t.Error("fresh thread must have no frames (lua_getstack level 0 = 0)")
	}
	if got := co.GetTop(); got != 0 {
		t.Errorf("fresh GetTop = %d, want 0", got)
	}
}

func TestNewThreadNestedInheritsMainThread(t *testing.T) {
	main := NewState()
	a := NewThread(main)
	b := NewThread(a) // coroutine created from inside a coroutine
	if b.mainthread != main {
		t.Error("nested NewThread must inherit the MAIN thread, not the creator")
	}
	if b.IsMain() {
		t.Error("nested coroutine must not report IsMain")
	}
}

func TestNewThreadStacksIndependent(t *testing.T) {
	main := NewState()
	a := NewThread(main)
	b := NewThread(main)
	if err := a.Push(value.Int(7)); err != nil {
		t.Fatal(err)
	}
	if !b.Get(0).IsNil() || b.Top() != 1 {
		t.Error("writing to one thread must not touch another")
	}
}

// --- thread value (LUA_TTHREAD object; KindThread Payload = *State) ---------

func TestThreadValueRoundTrip(t *testing.T) {
	co := NewThread(NewState())
	v := NewThreadValue(co)
	if v.Kind() != value.KindThread {
		t.Errorf("kind = %v, want KindThread", v.Kind())
	}
	if name := value.TypeName(v.Kind()); name != "thread" {
		t.Errorf("type name = %q, want \"thread\"", name)
	}
	got, ok := AsThread(v)
	if !ok || got != co {
		t.Errorf("AsThread round trip = (%v, %v), want (%v, true)", got, ok, co)
	}
}

func TestAsThreadRejectsNonThreads(t *testing.T) {
	for _, v := range []value.Value{
		value.Nil(),
		value.Bool(true),
		value.Int(1),
		value.Float(1.5),
		value.Str("thread"),
	} {
		if s, ok := AsThread(v); ok || s != nil {
			t.Errorf("AsThread(%v) = (%v, %v), want (nil, false)", v, s, ok)
		}
	}
	// Typed-nil payload trap (ADR-0008): a KindThread object whose Payload
	// is a nil *State must not masquerade as a thread.
	typedNil := value.Ref(value.NewRefObject(value.KindThread, (*State)(nil)))
	if s, ok := AsThread(typedNil); ok || s != nil {
		t.Errorf("AsThread(typed-nil) = (%v, %v), want (nil, false)", s, ok)
	}
}

// --- relative top and frame probe (lua_gettop / lua_getstack level 0) -------

func TestGetTopIsRelative(t *testing.T) {
	L := NewState()
	// Base level: top=1 past the nil function entry -> gettop 0 (the
	// official lua_gettop after lua_newstate; lapi.c:176-178).
	if got := L.GetTop(); got != 0 {
		t.Errorf("fresh GetTop = %d, want 0", got)
	}
	if err := L.PushMany([]value.Value{value.Int(1), value.Int(2), value.Int(3)}); err != nil {
		t.Fatal(err)
	}
	if got := L.GetTop(); got != 3 {
		t.Errorf("GetTop after 3 pushes = %d, want 3", got)
	}
	// Above a C frame the count is relative to the FRAME's function slot:
	// the official C function's view of its arguments.
	frame := &CallInfo{Func: 3, Top: L.Top() + MinStack, Status: CistC}
	L.PushFrame(frame)
	if err := L.PushMany([]value.Value{value.Int(4), value.Int(5)}); err != nil {
		t.Fatal(err)
	}
	// Absolute top is 6 (3 pushed + 2 in the frame's argument area); the
	// frame's function slot is 3 -> GetTop = 6 - 4 = 2 arguments.
	if got := L.Top(); got != 6 {
		t.Errorf("absolute Top = %d, want 6", got)
	}
	if got := L.GetTop(); got != 2 {
		t.Errorf("GetTop inside frame = %d, want 2", got)
	}
	L.PopFrameTo(0)
}

func TestGetTopOfficialCoroutineGeometry(t *testing.T) {
	// Probe-pinned geometries (cprobe3, official 5.4.9):
	//   fresh coroutine:     [nil@0, f@1], top=2 -> GetTop=1 ("suspended")
	//   completed (any n):   top=1, ci=base      -> GetTop=0 ("dead")
	L := NewState()
	// Fresh shape: cocreate moved the function to slot 1 (lua_xmove, lapi.c).
	L.Set(1, value.Int(0)) // placeholder for the function value
	if err := L.SetTopUnfilled(2); err != nil {
		t.Fatal(err)
	}
	if got := L.GetTop(); got != 1 {
		t.Errorf("fresh-coroutine GetTop = %d, want 1 (probe: gettop=1)", got)
	}
	// Completed shape: results moved onto the function slot (moveresults,
	// ldo.c:459-504), then auxresume's xmove popped them (lcorolib.c:44).
	L.PopFrameTo(0)
	L.SetTopUnfilled(1)
	if got := L.GetTop(); got != 0 {
		t.Errorf("completed-coroutine GetTop = %d, want 0 (probe: gettop=0)", got)
	}
}

func TestHasFrames(t *testing.T) {
	L := NewState()
	if L.HasFrames() {
		t.Error("fresh thread: lua_getstack(co,0) must be 0 (ldebug.c:170)")
	}
	L.PushFrame(&CallInfo{Func: 1, Top: 21, Status: CistC})
	if !L.HasFrames() {
		t.Error("with a frame above base, lua_getstack(co,0) must be 1")
	}
	L.PopFrameTo(0)
	if L.HasFrames() {
		t.Error("after unwinding to base, lua_getstack(co,0) must be 0")
	}
}

// --- auxstatus state machine (lcorolib.c:117-146) ----------------------------

func TestCoroutineStatusMachine(t *testing.T) {
	main := NewState()

	// A "completed" coroutine: unwound to base, top=1 (probe: dead).
	completed := NewThread(main)
	// A "fresh" coroutine: function slot present, top=2 (probe: suspended).
	fresh := NewThread(main)
	fresh.Set(1, value.Int(0))
	if err := fresh.SetTopUnfilled(2); err != nil {
		t.Fatal(err)
	}
	// A "running" coroutine: frames above base, status OK.
	running := NewThread(main)
	running.PushFrame(&CallInfo{Func: 1, Top: 21, Status: CistC})
	// A "yielded" coroutine: status LUA_YIELD with frames alive (probe:
	// after cy yield: status=1 hasframe=1).
	yielded := NewThread(main)
	yielded.PushFrame(&CallInfo{Func: 1, Top: 21, Status: CistC})
	yielded.status = StatusYield
	// An "errored" coroutine: error status (COR-004 assigns the codes;
	// auxstatus's default branch maps ANY error status to dead).
	errored := NewThread(main)
	errored.status = StatusErrRun

	tests := []struct {
		name string
		self *State
		co   *State
		want int
	}{
		{"self observes running", fresh, fresh, CosRun},
		{"main observes main running", main, main, CosRun},
		{"yielded -> suspended", main, yielded, CosSuspended},
		{"running (frames, OK) -> normal", main, running, CosNormal},
		{"completed (no frames, gettop 0) -> dead", main, completed, CosDead},
		{"fresh (no frames, gettop 1) -> suspended", main, fresh, CosSuspended},
		{"error status -> dead", main, errored, CosDead},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CoroutineStatus(tt.self, tt.co)
			if got != tt.want {
				t.Errorf("CoroutineStatus = %d (%s), want %d (%s)",
					got, CoStateName(got), tt.want, CoStateName(tt.want))
			}
		})
	}
}

func TestCoStateNames(t *testing.T) {
	// statname verbatim (lcorolib.c:123-124) + COS enum (lcorolib.c:117-120).
	want := []string{"running", "dead", "suspended", "normal"}
	for i, name := range want {
		if got := CoStateName(i); got != name {
			t.Errorf("CoStateName(%d) = %q, want %q", i, got, name)
		}
	}
	if CosRun != 0 || CosDead != 1 || CosSuspended != 2 || CosNormal != 3 {
		t.Error("COS codes must match the official enum (lcorolib.c:117-120)")
	}
}

func TestThreadStatusErrorPredicate(t *testing.T) {
	// errorstatus(s) = (s > LUA_YIELD) — the official test behind
	// lua_resume's dead branch (ldo.c:871) and precover's loop (ldo.c:851).
	if StatusOK.IsError() || StatusYield.IsError() {
		t.Error("OK and YIELD are not error statuses")
	}
	for _, s := range []ThreadStatus{StatusErrRun, StatusErrSyntax, StatusErrMem, StatusErrErr, StatusErrFile} {
		if !s.IsError() {
			t.Errorf("status %d must be an error status (> LUA_YIELD)", s)
		}
	}
	// Official code values (lua.h:48-54, LUA_ERRFILE lauxlib.h:27).
	if StatusOK != 0 || StatusYield != 1 || StatusErrRun != 2 ||
		StatusErrSyntax != 3 || StatusErrMem != 4 || StatusErrErr != 5 ||
		StatusErrFile != 6 {
		t.Error("ThreadStatus values must match the official constants")
	}
}

// --- luaE_resetthread base (lstate.c:330-347) --------------------------------

func TestResetThreadUnwindsAndResets(t *testing.T) {
	main := NewState()
	co := NewThread(main)
	// Make the coroutine "dirty": frames above base, values on the stack,
	// an errfunc slot, and a YIELD status (a suspended coroutine — the
	// lua_closethread/luaB_close entry, lstate.c:350-357).
	co.PushFrame(&CallInfo{Func: 1, Top: 21, Status: 0})
	co.PushFrame(&CallInfo{Func: 4, Top: 30, Status: 0})
	if err := co.PushMany([]value.Value{value.Int(1), value.Int(2)}); err != nil {
		t.Fatal(err)
	}
	co.SetErrfunc(2)
	co.status = StatusYield

	status, err := co.ResetThread(StatusYield)
	if err != nil {
		t.Fatalf("ResetThread: %v", err)
	}
	if status != StatusOK {
		t.Errorf("returned status = %d, want StatusOK (YIELD normalizes, lstate.c:337-338)", status)
	}
	// Unwind to the base sentinel + reset its fields (lstate.c:331-336).
	if co.ci != 0 {
		t.Errorf("ci = %d, want 0 (unwind to base_ci)", co.ci)
	}
	base := co.Frame(0)
	if base.Func != 0 {
		t.Errorf("base Func = %d, want 0 (ci->func.p = L->stack.p)", base.Func)
	}
	if base.Status != CistC {
		t.Errorf("base Status = %#x, want CistC", base.Status)
	}
	if !co.Get(0).IsNil() {
		t.Error("slot 0 must be re-nil'd ('function' entry for basic 'ci')")
	}
	// status = LUA_OK unconditionally — "so it can run __close metamethods"
	// (lstate.c:339-340); errfunc cleared (lstate.c:341).
	if co.status != StatusOK {
		t.Errorf("status = %d, want StatusOK", co.status)
	}
	if co.ErrfuncSlot() != slotNone {
		t.Errorf("errfunc = %d, want slotNone", co.ErrfuncSlot())
	}
	// Success path: top = stack+1, ci->top = top+MINSTACK (lstate.c:344-346).
	if co.Top() != 1 {
		t.Errorf("top = %d, want 1", co.Top())
	}
	if base.Top != 1+MinStack {
		t.Errorf("base Top = %d, want %d", base.Top, 1+MinStack)
	}
	// Probe-pinned consequence: a reset coroutine reports dead (GetTop=0).
	if got := CoroutineStatus(main, co); got != CosDead {
		t.Errorf("status after reset = %s, want dead", CoStateName(got))
	}
}

func TestResetThreadFromOK(t *testing.T) {
	co := NewThread(NewState())
	co.PushFrame(&CallInfo{Func: 1, Top: 21})
	status, err := co.ResetThread(StatusOK)
	if err != nil {
		t.Fatalf("ResetThread: %v", err)
	}
	if status != StatusOK {
		t.Errorf("status = %d, want StatusOK (unchanged)", status)
	}
	if co.Top() != 1 || co.ci != 0 {
		t.Errorf("top/ci = %d/%d, want 1/0", co.Top(), co.ci)
	}
}

// --- nCcalls noyield marker port (lstate.h:104-117, ldo.c:654-668) ----------

func TestMainThreadNonYieldable(t *testing.T) {
	// lstate.c:382: lua_newstate runs incnny(L) — "main thread is always
	// non yieldable" — between preinit_thread (lstate.c:379) and the
	// mainthread assignment (lstate.c:387). The HIGH half of nCCalls is set
	// at birth; the masked C-call depth (getCcalls, lstate.h:107) stays 0.
	// Probe y03 pinned the observable: coroutine.isyieldable() == false on
	// the main thread, true inside a coroutine. COR-001 initially missed
	// this mark (NewState zeroed nCcalls for every thread); COR-002's
	// yieldable guard needs it to pick the right message on main.
	L := NewState()
	if L.nCCalls != incnnyInc {
		t.Errorf("main nCCalls = %#x, want %#x (the incnny half only)", L.nCCalls, incnnyInc)
	}
	if got := L.NCCalls(); got != 0 {
		t.Errorf("NCCalls = %d, want 0 (masked low half)", got)
	}
	if L.Yieldable() {
		t.Error("main thread must be non-yieldable (lstate.c:382)")
	}
	// Coroutines are the exception: lua_newthread adds no incnny
	// (preinit_thread zeroes nCcalls, lstate.c:254-268).
	co := NewThread(L)
	if co.nCCalls != 0 {
		t.Errorf("coroutine nCCalls = %#x, want 0", co.nCCalls)
	}
	if !co.Yieldable() {
		t.Error("a fresh coroutine must be yieldable")
	}
}

func TestNCCallsMasksNoYieldBits(t *testing.T) {
	// The base thread is a COROUTINE: lua_newthread runs preinit_thread
	// (nCcalls = 0, lstate.c:254-268) WITHOUT lua_newstate's incnny mark
	// (lstate.c:382 — main-only; pinned by TestMainThreadNonYieldable).
	L := NewThread(NewState())
	if L.NCCalls() != 0 || !L.Yieldable() {
		t.Fatal("fresh coroutine: NCCalls=0, Yieldable=true")
	}
	L.nCCalls = 5
	if L.NCCalls() != 5 || !L.Yieldable() {
		t.Error("low-bits-only count: NCCalls=5, Yieldable=true")
	}
	// nyci = (0x10000 | 1) (lstate.h:117): one noyield call in flight adds
	// 1 to each half. getCcalls masks (lstate.h:107).
	L.nCCalls = (1<<16 | 1) + 4
	if got := L.NCCalls(); got != 5 {
		t.Errorf("NCCalls = %d, want 5 (masked low half)", got)
	}
	if L.Yieldable() {
		t.Error("Yieldable must be false while a noyield call is in flight")
	}
	L.nCCalls = 1 << 16
	if L.Yieldable() {
		t.Error("high half alone clears yieldable")
	}
}

func TestCheckCStackWithNoYieldBits(t *testing.T) {
	// luaE_checkcstack (lstate.c:170-175) reads the MASKED count: with the
	// noyield half set, the raw value would misfire (raw >= 220 is always
	// true once bit 16 is set, masking the == 200 "C stack overflow" case).
	L := NewState()
	L.nCCalls = (1 << 16) | MaxCCalls
	err := L.checkCStack()
	if luaErr, ok := asLuaError(err); !ok || luaErr.Value.Str() != "C stack overflow" {
		t.Errorf("checkCStack with noyield bits at depth %d = %v, want \"C stack overflow\"",
			MaxCCalls, err)
	}
	L.nCCalls = (1 << 16) | (MaxCCalls / 10 * 11)
	err = L.checkCStack()
	if luaErr, ok := asLuaError(err); !ok || luaErr.Value.Str() != "error in error handling" {
		t.Errorf("checkCStack at 220 = %v, want \"error in error handling\"", err)
	}
}

func TestCallAndCallNoYieldCounters(t *testing.T) {
	// Coroutine base: the main thread is permanently non-yieldable
	// (incnny, lstate.c:382), so "stays yieldable inside luaD_call" is only
	// observable on a thread whose noyield half starts clear.
	L := NewThread(NewState())
	var duringCall, duringNoYield bool
	// A native that records the yieldable state while it runs.
	record := func(target *bool) NativeFunc {
		return func(L *State) (int, error) {
			*target = L.Yieldable()
			return 0, nil
		}
	}
	idxCall := pushNative(L, record(&duringCall))
	idxNoYield := pushNative(L, record(&duringNoYield))

	if err := L.Call(idxCall, 0); err != nil {
		t.Fatalf("Call: %v", err)
	}
	if !duringCall {
		t.Error("inside luaD_call (inc=1) the thread must stay yieldable")
	}
	if L.NCCalls() != 0 {
		t.Errorf("NCCalls after Call = %d, want 0", L.NCCalls())
	}

	if err := L.CallNoYield(idxNoYield, 0); err != nil {
		t.Fatalf("CallNoYield: %v", err)
	}
	if duringNoYield {
		t.Error("inside luaD_callnoyield (inc=nyci) the thread must NOT be yieldable")
	}
	if L.NCCalls() != 0 || !L.Yieldable() {
		t.Errorf("after CallNoYield: NCCalls=%d Yieldable=%v, want 0/true",
			L.NCCalls(), L.Yieldable())
	}
}
