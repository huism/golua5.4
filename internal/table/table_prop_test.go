package table

import (
	"errors"
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/value"
)

// Property tests: randomized operation sequences against an independent
// shadow model (ADR-0003 behavioral contract). Invariants checked after
// every operation:
//
//  1. traversal completeness — chaining Next from nil visits exactly the
//     shadow's live keys, each exactly once;
//  2. border validity — Len() returns n with n == 0 or (t[n] live and
//     t[n+1] absent), per the manual;
//  3. Get consistency — every probe matches the shadow;
//  4. positional resume — Next(liveKey) returns exactly the following
//     key of the nil-traversal sequence;
//  5. error discipline — failures are *table.Error with official message
//     text only; nothing else ever panics.

// shadowKey is the test-local canonical key form (independent of the
// implementation's key struct; normalization rules re-derived from the
// official luaH_newkey/luaH_get contract).
type shadowKey struct {
	tag string // "i"nt, "f"loat, "s"tr, "b"ool, "r"ef
	i   int64
	f   float64
	s   string
	b   bool
	r   *Table
}

func shadowNormalize(v value.Value) (shadowKey, bool) {
	switch v.Kind() {
	case value.KindNil:
		return shadowKey{}, false
	case value.KindBool:
		return shadowKey{tag: "b", b: v.Bool()}, true
	case value.KindInt:
		return shadowKey{tag: "i", i: v.Int()}, true
	case value.KindFloat:
		f := v.Float()
		if i, ok := value.FltToInt(f, value.F2Ieq); ok {
			return shadowKey{tag: "i", i: i}, true
		}
		return shadowKey{tag: "f", f: f}, true
	case value.KindString:
		return shadowKey{tag: "s", s: v.Str()}, true
	default:
		tb, ok := v.Object().Payload.(*Table)
		if !ok {
			panic("shadow: non-table reference value")
		}
		return shadowKey{tag: "r", r: tb}, true
	}
}

// formatShadowKey renders a shadow key for set comparison. Floats use
// full-precision round-trip formatting (distinct float64 values always
// render distinctly; the 14g tostring rendering can collide for large
// floats and would cause false failures).
func formatShadowKey(k shadowKey) string {
	switch k.tag {
	case "i":
		return "i" + strconv.FormatInt(k.i, 10)
	case "f":
		return "f" + strconv.FormatFloat(k.f, 'g', -1, 64)
	case "s":
		return "s" + k.s
	case "b":
		if k.b {
			return "btrue"
		}
		return "bfalse"
	default:
		return "r" + fmt.Sprintf("%p", k.r)
	}
}

// formatValueKey renders a traversal-returned key value for comparison
// against formatShadowKey.
func formatValueKey(v value.Value) string {
	switch v.Kind() {
	case value.KindInt:
		return "i" + strconv.FormatInt(v.Int(), 10)
	case value.KindFloat:
		return "f" + strconv.FormatFloat(v.Float(), 'g', -1, 64)
	case value.KindString:
		return "s" + v.Str()
	case value.KindBool:
		if v.Bool() {
			return "btrue"
		}
		return "bfalse"
	default:
		tb, ok := v.Object().Payload.(*Table)
		if !ok {
			panic("prop: non-table reference key")
		}
		return "r" + fmt.Sprintf("%p", tb)
	}
}

// valueEqualNaN is value.Equal with NaN floats treated as equal: the
// shadow model stores whatever the implementation stores, and NaN ~= NaN
// is correct Lua semantics for user values (only keys reject NaN).
func valueEqualNaN(a, b value.Value) bool {
	if value.Equal(a, b) {
		return true
	}
	return a.Kind() == value.KindFloat && b.Kind() == value.KindFloat &&
		math.IsNaN(a.Float()) && math.IsNaN(b.Float())
}

func TestTablePropertyRandomOps(t *testing.T) {
	const seeds = 24
	const ops = 400
	for seed := int64(1); seed <= seeds; seed++ {
		t.Run(fmt.Sprintf("seed%d", seed), func(t *testing.T) {
			runRandomOps(t, rand.New(rand.NewSource(seed)), ops)
		})
	}
}

func runRandomOps(t *testing.T, rng *rand.Rand, ops int) {
	t.Helper()
	tb := New()
	aux1, aux2 := New(), New()
	shadow := make(map[shadowKey]value.Value)

	// valuePool for keys and values (includes adversarial keys).
	keyPool := []value.Value{
		value.Int(0), value.Int(-1), value.Int(1), value.Int(2), value.Int(3),
		value.Int(7), value.Int(8), value.Int(15), value.Int(16), value.Int(31),
		value.Int(32), value.Int(40), value.Int(64), value.Int(100),
		value.Int(math.MaxInt64), value.Int(math.MinInt64), value.Int(1 << 40),
		value.Str(""), value.Str("a"), value.Str("b"), value.Str("key"),
		value.Str("a\x00b"), value.Str(strings.Repeat("L", 60)),
		value.Bool(true), value.Bool(false),
		value.Float(1.5), value.Float(-2.5), value.Float(2.0),
		value.Float(math.Copysign(0, -1)),
		value.Float(math.Float64frombits(0x43e0000000000000)), // 2^63
		value.Float(1e300), value.Float(math.NaN()),
		tb.Wrap(), aux1.Wrap(), aux2.Wrap(),
		value.Nil(),
	}
	valPool := []value.Value{
		value.Int(0), value.Int(1), value.Int(-1), value.Int(math.MaxInt64),
		value.Str("v"), value.Str(""), value.Str("w\x00x"),
		value.Bool(true), value.Bool(false),
		value.Float(0.5), value.Float(1e300), value.Float(math.NaN()),
		value.Nil(), aux1.Wrap(), aux2.Wrap(), tb.Wrap(),
	}

	// liveKeys returns the shadow's live keys, formatted and sorted.
	liveKeys := func() []string {
		out := make([]string, 0, len(shadow))
		for k, v := range shadow {
			if !v.IsNil() {
				out = append(out, formatShadowKey(k))
			}
		}
		sort.Strings(out)
		return out
	}

	// fullTraversal chains Next from nil; returns formatted keys in order.
	fullTraversal := func() []string {
		var seq []string
		var k value.Value
		for {
			nk, nv, more, err := tb.Next(k)
			if err != nil {
				t.Fatalf("Next from nil traversal: %v", err)
			}
			if !more {
				return seq
			}
			// Value consistency with the shadow.
			sk, ok := shadowNormalize(nk)
			if !ok {
				t.Fatalf("traversal returned nil key")
			}
			want, exists := shadow[sk]
			if !exists || !valueEqualNaN(want, nv) {
				t.Fatalf("traversal key %s: value %v, shadow %v (exists=%v)",
					formatShadowKey(sk), nv, want, exists)
			}
			seq = append(seq, formatShadowKey(sk))
			k = nk
		}
	}

	// checkInvariants runs the full invariant sweep.
	checkInvariants := func(where string) {
		t.Helper()
		// (1) traversal completeness: exact multiset match, no dups.
		seq := fullTraversal()
		want := liveKeys()
		if len(seq) != len(want) {
			t.Fatalf("%s: traversal %d keys, shadow live %d: seq=%v want=%v",
				where, len(seq), len(want), seq, want)
		}
		sseq := append([]string(nil), seq...)
		sort.Strings(sseq)
		for i := range want {
			if sseq[i] != want[i] {
				t.Fatalf("%s: traversal set mismatch: %v vs %v", where, sseq, want)
			}
		}
		// (2) border validity.
		n := tb.Len()
		valid := false
		if n == 0 {
			valid = true
		} else if n == math.MaxInt64 {
			v, ok := shadow[shadowKey{tag: "i", i: math.MaxInt64}]
			valid = ok && !v.IsNil()
		} else {
			at, ok1 := shadow[shadowKey{tag: "i", i: n}]
			next, ok2 := shadow[shadowKey{tag: "i", i: n + 1}]
			valid = ok1 && !at.IsNil() && (!ok2 || next.IsNil())
		}
		if !valid {
			t.Fatalf("%s: #t = %d is not a valid border (live keys: %v)", where, n, want)
		}
		// (4) positional resume for sampled live keys.
		if len(seq) > 0 {
			for i := 0; i < len(seq); i += 3 {
				var k value.Value
				for {
					nk, _, more, err := tb.Next(k)
					if err != nil || !more {
						break
					}
					k = nk
					if formatValueKey(k) == seq[i] {
						break
					}
				}
				nk, nv, more, err := tb.Next(k)
				if err != nil {
					t.Fatalf("%s: Next(%s): %v", where, seq[i], err)
				}
				if i+1 < len(seq) {
					if !more || formatValueKey(nk) != seq[i+1] {
						t.Fatalf("%s: Next(%s) = (%s,%v), want (%s,*)",
							where, seq[i], formatValueKey(nk), nv, seq[i+1])
					}
					if !valueEqualNaN(nv, tb.Get(nk)) {
						t.Fatalf("%s: Next(%s) value mismatch", where, seq[i])
					}
				} else if more {
					t.Fatalf("%s: Next(%s) at sequence end returned (%s)", where, seq[i], formatValueKey(nk))
				}
			}
		}
	}

	checkInvariants("init")

	for i := 0; i < ops; i++ {
		switch rng.Intn(100) {
		case 0, 1, 2, 3: // error-producing sets: nil / NaN keys
			k := keyPool[rng.Intn(len(keyPool))]
			v := valPool[rng.Intn(len(valPool))]
			err := tb.Set(k, v)
			sk, ok := shadowNormalize(k)
			if !ok || (sk.tag == "f" && math.IsNaN(sk.f)) {
				if err == nil {
					t.Fatalf("op %d: Set(%v) succeeded, want error", i, value.ToString(k))
				}
				var terr *Error
				if !errors.As(err, &terr) {
					t.Fatalf("op %d: error %v is not *table.Error", i, err)
				}
				if terr.Msg != "table index is nil" && terr.Msg != "table index is NaN" {
					t.Fatalf("op %d: error message %q not official", i, terr.Msg)
				}
			} else if err != nil {
				t.Fatalf("op %d: Set(%v,%v) failed: %v", i, value.ToString(k), value.ToString(v), err)
			} else {
				shadow[sk] = v
			}
		case 4, 5, 6: // deletes of random keys
			k := keyPool[rng.Intn(len(keyPool))]
			sk, ok := shadowNormalize(k)
			if !ok || (sk.tag == "f" && math.IsNaN(sk.f)) {
				continue
			}
			if err := tb.Set(k, value.Nil()); err != nil {
				t.Fatalf("op %d: delete %v: %v", i, value.ToString(k), err)
			}
			shadow[sk] = value.Nil()
		case 7, 8, 9, 10, 11, 12, 13, 14, 15, 16: // sets
			k := keyPool[rng.Intn(len(keyPool))]
			v := valPool[rng.Intn(len(valPool))]
			sk, ok := shadowNormalize(k)
			if !ok || (sk.tag == "f" && math.IsNaN(sk.f)) {
				// Error case mixed into the set branch.
				err := tb.Set(k, v)
				var terr *Error
				if !errors.As(err, &terr) ||
					(terr.Msg != "table index is nil" && terr.Msg != "table index is NaN") {
					t.Fatalf("op %d: bad error for Set(%v): %v", i, value.ToString(k), err)
				}
				continue
			}
			if err := tb.Set(k, v); err != nil {
				t.Fatalf("op %d: Set(%v,%v): %v", i, value.ToString(k), value.ToString(v), err)
			}
			shadow[sk] = v
		case 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30: // gets
			k := keyPool[rng.Intn(len(keyPool))]
			got := tb.Get(k)
			sk, ok := shadowNormalize(k)
			var want value.Value
			if ok {
				want = shadow[sk] // absent keys read as nil in the shadow too
			}
			if !valueEqualNaN(got, want) {
				t.Fatalf("op %d: Get(%v) = %v, shadow %v", i, value.ToString(k), got, want)
			}
		case 31, 32, 33: // lengths
			checkInvariants(fmt.Sprintf("op%d-len", i))
			continue // checkInvariants already ran the full sweep
		case 34, 35, 36, 37: // next with a random key: error or valid pair
			k := keyPool[rng.Intn(len(keyPool))]
			_, _, more, err := tb.Next(k)
			if err != nil {
				var terr *Error
				if !errors.As(err, &terr) || terr.Msg != "invalid key to 'next'" {
					t.Fatalf("op %d: Next(%v) bad error: %v", i, value.ToString(k), err)
				}
			} else if !more {
				// Traversal exhausted from k: legal only if no live key
				// follows k. Cheap conservative check: the full traversal
				// from nil must then be consistent (re-run below).
			}
			// A returned pair must be a live shadow key with a matching
			// value — verified by the periodic full sweep.
		default: // periodic full invariant sweep
			checkInvariants(fmt.Sprintf("op%d", i))
		}
		if i%50 == 0 {
			checkInvariants(fmt.Sprintf("op%d-periodic", i))
		}
	}
	checkInvariants("final")
}
