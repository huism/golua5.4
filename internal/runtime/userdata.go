package runtime

// Userdata support (STD-007 — the io library's file handles are the first
// consumers; STD-009 adds the uv[] user-value slots): the official
// lua_newuserdatauv allocation path (lapi.c:1344 lua_newuserdatauv ->
// luaS_newudata LUA_TUSERDATA — chained into the group at allocation) and
// the per-object metatable slot (Udata.metatable, lobject.h:459-466).
//
// The payload is Go-owned: the GC does not trace into it. The official
// udata carries uv[] user values (TValues, traversed by traverseudata,
// lgc.c:569-577); golua54 keeps them in UserDataObj.UVals (nuvalue slots,
// official lua_newuserdatauv's third parameter). Every userdata golua54
// creates from Lua-visible code has nuvalue=0 — matching the official's
// io FILE* handles (verified 2026-12-17: debug.setuservalue(io.open(...)
// file, 42) -> nil, the fail arm; the uv slots only become reachable with
// the host creation API, lua_newuserdatauv, Phase 10). A documented
// caliber deviation (TD-005 family): the ledger counts the object base,
// not the payload bytes.

import (
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// UserDataObj is the Go-side body of a userdata object: the official
// Udata's memory block (the opaque host payload — the io Stream, a future
// host object) plus the uv[] user-value slots (lobject.h:459-466's
// flexible TValue uv[1] array; nuvalue == len(UVals)).
type UserDataObj struct {
	Data  any           // opaque Go payload (official getudatamem's block)
	UVals []value.Value // official uvalue(o)->uv[]; nil = nuvalue 0
}

// NewUserdata creates a userdata value carrying payload with nuvalue=0 —
// the official io-handle caliber (verified: setuservalue on an io file
// takes the fail arm). The object is allocated AND chained into the group
// allgc at creation — lgc.c luaS/... the chain is what makes an
// unreferenced userdata collectable and finalizable: the design-D lazy net
// (markObject's first-sight chaining) would leave a never-sighted handle
// invisible to Lua-level collection, so its __gc would never run). The
// metatable slot starts nil; installation goes through
// SetUserdataMetatable (the official lua_setmetatable seams).
func (L *State) NewUserdata(payload any) value.Value {
	return L.newUserdata(payload, 0)
}

// NewUserdataUV creates a userdata value carrying payload with nuvalue
// user-value slots (all nil) — the official lua_newuserdatauv (lapi.c:
// 1344-1354). No Lua-visible creator exists yet (the public embedding API
// is Phase 10); the seam lands with STD-009 so debug.getuservalue/
// setuservalue have real storage to serve.
func (L *State) NewUserdataUV(payload any, nuvalue int) value.Value {
	return L.newUserdata(payload, nuvalue)
}

func (L *State) newUserdata(payload any, nuvalue int) value.Value {
	u := &UserDataObj{Data: payload}
	if nuvalue > 0 {
		u.UVals = make([]value.Value, nuvalue)
	}
	obj := value.NewRefObject(value.KindUserdata, u)
	L.gc.Link(&obj.GC, sizeOfObject(obj), obj)
	return value.Ref(obj)
}

// UserDataObjOf extracts the userdata body — ok is false for non-userdata
// values (the debug library's checktype(USERDATA) arm and io's filePayload
// both gate on it first).
func UserDataObjOf(v value.Value) (*UserDataObj, bool) {
	if v.Kind() != value.KindUserdata || v.Object() == nil {
		return nil, false
	}
	u, ok := v.Object().Payload.(*UserDataObj)
	return u, ok
}

// GetUserValue mirrors lua_getiuservalue (lapi.c:802-821): n outside
// [1, nuvalue] pushes nil and reports LUA_TNONE's "no value" (the official
// t = LUA_TNONE arm db_getuservalue turns into its single fail result);
// inside, the slot's current value.
func GetUserValue(v value.Value, n int) (value.Value, bool) {
	u, ok := UserDataObjOf(v)
	if !ok || n <= 0 || n > len(u.UVals) {
		return value.Nil(), false
	}
	return u.UVals[n-1], true
}

// SetUserValue mirrors lua_setiuservalue (lapi.c:973-990): n outside
// [1, nuvalue] returns false WITHOUT touching storage (the official res=0
// arm — db_setuservalue turns it into luaL_pushfail); inside, the slot is
// overwritten. The official's luaC_barrierback (lgc.c) rides golua54's
// ObjBarrier seam once uv-holding userdata exist (nuvalue>0 is Phase 10
// host territory — no barrier consumer is reachable before then).
func SetUserValue(v value.Value, n int, val value.Value) bool {
	u, ok := UserDataObjOf(v)
	if !ok {
		return false
	}
	if n <= 0 || n > len(u.UVals) {
		return false
	}
	u.UVals[n-1] = val
	return true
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
