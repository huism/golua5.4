package value

import (
	"errors"
	"math"
	"testing"
)

// Goldens verified against the official Lua 5.4.9 reference (probes
// 2026-12-12) and the lvm.c op_bitwise / luaV_shiftl sources.
func TestBitwiseOps(t *testing.T) {
	type bitCase struct {
		name  string
		run   func() (Value, error)
		want  Value // expected result when run returns no error
		badOp bool  // expect OpNoIntegerRep
	}
	cases := []bitCase{
		{"5&3", func() (Value, error) { return Band(Int(5), Int(3)) }, Int(1), false},
		{"5|3", func() (Value, error) { return Bor(Int(5), Int(3)) }, Int(7), false},
		{"5~3", func() (Value, error) { return Bxor(Int(5), Int(3)) }, Int(6), false},
		{"~0", func() (Value, error) { return Bnot(Int(0)) }, Int(-1), false},
		{"~5", func() (Value, error) { return Bnot(Int(5)) }, Int(-6), false},
		{"~minint", func() (Value, error) { return Bnot(Int(math.MinInt64)) }, Int(math.MaxInt64), false},
		// float operands with integral values coerce (F2Ieq).
		{"5.0&3.0", func() (Value, error) { return Band(Float(5), Float(3)) }, Int(1), false},
		{"-2.0&15", func() (Value, error) { return Band(Float(-2), Float(15)) }, Int(14), false},
		// non-integral float: "number has no integer representation".
		{"1.5&1", func() (Value, error) { return Band(Float(1.5), Int(1)) }, Nil(), true},
		{"1&1.5", func() (Value, error) { return Band(Int(1), Float(1.5)) }, Nil(), true},
		// out-of-int-range float.
		{"1e300&1", func() (Value, error) { return Band(Float(1e300), Int(1)) }, Nil(), true},
	}
	for _, c := range cases {
		got, err := c.run()
		if c.badOp {
			var opErr *OpError
			if !errors.As(err, &opErr) || opErr.Kind != OpNoIntegerRep {
				t.Errorf("%s: err = %v, want OpNoIntegerRep", c.name, err)
			} else if msg := opErr.Error(); msg != "number has no integer representation" {
				t.Errorf("%s: message = %q", c.name, msg)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: unexpected error %v", c.name, err)
			continue
		}
		if !Equal(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, ToString(got), ToString(c.want))
		}
	}
}

func TestShifts(t *testing.T) {
	cases := []struct {
		name string
		got  Value
		want Value
	}{
		{"1<<0", shl(1, 0), Int(1)},
		{"1<<63", shl(1, 63), Int(math.MinInt64)},
		{"1<<62", shl(1, 62), Int(1 << 62)},
		{"1<<64", shl(1, 64), Int(0)},
		{"1<<65", shl(1, 65), Int(0)},
		{"1<<100", shl(1, 100), Int(0)},
		{"1<<-1", shl(1, -1), Int(0)}, // right shift by 1
		{"1>>-1", shr(1, -1), Int(2)}, // left shift by 1
		// Official right shifts are LOGICAL (intop casts to unsigned):
		// -1 >> 63 is 1, not -1 (verified against the reference).
		{"-1>>1", shr(-1, 1), Int(math.MaxInt64)},
		{"-1>>62", shr(-1, 62), Int(3)},
		{"-1>>63", shr(-1, 63), Int(1)},
		{"-1>>64", shr(-1, 64), Int(0)},
		// -1 >> -64: shiftr(x,y) = shiftl(x, 0-y); 0-(-64) = 64 -> 0.
		{"-1>>-64", shr(-1, -64), Int(0)},
		{"minint>>1", shr(math.MinInt64, 1), Int(1 << 62)},
		{"minint>>63", shr(math.MinInt64, 63), Int(1)},
		{"minint<<1", shl(math.MinInt64, 1), Int(0)},
		{"5<<2.0", shlF(5, 2), Int(20)}, // integral float count
	}
	for _, c := range cases {
		if !Equal(c.got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, ToString(c.got), ToString(c.want))
		}
	}
}

func TestShiftByNonIntegral(t *testing.T) {
	_, err := Shl(Int(1), Float(2.5))
	var opErr *OpError
	if !errors.As(err, &opErr) || opErr.Kind != OpNoIntegerRep {
		t.Errorf("shift by 2.5: err = %v, want OpNoIntegerRep", err)
	}
}

func shl(x, y int64) Value {
	v, err := Shl(Int(x), Int(y))
	if err != nil {
		panic(err)
	}
	return v
}

func shr(x, y int64) Value {
	v, err := Shr(Int(x), Int(y))
	if err != nil {
		panic(err)
	}
	return v
}

func shlF(x int64, y float64) Value {
	v, err := Shl(Int(x), Float(y))
	if err != nil {
		panic(err)
	}
	return v
}
