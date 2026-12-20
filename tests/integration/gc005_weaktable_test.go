package integration

// GC-005 — weak tables & ephemerons end-to-end through the REAL compiler +
// VM + harness: the script-visible shapes of weak-value clearing, ephemeron
// survival, the strong fallback for an invalid __mode, and the generational
// mode, exercised as Lua programs. The engine mechanics (the three gray lists,
// convergeephemerons, clearbyvalues/clearbykeys, the iscleared string/non-
// collectable arms, the short-string caliber) are pinned by the unit tests in
// internal/runtime (gc005_weak_test.go); this battery pins what a Lua program
// can observe WITHOUT pairs/next (the base library is Phase 8).
//
// Golden discipline (CLAUDE.md §6): every expectation below was captured
// FIRST from the official 5.4.9 reference build (/tmp/cor001/build/lua,
// captures 2026-12-15, raw probes /tmp/gc005i) and the implementation was
// never bent to fit them. The official CLI starts GENERATIONAL (lua.c:645-646)
// while golua54 starts incremental — every probe carries an explicit
// collectgarbage mode prefix so the same source runs identically under both.
//
// Observability constraint: weak-KEY clearing is NOT pairs-free observable (a
// dead key cannot index the table), so it is verified at the Go level in
// internal/runtime; these programs cover the weak-VALUE / ephemeron / strong /
// string / generational shapes that ARE observable through a rooted key.
//
// Coverage map:
//   - i01 (probe): weak-value clearing via a rooted key + idempotence.
//   - i02 (probe): ephemeron survival — a live key keeps its value alive.
//   - i03 (probe): invalid __mode (a number) -> strong table, dead value survives.
//   - i04 (probe): a rooted weak value survives.
//   - i05 (probe): generational mode weak-value clearing.
//   - i06 (probe): a string value is never cleared (strings are values).
//   - i07 (probe): all-weak (kv) with both sides rooted survives.

import (
	"bytes"
	"testing"

	"github.com/huism/golua54/tests/harness"
)

func TestWeakTableProbeBattery(t *testing.T) {
	probes := []struct {
		name   string
		src    string
		golden string
	}{
		{
			name: "i01.lua",
			src: `-- GC-005 i01: weak-value clearing observable via a rooted key.
-- k is a live local (rooted); v is dropped, so only the weak slot holds it.
collectgarbage("incremental")
local t = setmetatable({}, {__mode = "v"})
local k = {}
local v = {}
t[k] = v
print(t[k] ~= nil)
v = nil
collectgarbage("collect")
print(t[k] == nil)
collectgarbage("collect")
print(t[k] == nil)
`,
			golden: "true\ntrue\ntrue\n",
		},
		{
			name: "i02.lua",
			src: `-- GC-005 i02: ephemeron survival - a live key keeps its value alive even
-- after the value's own strong reference (local v) is dropped.
collectgarbage("incremental")
local t = setmetatable({}, {__mode = "k"})
local k = {}
local v = {}
t[k] = v
v = nil
collectgarbage("collect")
print(t[k] ~= nil)
`,
			golden: "true\n",
		},
		{
			name: "i03.lua",
			src: `-- GC-005 i03: invalid __mode (a number) is not a string -> the table is
-- STRONG, so the (otherwise dead) value survives.
collectgarbage("incremental")
local t = setmetatable({}, {__mode = 42})
local k = {}
local v = {}
t[k] = v
v = nil
collectgarbage("collect")
print(t[k] ~= nil)
`,
			golden: "true\n",
		},
		{
			name: "i04.lua",
			src: `-- GC-005 i04: a rooted weak value survives (the value is still reachable).
collectgarbage("incremental")
local t = setmetatable({}, {__mode = "v"})
local k = {}
local v = {}
t[k] = v
collectgarbage("collect")
print(t[k] ~= nil)
`,
			golden: "true\n",
		},
		{
			name: "i05.lua",
			src: `-- GC-005 i05: generational mode weak-value clearing (the minor/major
-- cycles both run the atomic phase's weak wiring).
collectgarbage("generational")
local t = setmetatable({}, {__mode = "v"})
local k = {}
local v = {}
t[k] = v
v = nil
collectgarbage("collect")
print(t[k] == nil)
`,
			golden: "true\n",
		},
		{
			name: "i06.lua",
			src: `-- GC-005 i06: a string value is never cleared (strings are values, not
-- collectable weak references - iscleared's string arm).
collectgarbage("incremental")
local t = setmetatable({}, {__mode = "v"})
local k = {}
t[k] = "hello"
collectgarbage("collect")
print(t[k] ~= nil)
`,
			golden: "true\n",
		},
		{
			name: "i07.lua",
			src: `-- GC-005 i07: all-weak (kv) with both sides rooted survives.
collectgarbage("incremental")
local t = setmetatable({}, {__mode = "kv"})
local k = {}
local v = {}
t[k] = v
collectgarbage("collect")
print(t[k] ~= nil)
`,
			golden: "true\n",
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
