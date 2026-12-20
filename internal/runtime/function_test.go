package runtime

import (
	"testing"

	"github.com/huism/golua54/internal/value"
)

// --- UpvalueValue (VM-002 read channel for GETTABUP/SETTABUP) -------------

// TestUpvalueValue pins the official upvalue read semantics (lvm.c:1257-1324
// 'cl->upvals[b]->v.p'): closed upvalues return the stored value; open
// upvalues dereference their stack slot ON THE OWNING THREAD (uv.Owner —
// the official up->v points into the owner's stack, COR-006), so a slot
// mutation is visible through the upvalue (ADR-0005). The cross-thread form
// is pinned by TestUpvalueCrossThreadOwnerDeref (upvalue_test.go).
func TestUpvalueValue(t *testing.T) {
	L := NewState()
	closed := &Upvalue{Value: value.Int(7), StackIdx: slotNone}
	if got := L.UpvalueValue(closed); got.Kind() != value.KindInt || got.Int() != 7 {
		t.Errorf("closed upvalue = %v (%v), want int 7", got, got.Kind())
	}
	if err := L.Push(value.Str("live")); err != nil {
		t.Fatalf("push: %v", err)
	}
	slot := L.Top() - 1
	open := &Upvalue{StackIdx: slot, Owner: L}
	if got := L.UpvalueValue(open); !got.IsString() || got.Str() != "live" {
		t.Errorf("open upvalue = %v (%v), want string \"live\"", got, got.Kind())
	}
	// The open upvalue tracks its slot (identity, not a snapshot).
	L.Set(slot, value.Nil())
	if got := L.UpvalueValue(open); !got.IsNil() {
		t.Errorf("open upvalue after slot nil = %v, want nil", got)
	}
	// A closed upvalue ignores the stack entirely.
	if got := L.UpvalueValue(closed); got.Int() != 7 {
		t.Errorf("closed upvalue after slot churn = %v, want int 7", got)
	}
}

// TestAsFunctionRoundTrip pins the Wrap/AsFunction identity contract the VM
// frames rely on (frameProto resolves the closure through it).
func TestAsFunctionRoundTrip(t *testing.T) {
	native := func(L *State) (int, error) { return 0, nil }
	L := NewState()
	idx := pushNative(L, native)
	fn, ok := AsFunction(L.Get(idx))
	if !ok {
		t.Fatalf("AsFunction on native = !ok")
	}
	if fn.Native == nil || fn.Closure != nil {
		t.Errorf("native function shape wrong: Native=%v Closure=%v", fn.Native != nil, fn.Closure)
	}
	cl := &Closure{Proto: nil}
	wrapped := WrapFunction(&Function{Closure: cl})
	fn2, ok := AsFunction(wrapped)
	if !ok || fn2.Closure != cl {
		t.Errorf("closure round-trip lost identity")
	}
	// Non-function values and malformed payloads report !ok.
	for _, v := range []value.Value{value.Nil(), value.Int(1), value.Str("f")} {
		if _, ok := AsFunction(v); ok {
			t.Errorf("AsFunction(%v) = ok, want false", v.Kind())
		}
	}
	bad := value.Ref(value.NewRefObject(value.KindFunction, "not a function"))
	if _, ok := AsFunction(bad); ok {
		t.Errorf("AsFunction(bad payload) = ok, want false")
	}
}
