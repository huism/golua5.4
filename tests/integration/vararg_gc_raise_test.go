package integration

// VM-003 / GC regression — the OP_VARARG MultRet growth path must raise
// top to the frame bound (ci.Top) BEFORE the growth's CheckGC step, the
// official Protect/savestate invariant: Protect (lvm.c:1120,1127) wraps
// luaT_getvarargs (lvm.c:1887) with savestate = (savepc, L->top.p =
// ci->top.p), and checkstackGCp (ltm.c:263 -> ldo.h:48-52) runs the GC
// step (luaC_checkGC) BEFORE luaD_growstack — with top not yet advanced.
// A step at that site that reaches the finalizer phase pushes the __gc
// call at L->top (lgc.c:919-920: setobj2s(L, L->top.p++, tm/v)), and the
// atomic dead-slice clearing wipes [top, stack_last) (traversethread,
// lgc.c:649-650). While a statement is evaluating, the frame window
// [base, ci.Top) is live but top sits at base+nfix after OP_VARARGPREP —
// every register the expression already wrote above top would be
// destroyed. The same raise pattern guards the OP_CLOSURE/OP_CONCAT/
// OP_NEWTABLE step sites (exec_closure.go, exec_concat.go, exec_table.go);
// OP_VARARG MultRet was the only site missing it.
//
// The probe below is the deterministic reproduction of the official
// files.lua bug-in-5.3.1 block: testerr's select("#", ...) under GC
// pressure lost 'select' to a finalizer push at the stale top, so the
// protected call returned (false, nil) instead of the "too many
// arguments" message.
//
// Golden discipline (CLAUDE.md §6): captured from the official 5.4.9
// reference build (~/code/lua-ref/lua-5.4.9-src/lua-5.4.9/src/lua,
// 2026-12-20): bad=0, fired=200, exit 0. Without the raise, golua54
// diverges deterministically: bad=1, fired=201 — at iteration 1 the
// victim's OP_VARARG growth steps the collector with a stale top; the
// blast (default stepmul covers mark+sweep+callfin) runs all 200 setup
// finalizers inside it, and the first GCTM push lands the finalizer
// FUNCTION in select's register slot (top=base+1, below every register
// the statement already wrote). The copy loop only rewrites the spread
// destinations above the frame bound, so OP_CALL invokes the finalizer
// instead of select: n=nil and victim raises "bad n: nil" — the known
// "MSG" is lost, exactly like the official files.lua failure. The extra
// finalizer invocation (called as select) bumps fired to 201.
//
// Stack-geometry rationale (why the script is shaped like this):
//   - A prior call with 250 args lands len ~= 526 (placement linear
//     need, then the precall CheckStack doubling); that len_small makes
//     the main loop's placement double 526 -> ~1052 (>= the ~620 need,
//     so victim's precall fits without re-doubling), and victim's spread
//     target (~1229) then EXCEEDS len, so the OP_VARARG growth — and
//     its CheckGC step — fires.
//   - collectgarbage("restart") comes LAST: every definition above bills
//     (closure/table Link), and right after an earlier restart the debt
//     sits at 0 (lapi.c:1147-1150), so the next OP_NEWTABLE/OP_CLOSURE
//     CheckGC would run cycle 1 early — sweeping all 200 dead setup
//     objects and firing every finalizer before the loop starts. With
//     the restart here, debt stays 0 until victim's string.rep bill
//     (+20000 bytes; NewString links the string and bills the debt, no
//     CheckGC at the call site) makes it positive exactly at the growth.
//   - Default stepmul (100): the blast budget (debt/work2mem*stepmul +
//     stepsize ~= 70k work units) covers mark+sweep+callfin, so the
//     sweep queues the 200 setup finalizers and callfin runs them
//     inside the same blast.
//   - ITERS=40: only iteration 1 discriminates (its blast consumes all
//     200 finalizers); the remaining iterations pin stability — later
//     bills accumulate silently (len stays above the spread target: the
//     pcall C-frame window keeps inuse high, so the boundary shrink
//     never re-arms the stack) and bad must not grow.
//   - The victim errors with the known "MSG" every iteration; the
//     protected-call boundary keeps main's and driver's frame windows
//     small, and the drain loop (collectgarbage("step", 1000)) runs any
//     remaining finalizers so fired counts every registration exactly.

import (
	"bytes"
	"testing"

	"github.com/huism/golua54/tests/harness"
)

func TestVarargGCRaise(t *testing.T) {
	probes := []struct {
		name   string
		src    string
		golden string
	}{
		{
			name: "vararg_gc_raise.lua",
			src: `-- OP_VARARG MultRet growth: the GC step inside must not clobber the
-- running expression's live registers (official Protect/savestate:
-- lvm.c:1120,1127,1887 — top raised to ci->top before the call).
-- Golden: official 5.4.9 prints bad=0 fired=200 (captured 2026-12-20).
collectgarbage("incremental")
collectgarbage("stop")

-- 200 dying objects with finalizers: iteration 1's blast sweeps them
-- and runs all 200 finalizers inside the growth step.
local M = 200
local fired = 0
for i = 1, M do
  local t = setmetatable({}, {__gc = function() fired = fired + 1 end})
end

-- Prior call with 250 args lands len ~= 526 (placement linear need,
-- precall doubling), so the main loop's placement doubles to ~1052 and
-- victim's spread target (~1229) exceeds it: the OP_VARARG growth fires.
local small = {}
for i = 1, 250 do small[i] = i end
local function prior(msg, ...)
  return msg, select("#", ...)
end
prior("p", table.unpack(small))

local N = 600
local args = {}
for i = 1, N do args[i] = i end

-- victim mirrors the files.lua testerr geometry: a vararg frame whose
-- statement writes registers ABOVE top (top stays at base+1 after
-- VARARGPREP), bills the debt silently, then raises a known message.
local function victim(msg, ...)
  -- Silent debt bill (string.rep -> NewString, no CheckGC at the site).
  local pad = string.rep("0123456789", 2000)
  local n = select("#", ...)
  if n ~= N then error("bad n: " .. tostring(n), 0) end
  error(msg, 0)
end

-- driver keeps main's and its own frame windows small.
local function driver()
  return pcall(victim, "MSG", table.unpack(args))
end

-- Restart LAST: an earlier restart leaves debt=0 (lapi.c:1147-1150), and
-- the next definition's OP_NEWTABLE/OP_CLOSURE CheckGC would run cycle 1
-- early — sweeping and firing all 200 finalizers before the loop starts.
-- Here debt stays 0 until victim's rep bill makes it positive exactly at
-- the OP_VARARG growth site.
collectgarbage("restart")

local bad = 0
local ITERS = 40
for iter = 1, ITERS do
  local ok, err = driver()
  if ok or err ~= "MSG" then
    bad = bad + 1
    if bad <= 3 then
      print("BAD iter " .. iter .. " ok=" .. tostring(ok) .. " err=" .. tostring(err))
    end
  end
end
print("bad=" .. bad)

-- Drain the collector so every finalizer fires exactly once.
local done = false
while not done do done = collectgarbage("step", 1000) end
print("fired=" .. fired)
`,
			golden: "bad=0\nfired=200\n",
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
