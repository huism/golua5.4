// Public embedding API benchmarks (PRJ-014): the lua/ surface — state
// lifecycle, stack ops, global access, the GoFunc boundary, protected
// calls, debug hooks, registry refs, userdata + metatables, and type
// queries. These measure host-side machinery, not Lua workloads (those
// live in the VM/stdlib/pipeline batteries).
package benchmark

import (
	"testing"

	"github.com/huism/golua54/lua"
)

const (
	apiStackN    = 100 // stack values pushed/popped per iteration
	apiRefCycles = 50  // registry ref cycles per iteration
	apiHookLines = 500 // hook workload lines per iteration
)

// BenchmarkAPILifecycle measures state construction + teardown (bare
// state — the cheapest embedder shape).
func BenchmarkAPILifecycle(b *testing.B) {
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s := lua.NewState()
		s.Close()
	}
}

// BenchmarkAPILifecycleOpenLibs measures state construction + full
// library registration + teardown.
func BenchmarkAPILifecycleOpenLibs(b *testing.B) {
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s := lua.NewState()
		if err := s.OpenLibs(); err != nil {
			b.Fatal(err)
		}
		s.Close()
	}
}

// BenchmarkAPIStack measures stack push/get/pop throughput (apiStackN
// values per iteration; the sum check keeps the reads live).
func BenchmarkAPIStack(b *testing.B) {
	s := lua.NewState()
	b.Cleanup(s.Close)
	wantSum := int64(apiStackN) * (int64(apiStackN) - 1) / 2
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for k := 0; k < apiStackN; k++ {
			if err := s.Push(lua.Int(int64(k))); err != nil {
				b.Fatal(err)
			}
		}
		if s.Top() != apiStackN {
			b.Fatalf("stack top = %d, want %d", s.Top(), apiStackN)
		}
		sum := int64(0)
		for k := 1; k <= apiStackN; k++ {
			sum += s.Get(k).Int()
		}
		if sum != wantSum {
			b.Fatalf("stack sum = %d, want %d", sum, wantSum)
		}
		if err := s.Pop(apiStackN); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkAPISetsGets measures global-table access through the API
// (the Sets/Gets route — global name resolution cost).
func BenchmarkAPISetsGets(b *testing.B) {
	s := lua.NewState()
	b.Cleanup(s.Close)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for k := 0; k < apiStackN; k++ {
			if err := s.Sets("bench_global", lua.Int(int64(k))); err != nil {
				b.Fatal(err)
			}
			got, err := s.Gets("bench_global")
			if err != nil {
				b.Fatal(err)
			}
			if got.Int() != int64(k) {
				b.Fatalf("SetsGets round-trip: got %d, want %d", got.Int(), int64(k))
			}
		}
	}
}

// BenchmarkAPIFuncNoOp measures the GoFunc boundary on a no-op native
// function (the PrecallC route — the argument/return marshalling floor).
func BenchmarkAPIFuncNoOp(b *testing.B) {
	s := lua.NewState()
	b.Cleanup(s.Close)
	if err := s.Register("bench_noop", func(st *lua.State, args ...lua.Value) ([]lua.Value, error) {
		return nil, nil
	}); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := s.Call("bench_noop"); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkAPIFuncArgs measures the GoFunc boundary with arguments and a
// return value (sum of three int args).
func BenchmarkAPIFuncArgs(b *testing.B) {
	s := lua.NewState()
	b.Cleanup(s.Close)
	if err := s.Register("bench_sum", func(st *lua.State, args ...lua.Value) ([]lua.Value, error) {
		var total int64
		for _, a := range args {
			total += a.Int()
		}
		return []lua.Value{lua.Int(total)}, nil
	}); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		got, err := s.Call("bench_sum", lua.Int(1), lua.Int(2), lua.Int(3))
		if err != nil {
			b.Fatal(err)
		}
		if len(got) != 1 || got[0].Int() != 6 {
			b.Fatalf("bench_sum returned %v, want 6", got)
		}
	}
}

// BenchmarkAPIPCall measures the protected-call boundary (Gets + PCall
// of a Lua function per iteration).
func BenchmarkAPIPCall(b *testing.B) {
	s := lua.NewState()
	b.Cleanup(s.Close)
	if err := s.DoString("function bench_target(x) return x + 1 end"); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		fn, err := s.Gets("bench_target")
		if err != nil {
			b.Fatal(err)
		}
		out, err := s.PCall(fn, lua.Int(41))
		if err != nil {
			b.Fatal(err)
		}
		if len(out) != 1 || out[0].Int() != 42 {
			b.Fatalf("PCall returned %v, want 42", out)
		}
	}
}

// BenchmarkAPISetHookLine measures the debug-hook facility with a line
// mask (the Go callback overhead face). A warmup call verifies the hook
// actually fires — a silent no-hook bench would measure nothing.
func BenchmarkAPISetHookLine(b *testing.B) {
	s := lua.NewState()
	b.Cleanup(s.Close)
	if err := s.DoString(`
function hookwork(n)
  local acc = 0
  for i = 1, n do
    acc = acc + i
  end
  return acc
end`); err != nil {
		b.Fatal(err)
	}
	hookCalls := 0
	if err := s.SetHook(func(st *lua.State, ar *lua.Debug) error {
		hookCalls++
		return nil
	}, lua.MaskLine, 1); err != nil {
		b.Fatal(err)
	}
	if _, err := s.Call("hookwork", lua.Int(10)); err != nil {
		b.Fatal(err)
	}
	if hookCalls == 0 {
		b.Fatal("line hook never fired — workload would measure nothing")
	}
	want := int64(apiHookLines) * (int64(apiHookLines) + 1) / 2
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		got, err := s.Call("hookwork", lua.Int(apiHookLines))
		if err != nil {
			b.Fatal(err)
		}
		if len(got) != 1 || got[0].Int() != want {
			b.Fatalf("hookwork returned %v, want %d", got, want)
		}
	}
}

// BenchmarkAPIRegistryRef measures registry ref/GetRef/Unref cycles
// (apiRefCycles per iteration).
func BenchmarkAPIRegistryRef(b *testing.B) {
	s := lua.NewState()
	b.Cleanup(s.Close)
	v := lua.Str("bench-ref-value")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for k := 0; k < apiRefCycles; k++ {
			ref, err := s.Ref(v)
			if err != nil {
				b.Fatal(err)
			}
			got := s.GetRef(ref)
			if got.Str() != "bench-ref-value" {
				b.Fatal("GetRef mismatch")
			}
			if err := s.Unref(ref); err != nil {
				b.Fatal(err)
			}
		}
	}
}

// BenchmarkAPIUserdataMetatable measures userdata creation + metatable
// attach/read round-trip.
func BenchmarkAPIUserdataMetatable(b *testing.B) {
	s := lua.NewState()
	b.Cleanup(s.Close)
	if err := s.DoString("bench_mt = {}"); err != nil {
		b.Fatal(err)
	}
	mt, err := s.Gets("bench_mt")
	if err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ud, err := s.NewUserdata(struct{ X int }{7})
		if err != nil {
			b.Fatal(err)
		}
		if err := s.SetMetatable(ud, mt); err != nil {
			b.Fatal(err)
		}
		back := s.GetMetatable(ud)
		if !back.IsTable() {
			b.Fatal("metatable round-trip lost the table")
		}
	}
}

// BenchmarkAPITypes measures type queries across the five host-construct
// kinds (push + Type/Is* + pop per iteration).
func BenchmarkAPITypes(b *testing.B) {
	s := lua.NewState()
	b.Cleanup(s.Close)
	vals := []lua.Value{lua.Nil(), lua.Bool(true), lua.Int(1), lua.Float(1.5), lua.Str("t")}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, v := range vals {
			if err := s.Push(v); err != nil {
				b.Fatal(err)
			}
		}
		if s.Type(1) != lua.TypeNil || !s.IsNil(1) {
			b.Fatal("nil type mismatch")
		}
		if !s.IsBoolean(2) {
			b.Fatal("bool type mismatch")
		}
		if !s.IsInteger(3) {
			b.Fatal("int type mismatch")
		}
		if !s.IsNumber(4) {
			b.Fatal("float type mismatch")
		}
		if !s.IsString(5) {
			b.Fatal("string type mismatch")
		}
		if err := s.Pop(5); err != nil {
			b.Fatal(err)
		}
	}
}
