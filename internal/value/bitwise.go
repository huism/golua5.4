package value

// Bitwise primitives mirror the official op_bitwise family (lvm.c):
// operands are coerced to integers with tointegerns — integers pass
// through, floats must have an exact integral value (F2Ieq), otherwise
// OpNoIntegerRep ("number has no integer representation"). Shifts use
// luaV_shiftl semantics: counts beyond ±63 yield 0, negative counts
// shift the other way.

const nBits = 64 // NBITS: sizeof(lua_Integer) * CHAR_BIT on the target

// toBitInt coerces a number value to the integer operand of a bitwise op
// (official tointegerns with LUA_FLOORN2I = F2Ieq).
func toBitInt(v Value) (int64, error) {
	switch v.t {
	case KindInt:
		return v.i, nil
	case KindFloat:
		if i, ok := FltToInt(v.f, F2Ieq); ok {
			return i, nil
		}
		return 0, &OpError{Kind: OpNoIntegerRep, A: v}
	}
	panic("value: bitwise operand is not a number (got " + v.TypeName() + ")")
}

// Band returns a & b (official l_band).
func Band(a, b Value) (Value, error) {
	ia, err := toBitInt(a)
	if err != nil {
		return Nil(), err
	}
	ib, err := toBitInt(b)
	if err != nil {
		return Nil(), err
	}
	return Int(ia & ib), nil
}

// Bor returns a | b (official l_bor).
func Bor(a, b Value) (Value, error) {
	ia, err := toBitInt(a)
	if err != nil {
		return Nil(), err
	}
	ib, err := toBitInt(b)
	if err != nil {
		return Nil(), err
	}
	return Int(ia | ib), nil
}

// Bxor returns the bitwise exclusive-or of a and b (official l_bxor).
func Bxor(a, b Value) (Value, error) {
	ia, err := toBitInt(a)
	if err != nil {
		return Nil(), err
	}
	ib, err := toBitInt(b)
	if err != nil {
		return Nil(), err
	}
	return Int(ia ^ ib), nil
}

// Bnot returns ~a (official OP_BNOT: intop(^, ~0, ib)).
func Bnot(a Value) (Value, error) {
	ia, err := toBitInt(a)
	if err != nil {
		return Nil(), err
	}
	return Int(^ia), nil
}

// Shl returns a << b (official OP_SHL -> luaV_shiftl).
func Shl(a, b Value) (Value, error) {
	ia, err := toBitInt(a)
	if err != nil {
		return Nil(), err
	}
	ib, err := toBitInt(b)
	if err != nil {
		return Nil(), err
	}
	return Int(shiftl(ia, ib)), nil
}

// Shr returns a >> b (official OP_SHR -> luaV_shiftr = shiftl(a, 0-b)).
func Shr(a, b Value) (Value, error) {
	ia, err := toBitInt(a)
	if err != nil {
		return Nil(), err
	}
	ib, err := toBitInt(b)
	if err != nil {
		return Nil(), err
	}
	return Int(shiftl(ia, 0-ib)), nil // 0-MinInt wraps to MinInt (still < 0)
}

// shiftl mirrors luaV_shiftl exactly:
//   - negative count: right shift; counts <= -NBITS yield 0;
//   - non-negative count: left shift; counts >= NBITS yield 0.
//
// The official intop casts both operands to unsigned before shifting
// (lvm.h: l_castU2S(l_castS2U(v1) op l_castS2U(v2))), so right shifts are
// LOGICAL (zero-fill), not arithmetic: -1 >> 63 is 1, not -1 (verified
// against the reference). Go's >> on int64 is arithmetic, so the operand
// is converted to uint64 first. Left shifts discard out-going bits, which
// both languages define identically.
func shiftl(x, y int64) int64 {
	if y < 0 {
		if y <= -nBits {
			return 0
		}
		return int64(uint64(x) >> uint(-y)) // logical right shift
	}
	if y >= nBits {
		return 0
	}
	return x << uint(y)
}
