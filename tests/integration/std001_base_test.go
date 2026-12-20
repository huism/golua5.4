package integration

// STD-001 — the base library end-to-end through the REAL compiler + VM +
// harness: the luaopen_base globals that STD-001 lands (type, tonumber,
// select, assert, getmetatable, setmetatable, rawequal/rawlen/rawget/rawset,
// next, pairs, ipairs, _G, _VERSION) exercised as Lua programs against the
// harness NewEnv, which now registers the real internal/stdlib/base mirror via
// base.OpenBase (lbaselib.c:537-548). The battery complements the bare-state
// unit tests in internal/stdlib/base/library_test.go: it pins the FULL
// frame geometry (the VM call site, the __pairs metamethod's L.Call path, the
// generic-for driving of a pairs result, the ipairs iterator's generic-for
// driving incl. the __index-function metamethod call) that a bare state
// cannot reach.
//
// Golden discipline (CLAUDE.md §6): every expectation below was captured
// FIRST from the official Lua 5.4.9 reference build
// (~/code/lua-ref/lua-5.4.9-src/lua-5.4.9/src/lua, capture 2026-12-15/16,
// probes /tmp/std001 b01-b09 + /tmp/std001e2e s01-s06) and the implementation
// was never bent to fit them. Two official/golua54 divergences are deliberately
// kept OUT of these goldens and registered instead:
//   - getmetatable(string): the official returns its non-nil string metatable
//     (whose __index is the string library); golua54 has no string metatable
//     until STD-002 (KI-020), so getmetatable on a string reports nil. s03
//     therefore checks getmetatable only for tables and numbers.
//   - error decoration geometry: the official's "file:line: " prefix comes
//     from luaL_error's luaL_where(L, 1) at raise time (lauxlib.c:235-243) —
//     the position of the frame that called the C function ("" for a C caller,
//     no line) — NOT from the CLI msghandler (lua.c:135-147), which only
//     appends the traceback. Every raiser in this battery is called directly
//     by pcall (a C caller frame), so luaL_where(1) yields "" and the caught
//     errors compare BARE on both sides. The Lua-caller (decorated) arm and the
//     full level counting are pinned by the b-probes in
//     std001_base_golden_test.go.
//
// Coverage map:
//   - s01: type over all kinds; tonumber standard (decimal/hex/float/space-
//     trimmed) + pushfail nils; select '#' / positive / negative index + the
//     out-of-range error.
//   - s02: assert (all-arguments return, custom message, the default); the
//     raw* family (rawlen table/string, rawget hit/miss, rawset store + len,
//     rawequal number-by-value + object identity) + the rawlen type error.
//   - s03: getmetatable (table metatable, __index reachable, nil for a bare
//     table/number); __metatable protection ("locked" + the change refusal);
//     the setmetatable argument-error vocabulary; nil removal.
//   - s04: next (first/resume/exhausted + the invalid-key LUA error); pairs
//     default traversal under a generic-for; the __pairs METAMETHOD path
//     (L.Call returns the iterator triple; the generic-for then drives it).
//   - s05: the luaopen_base globals _VERSION ("Lua 5.4") and _G (the global
//     table itself).
//   - s06: ipairs (lbaselib.c:302-320) — the iterator triple, plain and
//     hole-truncated iteration under a generic-for, both __index arms (the
//     table chain AND the function call a bare state cannot make), string
//     control coercion, the maxinteger wrap-around, the non-indexable-state
//     typeerror, and the checkinteger vocabulary (the official '?' name for
//     the unnamed ipairsaux frame).

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/huism/golua54/tests/harness"
)

func TestStd001BaseLibraryBattery(t *testing.T) {
	probes := []struct {
		name   string
		src    string
		golden string
	}{
		{
			name: "s01.lua",
			src: `-- STD-001 s01: type over all kinds; tonumber standard conversion
-- (decimal/hex/float/space-trimmed) + pushfail nils; select '#' / positive /
-- negative index + the out-of-range error.
print(type(nil), type(true), type(1), type("s"), type({}), type(print))
print(tonumber("10"), tonumber("0x1F"), tonumber("1e2"), tonumber(" 42 "))
print(tonumber("123abc"), tonumber(true))
print(select("#", 1, 2, 3), select(2, "a", "b", "c"), select(-1, "a", "b", "c"))
print(pcall(select, 0))`,
			golden: "nil\tboolean\tnumber\tstring\ttable\tfunction\n" +
				"10\t31\t100.0\t42\n" +
				"nil\tnil\n" +
				"3\tb\tc\n" +
				"false\tbad argument #1 to 'select' (index out of range)\n",
		},
		{
			name: "s02.lua",
			src: `-- STD-001 s02: assert (all-arguments return, custom message); the raw*
-- family (rawlen table/string, rawget hit/miss, rawset store + len + the
-- nil-key LUA error a protected caller catches, rawequal number-by-value +
-- object identity) + the rawlen type error.
print(assert(1, "x", "y"))
print(pcall(assert, false, "custom"))
local t = {[1]="a", [2]="b", k="v"}
print(rawlen(t), rawlen("hello"))
print(rawget(t, 1), rawget(t, "k"), rawget(t, 99))
rawset(t, 3, "c")
print(t[3], #t)
print(rawequal(1, 1.0), rawequal(t, t))
print(pcall(rawset, {}, nil, 1))
print(pcall(rawlen, 42))`,
			golden: "1\tx\ty\n" +
				"false\tcustom\n" +
				"2\t5\n" +
				"a\tv\tnil\n" +
				"c\t3\n" +
				"true\ttrue\n" +
				"false\ttable index is nil\n" +
				"false\tbad argument #1 to 'rawlen' (table or string expected, got number)\n",
		},
		{
			name: "s03.lua",
			src: `-- STD-001 s03: getmetatable (table metatable, __index reachable, nil for a
-- bare table/number); __metatable protection; the setmetatable argument-error
-- vocabulary; nil removal. (getmetatable(string) is the KI-020/STD-002 gap —
-- omitted here on purpose.)
local t = setmetatable({}, {__index = function() return 7 end})
print(getmetatable(t).__index ~= nil)
print(getmetatable({}) == nil, getmetatable(42) == nil)
local p = setmetatable({}, {__metatable = "locked"})
print(getmetatable(p))
print(pcall(setmetatable, p, {}))
print(pcall(setmetatable, 42, {}))
print(pcall(setmetatable, {}))
local q = setmetatable({}, {})
print(setmetatable(q, nil) == q, getmetatable(q) == nil)`,
			golden: "true\n" +
				"true\ttrue\n" +
				"locked\n" +
				"false\tcannot change a protected metatable\n" +
				"false\tbad argument #1 to 'setmetatable' (table expected, got number)\n" +
				"false\tbad argument #2 to 'setmetatable' (nil or table expected, got no value)\n" +
				"true\ttrue\n",
		},
		{
			name: "s04.lua",
			src: `-- STD-001 s04: next (first/resume/exhausted + the invalid-key LUA error);
-- pairs default traversal under a generic-for; the __pairs METAMETHOD path
-- (L.Call returns the iterator triple; the generic-for then drives it).
local t = {10, 20, 30}
print(next(t))
local k, v = next(t, 1)
print(k, v)
print(next(t, 3))
print(pcall(next, {}, "nokey"))
local acc = {}
for k2, v2 in pairs({7, 8}) do acc[#acc+1] = k2 end
print(#acc)
local pt = setmetatable({7, 8}, {__pairs = function(self) return next, self, nil end})
local iter, s, ctl = pairs(pt)
print(type(iter), s == pt, ctl)
local sum = 0
for k3, v3 in pairs(pt) do sum = sum + v3 end
print(sum)`,
			golden: "1\t10\n" +
				"2\t20\n" +
				"nil\n" +
				"false\tinvalid key to 'next'\n" +
				"2\n" +
				"function\ttrue\tnil\n" +
				"15\n",
		},
		{
			name: "s05.lua",
			src: `-- STD-001 s05: the luaopen_base globals _VERSION ("Lua 5.4") and _G (the
-- global table itself).
print(_VERSION)
print(type(_G), _G == _G)
print(type(type), type(setmetatable))`,
			golden: "Lua 5.4\n" +
				"table\ttrue\n" +
				"function\tfunction\n",
		},
		{
			name: "s06.lua",
			src: `-- STD-001 s06: ipairs / ipairsaux (lbaselib.c:302-320) — the iterator
-- triple, plain iteration, the nil-hole stop, both __index arms (table
-- chain + function call), the wrap-around control increment, the
-- non-indexable-state typeerror, and the checkinteger vocabulary (the
-- official '?' name for the unnamed ipairsaux frame).
local t = {10, 20, 30}
local iter, st, ctrl = ipairs(t)
print(type(iter), st == t, ctrl)
print(select("#", ipairs(t)))
local s = ""
for i, v in ipairs(t) do s = s .. i .. ":" .. v .. " " end
print("[" .. s .. "]")
-- nil hole: iteration stops at the first nil (t[2] absent)
local t2 = {10, nil, 30}
s = ""
for i, v in ipairs(t2) do s = s .. i .. ":" .. v .. " " end
print("[" .. s .. "]")
-- __index as a table: ipairs walks the chain
local idx = {[1] = "a", [2] = "b", [3] = "c"}
local t3 = setmetatable({}, {__index = idx})
s = ""
for i, v in ipairs(t3) do s = s .. i .. ":" .. v .. " " end
print("[" .. s .. "]")
-- __index as a function: called with (chain object, raw key)
local t4 = setmetatable({}, {__index = function(_, i) if i <= 2 then return i * 100 end end})
s = ""
for i, v in ipairs(t4) do s = s .. i .. ":" .. v .. " " end
print("[" .. s .. "]")
-- string control coerces; wrap-around maxinteger + 1 -> mininteger (no
-- overflow error): the lookup misses and iteration ends. The literal is
-- math.maxinteger (the battery stays self-contained of the math library).
print(iter(st, "2"))
print(pcall(iter, t, 9223372036854775807))
-- non-indexable state: ipairs itself succeeds, the first iterator call
-- raises the official typeerror
local i42, s42, c42 = ipairs(42)
print(pcall(i42, s42, c42))
local inil, snil, cnil = ipairs(nil)
print(pcall(inil, snil, cnil))
-- error vocabulary
print(pcall(ipairs))
print(pcall(iter, t, 1.5))
print(pcall(iter, t, "x"))`,
			golden: "function\ttrue\t0\n" +
				"3\n" +
				"[1:10 2:20 3:30 ]\n" +
				"[1:10 ]\n" +
				"[1:a 2:b 3:c ]\n" +
				"[1:100 2:200 ]\n" +
				"3\t30\n" +
				"true\tnil\n" +
				"false\tattempt to index a number value\n" +
				"false\tattempt to index a nil value\n" +
				"false\tbad argument #1 to 'ipairs' (value expected)\n" +
				"false\tbad argument #2 to '?' (number has no integer representation)\n" +
				"false\tbad argument #2 to '?' (number expected, got string)\n",
		},
	}
	for _, p := range probes {
		t.Run(p.name, func(t *testing.T) {
			var out bytes.Buffer
			if err := harness.Run(p.name, p.src, &out); err != nil {
				t.Fatalf("run %s: %v", p.name, err)
			}
			if got := out.String(); got != p.golden {
				t.Errorf("output mismatch for %s:\ngot:\n%q\nwant:\n%q", p.name, got, p.golden)
			}
		})
	}
}

// TestDofileYieldResume pins the dofile yield-resume-return path (the
// files.lua:190-201 "test yielding during 'dofile'" shape, CONF-001). A
// chunk that yields inside dofile suspends through the resume worker's
// common poscall branch (ldo.c:828-835) — the yield resumptions never
// touch dofile's C frame. The RETURN resumption is different: unroll
// reaches dofile's frame and finishCcall (ldo.c:734-754) must complete it
// through the continuation lua_callk saved on the frame (lapi.c:1015-1016:
// k != NULL && yieldable -> ci->u.c.k = k before the yieldable luaD_call).
// Without that producer the frame arrived at finishCcall with K == nil and
// tripped the explicit Phase 10 boundary (cont.go:236) — files.lua died at
// :204 ("assert(f(200) == 100 + 200 * 101)", the third resumption).
//
// Golden captured FIRST from the official Lua 5.4.9 reference build
// (2026-12-19, probe /tmp/dfprobe.lua): the first resumption returns the
// chunk's first yield (10), the second its second yield (20), the third
// the chunk's return value (100 + 200*101 = 20300).
func TestDofileYieldResume(t *testing.T) {
	dir := t.TempDir()
	chunk := filepath.Join(dir, "yield-chunk.lua")
	body := "local x, z = coroutine.yield(10)\nlocal y = coroutine.yield(20)\nreturn x + y * z\n"
	if err := os.WriteFile(chunk, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	src := fmt.Sprintf(`-- df01: dofile across yields — the chunk yields twice, then returns.
local g = coroutine.wrap(dofile)
print("d1", g(%q))
print("d2", g(100, 101))
print("d3", g(200))`, chunk)
	var out bytes.Buffer
	if err := harness.Run("df01.lua", src, &out); err != nil {
		t.Fatalf("run df01.lua: %v", err)
	}
	if want := "d1\t10\nd2\t20\nd3\t20300\n"; out.String() != want {
		t.Errorf("output mismatch:\ngot:\n%q\nwant:\n%q", out.String(), want)
	}
}
