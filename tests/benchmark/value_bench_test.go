// Value benchmarks (PRJ-014): tagged-value arithmetic, bitwise ops,
// comparisons, conversions, and accessors. Fixed workload per timed
// iteration (valueWork ops — the vm_bench discipline). Operands are
// pre-created outside the timer so the numbers isolate the op machinery;
// the exception is BenchmarkValueConvert, where the string result IS the
// workload.
package benchmark

import (
	"testing"

	"github.com/huism/golua54/internal/value"
)

// valueWork ops per timed iteration.
const valueWork = 4096

// BenchmarkValueArithInt measures the integer add/mul chain (the int64
// tagged fast path — the dominant arithmetic route).
func BenchmarkValueArithInt(b *testing.B) {
	one := value.Int(1)
	v := value.Int(3)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for k := 0; k < valueWork; k++ {
			v = value.Add(v, one)
			v = value.Mul(v, one)
		}
		if v.Int() < 0 {
			b.Fatal("arithmetic chain went negative")
		}
	}
}

// BenchmarkValueArithFloat measures the float add/div chain.
func BenchmarkValueArithFloat(b *testing.B) {
	one := value.Float(1.0)
	v := value.Float(2.5)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for k := 0; k < valueWork; k++ {
			v = value.Add(v, one)
			v = value.Div(v, one)
		}
		if v.Float() < 0 {
			b.Fatal("float chain went negative")
		}
	}
}

// BenchmarkValueArithMixed measures int-op-float arithmetic with the
// promotion to float on EVERY op (the conversion-heavy mixed route).
func BenchmarkValueArithMixed(b *testing.B) {
	f := value.Float(0.5)
	v := value.Int(0)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for k := 0; k < valueWork; k++ {
			v = value.Add(value.Int(int64(k)&63), f)
		}
		if v.Float() < 0 {
			b.Fatal("mixed chain went negative")
		}
	}
}

// BenchmarkValueBitwise measures the bitwise op chain (xor/shl/band).
// Operands are valid ints — the error branches are unreachable; each op
// still checks its error (no silent ignores in the battery).
func BenchmarkValueBitwise(b *testing.B) {
	a := value.Int(0xF0F0F0F0)
	other := value.Int(0x0FF00FF0)
	one := value.Int(1)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for k := 0; k < valueWork/4; k++ {
			r, err := value.Bxor(a, other)
			if err != nil {
				b.Fatal(err)
			}
			s, err := value.Shl(r, one)
			if err != nil {
				b.Fatal(err)
			}
			t, err := value.Band(s, a)
			if err != nil {
				b.Fatal(err)
			}
			a = t
		}
		if a.Kind() != value.KindInt {
			b.Fatal("bitwise chain left the int domain")
		}
	}
}

// BenchmarkValueCompare measures the comparison ops on fixed operands
// (int-int and mixed float-int routes).
func BenchmarkValueCompare(b *testing.B) {
	x := value.Int(1)
	y := value.Int(2)
	f := value.Float(1.5)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n := 0
		for k := 0; k < valueWork; k++ {
			g1, err1 := value.Less(x, y) // int < int → true
			if err1 != nil {
				b.Fatal(err1)
			}
			g2, err2 := value.Less(f, x) // float < int → false
			if err2 != nil {
				b.Fatal(err2)
			}
			eq := value.Equal(x, y)
			if g1 {
				n++
			}
			if g2 {
				n++
			}
			if eq {
				n--
			}
		}
		if n != valueWork {
			b.Fatalf("comparison tally unexpected: %d", n)
		}
	}
}

// BenchmarkValueConvert measures number→string conversion throughput
// (the tostring path — the string result IS the workload).
func BenchmarkValueConvert(b *testing.B) {
	const convertWork = 1024
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		total := 0
		for k := 0; k < convertWork; k++ {
			s := value.NumberToString(value.Int(int64(k)))
			total += len(s)
		}
		if total == 0 {
			b.Fatal("conversion produced no output")
		}
	}
}

// BenchmarkValueToInt measures the float→int conversion gate on an
// integral value (the F2Ieq route — the official tointegerns shape).
func BenchmarkValueToInt(b *testing.B) {
	f := value.Float(42.0)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		got, ok := f.ToInt(value.F2Ieq)
		if !ok || got != 42 {
			b.Fatal("integral float rejected or misconverted by F2Ieq")
		}
	}
}

// BenchmarkValueAccessors measures Kind/TypeName/Is* accessor throughput.
func BenchmarkValueAccessors(b *testing.B) {
	v := value.Str("accessor")
	n := value.Int(7)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		acc := 0
		for k := 0; k < valueWork; k++ {
			if !v.IsString() {
				b.Fatal("wrong kind")
			}
			if n.TypeName() != "number" {
				b.Fatal("TypeName mismatch")
			}
			acc += len(v.Str())
		}
		if acc == 0 {
			b.Fatal("accessor chain produced nothing")
		}
	}
}
