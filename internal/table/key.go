package table

import (
	"github.com/huism/golua54/internal/value"
)

// keyTag identifies the Lua type class of a table key. The official
// equalkey (ltable.c) requires the raw type tag to match, so integer key
// 2 never matches float key 2.0 inside a hash lookup. Key normalization
// in Set/Get (luaH_newkey/luaH_get float->int coercion via F2Ieq)
// guarantees integral floats never exist as stored keys, so the tag
// separation is observable only through Next(), which deliberately does
// NOT normalize (official findindex only accepts ttisinteger keys
// positionally; every other key goes through getgeneric with tag-exact
// matching — verified by probe p30: next(t, 2.0) on a table holding
// integer key 2 raises "invalid key to 'next'").
type keyTag uint8

const (
	keyInt   keyTag = iota // integer key (int64)
	keyFloat               // float key: non-integral, or outside int64 range (e.g. 2^63)
	keyStr                 // string key (content-based, NUL bytes allowed)
	keyBool                // boolean key (false != true, distinct variants)
	keyRef                 // reference key (function/userdata/thread/table): object identity
)

// key is the canonical, hashable form of a Lua table key (ADR-0003).
// Exactly one field is meaningful per tag; the others stay zero, so Go's
// synthesized struct hashing and equality give precisely the official
// equalkey semantics: same tag required, then value comparison —
// integers by value, floats by == (NaN never matches, and NaN keys can
// never be stored), strings by content (two distinct Objects with equal
// content are the same key), booleans by value, references by object
// pointer (the ADR-0002 invariant of one Object per Lua object).
type key struct {
	t keyTag
	i int64         // keyInt: the integer; keyBool: 0 (false) / 1 (true)
	f float64       // keyFloat: never integral-in-range, never ±0, never NaN
	s string        // keyStr: content bytes
	o *value.Object // keyRef: identity
}

// normalizeKey converts a Lua value to its canonical key form, applying
// the official key normalization rules (luaH_newkey / luaH_get):
//   - integral floats within int64 range (F2Ieq) become integer keys —
//     this includes -0.0 -> 0 (probe p26: t[-0.0] and t[0] share a slot);
//   - nil has no key form (ok=false); Set reports the official
//     "table index is nil" error, Get yields nil;
//   - other floats (non-integral, or outside int64 range such as 2^63)
//     remain float keys (probe p26: t[2^63] is a distinct float key);
//   - NaN is rejected by the caller (Set) or simply never matches (Get);
//     normalizeKey itself does not test for it, keeping the float branch
//     a single F2Ieq probe.
func normalizeKey(v value.Value) (key, bool) {
	switch v.Kind() {
	case value.KindNil:
		return key{}, false
	case value.KindBool:
		k := key{t: keyBool}
		if v.Bool() {
			k.i = 1
		}
		return k, true
	case value.KindInt:
		return key{t: keyInt, i: v.Int()}, true
	case value.KindFloat:
		f := v.Float()
		if i, ok := value.FltToInt(f, value.F2Ieq); ok {
			return key{t: keyInt, i: i}, true
		}
		return key{t: keyFloat, f: f}, true
	case value.KindString:
		return key{t: keyStr, s: v.Str()}, true
	default:
		// Reference kinds: identity by the shared *Object.
		return key{t: keyRef, o: v.Object()}, true
	}
}

// keyValue reconstructs the Lua value for k. String keys produce a fresh
// Object (strings compare by content, so identity does not matter);
// reference keys reuse the stored object, preserving identity.
func (k key) keyValue() value.Value {
	switch k.t {
	case keyInt:
		return value.Int(k.i)
	case keyFloat:
		return value.Float(k.f)
	case keyStr:
		return value.Str(k.s)
	case keyBool:
		return value.Bool(k.i != 0)
	default:
		return value.Ref(k.o)
	}
}
