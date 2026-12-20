package lua

import (
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// resolve converts a public stack index to an absolute runtime slot. The
// official caliber (index2stack, lapi.c:93-107; probe 2026-12-18): a
// positive index addresses the frame's function slot plus the index —
// valid for 1..Top() (the official api_check "o < top" arm); a negative
// index counts from the top — valid for -Top()..-1 (the official
// "-idx <= top - (func+1)" arm). Index 0 and out-of-range indices are
// invalid (the official api_check rejects them; release builds are
// undefined, so golua54 validates).
func (s *State) resolve(i int) (int, bool) {
	n := s.L.GetTop()
	switch {
	case i > 0 && i <= n:
		return s.L.Index2Stack(i), true
	case i < 0 && -i <= n:
		return s.L.Index2Stack(i), true
	}
	return 0, false
}

// valueAt resolves and reads index i; an invalid index or a closed state
// reports false (callers needing the TypeNone distinction use Type).
func (s *State) valueAt(i int) (Value, bool) {
	if s.closed {
		return Value{}, false
	}
	slot, ok := s.resolve(i)
	if !ok {
		return Value{}, false
	}
	return Value{v: s.L.Get(slot)}, true
}

// --- stack operations ------------------------------------------------------

// Push appends v to the stack — the official lua_push* family. Unlike the
// official raw pushes (which assume reserved margin and longjmp "stack
// overflow"), exhaustion returns the runtime's error (doc.go's deviation
// list).
func (s *State) Push(v Value) error {
	if s.closed {
		return ErrStateClosed
	}
	return s.L.Push(v.unwrap())
}

// setTopOfficial implements the official lua_settop caliber (lapi.c:181-206,
// probe 2026-12-18): a non-negative index sets the resulting stack size
// directly — extension fills with nil, truncation discards; a negative
// index counts from the top — the resulting size is gettop + idx + 1,
// valid when -(idx+1) <= gettop (the official "invalid new top" api_check
// arm, lapi.c:195; the release build is undefined there, golua54 reports
// an OpError). Truncation closes the to-be-closed variables of the popped
// region first — lapi.c:200-203's luaF_close(newtop, CLOSEKTOP, 0), guarded
// by the tbc list reaching the new top — with the __close error propagating
// before the truncation lands (the official longjmps out of lua_settop
// with L->top.p untouched; the assignment at lapi.c:204 comes last).
func (s *State) setTopOfficial(idx int) error {
	gettop := s.L.GetTop()
	var target int // the runtime's absolute top (slot count) after the move
	switch {
	case idx >= 0:
		target = idx + 1
	case -(idx + 1) <= gettop:
		target = gettop + idx + 2
	default:
		return &OpError{Op: "settop", Arg: idx, Size: gettop}
	}
	if target <= gettop { // truncation: the official close arm
		if head, ok := s.L.TbcHead(); ok && head >= target {
			if err := s.L.CloseRaw(target, runtime.CloseTop, nil, false); err != nil {
				return err // untruncated: the official leaves top untouched
			}
		}
	}
	return s.L.SetTop(target)
}

// Pop discards the top n slots — the official lua_pop, which IS
// lua_settop(-(n)-1) (lua.h:405): pure truncation (no nil-fill), with the
// same close path as SetTop (setTopOfficial). n must satisfy
// 0 <= n <= Top(); outside that range the official is undefined and
// golua54 reports an OpError.
func (s *State) Pop(n int) error {
	if s.closed {
		return ErrStateClosed
	}
	size := s.L.GetTop()
	if n < 0 || n > size {
		return &OpError{Op: "pop", Arg: n, Size: size}
	}
	return s.setTopOfficial(-(n) - 1)
}

// Top returns the stack size — the official lua_gettop (lapi.c:176-178:
// top - (ci->func + 1)).
func (s *State) Top() int {
	if s.closed {
		return 0
	}
	return s.L.GetTop()
}

// Get peeks the value at index i without pushing — an invalid index (or a
// closed state) answers Nil, the official "no value" (LUA_TNONE) reading.
// The official lua_get pushes a copy; compose Get+Push for that pattern
// (doc.go's deviation list).
func (s *State) Get(i int) Value {
	v, _ := s.valueAt(i)
	return v
}

// Set writes v at index i in place, without changing the stack size. An
// invalid index or a closed state reports; the official has no raw
// in-place write (the closest is lua_replace's top-to-index move).
func (s *State) Set(i int, v Value) error {
	if s.closed {
		return ErrStateClosed
	}
	slot, ok := s.resolve(i)
	if !ok {
		return &OpError{Op: "set", Arg: i, Size: s.L.GetTop()}
	}
	s.L.Set(slot, v.unwrap())
	return nil
}

// SetTop sets the stack top at the official lua_settop caliber
// (setTopOfficial): a non-negative index is the resulting size (extension
// fills with nil, truncation discards); a negative index counts from the
// top (the resulting size is gettop + idx + 1, valid down to
// -(gettop+1)). Truncation closes the popped region's to-be-closed
// variables first. Budget exhaustion returns the runtime's overflow error.
func (s *State) SetTop(n int) error {
	if s.closed {
		return ErrStateClosed
	}
	return s.setTopOfficial(n)
}

// Insert moves the top element to index i, shifting the segment above it
// up — the official lua_insert (lua.h:401: lua_rotate(L, idx, 1); probe
// 2026-12-18 pinned the outcome chains).
func (s *State) Insert(i int) error {
	if s.closed {
		return ErrStateClosed
	}
	if _, ok := s.resolve(i); !ok {
		return &OpError{Op: "insert", Arg: i, Size: s.L.GetTop()}
	}
	s.L.Insert(i)
	return nil
}

// Remove drops the slot at index i, shifting the segment above it down —
// the official lua_remove IS lua_rotate(L, idx, -1) + lua_pop(1)
// (lua.h:403), so the final pop runs the close-aware settop caliber
// (setTopOfficial) like Pop does.
func (s *State) Remove(i int) error {
	if s.closed {
		return ErrStateClosed
	}
	if _, ok := s.resolve(i); !ok {
		return &OpError{Op: "remove", Arg: i, Size: s.L.GetTop()}
	}
	s.L.Rotate(i, -1)
	return s.setTopOfficial(-2)
}

// --- type queries ------------------------------------------------------------

// Type returns the official lua_type for index i; an invalid index (or a
// closed state) answers TypeNone (LUA_TNONE).
func (s *State) Type(i int) Type {
	v, ok := s.valueAt(i)
	if !ok {
		return TypeNone
	}
	return v.Type()
}

// The Is* family mirrors the official macros and functions exactly —
// lua.h:384-391 (tag equality) for the plain kinds, the lapi.c function
// calibers for the coercing ones (IsNumber/IsString/IsUserData delegate
// to the Value methods, which carry the official semantics; doc.go).
// Every query answers false for an invalid index or a closed state.

// IsNone reports lua_isnone (lua.h:390): the index addresses no value.
func (s *State) IsNone(i int) bool { return s.Type(i) == TypeNone }

// IsNoneOrNil reports lua_isnoneornil (lua.h:391).
func (s *State) IsNoneOrNil(i int) bool {
	t := s.Type(i)
	return t == TypeNone || t == TypeNil
}

// IsNil reports lua_isnil (lua.h:387).
func (s *State) IsNil(i int) bool { return s.Type(i) == TypeNil }

// IsBoolean reports lua_isboolean (lua.h:388).
func (s *State) IsBoolean(i int) bool { return s.Type(i) == TypeBoolean }

// IsNumber reports lua_isnumber (lapi.c:309-313): numbers and numeric
// strings.
func (s *State) IsNumber(i int) bool {
	v, ok := s.valueAt(i)
	return ok && v.IsNumber()
}

// IsString reports lua_isstring (lapi.c:316-319): strings and numbers.
func (s *State) IsString(i int) bool {
	v, ok := s.valueAt(i)
	return ok && v.IsString()
}

// IsTable reports lua_istable (lua.h:385).
func (s *State) IsTable(i int) bool { return s.Type(i) == TypeTable }

// IsFunction reports lua_isfunction (lua.h:384).
func (s *State) IsFunction(i int) bool { return s.Type(i) == TypeFunction }

// IsUserData reports lua_isuserdata (lapi.c:322-325): full and light
// userdata.
func (s *State) IsUserData(i int) bool {
	v, ok := s.valueAt(i)
	return ok && v.IsUserData()
}

// IsThread reports lua_isthread (lua.h:389).
func (s *State) IsThread(i int) bool { return s.Type(i) == TypeThread }

// IsInteger reports lua_isinteger (lapi.c:303-306): integer numbers only.
func (s *State) IsInteger(i int) bool {
	v, ok := s.valueAt(i)
	return ok && v.IsInteger()
}

// --- Check* family -----------------------------------------------------------

// CheckInteger reads stack index i as an integer — the official
// luaL_checkinteger chain (lauxlib.c:447-454 → lua_tointegerx → the
// tointeger macro with l_strton coercion, lvm.h:62-65): integers pass;
// floats convert when exactly integral (F2Ieq — LUA_FLOORN2I's default);
// numeric strings coerce; a float without an integer representation
// raises interrror's "number has no integer representation"
// (lauxlib.c:436-438); anything else the tag_error body "number
// expected, got X" (lauxlib.c:194-205). All message bodies pinned by
// probe 2026-12-18 against the Lua 5.4.9 reference build. A closed state
// returns ErrStateClosed.
func (s *State) CheckInteger(i int) (int64, error) {
	if s.closed {
		return 0, ErrStateClosed
	}
	slot, ok := s.resolve(i)
	if !ok {
		return 0, &TypeError{Index: i, Msg: "number expected, got no value"}
	}
	v := s.L.Get(slot)
	if v.Kind() == value.KindString {
		nv, ok := value.Str2Num(v.Str())
		if !ok {
			return 0, &TypeError{Index: i, Msg: "number expected, got string"}
		}
		v = nv
	}
	if iv, ok := v.ToInt(value.F2Ieq); ok {
		return iv, nil
	}
	if v.IsNumber() {
		// interrror's number arm (lauxlib.c:437-438): lua_isnumber true.
		return 0, &TypeError{Index: i, Msg: "number has no integer representation"}
	}
	return 0, &TypeError{Index: i, Msg: "number expected, got " + s.gotName(v)}
}

// CheckNumber reads stack index i as a float — the official luaL_checknumber
// chain (lauxlib.c:385-391 → lua_tonumberx → the tonumber macro with
// l_strton coercion, lvm.h:48-50): integers and floats pass, numeric
// strings coerce, anything else the tag_error body "number expected,
// got X". Probe 2026-12-18. A closed state returns ErrStateClosed.
func (s *State) CheckNumber(i int) (float64, error) {
	if s.closed {
		return 0, ErrStateClosed
	}
	slot, ok := s.resolve(i)
	if !ok {
		return 0, &TypeError{Index: i, Msg: "number expected, got no value"}
	}
	v := s.L.Get(slot)
	switch v.Kind() {
	case value.KindFloat:
		return v.Float(), nil
	case value.KindInt:
		return float64(v.Int()), nil
	case value.KindString:
		nv, ok := value.Str2Num(v.Str())
		if !ok {
			return 0, &TypeError{Index: i, Msg: "number expected, got string"}
		}
		if nv.Kind() == value.KindInt {
			return float64(nv.Int()), nil
		}
		return nv.Float(), nil
	}
	return 0, &TypeError{Index: i, Msg: "number expected, got " + s.gotName(v)}
}

// CheckString reads stack index i as a string — the official luaL_checkstring
// chain (lauxlib.c:405-410 → lua_tolstring → cvt2str = ttisnumber with
// the tostringbuff formatting, lvm.h:17): strings pass through, numbers
// format via the official rules (integers decimal, floats "%.14g" with
// the ".0" suffix), anything else the tag_error body "string expected,
// got X". Probe 2026-12-18. A closed state returns ErrStateClosed.
func (s *State) CheckString(i int) (string, error) {
	if s.closed {
		return "", ErrStateClosed
	}
	slot, ok := s.resolve(i)
	if !ok {
		return "", &TypeError{Index: i, Msg: "string expected, got no value"}
	}
	v := s.L.Get(slot)
	switch v.Kind() {
	case value.KindString:
		return v.Str(), nil
	case value.KindInt, value.KindFloat:
		return value.NumberToString(v), nil
	}
	return "", &TypeError{Index: i, Msg: "string expected, got " + s.gotName(v)}
}

// --- the official "got X" rendering ------------------------------------------

// gotName mirrors the official luaL_typeerror "got X" rendering
// (lauxlib.c:194-205, official order; probe 2026-12-18 pinned every arm):
// the metatable __name STRING arm first (luaL_getmetafield — a table with
// setmetatable({}, {__name="W"}) renders "got W"), then the light-
// userdata special name (lauxlib.c:199-201 — the error channel's
// spelling; the public type name stays "userdata"), then the standard
// typename (luaL_typename). Missing values never reach gotName: the
// Check* arms answer "no value" directly (probe b07).
func (s *State) gotName(v value.Value) string {
	if mt := s.metaTableOf(v); mt != nil {
		if nm := mt.Get(value.Str("__name")); nm.IsString() {
			return nm.Str()
		}
	}
	if v.Kind() == value.KindLightUserdata {
		return "light userdata"
	}
	return v.TypeName()
}

// metaTableOf mirrors the official metatable resolution (lauxlib.c:197's
// luaL_getmetafield caliber): tables carry per-object metatables,
// userdata the per-object slot, strings the per-type default; every other
// type has no installed default. The resolution is raw — no __metatable
// protection (that belongs to luaB_getmetatable, lbaselib.c).
func (s *State) metaTableOf(v value.Value) *table.Table {
	switch v.Kind() {
	case value.KindTable:
		if t, ok := table.AsTable(v); ok {
			return t.Metatable()
		}
	case value.KindUserdata:
		return runtime.UserdataMetatable(v)
	case value.KindString:
		return s.L.StringMetatable()
	}
	return nil
}
