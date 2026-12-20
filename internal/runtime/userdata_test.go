package runtime

// STD-007 commit A1: userdata support — the io library's file handles are
// the first consumers. These tests pin the Go-level mechanics the official
// C API + GC rely on (lua_newuserdatauv, lapi.c; the Udata.metatable slot,
// lobject.h:459-466; traverseudata, lgc.c:569-577; the lua_setmetatable
// userdata arm's barrier + checkfinalizer seams, lapi.c:944/947):
//
//   - NewUserdata allocates AND chains into the group (the lazy net would
//     leave a never-sighted handle invisible to Lua-level collection, so
//     its __gc would never run — the fd-leak shape).
//   - UserdataMetatable is the typed view of the per-object slot: nil for
//     non-userdata values and for a table's OWN metatable (the table path
//     goes through table.Table.Metatable, not here).
//   - SetUserdataMetatable installs/removes the slot and runs the two GC
//     seams in the official order (objbarrier, then checkfinalizer).
//   - traverseObject marks the metatable (the official traverseudata), so
//     a metatable reachable only through a userdata survives collection.

import (
	"testing"

	"github.com/huism/golua54/internal/gc"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

func TestNewUserdataChainsAndCarriesPayload(t *testing.T) {
	L := NewState()
	base := L.GCGroup().Ledger.Total()

	type payload struct{ n int }
	p := &payload{n: 7}
	ud := L.NewUserdata(p)

	if ud.Kind() != value.KindUserdata {
		t.Fatalf("kind = %v, want userdata", ud.Kind())
	}
	obj := ud.Object()
	if obj == nil {
		t.Fatal("nil object")
	}
	// STD-009: the payload rides the UserDataObj wrapper (the official
	// Udata's memory block + uv[] slots); extraction goes through the
	// typed view.
	u, ok := UserDataObjOf(ud)
	if !ok {
		t.Fatal("userdata body not extractable")
	}
	if got, ok := u.Data.(*payload); !ok || got.n != 7 {
		t.Errorf("payload = %#v, want the *payload{7}", u.Data)
	}
	if len(u.UVals) != 0 {
		t.Errorf("NewUserdata nuvalue = %d, want 0 (the official io-handle caliber)", len(u.UVals))
	}
	// The allocation chains the object into the group (the official
	// luaM_newobject + rawptr's chainin: an unreferenced userdata is still
	// collectable and finalizable — design-D lazy net would miss it).
	if !obj.GC.IsLinked() {
		t.Error("userdata not chained into the gc group at allocation")
	}
	if after := L.GCGroup().Ledger.Total(); after <= base {
		t.Errorf("ledger did not grow: base=%d after=%d", base, after)
	}
	// The metatable slot starts empty (lua_newuserdatauv's memset arm).
	if UserdataMetatable(ud) != nil {
		t.Error("fresh userdata carries a metatable")
	}
}

// STD-009: the uv[] user-value slots (official lua_newuserdatauv's nuvalue
// parameter, lapi.c:1344; lua_getiuservalue lapi.c:802-821;
// lua_setiuservalue lapi.c:973-990). Every Lua-visible userdata today
// carries nuvalue=0 (the io-handle caliber — the official setuservalue on
// an io file takes the fail arm); these tests pin the storage mechanics the
// Phase 10 host creation API will serve.
func TestUserValueSlots(t *testing.T) {
	L := NewState()

	// nuvalue=0: both channels fail (the official res=0 / LUA_TNONE arms).
	ud0 := L.NewUserdata(0)
	if v, ok := GetUserValue(ud0, 1); ok || !v.IsNil() {
		t.Errorf("getuservalue(nuvalue=0, 1) = (%v, %v), want (nil, false)", v, ok)
	}
	if SetUserValue(ud0, 1, value.Int(42)) {
		t.Error("setuservalue(nuvalue=0) succeeded")
	}

	// nuvalue=3: slots 1..3 live, 0 and 4 fail (official range gates).
	ud3 := L.NewUserdataUV("x", 3)
	for _, n := range []int{1, 2, 3} {
		if v, ok := GetUserValue(ud3, n); !ok || !v.IsNil() {
			t.Errorf("fresh slot %d = (%v, %v), want (nil, true)", n, v, ok)
		}
	}
	for _, n := range []int{0, -1, 4} {
		if _, ok := GetUserValue(ud3, n); ok {
			t.Errorf("getuservalue(%d) out of range succeeded", n)
		}
		if SetUserValue(ud3, n, value.Int(1)) {
			t.Errorf("setuservalue(%d) out of range succeeded", n)
		}
	}
	if !SetUserValue(ud3, 2, value.Int(42)) {
		t.Fatal("setuservalue(2) failed")
	}
	if v, _ := GetUserValue(ud3, 2); v.Kind() != value.KindInt || v.Int() != 42 {
		t.Errorf("slot 2 = %v, want 42", v)
	}

	// Non-userdata values fail both channels (db_setuservalue's
	// checktype(USERDATA) gates before these, but the API-level defense
	// mirrors the official api_check caliber).
	if _, ok := GetUserValue(value.Int(1), 1); ok {
		t.Error("getuservalue on a number succeeded")
	}
	if SetUserValue(value.Int(1), 1, value.Int(1)) {
		t.Error("setuservalue on a number succeeded")
	}
}

func TestUserdataMetatableTypedView(t *testing.T) {
	L := NewState()

	// Non-userdata values never report a metatable through this view — the
	// table's OWN metatable lives in table.Table.mt (the lookupTM/getTMByObj
	// arms keep the two paths separate).
	tbl := table.New()
	mt := table.New()
	tbl.SetMetatable(mt)
	if UserdataMetatable(tbl.Wrap()) != nil {
		t.Error("table reported a metatable through the userdata view")
	}
	if UserdataMetatable(value.Int(42)) != nil {
		t.Error("integer reported a metatable through the userdata view")
	}
	if UserdataMetatable(value.Nil()) != nil {
		t.Error("nil reported a metatable through the userdata view")
	}

	ud := L.NewUserdata(0)
	mtv := mt.Wrap()
	L.SetUserdataMetatable(ud, mtv)
	if got := UserdataMetatable(ud); got != mt {
		t.Errorf("metatable = %p, want %p", got, mt)
	}
	// The nil-metatable removal arm (the official's removal path: no
	// barrier, no finalizer — just the slot clearing).
	L.SetUserdataMetatable(ud, value.Nil())
	if UserdataMetatable(ud) != nil {
		t.Error("metatable survived the nil removal")
	}
	// Defensive arms: a non-userdata target is a no-op (callers type-check
	// first — the stdlib checks before calling), and a non-table metatable
	// value is refused rather than stored untyped.
	L.SetUserdataMetatable(value.Int(1), mtv) // must not panic
	L.SetUserdataMetatable(ud, value.Int(2))
	if UserdataMetatable(ud) != nil {
		t.Error("non-table metatable was stored")
	}
}

func TestSetUserdataMetatableFinalizerSeam(t *testing.T) {
	L := NewState()

	// The official lua_setmetatable userdata arm runs luaC_objbarrier then
	// luaC_checkfinalizer (lapi.c:944/947): a metatable carrying __gc
	// registers the object for finalization (FINALIZEDBIT + the finobj
	// move). The gate (gcfin.go: CheckFinalizer) is the official's.
	mt := table.New()
	gcFn := WrapFunction(&Function{Native: func(L *State) (int, error) { return 0, nil }})
	if err := mt.Set(value.Str("__gc"), gcFn); err != nil {
		t.Fatalf("mt.Set: %v", err)
	}

	ud := L.NewUserdata(0)
	if gc.IsFinalized(&ud.Object().GC) {
		t.Error("fresh userdata already finalized-flagged")
	}
	L.SetUserdataMetatable(ud, mt.Wrap())
	if !gc.IsFinalized(&ud.Object().GC) {
		t.Error("FINALIZEDBIT not set: checkfinalizer seam did not run")
	}

	// A metatable WITHOUT __gc leaves the object unregistered (hasGC gate,
	// gcfin.go:91).
	plain := table.New()
	ud2 := L.NewUserdata(0)
	L.SetUserdataMetatable(ud2, plain.Wrap())
	if gc.IsFinalized(&ud2.Object().GC) {
		t.Error("object finalized-flagged without a __gc metatable")
	}
}

func TestTraverseUserdataMarksMetatable(t *testing.T) {
	L := NewState()

	mt := table.New()
	ud := L.NewUserdata(0)
	mtv := mt.Wrap()
	L.SetUserdataMetatable(ud, mtv)

	udObj := ud.Object()
	mtObj := mtv.Object()
	L.markObject(udObj) // gray the userdata (the linked+white gate passes)
	L.propagateAll()    // drain: traverseObject must mark the metatable

	// traverseudata (lgc.c:569-577): the metatable is reachable ONLY through
	// the userdata here — if the traversal skipped it, the table would stay
	// white and be swept while the handle still references it.
	if gc.IsWhite(&mtObj.GC) {
		t.Error("metatable still white after userdata traversal (traverseudata gap)")
	}
	if !gc.IsBlack(&mtObj.GC) {
		t.Error("metatable not driven to black by propagateAll")
	}

	// A userdata WITHOUT a metatable traverses cleanly (the nil guard — the
	// official's markobjectN on a nil slot).
	ud2 := L.NewUserdata(0)
	L.markObject(ud2.Object())
	L.propagateAll() // must not panic, must not mark anything
}
