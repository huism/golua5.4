// Command native_function shows Go functions living inside Lua: Register
// (global natives), NewFunction (standalone function values), multi-return
// results, varargs, the argument-type vocabulary, the error channel
// (catchable from the script), and the Go-panic boundary conversion.
//
// Run it with:
//
//	go run ./examples/native_function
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
	fmt.Println("golua54 native_function demo — Register, NewFunction, values, errors")
	fmt.Println()

	var out bytes.Buffer
	s := lua.NewState(lua.WithStdout(&out))
	if err := s.OpenLibs(); err != nil {
		fmt.Fprintln(os.Stderr, "OpenLibs:", err)
		return 1
	}

	// Register: a GoFunc becomes a global Lua function. Its results become
	// the call's return values (the LUA_MULTRET caliber collects all).
	err := s.Register("double", func(st *lua.State, args ...lua.Value) ([]lua.Value, error) {
		return []lua.Value{lua.Int(args[0].Int() * 2)}, nil
	})
	check("Register(double)", err == nil, fmt.Sprint(err))
	out.Reset()
	s.DoString(`print(double(21))`)
	check("Lua calls the native: double(21) == 42",
		strings.TrimSpace(out.String()) == "42", fmt.Sprintf("out=%q", out.String()))

	// Multi-return: two results, two Lua receivers.
	s.Register("divmod", func(st *lua.State, args ...lua.Value) ([]lua.Value, error) {
		a, b := args[0].Int(), args[1].Int()
		return []lua.Value{lua.Int(a / b), lua.Int(a % b)}, nil
	})
	out.Reset()
	s.DoString(`local q, r = divmod(17, 5) print(q, r)`)
	check("multi-return: local q, r = divmod(17, 5)",
		strings.TrimSpace(out.String()) == "3\t2", fmt.Sprintf("out=%q", out.String()))

	// Varargs: the argument slice carries whatever the call passed.
	s.Register("count", func(st *lua.State, args ...lua.Value) ([]lua.Value, error) {
		return []lua.Value{lua.Int(int64(len(args)))}, nil
	})
	out.Reset()
	s.DoString(`print(count(1, 2, 3), count())`)
	check("varargs: count(1,2,3) == 3, count() == 0",
		strings.TrimSpace(out.String()) == "3\t0", fmt.Sprintf("out=%q", out.String()))

	// The argument-type vocabulary: TypeName renders the official
	// lua_typename words.
	s.Register("kindof", func(st *lua.State, args ...lua.Value) ([]lua.Value, error) {
		return []lua.Value{lua.Str(args[0].TypeName())}, nil
	})
	out.Reset()
	s.DoString(`print(kindof("s"), kindof(1), kindof(1.5), kindof(true), kindof(nil))`)
	check("TypeName: string/number/number/boolean/nil",
		strings.TrimSpace(out.String()) == "string\tnumber\tnumber\tboolean\tnil",
		fmt.Sprintf("out=%q", out.String()))

	// The error channel: a GoFunc's error becomes a Lua error the script
	// catches (pcall/xpcall) — the host's failure is data, never a crash.
	s.Register("fail", func(st *lua.State, args ...lua.Value) ([]lua.Value, error) {
		return nil, errors.New("native failure")
	})
	out.Reset()
	s.DoString(`local ok, e = pcall(fail) print(ok, e)`)
	check("error channel: catchable from the script",
		strings.TrimSpace(out.String()) == "false\tnative failure",
		fmt.Sprintf("out=%q", out.String()))

	// The panic boundary: a Go panic never crosses the API — the enclosing
	// protection boundary converts it (ADR-0008 (b)).
	s.Register("explode", func(st *lua.State, args ...lua.Value) ([]lua.Value, error) {
		panic("probe-panic-value")
	})
	out.Reset()
	s.DoString(`local ok, e = pcall(explode) print(ok, e)`)
	check("panic converts at the protection boundary",
		strings.Contains(out.String(), "false") &&
			strings.Contains(out.String(), "internal error: probe-panic-value"),
		fmt.Sprintf("out=%q", out.String()))

	// NewFunction: the same GoFunc shape as a standalone value — assign it
	// anywhere a Lua function fits.
	triple, err := s.NewFunction(func(st *lua.State, args ...lua.Value) ([]lua.Value, error) {
		return []lua.Value{lua.Int(args[0].Int() * 3)}, nil
	})
	check("NewFunction(triple)", err == nil, fmt.Sprint(err))
	s.Sets("triple", triple)
	out.Reset()
	s.DoString(`print(triple(14))`)
	check("the value is callable from Lua: triple(14) == 42",
		strings.TrimSpace(out.String()) == "42", fmt.Sprintf("out=%q", out.String()))

	// The running-thread view: a native receives the State view of the
	// thread it runs on (main here; the coroutine example shows the
	// coroutine-body view).
	s.Register("onMain", func(st *lua.State, args ...lua.Value) ([]lua.Value, error) {
		return []lua.Value{lua.Bool(!st.IsYieldable())}, nil
	})
	out.Reset()
	s.DoString(`print(onMain())`)
	check("the State view is the running thread's (main: not yieldable)",
		strings.TrimSpace(out.String()) == "true", fmt.Sprintf("out=%q", out.String()))

	s.Close()
	fmt.Println()
	if failures == 0 {
		fmt.Println("All probes matched their registered outcomes.")
		return 0
	}
	fmt.Printf("%d probe(s) FAILED.\n", failures)
	return 1
}
