// Command coroutine shows both coroutine faces: the Lua-side coroutine
// library pipeline and the Go-side handles behind it — CreateThread's
// stack anchor and Reference anchoring, Resume with the StatusOK/
// StatusYield vocabulary, the GoFunc yield contract (the suspension
// signal forwarded as-is; the resume arguments complete the frame), the
// yieldability guard, and CloseThread's official status switch.
//
// Run it with:
//
//	go run ./examples/coroutine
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
	fmt.Println("golua54 coroutine demo — Lua-side pipeline, Go-side handles, yield contract")
	fmt.Println()

	var out bytes.Buffer
	s := lua.NewState(lua.WithStdout(&out))
	if err := s.OpenLibs(); err != nil {
		fmt.Fprintln(os.Stderr, "OpenLibs:", err)
		return 1
	}

	// The yieldability guard: the main thread is permanently
	// non-yieldable (the official lua_isyieldable caliber).
	check("main thread is not yieldable", !s.IsYieldable(), "")
	err := s.Yield(lua.Int(1))
	check("yielding from the main thread reports explicitly",
		err != nil && strings.Contains(err.Error(), "yield from outside a coroutine"),
		fmt.Sprint(err))

	// The Lua-side pipeline: a classic producer-consumer over the
	// coroutine library.
	out.Reset()
	s.DoString(`
		local function producer()
			for i = 1, 3 do coroutine.yield(i * 10) end
		end
		local co = coroutine.create(producer)
		local got = {}
		while true do
			local ok, val = coroutine.resume(co)
			if not ok then error(val) end
			table.insert(got, val)
			if coroutine.status(co) == "dead" then break end
		end
		print("got " .. table.concat(got, ","))`)
	check("Lua-side producer-consumer",
		strings.TrimSpace(out.String()) == "got 10,20,30",
		fmt.Sprintf("out=%q", out.String()))

	// The Go-side handle: CreateThread anchors the thread value on the
	// creator's stack (the official lua_newthread caliber — the Go handle
	// is invisible to the Lua-layer collector, so the anchor or a
	// Reference is the host's job).
	s.DoString(`body = function(x) coroutine.yield(x + 1) return x + 2 end`)
	body, _ := s.Gets("body")
	topBefore := s.Top()
	co, err := s.CreateThread(body)
	check("CreateThread(body)", err == nil && co != nil, fmt.Sprint(err))
	check("the thread value anchors on the creator stack",
		s.Top() == topBefore+1, fmt.Sprintf("top=%d want=%d", s.Top(), topBefore+1))

	// Reference anchoring (the alternative to the stack anchor): Ref the
	// thread value, release the anchor, GetRef restores it (RAW — the
	// official caliber).
	threadVal := s.Get(-1)
	ref, refErr := s.Ref(threadVal)
	s.Pop(1) // release the stack anchor
	anchored := s.GetRef(ref)
	check("Reference anchoring: Ref/GetRef round trip keeps the thread",
		refErr == nil && ref >= 0 && anchored.Type() == lua.TypeThread,
		fmt.Sprintf("ref=%d err=%v type=%v", ref, refErr, anchored.TypeName()))
	s.Unref(ref)

	// Resume drives the body: the first resume binds x and collects the
	// yielded value; the second completes the frame with its arguments.
	vals, st, rerr := s.Resume(co, lua.Int(41))
	check("resume #1: StatusYield collects 42",
		st == lua.StatusYield && rerr == nil && len(vals) == 1 && vals[0].Int() == 42,
		fmt.Sprintf("st=%d vals=%v err=%v", st, vals, rerr))
	vals, st, rerr = s.Resume(co, lua.Int(999))
	check("resume #2: StatusOK carries the body's return (x+2 = 43)",
		st == lua.StatusOK && rerr == nil && len(vals) == 1 && vals[0].Int() == 43,
		fmt.Sprintf("st=%d vals=%v err=%v", st, vals, rerr))
	// The dead caliber: a later Resume reports the official error object.
	var lerr *lua.Error
	_, st, rerr = s.Resume(co, lua.Int(1))
	check("resuming the dead coroutine reports the official error",
		st == lua.StatusErrRun && errors.As(rerr, &lerr) &&
			lerr.Value.Str() == "cannot resume dead coroutine",
		fmt.Sprintf("st=%d err=%v", st, rerr))

	// The GoFunc yield contract: Yield returns the suspension signal; the
	// GoFunc forwards it AS-IS; Resume collects the yielded values and the
	// next resume's arguments complete the frame (the c-resume2 shape).
	yielder, err := s.NewFunction(func(st *lua.State, args ...lua.Value) ([]lua.Value, error) {
		return nil, st.Yield(lua.Str("yielded"), lua.Int(42))
	})
	check("NewFunction(yielder)", err == nil, fmt.Sprint(err))
	co2, err := s.CreateThread(yielder)
	check("CreateThread(yielder)", err == nil, fmt.Sprint(err))
	vals, st, rerr = s.Resume(co2)
	check("GoFunc yield: Resume collects the yielded values",
		st == lua.StatusYield && rerr == nil && len(vals) == 2 &&
			vals[0].Str() == "yielded" && vals[1].Int() == 42,
		fmt.Sprintf("st=%d vals=%v err=%v", st, vals, rerr))
	vals, st, rerr = s.Resume(co2, lua.Str("resumed"))
	check("resume completes the frame with its arguments",
		st == lua.StatusOK && rerr == nil && len(vals) == 1 && vals[0].Str() == "resumed",
		fmt.Sprintf("st=%d vals=%v err=%v", st, vals, rerr))

	// The running-thread view inside a coroutine body: the State a native
	// receives inside the body IS yieldable there.
	s.Register("can_yield", func(st *lua.State, args ...lua.Value) ([]lua.Value, error) {
		return []lua.Value{lua.Bool(st.IsYieldable())}, nil
	})
	out.Reset()
	s.DoString(`
		local co3 = coroutine.create(function() print(can_yield()) end)
		coroutine.resume(co3)`)
	check("inside a coroutine body the native's view is yieldable",
		strings.TrimSpace(out.String()) == "true", fmt.Sprintf("out=%q", out.String()))

	// CloseThread's official status switch: dead or suspended close
	// cleanly (nil); a running coroutine is rejected (not reachable from
	// the Go side here — the official guard, lcorolib.c:170-189).
	coS, err := s.CreateThread(mustLoad(s, `return function() coroutine.yield() end`))
	check("CreateThread(suspended-candidate)", err == nil, fmt.Sprint(err))
	s.Resume(coS) // now suspended
	check("CloseThread(suspended) == nil", s.CloseThread(coS) == nil, "")

	coD, _ := s.CreateThread(mustLoad(s, `return function() return "fin" end`))
	s.Resume(coD) // runs to completion — dead
	check("CloseThread(dead) == nil", s.CloseThread(coD) == nil, "")

	s.Close()
	fmt.Println()
	if failures == 0 {
		fmt.Println("All probes matched their registered outcomes.")
		return 0
	}
	fmt.Printf("%d probe(s) FAILED.\n", failures)
	return 1
}

// mustLoad compiles a body chunk for CreateThread (the example's helper —
// a load failure is a harness error and exits non-zero).
func mustLoad(s *lua.State, src string) lua.Value {
	v, err := s.LoadString(src)
	if err != nil {
		failures++
		fmt.Printf("  [FAIL] load body (%s): %v\n", src, err)
		return lua.Nil()
	}
	return v
}
