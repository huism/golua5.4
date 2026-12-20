package mathlib

// The xoshiro256** pseudo-random number generator engine — a verbatim mirror
// of lmathlib.c:246-666 (Lua 5.4.9). Lua 5.4 replaced the 5.3 rand() with a
// 64-bit-state xoshiro256** generator. This port uses Go's uint64 throughout
// (the official 64-bit path: Rand64 = unsigned long, SRand64 = long, and
// FIGS = l_floatatt(MANT_DIG) = DBL_MANT_DIG = 53 because 53 <= 64).
//
// Fidelity points pinned by the m06 golden battery (captured from the
// official 5.4.9 build, md5-verified):
//   - nextrand is drawn BEFORE math.random's argument switch, so even a
//     failed call (wrong number of arguments) advances the state — the
//     battery's "reseed(1,2); pcall(random,1,2,3); random()" yields the
//     SECOND sequence value, not the first.
//   - setseed loads [n1, 0xff, n2, 0] (0xff avoids the all-zero state) and
//     discards 16 outputs to spread the seed.
//   - random(0) returns the full 64-bit draw reinterpreted as a SIGNED
//     integer (negative values appear); random(lo,up) projects with unbiased
//     rejection sampling onto a Mersenne lim >= up-lo.
//   - randomseed(n1,n2) returns the two seeds; the default (no-arg) seed is
//     time+address and NOT reproducible.

import (
	"reflect"
	"time"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// RanState is the official RanState: four Rand64 words. It lives in the
// FULL userdata the official setrandfunc allocates (lmathlib.c:659-664 —
// lua_newuserdatauv(L, sizeof(RanState), 0)), shared as upvalue 1 by the
// random/randomseed C closures (KI-030 closure, 2026-12-18): the debug
// library observes it (m09 battery — type(ud) = "userdata", no metatable,
// one shared state across the two closures).
type RanState [4]uint64

const (
	figs        = 53        // DBL_MANT_DIG: mantissa bits of a double
	shift64Figs = 64 - figs // 11: bits I2d throws away
)

// scaleFIG = 2^(-FIGS) = 0.5 / 2^(FIGS-1) (lmathlib.c:349), i.e. 2^-53.
var scaleFIG = 0.5 / float64(uint64(1)<<52)

// rotl rotates x left by n bits (lmathlib.c:316-318). trim64 is the identity
// on Go's uint64, so the official's masking is a no-op here.
func rotl(x uint64, n int) uint64 {
	return (x << n) | (x >> (64 - n))
}

// nextrand advances the state and returns the next 64-bit output: the
// xoshiro256** scrambler res = rotl(state[1]*5, 7) * 9 (lmathlib.c:320-331).
func nextrand(state *RanState) uint64 {
	state0 := state[0]
	state1 := state[1]
	state2 := state[2] ^ state0
	state3 := state[3] ^ state1
	res := rotl(state1*5, 7) * 9
	state[0] = state0 ^ state3
	state[1] = state1 ^ state2
	state[2] = state2 ^ (state1 << 17)
	state[3] = rotl(state3, 45)
	return res
}

// i2d converts a 64-bit random value into a float in [0,1): take the top
// FIGS bits, reinterpret them as a signed 53-bit quantity, scale by 2^-FIGS,
// and correct the two's-complement sign when negative (lmathlib.c:351-358).
func i2d(x uint64) float64 {
	sx := int64(x >> shift64Figs)
	res := float64(sx) * scaleFIG
	if sx < 0 {
		res += 1.0 // correct the two's complement if negative
	}
	return res
}

// project maps the 64-bit random value ran onto [0, n] uniformly. When n+1 is
// a power of two the mask is exact; otherwise lim is the smallest Mersenne
// number >= n and the masked draw is retried until it lands in [0, n]
// (unbiased rejection sampling, lmathlib.c:549-571). The >>32 fold is present
// because the official integer type is 64 bits.
func project(ran uint64, n uint64, state *RanState) uint64 {
	if (n & (n + 1)) == 0 { // is 'n + 1' a power of 2?
		return ran & n // no bias
	}
	lim := n
	// compute the smallest (2^b - 1) not smaller than 'n'
	lim |= lim >> 1
	lim |= lim >> 2
	lim |= lim >> 4
	lim |= lim >> 8
	lim |= lim >> 16
	lim |= lim >> 32 // integer type has more than 32 bits
	for {
		ran &= lim // project 'ran' into [0..lim]
		if ran <= n {
			return ran
		}
		ran = nextrand(state) // not inside [0..n]? try again
	}
}

// setseed initializes the four state words from two seeds and discards 16
// outputs to "spread" the seed (lmathlib.c:609-620). state[1] = 0xff keeps the
// state from ever being all-zero. The official setseed also pushes the two
// seeds; here the callers (mathRandomseed) do the pushing, so this stays a
// pure state mutation.
func setseed(state *RanState, n1, n2 uint64) {
	state[0] = n1
	state[1] = 0xff // avoid a zero state
	state[2] = n2
	state[3] = 0
	for i := 0; i < 16; i++ {
		nextrand(state) // discard initial values to "spread" seed
	}
}

// randseed seeds the state from the current time and the address of L
// (lmathlib.c:628-632): the official combines time(NULL) with (size_t)L so
// the default seed is not reproducible (address-space-layout randomization).
// golua54 mirrors this with time.Now().Unix() and the reflect-derived address
// of the State — the pure-Go equivalent of the C pointer, no unsafe. The
// resulting stream is non-reproducible by design (the battery always reseeds
// with explicit integer seeds).
func randseed(L *runtime.State, state *RanState) {
	seed1 := uint64(time.Now().Unix())
	seed2 := uint64(reflect.ValueOf(L).Pointer())
	setseed(state, seed1, seed2)
}

// mathRandom mirrors math_random (lmathlib.c:574-606). The next pseudo-random
// value is drawn BEFORE the argument-count switch, so a failed call still
// advances the state (a verbatim fidelity point the m06 battery pins).
func mathRandom(L *runtime.State, state *RanState) (int, error) {
	rv := nextrand(state) // next pseudo-random value
	switch L.GetTop() {
	case 0: // no arguments: a float between 0 and 1
		return 1, L.Push(value.Float(i2d(rv)))
	case 1: // only an upper limit
		up, err := checkInteger(L, 1, "random")
		if err != nil {
			return 0, err
		}
		if up == 0 { // a single 0 as argument: full random integer
			return 1, L.Push(value.Int(int64(rv)))
		}
		return randomInterval(L, state, rv, 1, up)
	case 2: // lower and upper limits
		low, err := checkInteger(L, 1, "random")
		if err != nil {
			return 0, err
		}
		up, err := checkInteger(L, 2, "random")
		if err != nil {
			return 0, err
		}
		return randomInterval(L, state, rv, low, up)
	default:
		return 0, libError(L, "wrong number of arguments")
	}
}

// randomInterval is the shared tail of math_random: reject an empty interval,
// project the draw onto [0, up-low] and add low. The subtraction is done in
// uint64 so a negative span wraps exactly as the official's
// (lua_Unsigned)up - (lua_Unsigned)low does (e.g. random(-5,3) spans 8).
func randomInterval(L *runtime.State, state *RanState, rv uint64, low, up int64) (int, error) {
	if low > up {
		return 0, argError(L, 1, "random", "interval is empty")
	}
	p := project(rv, uint64(up)-uint64(low), state)
	return 1, L.Push(value.Int(int64(p + uint64(low))))
}

// randStateOf extracts the shared RanState from the CALLING closure's
// upvalue 1 — the official math_random/math_randomseed read
// ((RanState*)lua_touserdata(L, lua_upvalueindex(1))) (lmathlib.c:577/636): at the native
// boundary the frame's function slot holds the closure, whose upvalue 1 is
// the RanState userdata (setrandfunc, lmathlib.c:659-664). ok=false is the
// corrupted-slot arm: debug.setupvalue replaced the slot with anything but
// the RanState userdata (a number the official dereferences as NULL and a
// foreign userdata it reinterprets as RanState — both UB). The official
// SEGFAULTS on the number arm (verified 2026-12-18: exit 139 — no official
// error message exists); golua54 raises a clear Lua error for every
// corrupted shape instead (registered divergence, KNOWN_ISSUES KI-030).
func randStateOf(L *runtime.State) (*RanState, bool) {
	f, ok := runtime.AsFunction(L.Get(L.Ci().Func))
	if !ok || len(f.Upvals) == 0 {
		return nil, false
	}
	u, ok := runtime.UserDataObjOf(f.Upvals[0])
	if !ok {
		return nil, false
	}
	st, ok := u.Data.(*RanState)
	if !ok {
		return nil, false
	}
	return st, true
}

// mathRandomUpval/mathRandomseedUpval are the setrandfunc natives (the
// official math_random/math_randomseed bodies): they fetch the shared
// RanState through upvalue 1 and delegate to the pure engines, which keep
// their explicit-state signatures for the unit tests.
func mathRandomUpval(L *runtime.State) (int, error) {
	state, ok := randStateOf(L)
	if !ok {
		return 0, libError(L, "invalid RNG state: upvalue 1 was replaced (the official crashes here)")
	}
	return mathRandom(L, state)
}

func mathRandomseedUpval(L *runtime.State) (int, error) {
	state, ok := randStateOf(L)
	if !ok {
		return 0, libError(L, "invalid RNG state: upvalue 1 was replaced (the official crashes here)")
	}
	return mathRandomseed(L, state)
}

// mathRandomseed mirrors math_randomseed (lmathlib.c:635-646): with no
// argument it seeds from time+address; otherwise it seeds from the two integer
// arguments (the second defaulting to 0 via optinteger). Either way it returns
// the two seeds actually used.
func mathRandomseed(L *runtime.State, state *RanState) (int, error) {
	var s1, s2 int64
	if L.GetTop() == 0 { // lua_isnone(L, 1): no argument at all
		s1 = int64(time.Now().Unix())
		s2 = int64(uintptr(reflect.ValueOf(L).Pointer()))
	} else {
		n1, err := checkInteger(L, 1, "randomseed")
		if err != nil {
			return 0, err
		}
		n2, err := optInteger(L, 2, 0, "randomseed")
		if err != nil {
			return 0, err
		}
		s1, s2 = n1, n2
	}
	setseed(state, uint64(s1), uint64(s2))
	return 2, L.PushMany([]value.Value{value.Int(s1), value.Int(s2)})
}
