// Command embedding walks the golua54 embedding basics: state lifecycle,
// running chunks, calling Lua functions from Go (multi-return results),
// global exchange in both directions, the low-level stack API, the error
// boundary (Lua errors and the Go-panic conversion), the parallel
// multi-State ownership contract, and the defined post-close behavior.
//
// Run it with:
//
//	go run ./examples/embedding
//
// Self-verifying: every probe must produce its registered outcome; the
// process exits non-zero on any mismatch.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/huism/golua54/lua"
)

var failures int

// check reports one probe's outcome (the examples' shared harness shape).
func check(probe string, ok bool, detail string) {
	if ok {
		fmt.Printf("  [ok]   %s\n", probe)
		return
	}
	failures++
	fmt.Printf("  [FAIL] %s (%s)\n", probe, detail)
}

func main() {
	if demo() != 0 {
		os.Exit(1)
	}
}

func demo() int {
	fmt.Println("golua54 embedding demo — lifecycle, execution, stack API, error boundary")
	fmt.Println()

	// The State owns its I/O channels: WithStdout captures the script's
	// print output (the default is the process's os.Stdout).
	var out bytes.Buffer
	s := lua.NewState(lua.WithStdout(&out))

	// Lifecycle: OpenLibs installs the full official-compatible set.
	check("OpenLibs", s.OpenLibs() == nil, "open failed")

	// Running a chunk, then calling its function from Go.
	check("DoString defines add",
		s.DoString(`function add(a, b) return a + b end`) == nil, "")
	res, err := s.Call("add", lua.Int(10), lua.Int(20))
	check("Call(add, 10, 20) == 30",
		err == nil && len(res) == 1 && res[0].Int() == 30,
		fmt.Sprintf("res=%v err=%v", res, err))

	// Multi-return results travel in the slice (the LUA_MULTRET caliber).
	s.DoString(`function divmod(a, b) return a // b, a % b end`)
	res, err = s.Call("divmod", lua.Int(17), lua.Int(5))
	check("multi-return: divmod(17, 5) == 3, 2",
		err == nil && len(res) == 2 && res[0].Int() == 3 && res[1].Int() == 2,
		fmt.Sprintf("res=%v err=%v", res, err))

	// Globals in both directions (metamethod-aware, the luaL_getfield/
	// setfield caliber).
	out.Reset()
	s.Sets("greeting", lua.Str("hello from Go"))
	s.DoString(`print(greeting)`)
	g, gerr := s.Gets("greeting")
	check("Sets/Gets round trip + print capture",
		gerr == nil && g.Str() == "hello from Go" &&
			strings.Contains(out.String(), "hello from Go"),
		fmt.Sprintf("g=%v err=%v out=%q", g, gerr, out.String()))

	// Error boundary: a Lua error surfaces as *lua.Error carrying the
	// original object and the traceback snapshot.
	err = s.DoString(`error("boom")`)
	var le *lua.Error
	check("Lua error is *lua.Error with object + traceback",
		errors.As(err, &le) && strings.Contains(le.Error(), "boom") && le.Traceback != "",
		fmt.Sprintf("err=%v", err))

	// The Go-panic conversion: a panic inside a native never crosses the
	// API — the protection boundary converts it to a catchable Lua error.
	s.Register("explode", func(st *lua.State, args ...lua.Value) ([]lua.Value, error) {
		panic("probe-panic-value")
	})
	out.Reset()
	s.DoString(`local ok, e = pcall(explode) print(ok, e)`)
	check("Go panic converts at the protection boundary",
		strings.Contains(out.String(), "false") &&
			strings.Contains(out.String(), "internal error: probe-panic-value"),
		fmt.Sprintf("out=%q", out.String()))

	// The low-level stack API: Push/Top/Get/Check*/Pop exchange Go values
	// with the official index caliber (1-based, negative from the top).
	s.Push(lua.Int(7))
	s.Push(lua.Str("x"))
	top := s.Top()
	v1, v2 := s.Get(1), s.Get(2)
	n, _ := s.CheckInteger(1)
	str2, _ := s.CheckString(2)
	s.Pop(2)
	check("stack API: Push/Top/Get/Check*/Pop",
		top == 2 && v1.Int() == 7 && v2.Str() == "x" && n == 7 && str2 == "x" && s.Top() == 0,
		fmt.Sprintf("top=%d v1=%v v2=%v n=%d str2=%q top-after=%d", top, v1, v2, n, str2, s.Top()))

	// The ownership contract: one State is single-goroutine; independent
	// States run in parallel (each owns its runtime state and GC group).
	const workers = 4
	var wg sync.WaitGroup
	sums := make([]int64, workers)
	errs := make([]error, workers)
	for i := range workers {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			w := lua.NewState()
			defer w.Close()
			if err := w.OpenLibs(); err != nil {
				errs[id] = err
				return
			}
			if err := w.DoString(`local sum = 0
				for i = 1, 50000 do sum = sum + i end
				result = sum`); err != nil {
				errs[id] = err
				return
			}
			v, err := w.Gets("result")
			if err != nil {
				errs[id] = err
				return
			}
			sums[id] = v.Int()
		}(i)
	}
	wg.Wait()
	want := int64(50000 * 50001 / 2)
	ok := true
	detail := ""
	for _, err := range errs {
		if err != nil {
			ok, detail = false, err.Error()
		}
	}
	for _, sum := range sums {
		if sum != want {
			ok, detail = false, fmt.Sprintf("sum=%d want=%d", sum, want)
		}
	}
	check("parallel multi-State: 4 workers agree (single-goroutine per State)", ok, detail)

	// Close contract: idempotent; post-close behavior is defined and never
	// a panic — mutating ops report ErrStateClosed, queries answer the
	// empty-state values.
	s.Close()
	s.Close() // idempotent
	check("post-close: mutating op reports ErrStateClosed",
		errors.Is(s.Push(lua.Int(1)), lua.ErrStateClosed), "push after close")
	check("post-close: queries answer the empty-state value",
		s.Top() == 0 && s.Get(1).IsNil() && s.Type(1) == lua.TypeNone,
		fmt.Sprintf("top=%d type=%v", s.Top(), s.Type(1)))

	fmt.Println()
	if failures == 0 {
		fmt.Println("All probes matched their registered outcomes.")
		return 0
	}
	fmt.Printf("%d probe(s) FAILED.\n", failures)
	return 1
}
