// Package value implements the Lua 5.4 value representation (ADR-0002):
// an explicit tagged struct with no unsafe and no NaN-boxing.
//
// A Value carries a type tag plus union storage: numbers split into
// KindInt (int64) and KindFloat (float64) per Lua 5.3+ core semantics;
// strings and reference kinds (function/userdata/light userdata/thread/
// table) live in a heap-allocated Object so the Lua-layer GC can track
// them (light userdata excepted: its object is never chained — see
// KindLightUserdata).
//
// Arithmetic, comparison and conversion primitives here mirror the official
// lvm.c/lobject.c/lvm.h semantics verified against the Lua 5.4.9 reference
// (integer overflow wraps two's-complement; luaV_idiv/luaV_mod special-case
// divisors -1 and 0; int/float comparisons use the exact l_intfitsf rule;
// number parsing follows luaO_str2num including hex-integer wraparound).
// String-to-number coercion in arithmetic ("10" + 5) is NOT a VM primitive:
// the official implementation provides it through the stdlib string
// metatable (lstrlib.c), so it belongs to the runtime/stdlib layer.
package value

import "github.com/huism/golua54/internal/gc"

// Kind enumerates the Lua basic types. Number is split into KindInt and
// KindFloat (the official LUA_VNUMINT/LUA_VNUMFLT variants); both report
// the type name "number".
type Kind uint8

const (
	KindNil           Kind = iota // nil
	KindBool                      // boolean (stored false/true in Int storage)
	KindInt                       // integer number (int64)
	KindFloat                     // float number (float64)
	KindString                    // string (bytes, may contain NUL)
	KindFunction                  // Go/Lua function object
	KindUserdata                  // userdata object
	KindLightUserdata             // light userdata (STD-009: the official
	// LUA_TLIGHTUSERDATA — a bare pointer with no GC header (lobject.h).
	// The PUBLIC type name is "userdata" (luaT_typenames_, ltm.h:69 —
	// verified against 5.4.9: type(debug.upvalueid(f,1)) == "userdata");
	// only the error-message channel distinguishes it (luaL_typeerror's
	// special "light userdata" arm, lauxlib.c:199-200). Objects of this
	// kind are never chained into the Lua-layer GC and never traced
	// (runtime markObject's early return): their reclamation rides the Go
	// GC through the owning Go field, matching the official's non-GC raw
	// pointer caliber. The sole creator is the runtime's upvalue-id token
	// (debug.upvalueid), one cached object per Upvalue.
	KindThread // coroutine thread object
	KindTable  // table object
)

// typeName maps kinds to the official lua_typename strings.
var typeName = [...]string{
	KindNil:           "nil",
	KindBool:          "boolean",
	KindInt:           "number",
	KindFloat:         "number",
	KindString:        "string",
	KindFunction:      "function",
	KindUserdata:      "userdata",
	KindLightUserdata: "userdata", // luaT_typenames_: both userdata tags
	// share the public name (verified 5.4.9: type(lightuserdata) ==
	// "userdata"); the "light userdata" spelling exists ONLY in the
	// luaL_typeerror message channel (lauxlib.c:199-200).
	KindThread: "thread",
	KindTable:  "table",
}

// TypeName returns the official type name of k.
func TypeName(k Kind) string {
	if k > KindTable {
		return "unknown"
	}
	return typeName[k]
}

// Object is a heap-allocated Lua object (ADR-0002). Strings keep their
// content and a lazily computed hash cache; reference kinds keep their
// concrete payload in Payload (set by the owning package — runtime.Table,
// runtime.Function, ... — as an untyped pointer to avoid import cycles;
// the Go GC still tracks it, Lua-layer reachability is managed per ADR-0004).
//
// GC header (GC-001): every Object carries the official CommonHeader's GC
// record (internal/gc.Header). Chaining into the group allgc and accounting
// happen at container-write chokepoints (design D, docs/TASKS.md GC-001:
// the pure constructors below have no State context) plus a lazy net when
// the collector first observes the object; an unchained object is invisible
// to Lua-level collection and reclamation falls to the Go GC (registered
// deviation).
type Object struct {
	t       Kind   // object kind: KindString or a reference kind
	s       string // string content (KindString only); bytes, NUL allowed
	hash    uint64 // cached string hash; 0 means "not computed yet"
	Payload any    // concrete payload for reference kinds
	// Metatable is the per-object metatable slot — the official Udata.
	// metatable (lobject.h:463). Tables carry theirs INSIDE *table.Table (the
	// official Table.metatable); userdata carries it here. Typed *table.Table
	// owned by the runtime/vm layer (the gc-leaf `any` precedent:
	// gc.Group.StringMeta/Registry); the GC's userdata traversal marks it
	// (traverseudata, lgc.c:569-577) and the metamethod lookups read it
	// (luaT_gettmbyobj, ltm.c:71-84). Strings use the type-global default
	// slot instead (runtime State.StringMetatable — no per-object metatable);
	// every other kind carries nil.
	Metatable any
	GC        gc.Header
}

// Kind returns the object's kind.
func (o *Object) Kind() Kind { return o.t }

// String returns the content of a string object.
func (o *Object) String() string { return o.s }

// Hash returns the cached content hash of a string object, computing and
// storing it on first use. Hash values are implementation-defined (the
// official seed-based hash is not observable from Lua); 0 is the "empty"
// sentinel, so a computed hash of 0 is simply recomputed on next access,
// matching the official strategy.
func (o *Object) Hash() uint64 {
	if o.hash == 0 {
		o.hash = hashString(o.s)
		// A computed hash of 0 stays 0: it is simply recomputed on next
		// access, exactly like the official empty-hash sentinel strategy.
	}
	return o.hash
}

// Value is a Lua value: a type tag plus union storage (ADR-0002).
// It is copied by assignment; reference kinds share the *Object.
type Value struct {
	t Kind
	i int64   // integer storage (KindInt, KindBool 0/1)
	f float64 // float storage (KindFloat)
	o *Object // heap object (KindString and reference kinds)
}

// Nil returns the nil value.
func Nil() Value { return Value{t: KindNil} }

// Bool returns a boolean value.
func Bool(b bool) Value {
	v := Value{t: KindBool}
	if b {
		v.i = 1
	}
	return v
}

// Int returns an integer number value.
func Int(i int64) Value { return Value{t: KindInt, i: i} }

// Float returns a float number value.
func Float(f float64) Value { return Value{t: KindFloat, f: f} }

// Str returns a string value wrapping s in a fresh Object. Strings compare
// by content (official equality is content-based; interning is a runtime
// optimization decided later per ADR-0002).
func Str(s string) Value { return Value{t: KindString, o: &Object{t: KindString, s: s}} }

// Ref returns a value of the object's kind referencing o. o must be a
// reference-kind object (function/userdata/light userdata/thread/table).
func Ref(o *Object) Value { return Value{t: o.t, o: o} }

// NewRefObject allocates a reference-kind object (function/userdata/
// light userdata/thread/table) carrying payload — the concrete Go object
// owned by the package implementing that kind. Per the ADR-0002 invariant
// exactly one object is allocated per Lua object, so object pointers are
// valid identity for reference comparison and table keys.
func NewRefObject(kind Kind, payload any) *Object {
	return &Object{t: kind, Payload: payload}
}

// Kind returns the value's type tag.
func (v Value) Kind() Kind { return v.t }

// IsNil reports whether v is nil.
func (v Value) IsNil() bool { return v.t == KindNil }

// IsBool reports whether v is a boolean.
func (v Value) IsBool() bool { return v.t == KindBool }

// IsNumber reports whether v is an integer or float number.
func (v Value) IsNumber() bool { return v.t == KindInt || v.t == KindFloat }

// IsString reports whether v is a string.
func (v Value) IsString() bool { return v.t == KindString }

// IsFalse reports official falsiness: only nil and false are false.
func (v Value) IsFalse() bool {
	return v.t == KindNil || (v.t == KindBool && v.i == 0)
}

// IsTrue reports official truthiness: everything except nil and false.
func (v Value) IsTrue() bool { return !v.IsFalse() }

// Bool returns the boolean payload. Precondition: v.IsBool().
func (v Value) Bool() bool { return v.i != 0 }

// Int returns the integer payload. Precondition: v.t == KindInt.
func (v Value) Int() int64 { return v.i }

// Float returns the float payload. Precondition: v.t == KindFloat.
func (v Value) Float() float64 { return v.f }

// Str returns the string content. Precondition: v.IsString().
func (v Value) Str() string { return v.o.s }

// Object returns the heap object. Precondition: v is KindString or a
// reference kind.
func (v Value) Object() *Object { return v.o }

// TypeName returns the official type name of v ("number" for both number
// variants).
func (v Value) TypeName() string { return TypeName(v.t) }

// ToString converts v to its official tostring() representation for the
// kinds the Value layer owns: nil -> "nil", boolean -> "true"/"false",
// numbers via the official tostringbuff rules (see NumberToString), strings
// to their content. Reference kinds (function/userdata/thread/table) are
// formatted by the runtime layer, which knows object addresses; ToString
// panics on them (internal invariant — never route user data here).
func ToString(v Value) string {
	switch v.t {
	case KindNil:
		return "nil"
	case KindBool:
		if v.i != 0 {
			return "true"
		}
		return "false"
	case KindInt, KindFloat:
		return NumberToString(v)
	case KindString:
		return v.o.s
	default:
		panic("value.ToString: reference kinds require runtime formatting")
	}
}
