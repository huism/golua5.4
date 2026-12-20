package lua

import (
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// Type enumerates the Lua basic types with the official LUA_T* numbering
// (lua.h). TypeNone is LUA_TNONE (-1): the type of a missing or invalid
// stack index — not of any value itself. golua54 splits numbers into
// integer and float kinds internally; both present as TypeNumber, the
// official caliber.
type Type int

const (
	TypeNone          Type = iota - 1 // LUA_TNONE (-1)
	TypeNil                           // LUA_TNIL
	TypeBoolean                       // LUA_TBOOLEAN
	TypeLightUserData                 // LUA_TLIGHTUSERDATA
	TypeNumber                        // LUA_TNUMBER
	TypeString                        // LUA_TSTRING
	TypeTable                         // LUA_TTABLE
	TypeFunction                      // LUA_TFUNCTION
	TypeUserData                      // LUA_TUSERDATA
	TypeThread                        // LUA_TTHREAD
)

// TypeName returns the official lua_typename string. Both userdata tags
// share the public name "userdata" (luaT_typenames_, ltm.h:69 — verified
// 5.4.9: type(lightuserdata) == "userdata"; the "light userdata" spelling
// exists only in the error-message channel, lauxlib.c:199-200). TypeNone
// renders "no value" (the luaL_typename caliber, probe 2026-12-18).
func (t Type) TypeName() string {
	switch t {
	case TypeNone:
		return "no value"
	case TypeNil:
		return "nil"
	case TypeBoolean:
		return "boolean"
	case TypeLightUserData, TypeUserData:
		return "userdata"
	case TypeNumber:
		return "number"
	case TypeString:
		return "string"
	case TypeTable:
		return "table"
	case TypeFunction:
		return "function"
	case TypeThread:
		return "thread"
	}
	return "unknown"
}

// typeOf maps an internal kind to its public type. Every defined kind is
// covered; the default arm is an internal-invariant tripwire.
func typeOf(k value.Kind) Type {
	switch k {
	case value.KindNil:
		return TypeNil
	case value.KindBool:
		return TypeBoolean
	case value.KindInt, value.KindFloat:
		return TypeNumber
	case value.KindString:
		return TypeString
	case value.KindTable:
		return TypeTable
	case value.KindFunction:
		return TypeFunction
	case value.KindUserdata:
		return TypeUserData
	case value.KindLightUserdata:
		return TypeLightUserData
	case value.KindThread:
		return TypeThread
	}
	panic("lua: typeOf: unmapped internal kind")
}

// Value is a Lua value exchanged with the host (ADR-0006): a snapshot of
// a stack slot or of a constructor input. Basic kinds carry their payload
// directly; reference kinds (table, function, userdata, thread) keep the
// object identity — two Values wrapping the same object see the same
// mutations. The zero Value is Nil.
//
// API-001 keeps reference kinds opaque here: the type checks and the
// Check* family validate them; the high-level layer (API-002 onward)
// converts them to host-side handles.
type Value struct {
	v value.Value
}

// unwrap exposes the internal value to the State layer.
func (v Value) unwrap() value.Value { return v.v }

// Constructors mirror the official lua_push* value family.

// Nil returns the nil value.
func Nil() Value { return Value{v: value.Nil()} }

// Bool returns a boolean value.
func Bool(b bool) Value { return Value{v: value.Bool(b)} }

// Int returns an integer number value.
func Int(i int64) Value { return Value{v: value.Int(i)} }

// Float returns a float number value.
func Float(f float64) Value { return Value{v: value.Float(f)} }

// Str returns a string value. The content is raw bytes — NUL bytes are
// preserved (the official TString caliber, lstrlib/lstring.c).
func Str(s string) Value { return Value{v: value.Str(s)} }

// Type returns the official lua_type of v.
func (v Value) Type() Type { return typeOf(v.v.Kind()) }

// TypeName returns the official lua_typename string of v.
func (v Value) TypeName() string { return v.Type().TypeName() }

// Type checks — the official lua_is* calibers exactly (see doc.go's
// deviation list): the tag-equality macros (lua.h:384-391) for the plain
// kinds, and the lapi.c function semantics for the coercing ones.

// IsNil reports whether v is nil (lua_isnil, lua.h:387).
func (v Value) IsNil() bool { return v.v.Kind() == value.KindNil }

// IsBoolean reports whether v is a boolean (lua_isboolean, lua.h:388).
func (v Value) IsBoolean() bool { return v.v.Kind() == value.KindBool }

// IsInteger reports whether v is an integer number (lua_isinteger,
// lapi.c:303-306: ttisinteger — floats do not count).
func (v Value) IsInteger() bool { return v.v.Kind() == value.KindInt }

// IsNumber reports the official lua_isnumber caliber (lapi.c:309-313):
// numbers AND strings coercible to numbers — the tonumber macro's
// l_strton arm (lvm.h:51-52).
func (v Value) IsNumber() bool {
	switch v.v.Kind() {
	case value.KindInt, value.KindFloat:
		return true
	case value.KindString:
		_, ok := value.Str2Num(v.v.Str())
		return ok
	}
	return false
}

// IsString reports the official lua_isstring caliber (lapi.c:316-319):
// strings AND numbers (cvt2str = ttisnumber, lvm.h:17).
func (v Value) IsString() bool {
	switch v.v.Kind() {
	case value.KindString, value.KindInt, value.KindFloat:
		return true
	}
	return false
}

// IsTable reports whether v is a table (lua_istable, lua.h:385).
func (v Value) IsTable() bool { return v.v.Kind() == value.KindTable }

// IsFunction reports whether v is a function — Lua closure or native
// (lua_isfunction, lua.h:384). The official lua_iscfunction (lapi.c:297-300)
// distinguishes the native kind; that split arrives with the function
// surface (API-003).
func (v Value) IsFunction() bool { return v.v.Kind() == value.KindFunction }

// IsUserData reports the official lua_isuserdata caliber (lapi.c:322-325):
// full userdata AND light userdata.
func (v Value) IsUserData() bool {
	return v.v.Kind() == value.KindUserdata || v.v.Kind() == value.KindLightUserdata
}

// IsThread reports whether v is a coroutine thread (lua_isthread,
// lua.h:389).
func (v Value) IsThread() bool { return v.v.Kind() == value.KindThread }

// IsFalse reports whether v is nil or boolean false — the official
// l_isfalse caliber (lobject.h) behind lua_toboolean.
func (v Value) IsFalse() bool { return v.v.IsFalse() }

// IsTrue reports whether v is not false — the official lua_toboolean
// caliber: only nil and false are false; 0 and "" are true.
func (v Value) IsTrue() bool { return v.v.IsTrue() }

// Accessors — the official lua_to* conversion chains, including the
// string-coercion arms and the official failure defaults.

// Int converts v as the official lua_tointeger (lapi.c:389-396 → the
// tointeger macro, lvm.h:62-64): integers pass; floats convert when
// exactly integral (F2Ieq — LUA_FLOORN2I's default, lvm.h:35-37); strings
// coerce via l_strton first; anything else — or a float without an integer
// representation — is 0. Probe 2026-12-18 pinned the chain.
func (v Value) Int() int64 {
	if i, ok := v.v.ToInt(value.F2Ieq); ok {
		return i
	}
	if v.v.Kind() == value.KindString {
		if nv, ok := value.Str2Num(v.v.Str()); ok {
			if i, ok := nv.ToInt(value.F2Ieq); ok {
				return i
			}
		}
	}
	return 0
}

// Float converts v as the official lua_tonumber (lapi.c → the tonumber
// macro, lvm.h:51-52 → luaV_tonumber_ with l_strton coercion): integers
// cast to float, floats pass, numeric strings coerce, anything else is 0.
func (v Value) Float() float64 {
	switch v.v.Kind() {
	case value.KindFloat:
		return v.v.Float()
	case value.KindInt:
		return float64(v.v.Int())
	case value.KindString:
		if nv, ok := value.Str2Num(v.v.Str()); ok {
			if nv.Kind() == value.KindInt {
				return float64(nv.Int())
			}
			return nv.Float()
		}
	}
	return 0
}

// Str converts v as the official lua_tostring (lapi.c's lua_tolstring
// chain): strings pass through; numbers format via the official
// tostringbuff rules (value.NumberToString — integers decimal, floats
// "%.14g" with the ".0" suffix rule); anything else is "" (the official
// NULL arm — cvt2str = ttisnumber, lvm.h:17).
func (v Value) Str() string {
	switch v.v.Kind() {
	case value.KindString:
		return v.v.Str()
	case value.KindInt, value.KindFloat:
		return value.NumberToString(v.v)
	}
	return ""
}

// Bool converts v as the official lua_toboolean (lapi.c: !l_isfalse):
// only nil and false are false.
func (v Value) Bool() bool { return !v.v.IsFalse() }

// Userdata extracts the host payload of a userdata value — the official
// lua_touserdata/getudatamem caliber (lapi.c:456-459 + lobject.h:493: the block cast of a
// userdata; the public form hands back the Go payload NewUserdata stored).
// ok is false for any other value — including light userdata (the
// official light userdata is a raw pointer value with no Go-payload
// channel; golua54's host payloads live on full userdata, userdata.go).
func (v Value) Userdata() (any, bool) {
	u, ok := runtime.UserDataObjOf(v.v)
	if !ok {
		return nil, false
	}
	return u.Data, true
}
