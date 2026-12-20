package runtime

import (
	"testing"

	"github.com/huism/golua54/internal/value"
)

// VM-003 open-upvalue machinery tests (official lfunc.c: newupval lfunc.c:
// 64-80, luaF_findupval lfunc.c:87-99, luaF_closeupval lfunc.c:193-207,
// luaF_close lfunc.c:227-237). Golden discipline: expectations derived from
// the official sources; the list order, identity reuse, and close semantics
// are pinned here at the runtime layer (the VM-side consumers — CLOSURE /
// RETURN k=1 / OP_CLOSE / SETUPVAL — are pinned in internal/vm).

func TestFindUpvalueIdentityAndOrder(t *testing.T) {
	L := NewState()
	// Create out of order: the list stays sorted by descending level
	// (official list invariant, lstate.h; findupval's walk condition
	// 'uplevel(p) >= level').
	uv5 := L.FindUpvalue(5)
	uv3 := L.FindUpvalue(3)
	uv4 := L.FindUpvalue(4)
	if len(L.openupvals) != 3 {
		t.Fatalf("open list len = %d, want 3", len(L.openupvals))
	}
	if L.openupvals[0] != uv5 || L.openupvals[1] != uv4 || L.openupvals[2] != uv3 {
		t.Errorf("list order = [%d %d %d], want levels [5 4 3]",
			L.openupvals[0].StackIdx, L.openupvals[1].StackIdx, L.openupvals[2].StackIdx)
	}
	// Reuse: every closure capturing the same local shares ONE UpVal
	// (official findupval returns the existing entry on level match) —
	// a write through one must be visible through the others.
	if got := L.FindUpvalue(5); got != uv5 {
		t.Errorf("FindUpvalue(5) = %v, want the existing upvalue (identity)", got)
	}
	if got := L.FindUpvalue(4); got != uv4 {
		t.Errorf("FindUpvalue(4) = %v, want the existing upvalue (identity)", got)
	}
	// Open upvalues start with a nil value field (the value lives in the
	// stack slot; UpvalueValue dereferences it).
	if !uv5.Value.IsNil() {
		t.Errorf("open upvalue Value = %v, want nil", uv5.Value)
	}
	if got := L.UpvalueValue(uv5); !got.IsNil() {
		t.Errorf("UpvalueValue(open, empty slot) = %v, want nil", got)
	}
}

func TestCloseUpvaluesMovesValueOut(t *testing.T) {
	L := NewState()
	L.Set(3, value.Int(33))
	L.Set(4, value.Int(44))
	L.Set(5, value.Int(55))
	uv5 := L.FindUpvalue(5)
	uv4 := L.FindUpvalue(4)
	uv3 := L.FindUpvalue(3)
	// Close at level 4: upvalues at or above 4 move their slot value into
	// the UpVal and leave the open list; the one below stays open
	// (official closeupval's 'uplevel(uv) >= level' loop).
	L.CloseUpvalues(4)
	if uv5.StackIdx != slotNone || uv5.Value.Int() != 55 {
		t.Errorf("uv5 = {idx %d, val %v}, want closed with 55", uv5.StackIdx, uv5.Value)
	}
	if uv4.StackIdx != slotNone || uv4.Value.Int() != 44 {
		t.Errorf("uv4 = {idx %d, val %v}, want closed with 44", uv4.StackIdx, uv4.Value)
	}
	if uv3.StackIdx != 3 {
		t.Errorf("uv3.StackIdx = %d, want still open at 3", uv3.StackIdx)
	}
	if len(L.openupvals) != 1 || L.openupvals[0] != uv3 {
		t.Errorf("open list = %v, want [uv3]", L.openupvals)
	}
	// A closed upvalue reads its stored value even after the slot changes.
	L.Set(5, value.Int(999))
	if got := L.UpvalueValue(uv5); got.Int() != 55 {
		t.Errorf("closed uv5 reads %v, want 55 (slot no longer authoritative)", got)
	}
	// Re-closing is a no-op (closed entries are off the list).
	L.CloseUpvalues(1)
	if uv3.Value.Int() != 33 || uv3.StackIdx != slotNone {
		t.Errorf("uv3 after CloseUpvalues(1) = {idx %d, val %v}, want closed with 33",
			uv3.StackIdx, uv3.Value)
	}
	if len(L.openupvals) != 0 {
		t.Errorf("open list len = %d, want 0", len(L.openupvals))
	}
}

func TestSetUpvalueOpenAndClosed(t *testing.T) {
	L := NewState()
	L.Set(2, value.Int(1))
	uv := L.FindUpvalue(2)
	// Open: the write lands on the stack slot (official setobj(uv->v.p, v)
	// with v.p pointing into the stack).
	L.WriteUpvalue(uv, value.Int(7))
	if got := L.Get(2); got.Int() != 7 {
		t.Errorf("slot 2 = %v, want 7 (open write through slot)", got)
	}
	if !uv.Value.IsNil() {
		t.Errorf("open uv Value = %v, want nil (slot authoritative)", uv.Value)
	}
	// Closed: the write lands on the stored value.
	L.CloseUpvalues(2)
	L.WriteUpvalue(uv, value.Int(9))
	if uv.Value.Int() != 9 {
		t.Errorf("closed uv Value = %v, want 9", uv.Value)
	}
	if got := L.Get(2); got.Int() != 7 {
		t.Errorf("slot 2 = %v, want 7 (closed write must not touch the dead slot)", got)
	}
}

func TestPcallErrorClosesUpvaluesAboveSavedTop(t *testing.T) {
	// Official luaD_pcall's error path: luaD_closeprotected (ldo.c:988)
	// closes open upvalues down to old_top so closures surviving the
	// unwinding observe their captured values instead of dead slots.
	L := NewState()
	L.Set(2, value.Int(42))
	uv := L.FindUpvalue(2) // level 2 >= the boundary top (1) -> closed by it
	err := L.Pcall(func() error {
		if err := L.Push(value.Str("boom")); err != nil {
			return err
		}
		return L.Raise(value.Str("boom"))
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if uv.StackIdx != slotNone {
		t.Errorf("uv still open at slot %d, want closed by the boundary", uv.StackIdx)
	}
	if uv.Value.Int() != 42 {
		t.Errorf("closed uv Value = %v, want 42 (moved out of the slot)", uv.Value)
	}
	if got := L.UpvalueValue(uv); got.Int() != 42 {
		t.Errorf("UpvalueValue = %v, want 42", got)
	}
}

func TestPcallAtClosesUpvaluesFromOldTop(t *testing.T) {
	// CONF-001/B1 regression (official closure.lua:126): lua_pcallk path 1
	// (lapi.c:1063-1066) passes old_top = c.func — the protected function's
	// slot — to luaD_pcall, so the boundary's luaF_close (ldo.c:988) also
	// covers the callee's PARAMETER slots (funcIdx+1..), which sit below
	// the stack top at the boundary's entry (function + arguments). Closing
	// at the entry top instead leaks captured parameter upvalues: after the
	// unwinding the next call reuses the dead slot and the surviving
	// closure reads garbage (the official reads the captured value).
	//
	// Layout mirroring pcall(f, arg): func slot 3, param slot 4, entry top
	// 5 (one past the argument). The param slot is below the entry top but
	// at/above old_top=3 — the boundary must close it.
	L := NewState()
	const funcIdx = 3
	if err := L.SetTopUnfilled(funcIdx + 2); err != nil { // entry top = 5
		t.Fatal(err)
	}
	L.Set(funcIdx+1, value.Int(4)) // the callee's parameter value
	uv := L.FindUpvalue(funcIdx + 1)
	err := L.PcallAt(funcIdx, func() error {
		return L.Raise(value.Str("boom"))
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if uv.StackIdx != slotNone {
		t.Errorf("uv still open at slot %d, want closed by the old_top=%d boundary (param slot %d < entry top)",
			uv.StackIdx, funcIdx, funcIdx+1)
	}
	if got := L.UpvalueValue(uv); got.Int() != 4 {
		t.Errorf("closed uv Value = %v, want 4 (moved out of the slot)", got)
	}
	// The entry-top close level (plain Pcall) must NOT close it — that is
	// the pre-fix behavior this test pins as wrong for the pcall boundary
	// (the upvalue stays open below the boundary level).
	L2 := NewState()
	if err := L2.SetTopUnfilled(funcIdx + 2); err != nil {
		t.Fatal(err)
	}
	L2.Set(funcIdx+1, value.Int(4))
	uv2 := L2.FindUpvalue(funcIdx + 1)
	err = L2.Pcall(func() error {
		return L2.Raise(value.Str("boom"))
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if uv2.StackIdx != funcIdx+1 {
		t.Errorf("plain Pcall closed the param upvalue (slot %d), want it open below the entry top",
			uv2.StackIdx)
	}
}

func TestUpvalueCrossThreadOwnerDeref(t *testing.T) {
	// COR-006 regression (probes p06/x10, official capture 2026-12-15): the
	// official UpVal's v pointer targets the stack of the thread that
	// captured the local (lstate.h UpVal union), so a closure running on
	// ANOTHER thread reads and writes the OWNER's slot. Before the fix, an
	// open upvalue stored only the slot index and dereferenced the READING
	// thread's stack — a coroutine body saw garbage at the same index of its
	// own stack (the p06 "thread expected, got function" failure).
	main := NewState()
	// GC-002 stack discipline: the official keeps every live value below
	// top (the API entries — lua_settop/lua_pushinteger — raise it), and
	// the atomic dead-slice clearing nils [top, stack_last) (traversethread,
	// lgc.c:649-650). A raw slot write above top is a DEAD slot by that
	// caliber. Raise top over the captured register first, so the value is
	// live when NewThread's luaC_checkGC step (lstate.c:298) runs the
	// collector.
	if err := main.SetTopUnfilled(4); err != nil {
		t.Fatalf("SetTopUnfilled: %v", err)
	}
	main.Set(3, value.Int(10))
	uv := main.FindUpvalue(3) // owner = main (only FindUpvalue appends)
	co := NewThread(main)
	// Decoy at the same index on the coroutine's stack: a dereference
	// through the wrong state would observe this instead.
	co.Set(3, value.Str("decoy"))
	// Read through the coroutine thread: follows Owner -> main's slot.
	if got := co.UpvalueValue(uv); got.Int() != 10 {
		t.Errorf("co.UpvalueValue = %v, want 10 (the owner's slot)", got)
	}
	// Write through the coroutine thread: lands on main's slot (official
	// setobj(uv->v.p, v) — the write follows the pointer like the read).
	co.WriteUpvalue(uv, value.Int(77))
	if got := main.Get(3); got.Int() != 77 {
		t.Errorf("main slot 3 = %v, want 77 (write through the owner)", got)
	}
	if got := co.Get(3); !got.IsString() || got.Str() != "decoy" {
		t.Errorf("co slot 3 = %v, want the untouched decoy", got)
	}
	// The owner's close still moves the value out and detaches Owner
	// (CloseUpvalues reads through Owner too — the faithful mirror of
	// 'setobj(&uv->u.value, uv->v.p); uv->v.p = &uv->u.value').
	main.CloseUpvalues(3)
	if uv.StackIdx != slotNone || uv.Value.Int() != 77 || uv.Owner != nil {
		t.Errorf("closed uv = {idx %d, val %v, owner %v}, want closed 77, owner nil",
			uv.StackIdx, uv.Value, uv.Owner)
	}
	// A closed upvalue reads its stored value from any thread.
	if got := co.UpvalueValue(uv); got.Int() != 77 {
		t.Errorf("closed cross-thread read = %v, want 77", got)
	}
}

func TestPcallErrorKeepsUpvaluesBelowSavedTop(t *testing.T) {
	// Upvalues below the boundary level belong to frames that outlive the
	// failed call — they must stay open (official: closeupval stops at the
	// first uplevel < level).
	L := NewState()
	L.Set(1, value.Int(11))
	uv := L.FindUpvalue(1) // level 1 < savedTop 2 -> below the boundary
	if err := L.Push(value.Int(5)); err != nil {
		t.Fatal(err)
	}
	savedTop := L.Top()
	if savedTop != 2 {
		t.Fatalf("precondition: savedTop = %d, want 2", savedTop)
	}
	err := L.Pcall(func() error {
		return L.Raise(value.Str("boom"))
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if uv.StackIdx != 1 {
		t.Errorf("uv.StackIdx = %d, want still open at 1 (below boundary)", uv.StackIdx)
	}
}
