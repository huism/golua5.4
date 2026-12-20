package compiler

import (
	"math"

	"github.com/huism/golua54/internal/value"
)

// Constant pool (official lcode.c:544-654: addk + the typed adders).
//
// The official caches constant positions in the scanner's table (ls->h),
// which ALL functions of a chunk share: an index cached by one function
// can be stale for another ("entering or exiting a function can make some
// indices wrong"). Reuse therefore revalidates: the cached index must be
// within the current function's pool AND hold a value of the same type tag
// that raw-equals the new one; otherwise a fresh entry is appended and the
// cache slot overwritten. The observable contract is the pool contents and
// the instruction indices — both reproduced here (verified against official
// luac -l listings, including the cross-function staleness scenario).
//
// Keys cannot be raw values: nil is not a valid table key (the official
// uses the table object itself as a unique key), and integral float keys
// would collide with integer keys (luaH_newkey normalizes integral floats
// to integers). numberK therefore builds an alternative key for integral
// floats — the smallest power-of-two fraction still significant at the
// value's scale (2^-52 for doubles): k = (v == 0) ? q : r + r*q. At worst
// this wastes an entry with a duplicate; it never loses correctness,
// because addk revalidates the stored value, not the key.

// constKey kinds.
const (
	keyNil uint8 = iota
	keyBool
	keyInt
	keyFloat // only non-integral, non-NaN floats reach this form
	keyString
)

// constKey is the canonical cache key of a constant (the Go equivalent of
// the official table lookup key: normalized integral floats, content-equal
// strings, exact integers).
type constKey struct {
	kind uint8
	b    bool
	i    int64
	f    float64
	s    string
}

// keyFor builds the canonical cache key of a constant value. It reports
// false for NaN floats — the official luaH_newkey raises "table index is
// NaN" for NaN keys (unreachable from source: the lexer produces no NaN
// literals and constfolding refuses NaN results, lcode.c:1370-1372).
func keyFor(v value.Value) (constKey, bool) {
	switch v.Kind() {
	case value.KindNil:
		return constKey{kind: keyNil}, true
	case value.KindBool:
		return constKey{kind: keyBool, b: v.Bool()}, true
	case value.KindInt:
		return constKey{kind: keyInt, i: v.Int()}, true
	case value.KindFloat:
		f := v.Float()
		if math.IsNaN(f) {
			return constKey{}, false
		}
		if i, ok := value.FltToInt(f, value.F2Ieq); ok {
			// luaH_newkey normalization: an integral float key is
			// inserted as an integer key.
			return constKey{kind: keyInt, i: i}, true
		}
		return constKey{kind: keyFloat, f: f}, true
	case value.KindString:
		return constKey{kind: keyString, s: v.Str()}, true
	}
	return constKey{}, false // no other kind is a constant
}

// addk returns the pool index of value v for the current function, adding
// a new entry when needed (official addk, lcode.c:544-573). key is the
// canonical cache key (the official passes a TValue key built by the
// caller: the value itself, or the integral-float alternative).
func (c *Compiler) addk(fs *FuncState, key constKey, v value.Value) int {
	if idx, ok := c.kmap[key]; ok {
		k := idx
		// Reuse only when the cached index still points at an equal value
		// of the same type tag in the CURRENT function's pool
		// (official: k < fs->nk && ttypetag == ttypetag &&
		// luaV_rawequalobj).
		if k < len(fs.f.K) && fs.f.K[k].Kind() == v.Kind() && rawEqual(fs.f.K[k], v) {
			return k
		}
	}
	// Constant not found; create a new entry.
	k := len(fs.f.K)
	fs.f.K = append(fs.f.K, v)
	c.kmap[key] = k
	return k
}

// rawEqual compares two same-tag constants (official luaV_rawequalobj,
// restricted to the same-tag case addk guarantees). Go float == matches C
// semantics here: NaN != NaN, +0.0 == -0.0.
func rawEqual(a, b value.Value) bool {
	switch a.Kind() {
	case value.KindInt:
		return a.Int() == b.Int()
	case value.KindFloat:
		return a.Float() == b.Float()
	case value.KindString:
		return a.Str() == b.Str()
	case value.KindBool:
		return a.Bool() == b.Bool()
	default: // nil
		return true
	}
}

// stringK adds a string to the pool (official stringK, lcode.c:576-584).
// The official keys on the interned TString (pointer equality via
// luaS_newlstr); content equality is the equivalent here.
func (c *Compiler) stringK(fs *FuncState, s string) int {
	if c.err != nil {
		return -1
	}
	return c.addk(fs, constKey{kind: keyString, s: s}, value.Str(s))
}

// intK adds an integer to the pool (official luaK_intK, lcode.c:586-600).
func (c *Compiler) intK(fs *FuncState, i int64) int {
	if c.err != nil {
		return -1
	}
	return c.addk(fs, constKey{kind: keyInt, i: i}, value.Int(i))
}

// numberK adds a float to the pool (official luaK_numberK, lcode.c:603-623).
// Integral values get the alternative key (r + r*2^-52, or 2^-52 for zero)
// so they cannot collide with integer keys; the stored value stays the
// original float. NaN fails the key build with the official
// "table index is NaN" error (unreachable from source — see keyFor).
func (c *Compiler) numberK(fs *FuncState, r float64) int {
	if c.err != nil {
		return -1
	}
	key := constKey{kind: keyFloat, f: r}
	if ik, ok := value.FltToInt(r, value.F2Ieq); ok {
		// must build an alternative key
		const q = 0x1p-52 // 2^(-MANT_DIG+1), MANT_DIG = 53 (official ldexp(1.0, -nbm+1))
		var k float64
		if ik == 0 {
			k = q
		} else {
			k = r + r*q
		}
		var ok2 bool
		key, ok2 = keyFor(value.Float(k))
		if !ok2 {
			c.fail("table index is NaN")
			return -1
		}
		// The alternative key may itself be integral (large magnitudes),
		// in which case keyFor normalized it to an integer key — exactly
		// like the official luaH_newkey; addk's tag check then keeps
		// integer and float entries apart.
	}
	if key.kind == keyFloat && math.IsNaN(key.f) {
		c.fail("table index is NaN")
		return -1
	}
	return c.addk(fs, key, value.Float(r))
}

// boolF adds false to the pool (official boolF, lcode.c:626-634).
func (c *Compiler) boolF(fs *FuncState) int {
	if c.err != nil {
		return -1
	}
	return c.addk(fs, constKey{kind: keyBool, b: false}, value.Bool(false))
}

// boolT adds true to the pool (official boolT, lcode.c:636-644).
func (c *Compiler) boolT(fs *FuncState) int {
	if c.err != nil {
		return -1
	}
	return c.addk(fs, constKey{kind: keyBool, b: true}, value.Bool(true))
}

// nilK adds nil to the pool (official nilK, lcode.c:646-657). Nil cannot
// be a table key, so the official uses the scanner table itself as the
// unique key; the keyNil sentinel plays that role here.
func (c *Compiler) nilK(fs *FuncState) int {
	if c.err != nil {
		return -1
	}
	return c.addk(fs, constKey{kind: keyNil}, value.Nil())
}
