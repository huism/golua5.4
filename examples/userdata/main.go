// Command userdata shows host payloads riding Lua objects: creation, the
// payload round trip, identity through Lua-side storage, metatables via
// the Go-side SetMetatable (the official lua_setmetatable caliber — the
// Lua-side setmetatable builtin stays table-only), __tostring/__index
// dispatch through GoFunc natives, and the registered rejections.
//
// Run it with:
//
//	go run ./examples/userdata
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

// Counter is the host payload type — an arbitrary Go value travels with
// the userdata object. The GC does not trace into the payload (Go owns
// it; the official udata carries only the opaque block).
type Counter struct {
	Owner string
	Count int
}

func main() {
	if demo() != 0 {
		os.Exit(1)
	}
}

func demo() int {
	fmt.Println("golua54 userdata demo — payloads, metatables, identity, rejections")
	fmt.Println()

	var out bytes.Buffer
	s := lua.NewState(lua.WithStdout(&out))
	if err := s.OpenLibs(); err != nil {
		fmt.Fprintln(os.Stderr, "OpenLibs:", err)
		return 1
	}

	// Creation + the payload round trip.
	ud, err := s.NewUserdata(Counter{Owner: "worker", Count: 5})
	check("NewUserdata(payload)", err == nil, fmt.Sprint(err))
	check("Sets round trip", s.Sets("counter", ud) == nil, "")
	back, ok := ud.Userdata()
	c, isCounter := back.(Counter)
	check("payload round trip: Userdata() restores the Go value",
		ok && isCounter && c.Owner == "worker" && c.Count == 5,
		fmt.Sprintf("payload=%v ok=%t", back, ok))

	// The metatable: built on the Lua side, attached on the Go side. The
	// Lua-side setmetatable builtin is table-only (the official caliber);
	// userdata metatables ride lua_setmetatable — here SetMetatable. The
	// metamethods are Lua closures over Go natives that read the payload.
	s.Register("native_tostring", func(st *lua.State, args ...lua.Value) ([]lua.Value, error) {
		p, ok := args[0].Userdata()
		c, isCounter := p.(Counter)
		if !ok || !isCounter {
			return nil, fmt.Errorf("payload lost")
		}
		return []lua.Value{lua.Str(fmt.Sprintf("Counter(%s,%d)", c.Owner, c.Count))}, nil
	})
	s.Register("native_index", func(st *lua.State, args ...lua.Value) ([]lua.Value, error) {
		p, ok := args[0].Userdata()
		c, isCounter := p.(Counter)
		if !ok || !isCounter {
			return nil, fmt.Errorf("payload lost")
		}
		switch args[1].Str() {
		case "owner":
			return []lua.Value{lua.Str(c.Owner)}, nil
		case "count":
			return []lua.Value{lua.Int(int64(c.Count))}, nil
		}
		return []lua.Value{lua.Nil()}, nil
	})
	if err := s.DoString(`
		mt = {}
		mt.__tostring = function(u) return native_tostring(u) end
		mt.__index = function(u, k) return native_index(u, k) end`); err != nil {
		check("metatable script", false, err.Error())
	}
	mtv, _ := s.Gets("mt")
	check("SetMetatable(userdata, table)", s.SetMetatable(ud, mtv) == nil, "")

	out.Reset()
	s.DoString(`print(tostring(counter)) print(counter.owner, counter.count)`)
	check("__tostring/__index dispatch through the natives",
		strings.TrimSpace(out.String()) == "Counter(worker,5)\nworker\t5",
		fmt.Sprintf("out=%q", out.String()))

	// Identity survives Lua-side storage: the object outlives its global.
	out.Reset()
	s.DoString(`holder = {counter} counter = nil print(tostring(holder[1] ~= nil))`)
	check("identity through storage (global cleared, object alive)",
		strings.TrimSpace(out.String()) == "true", fmt.Sprintf("out=%q", out.String()))

	// GetMetatable round trip on a live object.
	ud2, _ := s.NewUserdata(Counter{Owner: "second", Count: 1})
	s.Sets("counter2", ud2)
	s.SetMetatable(ud2, mtv)
	got := s.GetMetatable(ud2)
	check("GetMetatable round trip", got.IsTable(), got.TypeName())

	// The registered rejections — loud, never faked (CLAUDE.md §6): a
	// non-table metatable is a TypeError; kinds other than table/userdata/
	// string report the unimplemented type-global slots explicitly.
	err = s.SetMetatable(ud2, lua.Int(5))
	var terr *lua.TypeError
	check("SetMetatable(userdata, non-table) rejects",
		errors.As(err, &terr) && strings.Contains(terr.Error(), "table expected"),
		fmt.Sprint(err))
	err = s.SetMetatable(lua.Bool(true), mtv)
	check("SetMetatable(boolean target) reports loudly",
		err != nil && strings.Contains(err.Error(), "unimplemented"), fmt.Sprint(err))

	fmt.Println()
	fmt.Println("Note: __gc finalizers register through the metatable (the")
	fmt.Println("checkfinalizer caliber); their firing is the collector's job —")
	fmt.Println("there is no public GC step, and Close does not run __gc (the")
	fmt.Println("official lua_close frees objects without running finalizers).")
	fmt.Println()

	s.Close()
	if failures == 0 {
		fmt.Println("All probes matched their registered outcomes.")
		return 0
	}
	fmt.Printf("%d probe(s) FAILED.\n", failures)
	return 1
}
