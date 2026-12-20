package lua

import (
	"errors"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// The userdata battery pins the public NewUserdata/GetMetatable/
// SetMetatable surface against the official C probe golden
// (/tmp/api003/p2_ud.c, Lua 5.4.9 reference build, captured 2026-12-19):
// the metatable round trip, the __gc finalizer firing at collection, the
// type-global caliber (number has no metatable; string carries the string
// library's default), the nil-set removal, and the api_check type body.

func TestUserdataMetatableGolden(t *testing.T) {
	var out strings.Builder
	s := NewState(WithStdout(&out))
	t.Cleanup(s.Close)
	if err := s.OpenLibs(); err != nil {
		t.Fatalf("OpenLibs: %v", err)
	}
	if err := s.DoString("__mt = {__gc = function(u) print('__gc fired') end}"); err != nil {
		t.Fatalf("DoString: %v", err)
	}
	mt, err := s.Gets("__mt")
	if err != nil {
		t.Fatalf("Gets(__mt): %v", err)
	}
	// Golden: "setmetatable returned 1" — the public form reports success
	// with a nil error.
	ud, err := s.NewUserdata("payload")
	if err != nil {
		t.Fatalf("NewUserdata: %v", err)
	}
	if err := s.SetMetatable(ud, mt); err != nil {
		t.Fatalf("SetMetatable: %v", err)
	}
	// Golden: "getmetatable returned 1, type=table" — the public form
	// answers the metatable (Nil means absence).
	got := s.GetMetatable(ud)
	if !got.IsTable() {
		t.Fatalf("GetMetatable: got %s, want table", got.TypeName())
	}
	// Golden: "__gc type=function".
	mtTbl, ok := table.AsTable(got.unwrap())
	if !ok {
		t.Fatal("metatable is not a table")
	}
	gcV := Value{v: mtTbl.Get(value.Str("__gc"))}
	if gcV.Type() != TypeFunction {
		t.Errorf("__gc: got %s, want function", gcV.TypeName())
	}
	// Golden: "userdata type=userdata" + the payload round trip.
	if ud.Type() != TypeUserData {
		t.Errorf("userdata type: got %s", ud.TypeName())
	}
	if p, ok := ud.Userdata(); !ok || p != "payload" {
		t.Errorf("Userdata payload: got (%v, %t), want (\"payload\", true)", p, ok)
	}
	// Golden: "before collect" / "__gc fired" / "after collect" — the
	// unreferenced userdata is collected and its __gc runs (the official
	// probe runs three full collections; golua54's Collect mirrors
	// LUA_GCCOLLECT).
	ud = Nil()
	mt = Nil()
	for range 3 {
		s.L.Collect()
	}
	if !strings.Contains(out.String(), "__gc fired") {
		t.Errorf("__gc did not fire at collection; stdout: %q", out.String())
	}

	// Golden: "getmetatable(number) returned 0" — the type-global slots are
	// unimplemented beyond strings: the getter answers Nil consistently
	// (the setter rejects those kinds below).
	if v := s.GetMetatable(Int(5)); !v.IsNil() {
		t.Errorf("GetMetatable(number): got %s, want nil", v.TypeName())
	}
	// Golden: "getmetatable(string) returned 1" + "string mt __index type=table".
	smt := s.GetMetatable(Str("s"))
	if !smt.IsTable() {
		t.Fatalf("GetMetatable(string): got %s, want the string library's metatable", smt.TypeName())
	}
	smtTbl, _ := table.AsTable(smt.unwrap())
	idxV := Value{v: smtTbl.Get(value.Str("__index"))}
	if !idxV.IsTable() {
		t.Errorf("string metatable __index: got %s, want table", idxV.TypeName())
	}

	// Golden: "(removal path below)" / "getmetatable after nil-set returned 0".
	ud2, err := s.NewUserdata(nil)
	if err != nil {
		t.Fatalf("NewUserdata: %v", err)
	}
	if err := s.SetMetatable(ud2, mt); err != nil {
		t.Fatalf("SetMetatable: %v", err)
	}
	if err := s.SetMetatable(ud2, Nil()); err != nil {
		t.Fatalf("SetMetatable(nil): %v", err)
	}
	if v := s.GetMetatable(ud2); !v.IsNil() {
		t.Errorf("GetMetatable after nil-set: got %s, want nil", v.TypeName())
	}
}

func TestUserdataMetatableTypeChecks(t *testing.T) {
	s := NewState()
	t.Cleanup(s.Close)
	if err := s.OpenLibs(); err != nil {
		t.Fatalf("OpenLibs: %v", err)
	}
	ud, err := s.NewUserdata(nil)
	if err != nil {
		t.Fatalf("NewUserdata: %v", err)
	}
	// Golden caliber: the api_check body "table expected" (lapi.c:940) with
	// the host-level index prefix (the R1 convention — the metatable is the
	// second argument).
	err = s.SetMetatable(ud, Int(5))
	var terr *TypeError
	if !errors.As(err, &terr) || terr.Index != 2 || terr.Msg != "table expected" {
		t.Errorf("SetMetatable(non-table): got %v, want index 2: table expected", err)
	}
	// The type-global kinds report loudly (registered deviation: the
	// official G->mt slots are unimplemented beyond strings — CLAUDE.md §6).
	fn, err := s.NewFunction(func(st *State, args ...Value) ([]Value, error) {
		return nil, nil
	})
	if err != nil {
		t.Fatalf("NewFunction: %v", err)
	}
	for _, v := range []Value{Int(5), Bool(true), fn, Nil()} {
		if err := s.SetMetatable(v, Nil()); err == nil {
			t.Errorf("SetMetatable(%s): want the unimplemented report", v.TypeName())
		}
	}
	// A table metatable on a table value: the official table arm
	// (lapi.c:933-963 — slot write + barrier + finalizer registration).
	if err := s.DoString("t = {}\n__mt = {}"); err != nil {
		t.Fatalf("DoString: %v", err)
	}
	tbl, err := s.Gets("t")
	if err != nil {
		t.Fatalf("Gets: %v", err)
	}
	mtm, err := s.Gets("__mt")
	if err != nil {
		t.Fatalf("Gets(__mt): %v", err)
	}
	if err := s.SetMetatable(tbl, mtm); err != nil {
		t.Fatalf("SetMetatable(table): %v", err)
	}
	if got := s.GetMetatable(tbl); !got.IsTable() {
		t.Errorf("GetMetatable(table): got %s, want table", got.TypeName())
	}
	// The removal path on a table.
	if err := s.SetMetatable(tbl, Nil()); err != nil {
		t.Fatalf("SetMetatable(table, nil): %v", err)
	}
	if v := s.GetMetatable(tbl); !v.IsNil() {
		t.Errorf("GetMetatable after nil-set: got %s, want nil", v.TypeName())
	}
}

func TestUserdataClosedState(t *testing.T) {
	s := NewState()
	s.Close()
	if v, err := s.NewUserdata("x"); !v.IsNil() || !errors.Is(err, ErrStateClosed) {
		t.Errorf("NewUserdata on closed: got (%v, %v), want (nil, ErrStateClosed)", v.TypeName(), err)
	}
	if err := s.SetMetatable(Nil(), Nil()); !errors.Is(err, ErrStateClosed) {
		t.Errorf("SetMetatable on closed: got %v, want ErrStateClosed", err)
	}
	if v := s.GetMetatable(Nil()); !v.IsNil() {
		t.Errorf("GetMetatable on closed: got %s, want nil", v.TypeName())
	}
	// The Userdata accessor is a pure value query — it works on any value
	// (no state involvement).
	if _, ok := Str("x").Userdata(); ok {
		t.Error("Userdata on a string reported ok")
	}
}

func TestUserdataPayloadIdentity(t *testing.T) {
	s := NewState()
	t.Cleanup(s.Close)
	// Struct payloads survive the round trip (the opaque-block caliber —
	// the GC does not trace into the payload).
	type handle struct{ n int }
	h := &handle{n: 42}
	ud, err := s.NewUserdata(h)
	if err != nil {
		t.Fatalf("NewUserdata: %v", err)
	}
	got, ok := ud.Userdata()
	if !ok {
		t.Fatal("Userdata: ok = false")
	}
	if gh, ok := got.(*handle); !ok || gh != h {
		t.Errorf("Userdata payload: got %v, want the original *handle", got)
	}
	// The payload identity survives Lua-side storage: a table slot holding
	// the value reads back the same object.
	if err := s.DoString("t = {}"); err != nil {
		t.Fatalf("DoString: %v", err)
	}
	tbl, err := s.Gets("t")
	if err != nil {
		t.Fatalf("Gets: %v", err)
	}
	tblTbl, ok := table.AsTable(tbl.unwrap())
	if !ok {
		t.Fatal("t is not a table")
	}
	if err := tblTbl.Set(value.Str("ud"), ud.unwrap()); err != nil {
		t.Fatalf("table Set: %v", err)
	}
	back, ok := Value{v: tblTbl.Get(value.Str("ud"))}.Userdata()
	if !ok {
		t.Fatal("Userdata on the stored value: ok = false")
	}
	if bh, ok := back.(*handle); !ok || bh != h {
		t.Errorf("stored payload: got %v, want the original *handle", back)
	}
}
