// Table benchmarks (PRJ-014): array part, hash part, iteration, and the
// constructor path on standalone tables (table.New()). GC accounting
// engages when a table joins a group — the VM path is covered by
// BenchmarkVMTable; these numbers isolate the table machinery itself.
package benchmark

import (
	"strconv"
	"testing"

	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

const (
	tableArrayN = 10000
	tableHashN  = 5000
)

// setArray fills t with int keys 1..n → int values (error-checked).
func setArray(b *testing.B, t *table.Table, n int) {
	b.Helper()
	for i := 1; i <= n; i++ {
		if err := t.Set(value.Int(int64(i)), value.Int(int64(i)*2)); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkTableSetArray measures array-part construction (sequential
// int keys — the growFor path, the dominant Lua table workload shape).
func BenchmarkTableSetArray(b *testing.B) {
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		t := table.New()
		setArray(b, t, tableArrayN)
	}
}

// BenchmarkTableGetArray measures array-part reads on a prebuilt table
// (isolated probe throughput — construction is BenchmarkTableSetArray).
func BenchmarkTableGetArray(b *testing.B) {
	t := table.New()
	setArray(b, t, tableArrayN)
	sumWant := int64(0)
	for i := 1; i <= tableArrayN; i++ {
		sumWant += int64(i) * 2
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sum := int64(0)
		for k := 1; k <= tableArrayN; k++ {
			sum += t.Get(value.Int(int64(k))).Int()
		}
		if sum != sumWant {
			b.Fatalf("array sum mismatch: %d != %d", sum, sumWant)
		}
	}
}

// BenchmarkTableSetHash measures hash-part construction with string keys
// (keys prebuilt outside the timer; a fresh table per iteration keeps
// the growth path in the workload).
func BenchmarkTableSetHash(b *testing.B) {
	keys := make([]value.Value, tableHashN)
	for i := range keys {
		keys[i] = value.Str("key" + strconv.Itoa(i))
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		t := table.New()
		for k := 0; k < tableHashN; k++ {
			if err := t.Set(keys[k], value.Int(int64(k))); err != nil {
				b.Fatal(err)
			}
		}
	}
}

// BenchmarkTableGetHash measures hash-part reads (string keys, prebuilt
// table — isolated probe throughput).
func BenchmarkTableGetHash(b *testing.B) {
	t := table.New()
	keys := make([]value.Value, tableHashN)
	for i := range keys {
		keys[i] = value.Str("key" + strconv.Itoa(i))
		if err := t.Set(keys[i], value.Int(int64(i))); err != nil {
			b.Fatal(err)
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sum := int64(0)
		for k := 0; k < tableHashN; k++ {
			sum += t.Get(keys[k]).Int()
		}
		if sum != int64(tableHashN)*(int64(tableHashN)-1)/2 {
			b.Fatal("hash sum mismatch")
		}
	}
}

// BenchmarkTableIterate measures the generic Next walk over a mixed
// table (array + hash parts — the pairs/ipairs-style traversal route).
func BenchmarkTableIterate(b *testing.B) {
	t := table.New()
	setArray(b, t, 5000)
	keys := make([]value.Value, 2000)
	for i := range keys {
		keys[i] = value.Str("hk" + strconv.Itoa(i))
		if err := t.Set(keys[i], value.Int(int64(i))); err != nil {
			b.Fatal(err)
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		seen := 0
		k := value.Nil()
		for {
			nk, _, more, err := t.Next(k)
			if err != nil {
				b.Fatal(err)
			}
			if !more {
				break
			}
			k = nk
			seen++
		}
		if seen != 7000 {
			b.Fatalf("iteration saw %d entries, want 7000", seen)
		}
	}
}

// BenchmarkTableSetList measures the constructor path (table {…}
// compilation target — SetList preallocation).
func BenchmarkTableSetList(b *testing.B) {
	vals := make([]value.Value, 1000)
	for i := range vals {
		vals[i] = value.Int(int64(i))
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		t := table.New()
		if err := t.SetList(int64(len(vals)), vals...); err != nil {
			b.Fatal(err)
		}
		if int64(t.Len()) != int64(len(vals)) {
			b.Fatal("SetList length mismatch")
		}
	}
}
