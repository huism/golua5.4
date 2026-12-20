package lua

import (
	"fmt"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// NewUserdata creates a userdata value carrying the host payload — the
// official lua_newuserdatauv caliber (lapi.c:1344-1354: the allocation
// chains the object into the group at creation, so an unreferenced
// userdata is collectable and its __gc runs; golua54's runtime links the
// carrier eagerly, userdata.go). The payload is Go-owned: the GC does not
// trace into it (the official udata carries only the opaque block plus the
// uv[] user-value slots; the public creation form takes nuvalue=0 — the
// io-handle caliber, and the uv slots arrive with the debug library's
// getuservalue/setuservalue surface when a host needs them).
//
// The payload travels with the object: Userdata extracts it back (the
// getudatamem/touserdata caliber), and the object identity survives
// Lua-side storage (tables, upvalues, the registry). A closed state
// reports ErrStateClosed.
func (s *State) NewUserdata(payload any) (Value, error) {
	if s.closed {
		return Nil(), ErrStateClosed
	}
	return Value{v: s.L.NewUserdata(payload)}, nil
}

// GetMetatable returns v's metatable — the official lua_getmetatable
// caliber (lapi.c:775-799): tables carry per-object metatables, userdata
// the per-object slot, strings the type-global default the string library
// installs at open. The official reports absence through its return value
// (0 — nothing pushed); the public form answers Nil() — check IsNil().
//
// Deviation (registered, doc.go): every OTHER kind answers Nil(). The
// official's default arm reads the type-global G->mt[ttype] slot, which
// golua54 does not implement beyond strings — no producer sets a
// type-global metatable for numbers, booleans, functions or threads
// (SetMetatable rejects those kinds), so the getter's Nil answer is the
// consistent caliber (the P2 golden's getmetatable(number) = 0 shape).
//
// The __metatable protection is luaB_getmetatable's concern (the
// Lua-level builtin, lbaselib.c: returns the __metatable field when
// present), not this C API mirror's. A closed state answers Nil().
func (s *State) GetMetatable(v Value) Value {
	if s.closed {
		return Nil()
	}
	switch v.v.Kind() {
	case value.KindTable:
		if t, ok := table.AsTable(v.v); ok {
			if mt := t.Metatable(); mt != nil {
				return Value{v: mt.Wrap()}
			}
		}
	case value.KindUserdata:
		if mt := runtime.UserdataMetatable(v.v); mt != nil {
			return Value{v: mt.Wrap()}
		}
	case value.KindString:
		if mt := s.L.StringMetatable(); mt != nil {
			return Value{v: mt.Wrap()}
		}
	}
	return Nil()
}

// SetMetatable installs mt as v's metatable — the official lua_setmetatable
// caliber (lapi.c:933-970): a nil metatable REMOVES v's current one (the
// official's ttisnil arm — mt = NULL, no barrier); the table and userdata
// arms run the GC seams in the official order (the object barrier, then
// the finalizer registration — luaC_objbarrier / luaC_checkfinalizer,
// lapi.c:949-950/957-958); the string arm writes the type-global slot (the
// official default branch: no barrier, no finalizer).
//
// A non-nil non-table metatable is a TypeError carrying the official
// api_check body "table expected" (lapi.c:942 — the debug
// assertion the official release builds skip; golua54 validates and
// reports, with the host-level index prefix per the R1 caliber).
//
// Deviation (registered, doc.go): kinds other than table, userdata and
// string report a Go-level error. The official's default arm writes the
// type-global G->mt[ttype] slot for every other type; golua54 implements
// that slot only for strings (the string library's default), so an
// unsupported kind reports loudly instead of silently dropping the write
// (CLAUDE.md §6 — unimplemented features report, never fake success).
//
// The __metatable protection layer belongs to luaB_setmetatable (the
// Lua-level builtin: "cannot change a protected metatable", lbaselib.c),
// not this C API mirror's.
func (s *State) SetMetatable(v Value, mt Value) error {
	if s.closed {
		return ErrStateClosed
	}
	var mtTbl *table.Table
	if !mt.IsNil() {
		t, ok := table.AsTable(mt.v)
		if !ok {
			return &TypeError{Index: 2, Msg: "table expected"} // the api_check body (lapi.c:942)
		}
		mtTbl = t
	}
	switch v.v.Kind() {
	case value.KindTable:
		tbl, ok := table.AsTable(v.v)
		if !ok {
			break // defensive: a table-kind value always resolves
		}
		tbl.SetMetatable(mtTbl) // raw slot write (the official hvalue(obj)->metatable = mt)
		if mtTbl != nil {
			s.L.ObjBarrier(v.v, mt.v)      // luaC_objbarrier (lapi.c:949)
			s.L.CheckFinalizer(v.v, mtTbl) // luaC_checkfinalizer (lapi.c:950)
		}
	case value.KindUserdata:
		// The runtime seam carries the official order: nil removes, a table
		// installs + barriers + registers the finalizer (userdata.go:131).
		s.L.SetUserdataMetatable(v.v, mt.v)
	case value.KindString:
		// The official default branch for strings: the type-global slot,
		// nil clears it, no barrier (the string metatable is a root).
		s.L.SetStringMetatable(mtTbl)
	default:
		return fmt.Errorf("lua: setmetatable: type-global metatables are unimplemented for %s values "+
			"(the official G->mt[ttype] slots; only strings carry a default)", v.TypeName())
	}
	return nil
}
