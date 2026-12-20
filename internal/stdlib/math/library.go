// Package mathlib implements the Lua 5.4 math library (lmathlib.c) as a
// function-by-function port: the 21 core functions (abs, acos, asin, atan,
// ceil, cos, deg, exp, tointeger, floor, fmod, ult, log, max, min, modf, rad,
// sin, sqrt, tan, type), the 8 LUA_COMPAT_5_3 functions the reference build
// enables (atan2, cosh, sinh, tanh, pow, frexp, ldexp, log10), the
// xoshiro256** RNG (random, randomseed — see rand.go) and the 4 constants
// (pi, huge, maxinteger, mininteger). (STD-004.)
//
// The reference 5.4.9 build uses the distribution Makefile default, which
// defines LUA_COMPAT_5_3, so the compat functions are included for differential
// parity (lmathlib.c:674-717).
//
// # Transcendental equivalence
//
// Go's math package and glibc/x86 hardware (which the official reference uses)
// agree bit-for-bit at Lua's %.14g rendering for every value the golden battery
// and the differential corpus exercise, with two registered caveats:
//
//   - tan(pi/4): official 0.99999999999999989 vs Go exactly 1.0 — a 1-ulp
//     difference inside the C99 implementation-defined transcendental tolerance;
//     both render "1.0" at %.14g, so it is invisible to the batteries.
//   - a few NaN *signs* differ (Go normalizes some to +nan where glibc produces
//     -nan, or vice versa). Each difference is corrected below by a minimal,
//     probe-verified helper rather than by reimplementing the transcendental.
//
// # NaN-sign corrections (probe-verified against the official 5.4.9 binary)
//
// golua54's value.NumberToString renders NaN by Signbit, so the helpers return
// explicitly signed NaNs. The corrections are exactly the probe-measured gaps;
// the domain-error words carry the host caliber through platform.DomainNaN /
// platform.FmodDomainNaN (the MSVC CRT arm probed 2026-12-21, the glibc arm
// the reference host — ADR-0009):
//
//   - sin/cos/tan: ±inf → the host-caliber domain NaN (Go gives +nan); NaN →
//     propagate the input sign (Go's Cos normalizes -nan to +nan).
//   - log (natural) and log2: NaN → propagate; x < 0 (including -inf) → the
//     host-caliber domain NaN (Go normalizes the domain error to +nan).
//   - log10: NaN → propagate (Go's Log10 normalizes -nan to +nan); the domain
//     (-2, -inf) → the host-caliber word (Go and glibc the unsigned "nan",
//     the MSVC CRT the negative indefinite).
//   - asin/acos: the domain (|x| > 1) → the host-caliber word (the same
//     unsigned/indefinite split as log10); NaN inputs propagate (Go's Asin).
//   - fmod (float path): y == 0 → the host-caliber domain NaN (wins over NaN
//     propagation); a NaN operand → propagate (x first); x ±inf → the
//     host-caliber domain NaN (the MSVC CRT splits it by the dividend's sign);
//     otherwise Go's Mod (which preserves the dividend sign and handles
//     finite/inf y exactly).
//   - pow: a NaN base with an odd integral exponent → unsigned (both hosts);
//     other NaN operands → propagate (x first); negative base with a
//     non-integer exponent → the host-caliber domain NaN (Go's Pow is
//     inconsistent here: +nan for some, -nan for others). Mirrors value.Pow —
//     keep in sync.
//   - cosh: NaN → propagate (Go's Cosh normalizes -nan to +nan).
//   - atan2 (shared by atan and atan2): NaN → propagate (y first, then x; Go's
//     Atan2 normalizes).
//
// Verified to need NO correction (Go already matches glibc/hardware): abs
// (fabs — including -0.0 → +0.0 and -nan → +nan), sqrt, exp, sinh,
// tanh, frexp, ldexp, deg, rad.
//
// # Error decoration
//
// Follows the official two-channel rule (ADR-0008), identical to the string and
// table libraries: libError mirrors luaL_error (the "file:line: " prefix from
// the immediate caller frame; a C caller yields the bare message). The name
// channel: the STD-007 seam (L.ArgName) resolves the call-site name from a Lua
// caller — the method arg-- and from-Lua-local-alias shapes are reproduced
// (VM-010 closed the KI-028(1)(2) arms, n01-n10 battery); the NULL arm takes
// funcName ("math."+registered — or the bare registered name for a
// present-but-unnamed frame, the KI-028(6) residual topology). atan2 shares
// math_atan's body (fname 'atan'), so its C-boundary fallback reports
// 'math.atan'; the official registers the SAME C function under both names
// (lmathlib.c:726/745) and its C-boundary scan is PROCESS-NONDETERMINISTIC —
// whichever of the two identical-value keys the per-process lua_next order
// hits first (probes measured 'math.atan' in 6/8 runs and 'math.atan2' in
// 2/8; the raw pairs(math) order itself varies across processes — KI-028(3),
// expanded evidence 2026-12-20). From a Lua frame the official gets the
// call-site name ('atan2' when called as math.atan2) — reproduced by the
// resolver's field arm. golua54's deterministic "math.atan" is one of the two
// valid official outputs; no deterministic mirror can match both.
//
// # Registered deviations
//
//   - After debug.setupvalue replaces the RNG upvalue with a non-userdata
//     value, the official dereferences lua_touserdata's NULL and segfaults
//     (exit 139, verified 2026-12-18 — no official message exists);
//     golua54 raises a clear Lua error instead (KNOWN_ISSUES KI-030).
//   - randseed seeds from time.Now().Unix() and the reflect-derived address of
//     the State instead of time(NULL) and (size_t)L — the pure-Go equivalent of
//     the C pointer, no unsafe. The default seed is non-reproducible by design
//     (the batteries always reseed with explicit integers).
package mathlib

import (
	"math"

	"github.com/huism/golua54/internal/platform"
	"github.com/huism/golua54/internal/runtime"
	luaTable "github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// LUA_MAXINTEGER / LUA_MININTEGER (llimits.h): the int64 range bounds, stored
// as math.maxinteger / math.mininteger.
const (
	maxInteger = 9223372036854775807
	minInteger = -9223372036854775808
)

// piF is the official PI constant: double(π), the double nearest
// 3.14159265358979323846... (lmathlib.c:770 lua_pushnumber(L, PI)).
var piF = float64(math.Pi)

// degFactor / radFactor are the official degree/radian multipliers. The official
// computes 180.0/PI and PI/180.0; piF is a var so these are runtime divisions,
// bit-identical to C's folded constants (verified: deg(1) = 57.295779513082323,
// rad(1) = 0.017453292519943295 at %.17g).
var (
	degFactor = 180.0 / piF
	radFactor = piF / 180.0
)

// Signed NaN constant — the glibc-caliber domain value the correction
// helpers compute; golua54 renders NaN by Signbit, so negNaN makes their
// intent explicit. The Windows arm swaps a domain NaN for the MSVC CRT's
// negative indefinite through platform.DomainNaN (probe 2026-12-21); +nan
// results (C fabs, the glibc log10/asin/acos domains, ...) pass through
// the Go transcendental functions uncorrected.
var negNaN = -math.NaN() // -nan: glibc log/trig domain, C fmod(-inf), ...

// ---- NaN-sign correction helpers (probe-verified; see package doc) ----

// trigCorr handles sin/cos/tan: ±inf → the host-caliber domain NaN
// (platform.DomainNaN — the MSVC CRT negative indefinite, glibc the
// sign-bit-set negNaN), NaN → propagate the input sign.
func trigCorr(f func(float64) float64, x float64) float64 {
	if math.IsNaN(x) {
		return x
	}
	if math.IsInf(x, 0) {
		return platform.DomainNaN(negNaN)
	}
	return f(x)
}

// logCorr handles the natural log and log2: NaN → propagate; x < 0
// (including -inf) → the host-caliber domain NaN (platform.DomainNaN —
// glibc's domain error caliber). Go normalizes all of these to +nan.
func logCorr(f func(float64) float64, x float64) float64 {
	if math.IsNaN(x) {
		return x
	}
	if x < 0 {
		return platform.DomainNaN(negNaN)
	}
	return f(x)
}

// log10Corr: NaN → propagate (Go's Log10 normalizes -nan to +nan); the
// domain (x < 0) → the host-caliber word (platform.DomainNaN: Go and glibc
// the unsigned "nan", the MSVC CRT the negative indefinite).
func log10Corr(x float64) float64 {
	if math.IsNaN(x) {
		return x
	}
	return platform.DomainNaN(math.Log10(x))
}

// fmodCorr handles the float fmod path. Order matters (probe-verified):
// y == 0 → the host-caliber domain NaN (wins over NaN propagation); a NaN
// operand → propagate (x first); x ±inf → the host-caliber domain NaN (the
// MSVC CRT splits it by the dividend's sign — platform.FmodDomainNaN);
// otherwise Go's Mod.
func fmodCorr(x, y float64) float64 {
	if y == 0 {
		return platform.FmodDomainNaN(x, y)
	}
	if math.IsNaN(x) {
		return x
	}
	if math.IsNaN(y) {
		return y
	}
	if math.IsInf(x, 0) {
		return platform.FmodDomainNaN(x, y)
	}
	return math.Mod(x, y)
}

// powCorr mirrors value.Pow's NaN rules (both official paths answer C's
// pow — keep in sync): C99's pow(x, ±0) = 1 wins over the NaN-base rules;
// a NaN base with an odd integral exponent → unsigned (both reference
// hosts render "nan"); other NaN operands propagate (x first); the C99
// domain error → the host-caliber NaN (platform.DomainNaN).
// Infinite bases carry the same guard value.Pow uses: C99 pow(-inf, y)
// answers ±inf/±0 for non-odd y, not the domain-error NaN — without it
// pow(-inf, 0.5) diverged from the official on BOTH hosts (-nan vs +inf;
// registered fix, 2026-12-20).
func powCorr(x, y float64) float64 {
	if math.IsNaN(x) {
		if y == 0 {
			return math.Pow(x, y) // C99: pow(x, ±0) = 1 for any base
		}
		if oddIntegralExponent(y) {
			return math.NaN() // odd integral exponent: unsigned on both hosts
		}
		return x // propagate the base operand's bits
	}
	if math.IsNaN(y) {
		return y // propagate the exponent operand's bits
	}
	if x < 0 && !math.IsInf(x, 0) && !math.IsInf(y, 0) && y != math.Trunc(y) {
		return platform.DomainNaN(negNaN)
	}
	return math.Pow(x, y)
}

// oddIntegralExponent reports whether y is a finite odd integral value — the
// exponent set for which both reference hosts render a NaN-base pow result
// unsigned ("nan"; glibc probes p16-p24 2026-12-12, the MSVC CRT probe
// 2026-12-21). Mirrors value.oddIntegral — keep in sync.
func oddIntegralExponent(y float64) bool {
	return !math.IsInf(y, 0) && y == math.Floor(y) && math.Mod(y, 2) != 0
}

// coshCorr: NaN propagates (Go's Cosh normalizes -nan to +nan).
func coshCorr(x float64) float64 {
	if math.IsNaN(x) {
		return x
	}
	return math.Cosh(x)
}

// atan2Corr (shared by atan and atan2): NaN propagates (y first, then x; Go's
// Atan2 normalizes).
func atan2Corr(y, x float64) float64 {
	if math.IsNaN(y) {
		return y
	}
	if math.IsNaN(x) {
		return x
	}
	return math.Atan2(y, x)
}

// ---- core functions (mathlib[] registration order, lmathlib.c:723-743) ----

// MathAbsNative mirrors math_abs (lmathlib.c:29): the integer path uses unsigned
// negation (so INT_MIN stays INT_MIN); the float path uses fabs.
func MathAbsNative(L *runtime.State) (int, error) {
	const fname = "abs"
	if v, ok := stackArg(L, 1); ok && v.Kind() == value.KindInt {
		n := v.Int()
		if n < 0 {
			n = int64(uint64(0) - uint64(n)) // 0u - (lua_Unsigned)n
		}
		return 1, L.Push(value.Int(n))
	}
	x, err := checkNumber(L, 1, fname)
	if err != nil {
		return 0, err
	}
	f := math.Abs(x)
	if f == 0 {
		f = 0 // C fabs normalizes -0.0 to +0.0 (Go's Abs already does on x86-64)
	}
	return 1, L.Push(value.Float(f))
}

// MathSinNative mirrors math_sin (lmathlib.c:40).
func MathSinNative(L *runtime.State) (int, error) {
	x, err := checkNumber(L, 1, "sin")
	if err != nil {
		return 0, err
	}
	return 1, L.Push(value.Float(trigCorr(math.Sin, x)))
}

// MathCosNative mirrors math_cos (lmathlib.c:45).
func MathCosNative(L *runtime.State) (int, error) {
	x, err := checkNumber(L, 1, "cos")
	if err != nil {
		return 0, err
	}
	return 1, L.Push(value.Float(trigCorr(math.Cos, x)))
}

// MathTanNative mirrors math_tan (lmathlib.c:50).
func MathTanNative(L *runtime.State) (int, error) {
	x, err := checkNumber(L, 1, "tan")
	if err != nil {
		return 0, err
	}
	return 1, L.Push(value.Float(trigCorr(math.Tan, x)))
}

// MathAsinNative mirrors math_asin (lmathlib.c:55). The domain (|x| > 1)
// rides platform.DomainNaN: the MSVC CRT negative indefinite ("-nan(ind)"),
// glibc/Go the unsigned default ("nan"); NaN inputs propagate (Go's Asin).
func MathAsinNative(L *runtime.State) (int, error) {
	x, err := checkNumber(L, 1, "asin")
	if err != nil {
		return 0, err
	}
	return 1, L.Push(value.Float(platform.DomainNaN(math.Asin(x))))
}

// MathAcosNative mirrors math_acos (lmathlib.c:60). The domain rides
// platform.DomainNaN (the asin split); NaN inputs propagate (Go's Acos).
func MathAcosNative(L *runtime.State) (int, error) {
	x, err := checkNumber(L, 1, "acos")
	if err != nil {
		return 0, err
	}
	return 1, L.Push(value.Float(platform.DomainNaN(math.Acos(x))))
}

// MathAtanNative mirrors math_atan (lmathlib.c:65): atan2(y, optnumber(2,1)).
// Also registered as the compat "atan2" (the official maps {"atan2", math_atan}).
func MathAtanNative(L *runtime.State) (int, error) {
	const fname = "atan"
	y, err := checkNumber(L, 1, fname)
	if err != nil {
		return 0, err
	}
	x, err := optNumber(L, 2, 1, fname)
	if err != nil {
		return 0, err
	}
	return 1, L.Push(value.Float(atan2Corr(y, x)))
}

// MathTointegerNative mirrors math_toint (lmathlib.c:73): lua_tointegerx with a
// checkany + pushfail (nil) fallback.
func MathTointegerNative(L *runtime.State) (int, error) {
	const fname = "tointeger"
	if v, ok := stackArg(L, 1); ok {
		if n, ok2 := toIntegerValue(v); ok2 {
			return 1, L.Push(value.Int(n))
		}
	}
	if err := checkAny(L, 1, fname); err != nil {
		return 0, err
	}
	return 1, L.Push(value.Nil()) // luaL_pushfail
}

// MathFloorNative mirrors math_floor (lmathlib.c:95): an integer is its own
// floor (returned unchanged); otherwise floor + pushnumint.
func MathFloorNative(L *runtime.State) (int, error) {
	const fname = "floor"
	if v, ok := stackArg(L, 1); ok && v.Kind() == value.KindInt {
		return 1, L.Push(v) // integer is its own floor (lua_settop(L, 1))
	}
	d, err := checkNumber(L, 1, fname)
	if err != nil {
		return 0, err
	}
	if err := pushNumInt(L, math.Floor(d)); err != nil {
		return 0, err
	}
	return 1, nil
}

// MathCeilNative mirrors math_ceil (lmathlib.c:106).
func MathCeilNative(L *runtime.State) (int, error) {
	const fname = "ceil"
	if v, ok := stackArg(L, 1); ok && v.Kind() == value.KindInt {
		return 1, L.Push(v) // integer is its own ceil
	}
	d, err := checkNumber(L, 1, fname)
	if err != nil {
		return 0, err
	}
	if err := pushNumInt(L, math.Ceil(d)); err != nil {
		return 0, err
	}
	return 1, nil
}

// MathFmodNative mirrors math_fmod (lmathlib.c:117): both-integer uses C's %
// (with the -1/0 special cases); otherwise the float path with fmodCorr.
func MathFmodNative(L *runtime.State) (int, error) {
	const fname = "fmod"
	v1, ok1 := stackArg(L, 1)
	v2, ok2 := stackArg(L, 2)
	if ok1 && ok2 && v1.Kind() == value.KindInt && v2.Kind() == value.KindInt {
		d := v2.Int()
		if uint64(d)+1 <= 1 { // special cases: -1 or 0
			if d == 0 {
				return 0, argError(L, 2, fname, "zero")
			}
			return 1, L.Push(value.Int(0)) // avoid overflow with INT_MIN / -1
		}
		return 1, L.Push(value.Int(v1.Int() % d))
	}
	x, err := checkNumber(L, 1, fname)
	if err != nil {
		return 0, err
	}
	y, err := checkNumber(L, 2, fname)
	if err != nil {
		return 0, err
	}
	return 1, L.Push(value.Float(fmodCorr(x, y)))
}

// MathModfNative mirrors math_modf (lmathlib.c:139). It reproduces the C logic
// rather than Go's math.Modf (which returns (inf, -nan) for an infinite input,
// but the official returns (inf, 0.0) via the n == ip test).
func MathModfNative(L *runtime.State) (int, error) {
	const fname = "modf"
	if v, ok := stackArg(L, 1); ok && v.Kind() == value.KindInt {
		if err := L.Push(v); err != nil { // number is its own integer part
			return 0, err
		}
		return 2, L.Push(value.Float(0)) // no fractional part
	}
	n, err := checkNumber(L, 1, fname)
	if err != nil {
		return 0, err
	}
	var ip float64
	if n < 0 {
		ip = math.Ceil(n) // integer part rounds toward zero
	} else {
		ip = math.Floor(n)
	}
	if err := pushNumInt(L, ip); err != nil {
		return 0, err
	}
	var frac float64
	if n == ip {
		frac = 0.0 // test needed for inf/-inf
	} else {
		frac = n - ip
	}
	return 2, L.Push(value.Float(frac))
}

// MathSqrtNative mirrors math_sqrt (lmathlib.c:156). No correction: Go's Sqrt
// matches hardware/glibc (negative → -nan, NaN propagates its sign).
func MathSqrtNative(L *runtime.State) (int, error) {
	x, err := checkNumber(L, 1, "sqrt")
	if err != nil {
		return 0, err
	}
	return 1, L.Push(value.Float(math.Sqrt(x)))
}

// MathUltNative mirrors math_ult (lmathlib.c:162): unsigned less-than.
func MathUltNative(L *runtime.State) (int, error) {
	const fname = "ult"
	a, err := checkInteger(L, 1, fname)
	if err != nil {
		return 0, err
	}
	b, err := checkInteger(L, 2, fname)
	if err != nil {
		return 0, err
	}
	return 1, L.Push(value.Bool(uint64(a) < uint64(b)))
}

// MathLogNative mirrors math_log (lmathlib.c:169): base dispatch — none/nil →
// natural log, base 2 → log2, base 10 → log10, else log(x)/log(base).
func MathLogNative(L *runtime.State) (int, error) {
	const fname = "log"
	x, err := checkNumber(L, 1, fname)
	if err != nil {
		return 0, err
	}
	var res float64
	v2, ok := stackArg(L, 2)
	if !ok || v2.IsNil() { // lua_isnoneornil(2)
		res = logCorr(math.Log, x)
	} else {
		base, err := checkNumber(L, 2, fname)
		if err != nil {
			return 0, err
		}
		switch {
		case base == 2.0:
			res = logCorr(math.Log2, x)
		case base == 10.0:
			res = log10Corr(x)
		default:
			res = logCorr(math.Log, x) / logCorr(math.Log, base)
		}
	}
	return 1, L.Push(value.Float(res))
}

// MathExpNative mirrors math_exp (lmathlib.c:190). No correction (Go's Exp
// propagates NaN; exp(±inf) matches).
func MathExpNative(L *runtime.State) (int, error) {
	x, err := checkNumber(L, 1, "exp")
	if err != nil {
		return 0, err
	}
	return 1, L.Push(value.Float(math.Exp(x)))
}

// MathDegNative mirrors math_deg (lmathlib.c:195).
func MathDegNative(L *runtime.State) (int, error) {
	x, err := checkNumber(L, 1, "deg")
	if err != nil {
		return 0, err
	}
	return 1, L.Push(value.Float(x * degFactor))
}

// MathRadNative mirrors math_rad (lmathlib.c:200).
func MathRadNative(L *runtime.State) (int, error) {
	x, err := checkNumber(L, 1, "rad")
	if err != nil {
		return 0, err
	}
	return 1, L.Push(value.Float(x * radFactor))
}

// MathMinNative mirrors math_min (lmathlib.c:206): argcheck n >= 1, then a
// lua_compare(OPLT) scan; equal values keep the first, NaN is never selected.
func MathMinNative(L *runtime.State) (int, error) {
	const fname = "min"
	n := L.GetTop()
	if n < 1 {
		return 0, argError(L, 1, fname, "value expected")
	}
	imin := 1
	for i := 2; i <= n; i++ {
		// Compare takes frame-relative 1-based pseudo-indices (it adds
		// Ci().Func internally), mirroring lua_compare(L, i, imin, OPLT).
		lt, err := L.Compare(i, imin, runtime.CmpLt)
		if err != nil {
			return 0, err
		}
		if lt {
			imin = i
		}
	}
	return 1, L.Push(L.Get(L.Ci().Func + imin))
}

// MathMaxNative mirrors math_max (lmathlib.c:220).
func MathMaxNative(L *runtime.State) (int, error) {
	const fname = "max"
	n := L.GetTop()
	if n < 1 {
		return 0, argError(L, 1, fname, "value expected")
	}
	imax := 1
	for i := 2; i <= n; i++ {
		// Frame-relative 1-based pseudo-indices, as in MathMinNative.
		lt, err := L.Compare(imax, i, runtime.CmpLt)
		if err != nil {
			return 0, err
		}
		if lt {
			imax = i
		}
	}
	return 1, L.Push(L.Get(L.Ci().Func + imax))
}

// MathTypeNative mirrors math_type (lmathlib.c:234): "integer"/"float" for
// numbers, else checkany + pushfail (nil). Strings are NOT coerced (lua_type is
// LUA_TSTRING, not LUA_TNUMBER).
func MathTypeNative(L *runtime.State) (int, error) {
	const fname = "type"
	if v, ok := stackArg(L, 1); ok {
		switch v.Kind() {
		case value.KindInt:
			return 1, L.Push(L.NewString("integer"))
		case value.KindFloat:
			return 1, L.Push(L.NewString("float"))
		}
	}
	if err := checkAny(L, 1, fname); err != nil {
		return 0, err
	}
	return 1, L.Push(value.Nil())
}

// ---- LUA_COMPAT_5_3 functions (lmathlib.c:676-715) ----

// MathCoshNative mirrors math_cosh (lmathlib.c:676).
func MathCoshNative(L *runtime.State) (int, error) {
	x, err := checkNumber(L, 1, "cosh")
	if err != nil {
		return 0, err
	}
	return 1, L.Push(value.Float(coshCorr(x)))
}

// MathSinhNative mirrors math_sinh (lmathlib.c:681). No correction.
func MathSinhNative(L *runtime.State) (int, error) {
	x, err := checkNumber(L, 1, "sinh")
	if err != nil {
		return 0, err
	}
	return 1, L.Push(value.Float(math.Sinh(x)))
}

// MathTanhNative mirrors math_tanh (lmathlib.c:686). No correction.
func MathTanhNative(L *runtime.State) (int, error) {
	x, err := checkNumber(L, 1, "tanh")
	if err != nil {
		return 0, err
	}
	return 1, L.Push(value.Float(math.Tanh(x)))
}

// MathPowNative mirrors math_pow (lmathlib.c:691).
func MathPowNative(L *runtime.State) (int, error) {
	const fname = "pow"
	x, err := checkNumber(L, 1, fname)
	if err != nil {
		return 0, err
	}
	y, err := checkNumber(L, 2, fname)
	if err != nil {
		return 0, err
	}
	return 1, L.Push(value.Float(powCorr(x, y)))
}

// MathFrexpNative mirrors math_frexp (lmathlib.c:698): the mantissa (float)
// and the exponent (integer). The mantissa passes through (Go's Frexp
// matches: NaN propagates, inf → inf, 0 → 0); the non-finite exponent rides
// platform.FrexpNonFiniteExponent — the MSVC CRT answers -1 for the whole
// non-finite family, glibc/Go 0 (probe 2026-12-21).
func MathFrexpNative(L *runtime.State) (int, error) {
	const fname = "frexp"
	x, err := checkNumber(L, 1, fname)
	if err != nil {
		return 0, err
	}
	frac, exp := math.Frexp(x)
	if math.IsInf(x, 0) || math.IsNaN(x) {
		exp = platform.FrexpNonFiniteExponent()
	}
	return 2, L.PushMany([]value.Value{value.Float(frac), value.Int(int64(exp))})
}

// MathLdexpNative mirrors math_ldexp (lmathlib.c:705). The exponent is cast to
// C int (the official's (int)luaL_checkinteger); on the 64-bit target int is
// 64 bits, so the cast is value-preserving.
func MathLdexpNative(L *runtime.State) (int, error) {
	const fname = "ldexp"
	x, err := checkNumber(L, 1, fname)
	if err != nil {
		return 0, err
	}
	ep, err := checkInteger(L, 2, fname)
	if err != nil {
		return 0, err
	}
	return 1, L.Push(value.Float(math.Ldexp(x, int(ep))))
}

// MathLog10Native mirrors math_log10 (lmathlib.c:712).
func MathLog10Native(L *runtime.State) (int, error) {
	x, err := checkNumber(L, 1, "log10")
	if err != nil {
		return 0, err
	}
	return 1, L.Push(value.Float(log10Corr(x)))
}

// ---- registration tables ----

// mathFuncs is the official mathlib[] core registration table (lmathlib.c:723-743),
// in source order.
var mathFuncs = []struct {
	name string
	fn   runtime.NativeFunc
}{
	{"abs", MathAbsNative},
	{"acos", MathAcosNative},
	{"asin", MathAsinNative},
	{"atan", MathAtanNative},
	{"ceil", MathCeilNative},
	{"cos", MathCosNative},
	{"deg", MathDegNative},
	{"exp", MathExpNative},
	{"tointeger", MathTointegerNative},
	{"floor", MathFloorNative},
	{"fmod", MathFmodNative},
	{"ult", MathUltNative},
	{"log", MathLogNative},
	{"max", MathMaxNative},
	{"min", MathMinNative},
	{"modf", MathModfNative},
	{"rad", MathRadNative},
	{"sin", MathSinNative},
	{"sqrt", MathSqrtNative},
	{"tan", MathTanNative},
	{"type", MathTypeNative},
}

// compatFuncs is the LUA_COMPAT_5_3 addition (lmathlib.c:744-753). The reference
// build enables it, so these are present for differential parity. atan2 maps to
// math_atan (the official {"atan2", math_atan}).
var compatFuncs = []struct {
	name string
	fn   runtime.NativeFunc
}{
	{"atan2", MathAtanNative},
	{"cosh", MathCoshNative},
	{"sinh", MathSinhNative},
	{"tanh", MathTanhNative},
	{"pow", MathPowNative},
	{"frexp", MathFrexpNative},
	{"ldexp", MathLdexpNative},
	{"log10", MathLog10Native},
}

// NewLib builds the math library table, mirroring luaopen_math (lmathlib.c:768-780):
// the function tables, then the pi/huge/maxinteger/mininteger constants, then
// the RNG (setrandfunc: the RanState userdata shared as upvalue 1 by both
// closures; L seeds it from time + address).
func NewLib(L *runtime.State) (value.Value, error) {
	tbl := luaTable.New()
	set := func(name string, v value.Value) error {
		return tbl.Set(L.NewString(name), v)
	}
	wrap := func(fn runtime.NativeFunc) value.Value {
		return runtime.WrapFunction(&runtime.Function{Native: fn})
	}
	for _, r := range mathFuncs {
		if err := set(r.name, wrap(r.fn)); err != nil {
			return value.Nil(), err
		}
	}
	for _, r := range compatFuncs {
		if err := set(r.name, wrap(r.fn)); err != nil {
			return value.Nil(), err
		}
	}
	if err := set("pi", value.Float(piF)); err != nil {
		return value.Nil(), err
	}
	if err := set("huge", value.Float(math.Inf(1))); err != nil {
		return value.Nil(), err
	}
	if err := set("maxinteger", value.Int(maxInteger)); err != nil {
		return value.Nil(), err
	}
	if err := set("mininteger", value.Int(minInteger)); err != nil {
		return value.Nil(), err
	}
	// setrandfunc (lmathlib.c:659-664) verbatim: allocate the RanState
	// FULL userdata (nuvalue=0), seed it, then register both natives with
	// nupvalues=1 — luaL_setfuncs pushes the SAME userdata value into each
	// closure's own upvalue array (two separate slices here, mirroring the
	// official two CClosure upvalue[] allocations: debug.upvalueid tokens
	// are per-slot addresses, so sharing one slice would collapse the
	// cross-closure distinctness the m09 golden pins).
	state := new(RanState)
	randseed(L, state)
	ud := L.NewUserdata(state)
	if err := set("random", runtime.WrapFunction(&runtime.Function{
		Native: mathRandomUpval,
		Upvals: []value.Value{ud},
	})); err != nil {
		return value.Nil(), err
	}
	if err := set("randomseed", runtime.WrapFunction(&runtime.Function{
		Native: mathRandomseedUpval,
		Upvals: []value.Value{ud},
	})); err != nil {
		return value.Nil(), err
	}
	return tbl.Wrap(), nil
}
