package integration

// GC-004 — the generational engine end-to-end through the REAL compiler +
// VM + harness: the script-visible shapes of the minor-collection mode (the
// mode-name alternation, the step cycle-end signal difference, the parameter
// calibers, the stop choreography and the count shape) exercised as Lua
// programs. The engine mechanics (boundaries, ages, the watch lifecycle,
// good/bad collections) are pinned by the unit tests in internal/gc and
// internal/runtime; this battery pins what a Lua program can observe.
//
// Golden discipline (CLAUDE.md §6): every expectation below was captured
// FIRST from the official 5.4.9 reference build (/tmp/cor001/build/lua,
// captures 2026-12-15 — the raw probes /tmp/gc004 BEFORE the implementation
// existed, the adapted programs /tmp/gc004c re-captured live at integration
// time) and the implementation was never bent to fit them.
//
// Context note: the official CLI starts GENERATIONAL (lua.c:645-646) while
// golua54 starts incremental — every probe carries an explicit
// collectgarbage("generational") prefix (g04's source already opens with
// it) so the same source runs identically under both interpreters; the CLI
// startup switch is a Phase 10 registration. The goldens are identical on
// both sides by construction (the prefix makes golua54's start state equal
// the official CLI's).
//
// Coverage map:
//   - g01 (probe gn01): the mode-name alternation on a gen-starting state —
//     each switch reports the PRE-switch mode name (pushmode's formula,
//     lbaselib.c:184-192) — plus isrunning.
//   - g02 (probe gn02): the step cycle-end signal — a generational minor
//     collection ends at GCSpropagate (finishgencycle's "skip restart"), so
//     the debt>0 && GCSpause signal is FALSE; the incremental step on the
//     same small heap completes to GCSpause -> TRUE.
//   - g03 (probe gn03): the generational parameter acceptance — the return
//     is the pre-switch mode name; (30, 150) = minormul raw / majormul
//     ÷4-stored (lapi.c:1203-1205; the read-back calibers are pinned by the
//     unit tests, the acceptance by this program).
//   - g04 (probe gn04): the gen-mode stop choreography — stop, the step
//     still runs (the lapi.c:1179 temporary gcstp clear) but reports false
//     (the gen minor ends at propagate), isrunning stays false, restart
//     restores.
//   - g05 (probe gn05): the count shape in a gen context — allocation grows
//     it, the value renders as a number, collect runs and isrunning stays
//     true. The absolute KB values are the structural-estimate caliber
//     (TD-005(7)) — the SHAPES are the portable goldens.
//
// No uncaught errors in the batch, so the chunk name never leaks into
// stdout (the decoration convention of the GC-003 batch, p98/cg09).

import (
	"bytes"
	"testing"

	"github.com/huism/golua54/tests/harness"
)

func TestGenerationalProbeBattery(t *testing.T) {
	probes := []struct {
		name   string
		src    string
		golden string
	}{
		{
			name: "g01.lua",
			src: `-- GC-004 g01: mode-name alternation on a gen-starting state + isrunning.
-- The prefix aligns golua54's incremental start with the official CLI's
-- generational start (lua.c:645-646, a Phase 10 registration).
collectgarbage("generational")
print(collectgarbage("incremental"))
print(collectgarbage("generational"))
print(collectgarbage("incremental"))
print(collectgarbage("generational"))
print(collectgarbage("isrunning"))
`,
			golden: "generational\nincremental\ngenerational\nincremental\ntrue\n",
		},
		{
			name: "g02.lua",
			src: `-- GC-004 g02: the step cycle-end signal — the gen minor ends at
-- GCSpropagate (finishgencycle "skip restart") -> false; the incremental
-- step completes the small heap to GCSpause -> true.
collectgarbage("generational")
print(collectgarbage("step", 0))
collectgarbage("incremental")
print(collectgarbage("step", 0))
`,
			golden: "false\ntrue\n",
		},
		{
			name: "g03.lua",
			src: `-- GC-004 g03: generational parameter acceptance — the return is the
-- PRE-switch mode name; (30,150) = minormul raw / majormul /4-stored.
collectgarbage("generational")
print(collectgarbage("generational"))
print(collectgarbage("generational", 30, 150))
collectgarbage("incremental")
print(collectgarbage("generational", 30, 150))
`,
			golden: "generational\ngenerational\nincremental\n",
		},
		{
			name: "g04.lua",
			src: `-- GC-004 g04: gen-mode stop choreography — stop, step still runs (the
-- temporary gcstp clear) but reports false, isrunning stays false, restart
-- restores. (No adaptation prefix needed: the source opens with the switch.)
collectgarbage("generational")
collectgarbage("stop")
print(collectgarbage("step", 0))
print(collectgarbage("isrunning"))
collectgarbage("restart")
print(collectgarbage("isrunning"))
`,
			golden: "false\nfalse\ntrue\n",
		},
		{
			name: "g05.lua",
			src: `-- GC-004 g05: the count shape in a gen context — allocation grows it,
-- it renders as a number, collect runs, isrunning stays true. The absolute
-- KB values are the structural-estimate caliber (TD-005(7)).
collectgarbage("generational")
local c1 = collectgarbage("count")
local t = {}
for i = 1, 1000 do t[i] = {} end
local c2 = collectgarbage("count")
print(c2 > c1, type(c1))
collectgarbage("collect")
print(collectgarbage("isrunning"))
`,
			golden: "true\tnumber\ntrue\n",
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
