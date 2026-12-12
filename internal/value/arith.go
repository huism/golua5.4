package value

import "math"

// OpErrorKind classifies primitive-operation failures. The runtime layer
// turns these into official Lua errors (with position info); the Error
// methods below return the official message bodies verified against
// Lua 5.4.9.
type OpErrorKind int

const (
	// OpDivByZero: official "attempt to divide by zero" (luaV_idiv, n == 0).
	OpDivByZero OpErrorKind = iota
	// OpModByZero: official "attempt to perform 'n%0'" (luaV_mod, n == 0).
	OpModByZero
	// OpNoIntegerRep: official "number has no integer representation"
	// (luaG_tointerror — bitwise operands that are non-integral floats).
	OpNoIntegerRep
	// OpNoOrder: comparison of non-number, non-string operands without
	// metamethods. luaG_ordererror (ldebug.c) uses "attempt to compare %s
	// with %s", or "attempt to compare two %s values" when both operands
	// report the same type name.
	OpNoOrder
)

// OpError is a primitive-operation failure. A and B carry the operands for
// message assembly by the runtime layer.
type OpError struct {
	Kind OpErrorKind
	A, B Value
}

func (e *OpError) Error() string {
	switch e.Kind {
	case OpDivByZero:
		return "attempt to divide by zero"
	case OpModByZero:
		return "attempt to perform 'n%0'"
	case OpNoIntegerRep:
		return "number has no integer representation"
	case OpNoOrder:
		ta, tb := e.A.TypeName(), e.B.TypeName()
		if ta == tb {
			return "attempt to compare two " + ta + " values"
		}
		return "attempt to compare " + ta + " with " + tb
	}
	return "value: unknown operation error"
}

// Arithmetic primitives mirror the official op_arith family (lvm.c):
// integer+integer stays integer (overflow wraps two's-complement, matching
// intop on the reference build); otherwise both operands convert to float.
//
// Precondition: operands are numbers (KindInt/KindFloat). The VM and host
// API check types and route non-numbers to metamethods or official errors
// before calling these; violating the precondition is an internal bug and
// panics. String coercion ("10" + 5) is a stdlib string-metatable feature
// (lstrlib.c), not a VM primitive, and lives in the runtime/stdlib layer.

// numFloat returns the float64 of a number value (official cast_num).
func numFloat(v Value) float64 {
	if v.t == KindInt {
		return float64(v.i)
	}
	return v.f
}

// Add returns a + b (official OP_ADD: int+int wraps; otherwise float).
func Add(a, b Value) Value {
	requireNumber(a, b, "Add")
	if a.t == KindInt && b.t == KindInt {
		return Int(a.i + b.i) // two's-complement wrap, like intop(+)
	}
	return Float(numFloat(a) + numFloat(b))
}

// Sub returns a - b (official OP_SUB).
func Sub(a, b Value) Value {
	requireNumber(a, b, "Sub")
	if a.t == KindInt && b.t == KindInt {
		return Int(a.i - b.i)
	}
	return Float(numFloat(a) - numFloat(b))
}

// Mul returns a * b (official OP_MUL).
func Mul(a, b Value) Value {
	requireNumber(a, b, "Mul")
	if a.t == KindInt && b.t == KindInt {
		return Int(a.i * b.i)
	}
	return Float(numFloat(a) * numFloat(b))
}

// Div returns a / b as a float (official OP_DIV: always float).
func Div(a, b Value) Value {
	requireNumber(a, b, "Div")
	return Float(numFloat(a) / numFloat(b))
}

// IDiv returns a // b (floor division, official OP_IDIV).
//
// Integer path (luaV_idiv): divisor 0 -> OpDivByZero; divisor -1 -> 0-m
// (avoids the MinInt//-1 overflow, which wraps back to MinInt); otherwise
// C truncating division with the floor correction for mixed-sign
// non-exact quotients. Float path: floor(a/b) (luai_numidiv).
func IDiv(a, b Value) (Value, error) {
	requireNumber(a, b, "IDiv")
	if a.t == KindInt && b.t == KindInt {
		m, n := a.i, b.i
		if n == 0 {
			return Nil(), &OpError{Kind: OpDivByZero, A: a, B: b}
		}
		if n == -1 {
			return Int(0 - m), nil // intop(-, 0, m): wraps for MinInt
		}
		q := m / n
		if (m^n) < 0 && m%n != 0 {
			q-- // correct for the different rounding (floor vs trunc)
		}
		return Int(q), nil
	}
	return Float(math.Floor(numFloat(a) / numFloat(b))), nil
}

// Mod returns a % b (official OP_MOD).
//
// Integer path (luaV_mod): divisor 0 -> OpModByZero; divisor -1 -> 0
// (avoids the MinInt%-1 overflow); otherwise C99 remainder corrected
// toward the divisor's sign. Float path: fmod corrected per luai_nummod.
func Mod(a, b Value) (Value, error) {
	requireNumber(a, b, "Mod")
	if a.t == KindInt && b.t == KindInt {
		m, n := a.i, b.i
		if n == 0 {
			return Nil(), &OpError{Kind: OpModByZero, A: a, B: b}
		}
		if n == -1 {
			return Int(0), nil
		}
		r := m % n
		if r != 0 && (r^n) < 0 {
			r += n
		}
		return Int(r), nil
	}
	return Float(numMod(numFloat(a), numFloat(b))), nil
}

// numMod mirrors luai_nummod: fmod, then adjust when the remainder's sign
// differs from the divisor's sign.
//
// glibc fmod returns a sign-bit-set NaN for domain errors (divisor zero,
// infinite dividend) and for NaN propagation; the official reference prints
// "-nan" for all of these (verified: 1.0%0, -1.0%0, (0/0)%2, 2%(0/0),
// (1/0)%2). Go's software math.Mod returns a positive NaN instead, so the
// special cases below reproduce the glibc rendering the differential tests
// compare against. (Plain division needs no such case: Go's hardware
// 0.0/0.0 already yields -nan like glibc.)
func numMod(m, n float64) float64 {
	if math.IsNaN(m) || math.IsNaN(n) || n == 0 || math.IsInf(m, 0) {
		return math.Copysign(math.NaN(), -1)
	}
	r := math.Mod(m, n) // C fmod: result takes the sign of m
	if (r > 0 && n < 0) || (r < 0 && n > 0) {
		r += n
	}
	return r
}

// Pow returns a ^ b as a float (official OP_POW: always float,
// luai_numpow). The official fast path computes b == 2 as a*a; kept for
// fidelity.
//
// glibc pow sets the sign bit of every NaN it returns (domain errors and
// NaN propagation alike), while Go's math.Pow normalizes NaN results to
// +nan. The rules below reproduce the glibc rendering verified against the
// reference build (probes p16-p24, 2026-12-12):
//
//   - NaN exponent -> -nan (0^nan, inf^nan, 2^nan, (-8)^nan, nan^nan);
//   - finite negative base with a non-integral, finite exponent -> -nan
//     (the C99 domain error: (-8)^(1/3), (-2)^0.5, (-8)^2.5);
//   - NaN base -> -nan except for odd integral exponents, which render
//     +nan (nan^1, nan^3, nan^-1, nan^5, nan^7 -> nan; nan^4, nan^6,
//     nan^2.5, nan^(1/0) -> -nan).
//
// Infinite bases need no special case: Go's math.Pow already matches glibc
// ((-inf)^0.5 = +inf, (-inf)^3 = -inf, (-inf)^-3 = -0, ...). Go's math.Pow
// and glibc pow can still differ by an ulp on rare inputs (registered in
// docs/KNOWN_ISSUES.md).
func Pow(a, b Value) Value {
	requireNumber(a, b, "Pow")
	x, y := numFloat(a), numFloat(b)
	if y == 2 {
		return Float(x * x) // official fast path; hardware NaN propagation
	}
	if math.IsNaN(y) {
		return Float(math.Copysign(math.NaN(), -1))
	}
	if x < 0 && !math.IsInf(x, 0) && !math.IsInf(y, 0) && y != math.Floor(y) {
		return Float(math.Copysign(math.NaN(), -1))
	}
	r := math.Pow(x, y)
	if math.IsNaN(r) && !oddIntegral(y) {
		r = math.Copysign(math.NaN(), -1)
	}
	return Float(r)
}

// oddIntegral reports whether y is a finite odd integral value — the only
// exponent set for which glibc pow returns +nan (rather than -nan) with a
// NaN base.
func oddIntegral(y float64) bool {
	return !math.IsInf(y, 0) && y == math.Floor(y) && math.Mod(y, 2) != 0
}

// Unm returns -a (official OP_UNM). Integers negate with wraparound
// (intop(-, 0, i): -MinInt is MinInt); floats negate sign-preserving
// (so -0.0 negates to +0.0, matching C).
func Unm(a Value) Value {
	requireNumber(a, a, "Unm")
	if a.t == KindInt {
		return Int(0 - a.i)
	}
	return Float(-a.f)
}

func requireNumber(a, b Value, op string) {
	if !a.IsNumber() || !b.IsNumber() {
		panic("value." + op + ": operand is not a number (got " + a.TypeName() +
			" and " + b.TypeName() + ")")
	}
}
