package integration

// GC-003 — the collectgarbage library end-to-end through the REAL compiler +
// VM + harness: the full lbaselib.c:199-256 mirror (option scan, the four
// intererror message arms, the GCSTPGC pushfail nils' script-visible shapes,
// the previous-value/setpause-0 choreography, the lu_byte truncation, the
// step cycle-end signal, the mode names, the count KB float) exercised as
// Lua programs, with the harness NewEnv registering the real
// internal/stdlib/base native.
//
// Golden discipline (CLAUDE.md §6): every expectation below was captured
// FIRST from the official 5.4.9 reference build (/tmp/cor001/build/lua,
// capture 2026-12-15, probes /tmp/gc003 + /tmp/gc003m) and the
// implementation was never bent to fit them. Context note: the official CLI
// starts GENERATIONAL (lua.c:645-646) while golua54 runs incremental — every
// mode-sensitive probe carries an explicit collectgarbage("incremental")
// prefix so the same source runs identically under both interpreters (probe
// cg05b pinned the CLI-side alternation; the CLI startup switch is a Phase
// 10 registration). Uncaught-error decoration is the CLI msghandler's
// (lua.c:135, Phase 10 — KI-026 family), so the message probes catch through
// pcall and compare the BARE object (the cg09 finding).
//
// Coverage map:
//   - cg01: the control family — no-arg default ("collect"), collect,
//     restart, stop; collect runs while stopped (no gcrunning gate,
//     lapi.c:1151-1154); all integer 0.
//   - cg02: isrunning true/false/true across stop/restart.
//   - cg03: the setpause/setstepmul previous-value choreography INCLUDING
//     the no-arg sets-0 quirk, the lu_byte truncation 5000 -> 904 and the
//     32-bit (int) cast 4294967596 -> 300 (pure arithmetic, both sides).
//   - cg04: the step cycle-end signal — basic step, data-added steps, the
//     stopped-collector temporary clear (runs, then stays stopped).
//   - cg05: the mode names are the mode BEFORE the switch; GCINC(300,400,20)
//     lands the parameters (setpause/setstepmul read them back).
//   - cg09: the caught error object is BARE (the decoration is the CLI
//     msghandler's) — the convention the message probes rely on.
//   - m01: the full message vocabulary through pcall — invalid option
//     (string + number coercion), optstring tag_error, the two intererror
//     arms (non-convertible, convertible-but-not-integral).
//   - m02: the numeric-argument coercion successes — step("100"),
//     step("1e2"), step(300.0) all convert and run (incremental context;
//     the gen-CLI falses of cg07d/j/k were context-specific).
//   - m03: the count shape — allocation grows it, collect preserves the
//     reachable heap exactly (gettotalbytes is invariant under setdebt,
//     lstate.c:89-95), and it renders as a number. The ABSOLUTE KB values
//     are the structural-estimate caliber (TD-005(7)) — the shapes are the
//     portable goldens.
//   - the generational switch: resolved by GC-004 — the official switches
//     modes and reports the pre-switch name; GC-003's registered loud
//     failure was implemented away and this file's boundary expectation
//     transitioned with it (TestCollectgarbageGenerationalSwitch).

import (
	"bytes"
	"testing"

	"github.com/huism/golua54/tests/harness"
)

func TestCollectgarbageProbeBattery(t *testing.T) {
	probes := []struct {
		name   string
		src    string
		golden string
	}{
		{
			name: "cg01.lua",
			src: `-- GC-003 cg01: the control family — default option, collect, restart,
-- stop; collect runs while stopped (no gcrunning gate).
collectgarbage("incremental")
print(collectgarbage())
print(collectgarbage("collect"))
print(collectgarbage("restart"))
print(collectgarbage("stop"))
print(collectgarbage("collect"))
print(collectgarbage("restart"))`,
			golden: "0\n0\n0\n0\n0\n0\n",
		},
		{
			name: "cg02.lua",
			src: `-- GC-003 cg02: isrunning across stop/restart (a fresh state runs — the
-- construction-time stop, GcStpGc, is cleared by newState).
collectgarbage("incremental")
print(collectgarbage("isrunning"))
collectgarbage("stop")
print(collectgarbage("isrunning"))
collectgarbage("restart")
print(collectgarbage("isrunning"))`,
			golden: "true\nfalse\ntrue\n",
		},
		{
			name: "cg03.lua",
			src: `-- GC-003 cg03: the setpause/setstepmul choreography — previous-value
-- semantics, the no-arg sets-0 quirk, the lu_byte truncation (5000 -> 904)
-- and the 32-bit (int) cast (4294967596 -> 300).
collectgarbage("incremental")
print(collectgarbage("setpause"))
print(collectgarbage("setpause", 300))
print(collectgarbage("setpause"))
print(collectgarbage("setstepmul"))
print(collectgarbage("setstepmul", 400))
print(collectgarbage("setpause", 5000))
print(collectgarbage("setpause"))
print(collectgarbage("setpause", 4294967596))
print(collectgarbage("setpause"))`,
			golden: "200\n0\n300\n100\n0\n0\n904\n0\n300\n",
		},
		{
			name: "cg04.lua",
			src: `-- GC-003 cg04: the step cycle-end signal — basic step, data-added steps,
-- the stopped-collector temporary clear (runs, then stays stopped).
collectgarbage("incremental")
print(collectgarbage("step", 0))
print(collectgarbage("step", 100))
print(collectgarbage("step", 1000000))
collectgarbage("stop")
print(collectgarbage("step", 0))
print(collectgarbage("isrunning"))
collectgarbage("restart")
print(collectgarbage("step", 0))`,
			golden: "true\ntrue\ntrue\ntrue\nfalse\ntrue\n",
		},
		{
			name: "cg05.lua",
			src: `-- GC-003 cg05: the mode names are the mode BEFORE the switch; the GCINC
-- parameters land (setpause/setstepmul read 300/400 back).
collectgarbage("incremental")
print(collectgarbage("incremental"))
print(collectgarbage("incremental", 300, 400, 20))
print(collectgarbage("setpause"))
print(collectgarbage("setstepmul"))`,
			golden: "incremental\nincremental\n300\n400\n",
		},
		{
			name: "cg09.lua",
			src: `-- GC-003 cg09: the caught error object is BARE — the official's
-- "file:line: " decoration on uncaught output comes from the CLI
-- msghandler (lua.c:135, Phase 10 registration; KI-026 family).
print(pcall(collectgarbage, "countb"))
print(pcall(collectgarbage, "step", 2.5))`,
			golden: "false\tbad argument #1 to 'collectgarbage' (invalid option 'countb')\n" +
				"false\tbad argument #2 to 'collectgarbage' (number has no integer representation)\n",
		},
		{
			name: "m01.lua",
			src: `-- GC-003 m01: the full message vocabulary through pcall — invalid option
-- (string + the number coercion BEFORE the scan), optstring tag_error, the
-- two intererror arms.
print(pcall(collectgarbage, "countb"))
print(pcall(collectgarbage, 42))
print(pcall(collectgarbage, true))
print(pcall(collectgarbage, "step", true))
print(pcall(collectgarbage, "step", "abc"))
print(pcall(collectgarbage, "step", "10.5"))
print(pcall(collectgarbage, "setpause", 2.7))
print(pcall(collectgarbage, "step", 2.5))`,
			golden: "false\tbad argument #1 to 'collectgarbage' (invalid option 'countb')\n" +
				"false\tbad argument #1 to 'collectgarbage' (invalid option '42')\n" +
				"false\tbad argument #1 to 'collectgarbage' (string expected, got boolean)\n" +
				"false\tbad argument #2 to 'collectgarbage' (number expected, got boolean)\n" +
				"false\tbad argument #2 to 'collectgarbage' (number expected, got string)\n" +
				"false\tbad argument #2 to 'collectgarbage' (number has no integer representation)\n" +
				"false\tbad argument #2 to 'collectgarbage' (number has no integer representation)\n" +
				"false\tbad argument #2 to 'collectgarbage' (number has no integer representation)\n",
		},
		{
			name: "m02.lua",
			src: `-- GC-003 m02: the numeric-argument coercion successes — numeric strings
-- and integral floats convert and run (incremental context; the gen-CLI
-- falses of cg07d/j/k were context-specific).
collectgarbage("incremental")
print(collectgarbage("step", "100"))
print(collectgarbage("step", "1e2"))
print(collectgarbage("step", 300.0))`,
			golden: "true\ntrue\ntrue\n",
		},
		{
			name: "m03.lua",
			src: `-- GC-003 m03: the count shape — allocation grows it, collect preserves
-- the reachable heap exactly (gettotalbytes invariant under setdebt), it
-- renders as a number. The absolute KB values are the structural-estimate
-- caliber (TD-005(7)) — the shapes are the portable goldens.
collectgarbage("incremental")
local c1 = collectgarbage("count")
local t = {}
for i = 1, 1000 do t[i] = {} end
local c2 = collectgarbage("count")
collectgarbage("collect")
local c3 = collectgarbage("count")
print(c2 > c1, c2 == c3, type(c1))`,
			golden: "true\ttrue\tnumber\n",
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

// TestCollectgarbageGenerationalSwitch pins the RESOLVED generational
// switch (GC-004): the official collectgarbage("generational") switches
// modes and reports the pre-switch mode name (probe cg05b's CLI
// alternation); GC-003's registered divergence — the loud "not implemented"
// error — was implemented away, so this test's expectation TRANSITIONED
// with it (the boundary era's golden "false\tcollectgarbage: generational
// mode is not implemented (GC-004)" is historical, recorded in
// docs/PROGRESS.md; no failing test was deleted). With the incremental
// context prefix the call reports "incremental" (the pre-switch name) and
// the switch lands for real. The full script-visible alternation battery
// lives in gc004_generational_test.go (g01/g03).
func TestCollectgarbageGenerationalSwitch(t *testing.T) {
	var out bytes.Buffer
	src := `-- GC-003 cg10 (resolved by GC-004): the generational switch from an
-- incremental context — reports the pre-switch mode name, lands the kind.
collectgarbage("incremental")
print(pcall(collectgarbage, "generational"))`
	if err := harness.Run("cg10.lua", src, &out); err != nil {
		t.Fatalf("run cg10.lua: %v", err)
	}
	want := "true\tincremental\n"
	if got := out.String(); got != want {
		t.Errorf("switch output:\ngot:\n%q\nwant:\n%q", got, want)
	}
}
