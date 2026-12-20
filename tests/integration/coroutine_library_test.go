package integration

// COR-006 — the coroutine library end-to-end through the REAL compiler + VM +
// harness: the full lcorolib.c mirror (create/resume/wrap/yield/status/
// running/isyieldable on top of COR-005's close) exercised as Lua programs,
// with the harness NewEnv registering the library table (NewLib = the
// luaopen_coroutine surface, lcorolib.c:206-209).
//
// Golden discipline (CLAUDE.md §6): every expectation below was captured
// FIRST from the official 5.4.9 reference build (/tmp/cor001/build/lua,
// capture 2026-12-15, probes /tmp/cor006 + /tmp/cor006c) and the
// implementation was never bent to fit them. The probes use ONLY the harness
// natives plus the coroutine library, so the same sources run identically
// under the official interpreter.
//
// Coverage map:
//   - p01: create/resume/yield/status + resume arguments + yield value
//     passing both directions (the coroutine.lua:34-69 shape).
//   - p02: wrap repeated calls, normal completion, dead-recall (the
//     completed shape carries status OK — RawStatus skips the close pass).
//   - p03: running/ismain, status(main) from main ("running", the auxstatus
//     self branch), resume(main) RETURNS (false, msg) — never raises.
//   - p04: isyieldable — no argument queries the running thread; main is
//     non-yieldable, a fresh coroutine is born yieldable.
//   - p05: resume(dead) -> (false, "cannot resume dead coroutine").
//   - p06: self-resume while running -> "cannot resume non-suspended
//     coroutine" (the ci != base_ci branch), returned not raised.
//   - p07: close(running) raises; close(fresh) -> true, dead after.
//   - p08: cocreate's checktype message; wrap error propagation — string
//     errors decorated (type string), table errors pass through (type
//     table, undecorated).
//   - msgs: the full message vocabulary — create's checktype (number / no
//     value), status's getco typeerror, close-running's bare raise,
//     yield-on-main's guard message.
//   - w04: the auxwrap decoration through a Lua caller — error()'s own
//     decoration (lbaselib.c:114-124, the error CALL line) nests inside
//     auxwrap's where prefix (the w() CALL line via the caller's Lua frame).
//   - w07: the error-recall choreography — the first call raises the body
//     error (error()'s decoration; auxwrap's where resolves to the pcall C
//     frame = ""), the SECOND call takes the RawStatus==OK skip branch and
//     raises the bare precheck message (probe case3's finding: resetthread
//     leaves status OK, lstate.c:339).
//   - x10/x11: cross-thread open-upvalue captures (the COR-006 runtime fix —
//     Upvalue.Owner): a coroutine body reading and writing a main-thread
//     local through the shared UpVal, and a capture that outlives the
//     capturing frame (closed into the UpVal) still read on the coroutine.

import (
	"bytes"
	"testing"

	"github.com/huism/golua54/tests/harness"
)

func TestCoroutineLibraryProbeBattery(t *testing.T) {
	probes := []struct {
		name   string
		src    string
		golden string
	}{
		{
			name: "p01.lua",
			src: `-- p01: create / resume / yield / status basics + resume arguments.
local co = coroutine.create(function()
  print("body-start")
  local a, b, c = coroutine.yield(1, 2, 3)
  print("yield-ret", a, b, c)
  return "done"
end)
print("st0", coroutine.status(co))
print("r1", coroutine.resume(co))
print("st1", coroutine.status(co))
print("r2", coroutine.resume(co, "x", "y"))
print("st2", coroutine.status(co))`,
			golden: "st0\tsuspended\n" +
				"body-start\n" +
				"r1\ttrue\t1\t2\t3\n" +
				"st1\tsuspended\n" +
				"yield-ret\tx\ty\tnil\n" +
				"r2\ttrue\tdone\n" +
				"st2\tdead\n",
		},
		{
			name: "p02.lua",
			src: `-- p02: wrap — repeated calls, normal completion, then dead.
local gen = coroutine.wrap(function()
  coroutine.yield(10)
  coroutine.yield(20)
  return 30
end)
print("w1", gen())
print("w2", gen())
print("w3", gen())
local ok, err = pcall(gen)
print("w4-ok", ok)
print("w5-type", type(err))`,
			golden: "w1\t10\n" +
				"w2\t20\n" +
				"w3\t30\n" +
				"w4-ok\tfalse\n" +
				"w5-type\tstring\n",
		},
		{
			name: "p03.lua",
			src: `-- p03: running + ismain + resume(main).
local co, ismain = coroutine.running()
print("ismain", ismain)
print("co-type", type(co))
print("co-status", coroutine.status(co))
local ok, err = pcall(coroutine.resume, co)
print("resume-main-ok", ok)
print("resume-main-errtype", type(err))`,
			golden: "ismain\ttrue\n" +
				"co-type\tthread\n" +
				"co-status\trunning\n" +
				"resume-main-ok\ttrue\n" +
				"resume-main-errtype\tboolean\n",
		},
		{
			name: "p04.lua",
			src: `-- p04: isyieldable — main thread vs a fresh coroutine.
print("no-arg", coroutine.isyieldable())
print("main-arg", coroutine.isyieldable(coroutine.running()))
local co = coroutine.create(function() end)
print("fresh-co", coroutine.isyieldable(co))`,
			golden: "no-arg\tfalse\n" +
				"main-arg\tfalse\n" +
				"fresh-co\ttrue\n",
		},
		{
			name: "p05.lua",
			src: `-- p05: resume a dead coroutine.
local co = coroutine.create(function() return 1 end)
print("r1", coroutine.resume(co))
print("st", coroutine.status(co))
local ok, err = pcall(coroutine.resume, co)
print("r2-ok", ok)
print("r2-type", type(err))`,
			golden: "r1\ttrue\t1\n" +
				"st\tdead\n" +
				"r2-ok\ttrue\n" +
				"r2-type\tboolean\n",
		},
		{
			name: "p06.lua",
			src: `-- p06: resume the RUNNING coroutine (self-resume) -> false + message.
local co
co = coroutine.create(function()
  local ok, err = pcall(coroutine.resume, co)
  print("self-ok", ok)
  print("self-type", type(err))
end)
print("r1", coroutine.resume(co))`,
			golden: "self-ok\ttrue\n" +
				"self-type\tboolean\n" +
				"r1\ttrue\n",
		},
		{
			name: "p07.lua",
			src: `-- p07: close the running coroutine -> error.
local ok, err = pcall(coroutine.close, coroutine.running())
print("close-running-ok", ok)
print("close-running-type", type(err))
-- close a fresh (suspended) coroutine with no tbc -> true
local co = coroutine.create(function() end)
print("close-fresh", coroutine.close(co))
print("close-fresh-st", coroutine.status(co))`,
			golden: "close-running-ok\tfalse\n" +
				"close-running-type\tstring\n" +
				"close-fresh\ttrue\n" +
				"close-fresh-st\tdead\n",
		},
		{
			name: "p08.lua",
			src: `-- p08: create type check + wrap error propagation (auxwrap).
local ok, err = pcall(coroutine.create, 42)
print("create-num-ok", ok)
print("create-num-type", type(err))
local w = coroutine.wrap(function() error("boom") end)
local ok2, err2 = pcall(w)
print("wrap-err-ok", ok2)
print("wrap-err-type", type(err2))
-- wrap a body that errors with a table object (non-string): no decoration
local w2 = coroutine.wrap(function() error({ code = 1 }) end)
local ok3, err3 = pcall(w2)
print("wrap-tbl-ok", ok3)
print("wrap-tbl-isTbl", type(err3))`,
			golden: "create-num-ok\tfalse\n" +
				"create-num-type\tstring\n" +
				"wrap-err-ok\tfalse\n" +
				"wrap-err-type\tstring\n" +
				"wrap-tbl-ok\tfalse\n" +
				"wrap-tbl-isTbl\ttable\n",
		},
		{
			name: "msgs.lua",
			src: `local ok1, e1 = pcall(coroutine.create, 42)
print("create42:", ok1, e1)
local ok2, e2 = pcall(coroutine.create)
print("create-noarg:", ok2, e2)
local main = coroutine.running()
local ok3, e3 = pcall(coroutine.resume, main)
print("resume-main:", ok3, e3)
local co = coroutine.create(function() end)
coroutine.resume(co)
local ok4, e4 = pcall(coroutine.resume, co)
print("resume-dead:", ok4, e4)
local ok5, e5 = pcall(coroutine.close, coroutine.running())
print("close-running:", ok5, e5)
local ok6, e6 = pcall(coroutine.status, 42)
print("status42:", ok6, e6)
local ok7, e7 = pcall(coroutine.yield)
print("yield-main:", ok7, e7)`,
			golden: "create42:\tfalse\tbad argument #1 to 'coroutine.create' (function expected, got number)\n" +
				"create-noarg:\tfalse\tbad argument #1 to 'coroutine.create' (function expected, got no value)\n" +
				"resume-main:\ttrue\tfalse\n" +
				"resume-dead:\ttrue\tfalse\n" +
				"close-running:\tfalse\tcannot close a running coroutine\n" +
				"status42:\tfalse\tbad argument #1 to 'coroutine.status' (thread expected, got number)\n" +
				"yield-main:\tfalse\tattempt to yield from outside a coroutine\n",
		},
		{
			name: "w04.lua",
			src: `local w = coroutine.wrap(
    function()
        error("boom")
    end)
local function caller()
    return w()
end
print(pcall(caller))`,
			// error()'s own decoration (line 3 = the error CALL line) nests
			// inside auxwrap's where (line 6 = the w() CALL line, resolved
			// through the caller's Lua frame).
			golden: "false\tw04.lua:6: w04.lua:3: boom\n",
		},
		{
			name: "x10.lua",
			// COR-006 regression: the coroutine body reads AND writes a
			// main-thread local through the shared open UpVal (the official
			// UpVal.v points into the OWNING thread's stack — lstate.h).
			// Pre-fix the read dereferenced the coroutine's own stack at the
			// same index and saw garbage (p06's "got function" failure).
			// Official capture 2026-12-15 (/tmp/cor006d/x10.lua).
			src: `local n = 0
local co = coroutine.create(function()
  n = n + 1
  n = n * 10
end)
print("r1", coroutine.resume(co))
print("r2", coroutine.resume(co))
print("n:", n)`,
			golden: "r1\ttrue\n" +
				"r2\tfalse\tcannot resume dead coroutine\n" +
				"n:\t10\n",
		},
		{
			name: "x11.lua",
			// The capture outlives the capturing frame: maker returns (the
			// local CLOSES into the UpVal), the wrap body still runs on its
			// thread and reads the stored value. Official capture 2026-12-15
			// (/tmp/cor006d/x11.lua).
			src: `local function maker()
  local v = 10
  return coroutine.wrap(function()
    return v
  end)
end
local w = maker()
print("w1:", w())`,
			golden: "w1:\t10\n",
		},
		{
			name: "w07.lua",
			src: `local w = coroutine.wrap(function() error("boom") end)
local ok1, e1 = pcall(w)
print("first-ok:", ok1)
print("first-msg:", e1)
local ok2, e2 = pcall(w)
print("second-ok:", ok2)
print("second-msg:", e2)
local w2 = coroutine.wrap(function() return 1 end)
print("w2-1:", w2())
print("w2-2:", pcall(w2))`,
			// First call: the body error decorated by error() (line 1);
			// auxwrap's where resolves to the pcall C frame = "" (invisible).
			// Second call: the RawStatus==OK skip branch — the bare precheck
			// message, undecorated (probe case3 / w07 official capture).
			golden: "first-ok:\tfalse\n" +
				"first-msg:\tw07.lua:1: boom\n" +
				"second-ok:\tfalse\n" +
				"second-msg:\tcannot resume dead coroutine\n" +
				"w2-1:\t1\n" +
				"w2-2:\tfalse\tcannot resume dead coroutine\n",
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

// TestCoroutineRunningIdentity pins the thread-value identity that the
// per-State object cache (runtime.NewThreadValue) provides: the official
// thread GC object IS the lua_State's LX header — one per lua_State — so
// repeated coroutine.running() calls return EQUAL thread values (suite
// coroutine.lua:788: assert(coroutine.running() == main)). The harness
// print refuses reference kinds, so the comparison happens in Lua and the
// boolean is what print renders.
func TestCoroutineRunningIdentity(t *testing.T) {
	var out bytes.Buffer
	src := `local a = coroutine.running()
local b = coroutine.running()
print("same:", a == b)
local co = coroutine.create(function() end)
local d = coroutine.create(function() end)
print("distinct:", co == d)
local thr, ismain = coroutine.running()
print("ismain:", ismain)
print("thr-is-main:", thr == a)`
	if err := harness.Run("ident.lua", src, &out); err != nil {
		t.Fatalf("run ident.lua: %v", err)
	}
	// Official capture 2026-12-15 (/tmp/cor006c/ident.lua): repeated
	// running() calls return the SAME thread object (the per-State cache);
	// two creates return DISTINCT threads.
	golden := "same:\ttrue\n" +
		"distinct:\tfalse\n" +
		"ismain:\ttrue\n" +
		"thr-is-main:\ttrue\n"
	if got := out.String(); got != golden {
		t.Errorf("output mismatch:\ngot:\n%q\nwant:\n%q", got, golden)
	}
}
