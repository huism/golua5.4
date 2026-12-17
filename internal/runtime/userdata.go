package runtime

// Userdata support (STD-007 — the io library's file handles are the first
// consumers): the official lua_newuserdatauv allocation path (lapi.c:
// lua_newuserdatauv -> luaM_newobject LUA_TUSERDATA — chained into the
// group at allocation) and the per-object metatable slot (Udata.metatable,
// lobject.h:459-466).
//
// The payload is Go-owned: the GC does not trace into it. The official
// udata carries uv[] user values (TValues, traversed by traverseudata,
// lgc.c:569-577); golua54 userdata carries none — the payload is an opaque
// Go object (the io Stream, a future host object) whose lifetime rides the
// Go GC while the LUA-layer lifecycle (collection, __gc finalization) rides
// the object chain + metatable. A documented caliber deviation (TD-005
// family): the ledger counts the object base, not the payload bytes.

import (
	"golua54/internal/table"
	"golua54/internal/value"
)

// NewUserdata creates a userdata value carrying payload (the official
// lua_newuserdatauv with nuvalue=0, lapi.c: the object is allocated AND
// chained into the group allgc at creation — lgc.c luaS/... the chain is
// what makes an unreferenced userdata collectable and finalizable: the
// design-D lazy net (markObject's first-sight chaining) would leave a
// never-sighted handle invisible to Lua-level collection, so its __gc would
// never run). The metatable slot starts nil; installation goes through
// SetUserdataMetatable (the official lua_setmetatable seams).
func (L *State) NewUserdata(payload any) value.Value {
	obj := value.NewRefObject(value.KindUserdata, payload)
	L.gc.Link(&obj.GC, sizeOfObject(obj), obj)
	return value.Ref(obj)
}

// UserdataMetatable returns the per-object metatable of a userdata value —
// the official uvalue(o)->metatable arm of luaT_gettmbyobj (ltm.c:75-77) /
// lua_getmetatable (lapi.c:903-928) — or nil when the value is not a
// userdata or carries no metatable. The typed view lives here (the gc-leaf
// `any` precedent: gc.Group.StringMeta/Registry; value stays table-free).
func UserdataMetatable(v value.Value) *table.Table {
	if v.Kind() != value.KindUserdata {
		return nil
	}
	obj := v.Object()
	if obj == nil {
		return nil
	}
	mt, _ := obj.Metatable.(*table.Table)
	return mt
}

// SetUserdataMetatable installs mt on a userdata object — the official
// lua_setmetatable userdata arm (lapi.c) with its two GC seams in the
// official order: the forward object barrier (luaC_objbarrier, lapi.c:944)
// and the finalizer registration (luaC_checkfinalizer, lapi.c:947 — the
// non-nil-metatable arm). A nil mt removes the slot (no barrier, no
// finalizer — the official's removal path). The __metatable-protection layer
// is a luaB_setmetatable (table-only) concern, not the C API's.
func (L *State) SetUserdataMetatable(obj value.Value, mt value.Value) {
	ud := obj.Object()
	if ud == nil || ud.Kind() != value.KindUserdata {
		return // defensive: callers pass userdata (the stdlib checks first)
	}
	if mt.IsNil() {
		ud.Metatable = nil
		return
	}
	mtTbl, ok := table.AsTable(mt)
	if !ok {
		return // defensive: the stdlib type-checks the metatable argument
	}
	ud.Metatable = mtTbl
	L.ObjBarrier(obj, mt)        // luaC_objbarrier (lapi.c:944)
	L.CheckFinalizer(obj, mtTbl) // luaC_checkfinalizer (lapi.c:947)
}
