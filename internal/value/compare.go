package value

import "bytes"

// Comparison primitives mirror the official lvm.c comparison family:
//
//   - Equal      <- luaV_equalobj with L == NULL (raw equality, no
//                  metamethods): same-variant comparisons by tag rules,
//                  cross-variant number equality via F2Ieq, strings by
//                  content, reference kinds by pointer identity.
//   - Less /
//     LessEqual  <- luaV_lessthan / luaV_lessequal for numbers (LTnum /
//                  LEnum, including the exact l_intfitsf int-vs-float
//                  precision rules) and for strings (official l_strcmp is
//                  byte-wise under the C locale); other operand kinds
//                  require metamethods and yield OpNoOrder here — the
//                  runtime layer resolves __lt/__le before erroring.

// Equal reports raw equality (official luaV_equalobj, no metamethods).
// Numbers of different variants compare equal only when both have exact
// integer values (so 1 == 1.0 but 1 ~= 1.5 and large inexact ints never
// equal their rounded floats). Strings compare by content. Reference kinds
// compare by object identity.
func Equal(a, b Value) bool {
	if a.t != b.t {
		if a.IsNumber() && b.IsNumber() {
			// One of them is an integer; if the other does not have an
			// integer value, they cannot be equal; otherwise compare
			// their integer values (official F2Ieq path).
			i1, ok1 := a.ToInt(F2Ieq)
			i2, ok2 := b.ToInt(F2Ieq)
			return ok1 && ok2 && i1 == i2
		}
		return false // different types (only numbers may cross variants)
	}
	switch a.t {
	case KindNil:
		return true
	case KindBool:
		// Official encodes false/true as distinct variant tags
		// (LUA_VFALSE/LUA_VTRUE): false == true is false, so compare
		// the stored bit.
		return a.i == b.i
	case KindInt:
		return a.i == b.i
	case KindFloat:
		return a.f == b.f // NaN ~= NaN, per IEEE and official luai_numeq
	case KindString:
		return a.o.s == b.o.s // content equality (official: interned-pointer, equivalent)
	default:
		return a.o == b.o // pointer identity for reference kinds
	}
}

// Less reports a < b. Numbers use the official LTnum rules; strings use
// byte-wise comparison (official l_strcmp under the C locale). Other kind
// combinations return OpNoOrder — the runtime layer tries __lt first.
func Less(a, b Value) (bool, error) {
	if a.IsNumber() && b.IsNumber() {
		return ltNum(a, b), nil
	}
	if a.IsString() && b.IsString() {
		return bytes.Compare([]byte(a.o.s), []byte(b.o.s)) < 0, nil
	}
	return false, &OpError{Kind: OpNoOrder, A: a, B: b}
}

// LessEqual reports a <= b (official LEnum / l_strcmp rules).
func LessEqual(a, b Value) (bool, error) {
	if a.IsNumber() && b.IsNumber() {
		return leNum(a, b), nil
	}
	if a.IsString() && b.IsString() {
		return bytes.Compare([]byte(a.o.s), []byte(b.o.s)) <= 0, nil
	}
	return false, &OpError{Kind: OpNoOrder, A: a, B: b}
}

// ltNum mirrors LTnum: int-int exact; int-float via LTintfloat;
// float-float via IEEE (< with NaN yielding false).
func ltNum(a, b Value) bool {
	if a.t == KindInt {
		li := a.i
		if b.t == KindInt {
			return li < b.i
		}
		return ltIntFloat(li, b.f)
	}
	lf := a.f // a must be float
	if b.t == KindFloat {
		return lf < b.f
	}
	return ltFloatInt(lf, b.i)
}

// leNum mirrors LEnum.
func leNum(a, b Value) bool {
	if a.t == KindInt {
		li := a.i
		if b.t == KindInt {
			return li <= b.i
		}
		return leIntFloat(li, b.f)
	}
	lf := a.f
	if b.t == KindFloat {
		return lf <= b.f
	}
	return leFloatInt(lf, b.i)
}

// ltIntFloat mirrors LTintfloat: if i is exactly representable as a float,
// compare as floats; otherwise i < f <=> i < ceil(f) (and if ceil(f) is out
// of integer range, f is either greater or less than all integers: the
// result is f > 0). NaN comparisons yield false.
func ltIntFloat(i int64, f float64) bool {
	if intFitsFloat(i) {
		return float64(i) < f
	}
	fi, ok := FltToInt(f, F2Iceil)
	if ok {
		return i < fi
	}
	return f > 0 // greater?
}

// leIntFloat mirrors LEintfloat (i <= f <=> i <= floor(f)).
func leIntFloat(i int64, f float64) bool {
	if intFitsFloat(i) {
		return float64(i) <= f
	}
	fi, ok := FltToInt(f, F2Ifloor)
	if ok {
		return i <= fi
	}
	return f > 0
}

// ltFloatInt mirrors LTfloatint (f < i <=> floor(f) < i).
func ltFloatInt(f float64, i int64) bool {
	if intFitsFloat(i) {
		return f < float64(i)
	}
	fi, ok := FltToInt(f, F2Ifloor)
	if ok {
		return fi < i
	}
	return f < 0 // less?
}

// leFloatInt mirrors LEfloatint (f <= i <=> ceil(f) <= i).
func leFloatInt(f float64, i int64) bool {
	if intFitsFloat(i) {
		return f <= float64(i)
	}
	fi, ok := FltToInt(f, F2Iceil)
	if ok {
		return fi <= i
	}
	return f < 0
}
