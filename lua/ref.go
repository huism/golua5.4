package lua

import (
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// RegistryRef is a registry reference — the official int reference of
// luaL_ref (lauxlib.h:89-90). The two sentinels are the official's
// predefined references verbatim (lauxlib.h:86-87):
//
//   - RefNoRef (-2, LUA_NOREF): the host-side "no reference yet"
//     placeholder — luaL_ref never returns it.
//   - RefNil (-1, LUA_REFNIL): the unique fixed reference nil gets.
//
// Released references keep their slot number; the free list hands them out
// again (the official linked-list caliber, lauxlib.c:672-676).
type RegistryRef int

const (
	RefNoRef RegistryRef = -2 // LUA_NOREF (lauxlib.h:86)
	RefNil   RegistryRef = -1 // LUA_REFNIL (lauxlib.h:87)
)

// refFreelist is the registry's free-list header index — the official
// freelist define verbatim (lauxlib.c:670: LUA_RIDX_LAST + 1, with
// LUA_RIDX_LAST == LUA_RIDX_GLOBALS == 2, lua.h:85-86). The header sits
// after the two predefined slots (mainthread, globals): t[freelist] heads
// the free list of released reference slots (lauxlib.c:672-676).
const refFreelist = runtime.RidxGlobals + 1

// Registry returns the registry table — the official registry caliber
// (LUA_REGISTRYINDEX, lua.h:44; layout comment lapi.c:656-661: the state's
// internal table holding the predefined slots, the reference area and
// the loader bookkeeping). Mutating it from the host is possible but
// unowned territory: the official reserves the table for the C API and the
// library layer; the public surface hands out References instead of raw
// slots. A closed state answers Nil().
func (s *State) Registry() Value {
	if s.closed {
		return Nil()
	}
	return Value{v: s.L.Registry().Wrap()}
}

// Ref stores v in the registry and returns its reference — the official
// luaL_ref(L, LUA_REGISTRYINDEX) caliber (lauxlib.c:677-702) with the
// stack dance collapsed into locals (the public form takes the value
// directly instead of reading it from the stack top):
//
//   - nil gets the unique fixed reference RefNil (nothing is stored);
//   - otherwise the free-list header t[freelist] is probed: absent on
//     first use, it is initialized to 0 (the empty-list marker);
//   - a nonzero head pops that slot off the free list (t[freelist] =
//     t[head], the linked-list unlink) and the slot is reused;
//   - a zero head allocates a fresh slot at rawlen(t)+1 (the official
//     lua_rawlen — the getn border caliber, lapi.c:426-435);
//   - the value is written raw into the slot (lua_rawseti — no
//     metamethods; golua54's table.Set is the raw luaH_finishset/
//     luaH_newkey mirror, table.go).
//
// The reference keeps the value reachable: the registry is a root, so the
// stored object (and everything it references) survives collection until
// Unref releases the slot. This is the host-held-reference channel the
// embedding contract names (ADR-0006): a coroutine thread value held by
// Go across collections must be anchored through a Reference (the Go
// handle is invisible to the Lua-layer collector).
func (s *State) Ref(v Value) (RegistryRef, error) {
	if s.closed {
		return RefNoRef, ErrStateClosed
	}
	if v.IsNil() {
		return RefNil, nil // 'nil' has a unique fixed reference (lauxlib.c:680-682)
	}
	reg := s.L.Registry()
	// The free-list probe (lauxlib.c:684-692): first access initializes
	// the header to 0 (the empty-list marker); later accesses read it.
	head := reg.Get(value.Int(refFreelist))
	var ref int
	if head.IsNil() {
		ref = 0
		if err := reg.Set(value.Int(refFreelist), value.Int(0)); err != nil {
			return RefNoRef, err
		}
	} else {
		ref = int(head.Int())
	}
	if ref != 0 {
		// A free element: unlink it — t[freelist] = t[ref] (the official's
		// rawgeti/rawseti pair, lauxlib.c:694-696). The slot keeps its
		// stale value until the store below overwrites it; the official
		// leaves the same window (the value is dead once unlinked).
		next := reg.Get(value.Int(int64(ref)))
		if err := reg.Set(value.Int(refFreelist), next); err != nil {
			return RefNoRef, err
		}
	} else {
		// No free element: a fresh slot at rawlen(t)+1 (lauxlib.c:698-699).
		ref = int(reg.Len()) + 1
	}
	if err := reg.Set(value.Int(int64(ref)), v.v); err != nil {
		return RefNoRef, err
	}
	return RegistryRef(ref), nil
}

// Unref releases a reference — the official luaL_unref caliber
// (lauxlib.c:705-714): the slot joins the free-list HEAD (t[ref] = the
// previous head, then t[freelist] = ref), so the stored value is dropped
// (the registry root is gone — the object becomes collectable unless
// another root reaches it) and the slot number is available for reuse.
//
// The sentinels are no-ops (the official's `if (ref >= 0)` guard: RefNil
// and RefNoRef both skip). The official does NOT nil the released slot —
// it holds the previous free-list head there — so GetRef on a released
// reference reads that stale value, not nil (the P1 golden's dangling
// caliber). Releasing the same reference twice corrupts the free list
// exactly as the official's does (the host owns the reference lifecycle).
func (s *State) Unref(ref RegistryRef) error {
	if s.closed {
		return ErrStateClosed
	}
	if ref < 0 {
		return nil // LUA_REFNIL / LUA_NOREF: no-op (lauxlib.c:706)
	}
	reg := s.L.Registry()
	// The official's rawgeti/rawseti/push/rawseti quartet (lauxlib.c:708-712):
	// the slot takes the previous head, then the header points at the slot.
	head := reg.Get(value.Int(refFreelist))
	if err := reg.Set(value.Int(int64(ref)), head); err != nil {
		return err
	}
	return reg.Set(value.Int(refFreelist), value.Int(int64(ref)))
}

// GetRef reads a reference — the official lua_rawgeti caliber
// (lua_rawgeti(L, LUA_REGISTRYINDEX, ref), lauxlib.c's raw access): the
// slot's current value, RAW (no metamethods). A released reference reads
// the stale value its Unref left (the previous free-list head — the
// official does not nil the slot); an unknown slot reads nil. The
// closed-state caliber answers Nil() like every query.
func (s *State) GetRef(ref RegistryRef) Value {
	if s.closed {
		return Nil()
	}
	return Value{v: s.L.Registry().Get(value.Int(int64(ref)))}
}
