package lua

import (
	"errors"
	"testing"

	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// The reference battery pins the public Ref/Unref/GetRef surface against
// the official C probe golden (/tmp/api003/p1_ref.c, Lua 5.4.9 reference
// build, captured 2026-12-19): the registry free-list arithmetic verbatim
// (lauxlib.c:663-714) — the predefined slots, the first-access header
// init, the fresh-slot allocation at rawlen+1, the unlink-on-reuse, the
// stale-value dangling read, and the sentinel no-ops.

func TestRefRegistryGolden(t *testing.T) {
	s := NewState()
	t.Cleanup(s.Close)

	// Fresh registry (golden "== fresh"): [1]=thread, [2]=table, [3..8]=nil.
	if v := s.GetRef(1); !v.IsThread() {
		t.Errorf("reg[1]: got %s, want thread", v.TypeName())
	}
	if v := s.GetRef(2); !v.IsTable() {
		t.Errorf("reg[2]: got %s, want table", v.TypeName())
	}
	for k := 3; k <= 8; k++ {
		if v := s.GetRef(RegistryRef(k)); !v.IsNil() {
			t.Errorf("reg[%d]: got %s, want nil", k, v.TypeName())
		}
	}

	// Golden: "ref(nil) = -1 (LUA_REFNIL=-1)" — the unique fixed reference.
	r, err := s.Ref(Nil())
	if r != RefNil || err != nil {
		t.Fatalf("Ref(Nil): got (%d, %v), want (RefNil, nil)", r, err)
	}
	if RefNil != -1 || RefNoRef != -2 {
		t.Errorf("sentinel values drifted: RefNil=%d RefNoRef=%d", RefNil, RefNoRef)
	}

	// Golden: "ref('hello') = 4", "ref(42) = 5" — fresh slots at rawlen+1
	// (the header initialized to 0 on first access: reg[3] = 0).
	r1, err := s.Ref(Str("hello"))
	if err != nil || r1 != 4 {
		t.Fatalf("Ref('hello'): got (%d, %v), want (4, nil)", r1, err)
	}
	r2, err := s.Ref(Int(42))
	if err != nil || r2 != 5 {
		t.Fatalf("Ref(42): got (%d, %v), want (5, nil)", r2, err)
	}
	// Golden "== two refs": reg[3]=0, reg[4]='hello', reg[5]=42.
	if v := s.GetRef(refFreelist); v.Type() != TypeNumber || v.Int() != 0 {
		t.Errorf("reg[freelist]: got %s %d, want number 0", v.TypeName(), v.Int())
	}
	if v := s.GetRef(r1); v.Type() != TypeString || v.Str() != "hello" {
		t.Errorf("reg[4]: got %s, want 'hello'", v.TypeName())
	}
	if v := s.GetRef(r2); v.Type() != TypeNumber || v.Int() != 42 {
		t.Errorf("reg[5]: got %s %d, want number 42", v.TypeName(), v.Int())
	}
	// Golden: "getref(4) = 'hello'" — the raw round trip.
	if v := s.GetRef(r1); v.Str() != "hello" {
		t.Errorf("GetRef round trip: got %q", v.Str())
	}

	// Golden "== after unref r1": reg[3]=4 (the header points at the slot),
	// reg[4]=0 (the slot took the previous head).
	if err := s.Unref(r1); err != nil {
		t.Fatalf("Unref(%d): %v", r1, err)
	}
	if v := s.GetRef(refFreelist); v.Type() != TypeNumber || v.Int() != int64(r1) {
		t.Errorf("reg[freelist] after unref: got %s %d, want number %d", v.TypeName(), v.Int(), r1)
	}
	if v := s.GetRef(r1); v.Type() != TypeNumber || v.Int() != 0 {
		t.Errorf("reg[4] after unref: got %s %d, want number 0 (the stale head)", v.TypeName(), v.Int())
	}

	// Golden: "ref('world') = 4 (expect 4)" — the free slot is reused.
	r3, err := s.Ref(Str("world"))
	if err != nil || r3 != r1 {
		t.Fatalf("Ref('world'): got (%d, %v), want (%d, nil)", r3, err, r1)
	}
	// Golden "== after reuse": reg[3]=0, reg[4]='world'.
	if v := s.GetRef(refFreelist); v.Type() != TypeNumber || v.Int() != 0 {
		t.Errorf("reg[freelist] after reuse: got %s %d, want number 0", v.TypeName(), v.Int())
	}
	if v := s.GetRef(r3); v.Type() != TypeString || v.Str() != "world" {
		t.Errorf("reg[4] after reuse: got %s, want 'world'", v.TypeName())
	}

	// Golden: "dangling getref(4): type=number int=0" — the released slot
	// reads the stale free-list integer (the official does not nil it).
	if err := s.Unref(r3); err != nil {
		t.Fatalf("Unref(%d): %v", r3, err)
	}
	if v := s.GetRef(r3); v.Type() != TypeNumber || v.Int() != 0 {
		t.Errorf("dangling GetRef: got %s %d, want number 0", v.TypeName(), v.Int())
	}

	// The sentinels are no-ops (the official `if (ref >= 0)` guard).
	if err := s.Unref(RefNil); err != nil {
		t.Errorf("Unref(RefNil): %v", err)
	}
	if err := s.Unref(RefNoRef); err != nil {
		t.Errorf("Unref(RefNoRef): %v", err)
	}

	// Golden: "ref(true) = 4" — the slot comes off the free list again.
	r4, err := s.Ref(Bool(true))
	if err != nil || r4 != 4 {
		t.Fatalf("Ref(true): got (%d, %v), want (4, nil)", r4, err)
	}
	// Golden "== final": reg[3]=0, reg[4]=true, reg[5]=42.
	if v := s.GetRef(refFreelist); v.Type() != TypeNumber || v.Int() != 0 {
		t.Errorf("reg[freelist] final: got %s %d, want number 0", v.TypeName(), v.Int())
	}
	if v := s.GetRef(r4); !v.IsBoolean() || !v.Bool() {
		t.Errorf("reg[4] final: got %s, want true", v.TypeName())
	}
	if v := s.GetRef(r2); v.Type() != TypeNumber || v.Int() != 42 {
		t.Errorf("reg[5] final: got %s %d, want number 42", v.TypeName(), v.Int())
	}
}

func TestRefValueKinds(t *testing.T) {
	s := NewState()
	t.Cleanup(s.Close)
	fn, err := s.NewFunction(func(st *State, args ...Value) ([]Value, error) {
		return nil, nil
	})
	if err != nil {
		t.Fatalf("NewFunction: %v", err)
	}
	// Every value kind round-trips through the registry (the raw store).
	refs := []struct {
		name string
		v    Value
	}{
		{"bool", Bool(true)},
		{"int", Int(-7)},
		{"float", Float(1.5)},
		{"string", Str("s")},
		{"function", fn},
	}
	for _, tc := range refs {
		r, err := s.Ref(tc.v)
		if err != nil {
			t.Fatalf("Ref(%s): %v", tc.name, err)
		}
		got := s.GetRef(r)
		if got.Type() != tc.v.Type() {
			t.Errorf("Ref(%s): got type %s, want %s", tc.name, got.TypeName(), tc.v.TypeName())
		}
		if err := s.Unref(r); err != nil {
			t.Fatalf("Unref(%s): %v", tc.name, err)
		}
	}
	// The table round trip keeps object identity (the registry roots it).
	if err := s.DoString("t = {}"); err != nil {
		t.Fatalf("DoString: %v", err)
	}
	tbl, err := s.Gets("t")
	if err != nil {
		t.Fatalf("Gets: %v", err)
	}
	r, err := s.Ref(tbl)
	if err != nil {
		t.Fatalf("Ref(table): %v", err)
	}
	got := s.GetRef(r)
	if !got.IsTable() || got.unwrap() != tbl.unwrap() {
		t.Error("the table reference lost object identity")
	}
}

func TestRefClosedState(t *testing.T) {
	s := NewState()
	s.Close()
	if r, err := s.Ref(Str("x")); r != RefNoRef || !errors.Is(err, ErrStateClosed) {
		t.Errorf("Ref on closed: got (%d, %v), want (RefNoRef, ErrStateClosed)", r, err)
	}
	if err := s.Unref(4); !errors.Is(err, ErrStateClosed) {
		t.Errorf("Unref on closed: got %v, want ErrStateClosed", err)
	}
	if v := s.GetRef(4); !v.IsNil() {
		t.Errorf("GetRef on closed: got %s, want nil", v.TypeName())
	}
	if v := s.Registry(); !v.IsNil() {
		t.Errorf("Registry on closed: got %s, want nil", v.TypeName())
	}
}

func TestRegistryValue(t *testing.T) {
	s := NewState()
	t.Cleanup(s.Close)
	reg := s.Registry()
	if !reg.IsTable() {
		t.Fatalf("Registry: got %s, want table", reg.TypeName())
	}
	// The official registry caliber (lua.h:44 + lapi.c:656-661): the same
	// table the reference surface operates on — the predefined slots are
	// visible through the raw view (the host may read; the reference API
	// owns the writes).
	if got, want := s.L.Registry().Wrap(), reg.unwrap(); got != want {
		t.Error("Registry is not the state's registry table")
	}
	// A Ref'd value is reachable through the raw table view (the registry
	// roots it — the official lua_rawgeti caliber).
	r, err := s.Ref(Str("anchored"))
	if err != nil {
		t.Fatalf("Ref: %v", err)
	}
	regTbl, ok := table.AsTable(reg.unwrap())
	if !ok {
		t.Fatal("registry is not a table")
	}
	if v := regTbl.Get(value.Int(int64(r))); v.Kind() != value.KindString || v.Str() != "anchored" {
		t.Errorf("registry slot %d: got kind %v, want 'anchored'", r, v.Kind())
	}
}
