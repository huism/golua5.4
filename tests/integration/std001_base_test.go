package integration

// STD-001 — the base library end-to-end through the REAL compiler + VM +
// harness: the luaopen_base globals that STD-001 lands (type, tonumber,
// select, assert, getmetatable, setmetatable, rawequal/rawlen/rawget/rawset,
// next, pairs, _G, _VERSION) exercised as Lua programs against the harness
// NewEnv, which now registers the real internal/stdlib/base mirror via
// base.OpenBase (lbaselib.c:537-548). The battery complements the bare-state
// unit tests in internal/stdlib/base/library_test.go: it pins the FULL
// frame geometry (the VM call site, the __pairs metamethod's L.Call path, the
// generic-for driving of a pairs result) that a bare state cannot reach.
//
// Golden discipline (CLAUDE.md §6): every expectation below was captured
// FIRST from the official Lua 5.4.9 reference build
// (~/code/lua-ref/lua-5.4.9-src/lua-5.4.9/src/lua, capture 2026-12-15,
// probes /tmp/std001 b01-b09 + /tmp/std001e2e s01-s05) and the implementation
// was never bent to fit them. Two official/golua54 divergences are deliberately
// kept OUT of these goldens and registered instead:
//   - getmetatable(string): the official returns its non-nil string metatable
//     (whose __index is the string library); golua54 has no string metatable
//     until STD-002 (KI-020), so getmetatable on a string reports nil. s03
//     therefore checks getmetatable only for tables and numbers.
//   - uncaught-error decoration: the official's "file:line: " prefix on an
//     uncaught error is the CLI msghandler's (lua.c:135, Phase 10 — KI-026
//     family); every error here is caught through pcall and compared BARE.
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

import (
	"bytes"
	"testing"

	"golua54/tests/harness"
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
-- family (rawlen table/string, rawget hit/miss, rawset store + len, rawequal
-- number-by-value + object identity) + the rawlen type error.
print(assert(1, "x", "y"))
print(pcall(assert, false, "custom"))
local t = {[1]="a", [2]="b", k="v"}
print(rawlen(t), rawlen("hello"))
print(rawget(t, 1), rawget(t, "k"), rawget(t, 99))
rawset(t, 3, "c")
print(t[3], #t)
print(rawequal(1, 1.0), rawequal(t, t))
print(pcall(rawlen, 42))`,
			golden: "1\tx\ty\n" +
				"false\tcustom\n" +
				"2\t5\n" +
				"a\tv\tnil\n" +
				"c\t3\n" +
				"true\ttrue\n" +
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
