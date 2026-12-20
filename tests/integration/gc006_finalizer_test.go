package integration

// GC-006 — finalizers (__gc) end-to-end through the REAL compiler + VM +
// harness: the script-visible shapes of the official finalization battery
// (f01-f17, goldens captured FIRST from the official 5.4.9 reference build
// /tmp/cor001/build/lua on 2026-12-15, raw probes /tmp/gc006/GOLDENS.txt).
// The engine mechanics (finobj/tobefnz lists, the FINALIZEDBIT lifecycle,
// the resurrection arm, the warning channel, the GCTM protection boundary)
// are pinned by the unit tests in internal/runtime (gc006_finalizer_test.go);
// this battery pins what a Lua program observes through print/collectgarbage/
// setmetatable WITHOUT the base library beyond the harness natives (the real
// setmetatable library function is Phase 8).
//
// Golden discipline (CLAUDE.md §6): every expectation below was captured from
// the official reference build BEFORE the implementation, and the
// implementation was never bent to fit them. The official CLI starts
// GENERATIONAL (lua.c:645-646) while golua54 starts incremental — every probe
// carries an explicit collectgarbage mode prefix so the same source runs
// identically under both.
//
// Probe map (raw probe -> integration probe; adaptations documented):
//
//	f01 -> f01  fires exactly once, no re-fire after re-death
//	f02 -> f02  __gc error is silent by default (nil warnf)
//	f03 -> f03  collectgarbage inside a finalizer -> nil (pushfail) for all options
//	f04 -> f04  resurrection: __gc stores its arg; no re-finalization
//	f05 -> f05  finalization order = REVERSE of registration
//	f06 -> f06  __close at frame exit runs BEFORE __gc at collection
//	f07 -> f07  step-driven incremental collection runs finalizers
//	f08 -> EXCLUDED: the harness setmetatable fixture's bad-argument message
//	       diverges from the official ("harness setmetatable: ..." vs
//	       "bad argument #1 to 'setmetatable' (...)") — the real library
//	       message is Phase 8; registered in docs/KNOWN_ISSUES.md (TD-005).
//	f09 -> f09  generational mode runs finalizers
//	f10 -> f10  weak value cleared this cycle finalized the same cycle
//	f11 -> f11  non-string error object: silent by default ("error object is
//	       not a string" is the warnf-hook path — pinned in the unit tests)
//	f12 -> f12  weak key with __gc finalized
//	f13 -> f13  __gc on a table held only by a dead coroutine's stack
//	f14 -> f14  order under a workload — ADAPTED: the harness has no table
//	       library, so table.concat becomes print(log[1] .. "," .. log[2]);
//	       the golden "b,a" is unchanged
//	f15 -> EXCLUDED: error() level decoration is VM-009 territory, not GC-006
//	       (its golden is pinned by the VM-009 battery)
//	f16 -> f16  allocation-driven GC runs finalizers (the official gc.lua GC1 shape)
//	f17 -> f17  an error in one finalizer does not stop the others
//
// The -W (warnfon) variants of f02/f11 are NOT here: golua54 has no CLI -W
// flag and no warnfon protocol until Phase 8/10; the five-part warning
// emission is pinned by the unit tests (TestFinalizerErrorWarnHook /
// TestFinalizerNonStringError) through the Warnf hook seam.

import (
	"bytes"
	"testing"

	"github.com/huism/golua54/tests/harness"
)

func TestFinalizerProbeBattery(t *testing.T) {
	probes := []struct {
		name   string
		src    string
		golden string
	}{
		{
			name: "f01.lua",
			src: `-- GC-006 f01: table __gc fires at all? count across two collects.
collectgarbage("incremental")
local n = 0
local t = setmetatable({}, {__gc = function() n = n + 1 end})
t = nil
collectgarbage("collect")
print(n)
collectgarbage("collect")
print(n)
`,
			golden: "1\n1\n",
		},
		{
			name: "f02.lua",
			src: `-- GC-006 f02: __gc error is silent by default (no warnf hook installed).
collectgarbage("incremental")
local t = setmetatable({}, {__gc = function() error("boom") end})
t = nil
collectgarbage("collect")
print("done")
`,
			golden: "done\n",
		},
		{
			name: "f03.lua",
			src: `-- GC-006 f03: collectgarbage inside a finalizer -> pushfail (nil) for all options.
collectgarbage("incremental")
local t = setmetatable({}, {__gc = function()
  print(collectgarbage("collect"))
  print(collectgarbage("count"))
  print(collectgarbage("isrunning"))
  print(collectgarbage("step"))
  print(collectgarbage("generational"))
end})
t = nil
collectgarbage("collect")
print("after")
`,
			golden: "nil\nnil\nnil\nnil\nnil\nafter\n",
		},
		{
			name: "f04.lua",
			src: `-- GC-006 f04: resurrection - __gc stores its argument; does __gc run again later?
collectgarbage("incremental")
local n = 0
local holder = {}
local t = setmetatable({}, {__gc = function(o) n = n + 1; holder[1] = o end})
t = nil
collectgarbage("collect")
print(n)
holder[1] = nil
collectgarbage("collect")
print(n)
collectgarbage("collect")
print(n)
`,
			golden: "1\n1\n1\n",
		},
		{
			name: "f05.lua",
			src: `-- GC-006 f05: finalization order for three dead tables (a,b,c registered in order).
collectgarbage("incremental")
local a = setmetatable({}, {__gc = function() print("a") end})
local b = setmetatable({}, {__gc = function() print("b") end})
local c = setmetatable({}, {__gc = function() print("c") end})
a = nil; b = nil; c = nil
collectgarbage("collect")
`,
			golden: "c\nb\na\n",
		},
		{
			name: "f06.lua",
			src: `-- GC-006 f06: __close + __gc interaction - close at frame exit, gc at collection.
collectgarbage("incremental")
local f = function()
  local x <close> = setmetatable({}, {
    __close = function() print("close") end,
    __gc = function() print("gc") end,
  })
  print("body")
end
f()
collectgarbage("collect")
print("end")
`,
			golden: "body\nclose\ngc\nend\n",
		},
		{
			name: "f07.lua",
			src: `-- GC-006 f07: incremental step-driven collection runs finalizers (GCScallfin).
collectgarbage("incremental")
local t = setmetatable({}, {__gc = function() print("gc") end})
t = nil
local done = false
while not done do
  done = collectgarbage("step", 1000)
end
print("stepdone")
`,
			golden: "gc\nstepdone\n",
		},
		{
			name: "f09.lua",
			src: `-- GC-006 f09: generational mode finalizers.
collectgarbage("generational")
local n = 0
local t = setmetatable({}, {__gc = function() n = n + 1 end})
t = nil
collectgarbage("collect")
print(n)
`,
			golden: "1\n",
		},
		{
			name: "f10.lua",
			src: `-- GC-006 f10: weak value cleared in this cycle becomes finalizable in the SAME cycle.
collectgarbage("incremental")
local n = 0
local kt = setmetatable({}, {__mode = "v"})
local k = {}
local v = setmetatable({}, {__gc = function() n = n + 1 end})
kt[k] = v
v = nil
k = nil
collectgarbage("collect")
print(n)
`,
			golden: "1\n",
		},
		{
			name: "f11.lua",
			src: `-- GC-006 f11: __gc error with a non-string error object - silent by default.
collectgarbage("incremental")
local t = setmetatable({}, {__gc = function() error({code = 1}) end})
t = nil
collectgarbage("collect")
print("done")
`,
			golden: "done\n",
		},
		{
			name: "f12.lua",
			src: `-- GC-006 f12: weak key with __gc - dead key finalized (markbeingfnz marks it).
collectgarbage("incremental")
local n = 0
local kt = setmetatable({}, {__mode = "k"})
local k = setmetatable({}, {__gc = function() n = n + 1 end})
local v = {}
kt[k] = v
k = nil
v = nil
collectgarbage("collect")
print(n)
`,
			golden: "1\n",
		},
		{
			name: "f13.lua",
			src: `-- GC-006 f13: __gc on a table held only by a dead coroutine's stack.
collectgarbage("incremental")
local n = 0
local co = coroutine.create(function()
  local t = setmetatable({}, {__gc = function() n = n + 1 end})
  coroutine.yield()
end)
coroutine.resume(co)
co = nil
collectgarbage("collect")
print(n)
`,
			golden: "1\n",
		},
		{
			name: "f14.lua",
			src: `-- GC-006 f14: __gc running a real workload - order vs other dead objects.
-- ADAPTED (harness has no table library): table.concat(log, ",") becomes
-- print(log[1] .. "," .. log[2]); the golden "b,a" is unchanged.
collectgarbage("incremental")
local log = {}
local a = setmetatable({}, {__gc = function() log[#log+1] = "a" end})
local b = setmetatable({}, {__gc = function() log[#log+1] = "b" end})
a = nil
b = nil
collectgarbage("collect")
print(log[1] .. "," .. log[2])
`,
			golden: "b,a\n",
		},
		{
			name: "f16.lua",
			src: `-- GC-006 f16: allocation-driven GC runs finalizers (official gc.lua GC1 shape).
collectgarbage("incremental")
local finish = false
local u = setmetatable({}, {__gc = function() finish = true end})
local b = {34}
local guard = 0
repeat guard = guard + 1; u = {} until finish or guard > 1000000
print(finish)
print(b[1] == 34)
print(guard < 1000000)
`,
			golden: "true\ntrue\ntrue\n",
		},
		{
			name: "f17.lua",
			src: `-- GC-006 f17: error in one finalizer does not stop the others (gc.lua:373 shape).
collectgarbage("incremental")
local s = 0
local mts = {}
for i = 1, 4 do
  local n = i
  mts[i] = setmetatable({}, {__gc = function()
    if n == 2 then error("mid") end
    s = s + 1
  end})
end
mts = nil
collectgarbage("collect")
print(s)  -- 3 (finalizers 1,3,4 ran; 2 errored)
`,
			golden: "3\n",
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
