package integration

// GC-008 — string creation must pace the incremental collector (the
// CONF-001 official-suite finding): the official caliber charges every
// luaS_newlstr creation to GCdebt — createstrobj -> luaC_newobj ->
// luaM_malloc_ => `g->GCdebt += sizelstring(l)` (lmem.c:212; lstring.h:26)
// — so a loop that only builds and discards strings still steps the
// collector and runs finalizers. The official suite's gc.lua GC1/GC2
// (gc.lua:57-96) depend on exactly that: `repeat u = tostring(i) ..
// tostring(i) until finish` (gc.lua:68) spun forever under golua54,
// because the lazy net only charges strings the collector can REACH and
// churn strings are never reached between cycles.
//
// Golden discipline (CLAUDE.md §6): both expectations were captured FIRST
// from the official 5.4.9 reference build (~/code/lua-ref, 2026-12-19,
// /tmp/churn_golden.lua + /tmp/countprobe.lua) and the implementation was
// never bent to fit them. The official finishes the churn at n=21; the
// goldens pin the SHAPE (finish fired within the bound / count rises),
// not the iteration count — pacing depth is an engine-caliber value
// (TD-005(7) family). The official CLI starts GENERATIONAL (lua.c:645-646)
// while golua54 starts incremental — every probe carries the explicit
// collectgarbage("incremental") prefix (gc003's discipline).

import (
	"bytes"
	"testing"

	"github.com/huism/golua54/tests/harness"
)

func TestStringChargeProbeBattery(t *testing.T) {
	probes := []struct {
		name   string
		src    string
		golden string
	}{
		{
			name: "sc01.lua",
			src: `-- GC-008 sc01: string churn must drive the incremental collector —
-- the official charges every creation (lmem.c:212), so the finalizer of
-- the replaced table fires without any table allocation. Bounded: a
-- non-pacing engine reports false instead of hanging (the gc.lua:68 hang
-- shape). Official 5.4.9 capture: finishes at n=21 -> "true true".
collectgarbage("incremental")
local finish = false
local u = setmetatable({}, {__gc = function() finish = true end})
local n = 0
repeat
  n = n + 1
  u = tostring(n) .. tostring(n)
  if n >= 500000 then break end
until finish
print(finish, n < 500000)`,
			golden: "true\ttrue\n",
		},
		{
			name: "sc02.lua",
			src: `-- GC-008 sc02: the ledger responds to string creation — creation
-- charges raise the accounted total collectgarbage("count") reports
-- (official: luaM_malloc_ debt increment, lmem.c:212). Shape golden; the
-- absolute KB values are the structural-estimate caliber (TD-005(7)).
collectgarbage("incremental")
local c1 = collectgarbage("count")
for i = 1, 20000 do
  local s = "x" .. i
end
local c2 = collectgarbage("count")
print(c2 > c1)`,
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
