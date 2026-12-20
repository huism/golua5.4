package debuglib_test

// STD-009 behaviors battery: the debug library's error channels, edge shapes,
// and thread forms through the REAL harness (compile + VM + protection
// boundary). Every expectation below was captured from the official Lua 5.4.9
// reference binary BEFORE the assertion was written (golden discipline,
// CLAUDE.md §6) — the pcall-wrapper channel (qualified "debug.<name>" names,
// no decoration), the direct channel (bare field name + "src:line: "
// decoration), the hook round-trips, the traceback coercions, the
// metatable raw-vs-protected split, the upvalue/local/user-value edges, the
// coroutine-thread forms, and the REPL exit shapes.
//
// The registered deviations (library.go package doc) are pinned where they
// surface: the setmetatable default arm raises instead of filling the
// official's per-type G(L)->mt slot, and the REPL refuses command lines
// instead of load+pcall. Everything else must match the official byte-for-
// byte — a mismatch here is a golua54 bug, not a deviation.

import (
	"bytes"
	"strings"
	"testing"

	"github.com/huism/golua54/tests/harness"
)

// runBehaviors runs src as chunk "debug_behaviors.lua" and returns stdout.
// The chunk name matters: the direct-form error decoration pins it.
func runBehaviors(t *testing.T, src string) string {
	t.Helper()
	var out bytes.Buffer
	if err := harness.Run("debug_behaviors.lua", src, &out); err != nil {
		t.Fatalf("run: %v\noutput so far:\n%s", err, out.String())
	}
	return out.String()
}

// runBehaviorsStdin is runBehaviors with an explicit stdin channel (the REPL
// test feeds it).
func runBehaviorsStdin(t *testing.T, src, stdin string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := harness.RunWithStdin("debug_behaviors.lua", src, strings.NewReader(stdin), &out)
	return out.String(), err
}

// TestDebugErrorChannels pins the pcall-wrapper error channel: the caller of
// the debug function is a C frame (pcall), so the name resolves to the
// qualified "debug.<name>" fallback and there is NO "src:line: " decoration
// (luaL_where renders nothing for a C caller). Each message below is the
// official 5.4.9 capture, verbatim.
func TestDebugErrorChannels(t *testing.T) {
	got := runBehaviors(t, `
print(pcall(debug.getupvalue, 42, 1))
print(pcall(debug.setupvalue, 42, 1, 1))
print(pcall(debug.upvalueid, 42, 1))
print(pcall(debug.upvaluejoin, 42, 1, print, 1))
print(pcall(debug.getlocal, 99, 1))
print(pcall(debug.setlocal, 99, 1, 1))
print(pcall(debug.getlocal))
print(pcall(debug.setlocal, 1))
print(pcall(debug.setlocal, 1, 1))
print(pcall(debug.getinfo, "x"))
print(pcall(debug.getinfo, 1, ">x"))
print(pcall(debug.getinfo, 1, "Z"))
print(pcall(debug.getinfo, print, 1))
print(pcall(debug.sethook, 42, "c"))
print(pcall(debug.sethook, function() end, true))
print(pcall(debug.setmetatable, {}, 42))
print(pcall(debug.setmetatable, {}))
print(pcall(debug.setuservalue, 42, 1))
print(pcall(debug.setuservalue, io.tmpfile(), "x", "n"))
print(pcall(debug.setcstacklimit, "x"))
print(pcall(debug.setcstacklimit))
print(pcall(debug.getupvalue, 42, "x"))
print(pcall(debug.setupvalue, 42, "x", 1))
print(pcall(debug.upvalueid, function() end, "x"))
print(pcall(debug.upvaluejoin, function() end, "x", function() end, 1))
print(pcall(debug.getmetatable))
print(pcall(debug.getinfo))
print(pcall(debug.getinfo, 1, true))
print(pcall(debug.sethook, function() end, "c", "x"))
print(pcall(debug.getuservalue, io.tmpfile(), "x"))
print(pcall(debug.traceback, "m", "x"))
print(pcall(debug.setcstacklimit, 3.5))
`)
	want := "false\tbad argument #1 to 'debug.getupvalue' (function expected, got number)\n" +
		"false\tbad argument #1 to 'debug.setupvalue' (function expected, got number)\n" +
		"false\tbad argument #1 to 'debug.upvalueid' (function expected, got number)\n" +
		"false\tbad argument #1 to 'debug.upvaluejoin' (function expected, got number)\n" +
		"false\tbad argument #1 to 'debug.getlocal' (level out of range)\n" +
		"false\tbad argument #1 to 'debug.setlocal' (level out of range)\n" +
		"false\tbad argument #2 to 'debug.getlocal' (number expected, got no value)\n" +
		"false\tbad argument #2 to 'debug.setlocal' (number expected, got no value)\n" +
		"false\tbad argument #3 to 'debug.setlocal' (value expected)\n" +
		"false\tbad argument #1 to 'debug.getinfo' (number expected, got string)\n" +
		"false\tbad argument #2 to 'debug.getinfo' (invalid option '>')\n" +
		"false\tbad argument #2 to 'debug.getinfo' (invalid option)\n" +
		"false\tbad argument #2 to 'debug.getinfo' (invalid option)\n" +
		"false\tbad argument #1 to 'debug.sethook' (function expected, got number)\n" +
		"false\tbad argument #2 to 'debug.sethook' (string expected, got boolean)\n" +
		"false\tbad argument #2 to 'debug.setmetatable' (nil or table expected, got number)\n" +
		"false\tbad argument #2 to 'debug.setmetatable' (nil or table expected, got no value)\n" +
		"false\tbad argument #1 to 'debug.setuservalue' (userdata expected, got number)\n" +
		"false\tbad argument #3 to 'debug.setuservalue' (number expected, got string)\n" +
		"false\tbad argument #1 to 'debug.setcstacklimit' (number expected, got string)\n" +
		"false\tbad argument #1 to 'debug.setcstacklimit' (number expected, got no value)\n" +
		// The second-round captures: the upvalue-index / count / level / option
		// argument checks, the missing-argument arms, and the float-representation
		// error (lauxlib.c checkinteger's F2Ieq-fail arm).
		"false\tbad argument #2 to 'debug.getupvalue' (number expected, got string)\n" +
		"false\tbad argument #2 to 'debug.setupvalue' (number expected, got string)\n" +
		"false\tbad argument #2 to 'debug.upvalueid' (number expected, got string)\n" +
		"false\tbad argument #2 to 'debug.upvaluejoin' (number expected, got string)\n" +
		"false\tbad argument #1 to 'debug.getmetatable' (value expected)\n" +
		"false\tbad argument #1 to 'debug.getinfo' (number expected, got no value)\n" +
		"false\tbad argument #2 to 'debug.getinfo' (string expected, got boolean)\n" +
		"false\tbad argument #3 to 'debug.sethook' (number expected, got string)\n" +
		"false\tbad argument #2 to 'debug.getuservalue' (number expected, got string)\n" +
		"false\tbad argument #2 to 'debug.traceback' (number expected, got string)\n" +
		"false\tbad argument #1 to 'debug.setcstacklimit' (number has no integer representation)\n"
	if got != want {
		t.Errorf("error channels mismatch:\ngot:\n%q\nwant:\n%s", got, want)
	}
}

// TestDebugBareNameChannel pins the direct-form error channel: the debug
// function is called from a Lua frame, so the name resolves to the bare field
// name ('getupvalue', not 'debug.getupvalue') and raiseError decorates with
// "src:line: " from the caller frame (Where(1)). Official capture shape:
// "bdirect.lua:1: bad argument #1 to 'getupvalue' (function expected, got
// number)".
func TestDebugBareNameChannel(t *testing.T) {
	got := runBehaviors(t, `
local ok, e = pcall(function() debug.getupvalue(42, 1) end)
print(ok, e)
local ok2, e2 = pcall(function() debug.getlocal(99, 1) end)
print(ok2, e2)
`)
	want := "false\tdebug_behaviors.lua:2: bad argument #1 to 'getupvalue' (function expected, got number)\n" +
		"false\tdebug_behaviors.lua:4: bad argument #1 to 'getlocal' (level out of range)\n"
	if got != want {
		t.Errorf("bare-name channel mismatch:\ngot:\n%q\nwant:\n%s", got, want)
	}
}

// TestDebugGetInfoShapes pins the getinfo result-table shapes: the function
// form (what/nparams/isvararg/func/transfer/tail fields), the 'l' arm on a
// function argument (currentline = -1 — no active frame), 'L' activelines for
// a Lua function vs nil for a C function, the out-of-range level (pushfail
// nil), and the main-chunk level form (what=main, nups=1 for _ENV,
// isvararg=true, name/namewhat NULL).
func TestDebugGetInfoShapes(t *testing.T) {
	got := runBehaviors(t, `
local function f(a, b)
  local x = a + b
  return x
end
local info = debug.getinfo(f, "flnSrtu")
print(info.what, info.nparams, info.isvararg)
print(type(info.func), info.ftransfer, info.ntransfer, info.istailcall)
print(info.linedefined > 0, info.lastlinedefined >= info.linedefined, info.source:sub(1, 1))
print(info.short_src, info.currentline)
local act = debug.getinfo(f, "L").activelines
print(type(act), next(act) ~= nil)
local ci = debug.getinfo(print, "fLu")
print(type(ci.func), ci.activelines, ci.nups)
print(debug.getinfo(999))
local mi = debug.getinfo(1, "flnSrtu")
print(mi.what, mi.nups, mi.isvararg)
print(mi.name == nil, mi.namewhat == "")
`)
	want := "Lua\t2\tfalse\n" +
		"function\t0\t0\tfalse\n" +
		"true\ttrue\t@\n" +
		"debug_behaviors.lua\t-1\n" +
		"table\ttrue\n" +
		"function\tnil\t0\n" +
		"nil\n" +
		"main\t1\ttrue\n" +
		"true\ttrue\n"
	if got != want {
		t.Errorf("getinfo shapes mismatch:\ngot:\n%q\nwant:\n%s", got, want)
	}
}

// TestDebugHookShapes pins the hook arm/disarm cycle: gethook with no hook
// pushfails (nil), the "cr"+count round-trip returns (function, true, "cr",
// 10), the "l" mask without count reports count 0 (the official's
// basehookcount arm), and sethook() with no arguments disarms.
func TestDebugHookShapes(t *testing.T) {
	got := runBehaviors(t, `
print(debug.gethook())
local h = function() end
debug.sethook(h, "cr", 10)
local f, m, c = debug.gethook()
print(type(f), f == h, m, c)
debug.sethook(h, "l")
f, m, c = debug.gethook()
print(type(f), m, c)
debug.sethook()
print(debug.gethook())
`)
	want := "nil\n" +
		"function\ttrue\tcr\t10\n" +
		"function\tl\t0\n" +
		"nil\n"
	if got != want {
		t.Errorf("hook shapes mismatch:\ngot:\n%q\nwant:\n%s", got, want)
	}
}

// TestDebugTracebackShapes pins the traceback message coercions: no message /
// explicit nil → no prefix; a number → NumberToString prefix; a table or
// function → returned untouched (not a string). The full traceback text is
// pinned by the d7 golden battery.
func TestDebugTracebackShapes(t *testing.T) {
	got := runBehaviors(t, `
print(debug.traceback():sub(1, 16))
print(debug.traceback(nil):sub(1, 16))
print(debug.traceback(42):sub(1, 2))
local t = {}
print(debug.traceback(t) == t)
local fn = print
print(debug.traceback(fn) == fn)
`)
	want := "stack traceback:\n" +
		"stack traceback:\n" +
		"42\n" +
		"true\n" +
		"true\n"
	if got != want {
		t.Errorf("traceback shapes mismatch:\ngot:\n%q\nwant:\n%s", got, want)
	}
}

// TestDebugMetaTableShapes pins the raw metatable split: getmetatable reads
// the RAW metatable (bypassing __metatable protection — type() says "table"
// where the base getmetatable says "protected"), numbers/booleans carry none,
// strings carry the default one, setmetatable returns its first argument and
// removes on nil.
//
// The last line pins a REGISTERED DEVIATION: the official fills the per-type
// slot G(L)->mt[ttype] for a number (silently succeeding); golua54 models no
// per-type default metatable outside the string slot and raises explicitly
// (library.go package doc). The C-caller channel leaves the message bare
// (no decoration).
func TestDebugMetaTableShapes(t *testing.T) {
	got := runBehaviors(t, `
local pt = setmetatable({}, {__metatable = "protected"})
print(type(debug.getmetatable(pt)), getmetatable(pt))
print(debug.getmetatable(42), debug.getmetatable(true))
print(type(debug.getmetatable("")))
local t2 = {}
print(debug.setmetatable(t2, {}) == t2)
print(getmetatable(t2) ~= nil)
print(debug.setmetatable(t2, nil) == t2)
print(getmetatable(t2) == nil)
local fh = io.tmpfile()
print(type(debug.getmetatable(fh)))
local mt = {}
print(debug.setmetatable(fh, mt) == fh, debug.getmetatable(fh) == mt)
local orig = debug.getmetatable("")
print(debug.setmetatable("", {}) == "")
print(debug.getmetatable("") ~= orig)
debug.setmetatable("", orig)
print(getmetatable("").__index ~= nil)
print(pcall(debug.setmetatable, 42, {}))
`)
	want := "table\tprotected\n" +
		"nil\tnil\n" +
		"table\n" +
		"true\n" + // setmetatable returns its first argument
		"true\n" + // the new metatable is visible through the base getmetatable
		"true\n" + // removal returns its first argument
		"true\n" + // the metatable is gone
		"table\n" + // the userdata carries a metatable slot
		"true\ttrue\n" + // the userdata set path: returns the handle, installs the mt
		"true\n" + // the string set path: returns its first argument
		"true\n" + // the replacement is visible
		"true\n" + // the restore puts the default __index back
		"false\tcannot set a metatable for this type\n"
	if got != want {
		t.Errorf("metatable shapes mismatch:\ngot:\n%q\nwant:\n%s", got, want)
	}
}

// TestDebugUpvalueShapes pins the upvalue edges: the level get (name+value),
// the setupvalue mutation, the out-of-range forms (getupvalue returns no
// results; setupvalue succeeds silently; upvalueid pushfails; upvaluejoin
// argchecks "invalid upvalue index" at the failing argument), the id
// identity/stability, and the join fuse (both closures share one upvalue).
func TestDebugUpvalueShapes(t *testing.T) {
	got := runBehaviors(t, `
local function g()
  local x = 1
  return function() x = x + 1 return x end
end
local h = g()
print(debug.getupvalue(h, 1))
debug.setupvalue(h, 1, 50)
print(h())
print(debug.getupvalue(h, 9))
print(pcall(debug.setupvalue, h, 9, 1))
print(debug.upvalueid(h, 9))
print(pcall(debug.upvalueid, h, 9))
local function g2()
  local m = 0
  return function() m = m + 1 return m end
end
local k = g2()
print(type(debug.upvalueid(h, 1)))
print(debug.upvalueid(h, 1) == debug.upvalueid(h, 1))
print(debug.upvalueid(h, 1) == debug.upvalueid(k, 1))
debug.upvaluejoin(h, 1, k, 1)
print(h(), k())
print(pcall(debug.upvaluejoin, h, 9, h, 1))
print(pcall(debug.upvaluejoin, h, 1, print, 1))
print(pcall(debug.upvaluejoin, print, 1, h, 1))
`)
	want := "x\t1\n" +
		"51\n" +
		"\n" + // getupvalue out of range: no results at all
		"true\n" + // setupvalue out of range: succeeds silently
		"nil\n" + // upvalueid out of range: pushfail
		"true\tnil\n" +
		"userdata\n" + // the id is a lightuserdata
		"true\n" + // the same closure reports the same id
		"false\n" + // different closures: different ids
		"1\t2\n" + // the join fuse: both closures now share k's upvalue
		"false\tbad argument #2 to 'debug.upvaluejoin' (invalid upvalue index)\n" +
		"false\tbad argument #4 to 'debug.upvaluejoin' (invalid upvalue index)\n" +
		"false\tbad argument #2 to 'debug.upvaluejoin' (invalid upvalue index)\n"
	if got != want {
		t.Errorf("upvalue shapes mismatch:\ngot:\n%q\nwant:\n%s", got, want)
	}
}

// TestDebugLocalShapes pins the local-variable edges: the level form returns
// (name, value) pairs, the function form returns the name only, a C function
// reports nil (no locals), an out-of-range index pushfails, and setlocal
// mutates (out-of-range returns nil after popping the residue).
func TestDebugLocalShapes(t *testing.T) {
	got := runBehaviors(t, `
local function f(x, y)
  local z = x + y
  print(debug.getlocal(1, 1))
  print(debug.getlocal(1, 2))
  print(debug.getlocal(1, 3))
  print(debug.getlocal(f, 1))
  print(debug.getlocal(print, 1))
  print(debug.getlocal(1, 9))
  print(debug.getlocal(f, 9))
  debug.setlocal(1, 1, 100)
  print(x)
  print(debug.setlocal(1, 9, 1))
  return z
end
print(f(1, 2))
`)
	want := "x\t1\n" +
		"y\t2\n" +
		"z\t3\n" +
		"x\n" + // function form: name only
		"nil\n" + // C function: no locals
		"nil\n" + // level form, index out of range
		"nil\n" + // function form, index out of range
		"100\n" + // setlocal mutated x
		"nil\n" + // setlocal out of range
		"3\n"
	if got != want {
		t.Errorf("local shapes mismatch:\ngot:\n%q\nwant:\n%s", got, want)
	}
}

// TestDebugUserValueShapes pins the user-value edges. The official 5.4 io
// handles carry nuvalue = 0 — getuservalue/setuservalue fail identically on
// both implementations (verified by capture: the official pushfails too), so
// there is NO divergence here. The pure-Lua surface cannot create a userdata
// with user-values (newproxy does not exist in 5.4), so the has-value arms
// are host territory.
func TestDebugUserValueShapes(t *testing.T) {
	got := runBehaviors(t, `
print(debug.getuservalue(42, 1))
print(debug.getuservalue(print, 1))
local f = io.tmpfile()
print(type(f))
print(debug.getuservalue(f, 1))
print(debug.getuservalue(f))
print(pcall(debug.setuservalue, f, "x", 1))
print(pcall(debug.setuservalue, f))
print(pcall(debug.setuservalue, f, 1))
`)
	want := "nil\n" + // non-userdata: pushfail
		"nil\n" + // function: not userdata
		"userdata\n" +
		"nil\n" + // nuvalue = 0: absent (official: same)
		"nil\n" + // n defaults to 1: absent
		"true\tnil\n" + // setiuservalue fails (no slot): pushfail
		"false\tbad argument #2 to 'debug.setuservalue' (value expected)\n" +
		"true\tnil\n"
	if got != want {
		t.Errorf("user-value shapes mismatch:\ngot:\n%q\nwant:\n%s", got, want)
	}
}

// TestDebugCStackLimit pins the registered deviation's observable surface:
// the official reports the effective limit after resizing its growable C
// stack (always LUAI_MAXCCALLS = 200 for any input); golua54's C-call budget
// is the compile-time MaxCCalls and the setter reports it unchanged.
func TestDebugCStackLimit(t *testing.T) {
	got := runBehaviors(t, `
print(debug.setcstacklimit(10))
print(debug.setcstacklimit(0))
print(debug.setcstacklimit(1000))
`)
	want := "200\n200\n200\n"
	if got != want {
		t.Errorf("setcstacklimit mismatch:\ngot:\n%q\nwant:\n%s", got, want)
	}
}

// TestDebugThreadForms pins the optional-thread argument (getthread): a
// suspended coroutine's frames are queryable from the main thread. The
// official's suspended coroutine keeps the yield C frame current, so level 1
// is the body frame (what=Lua, currentline > 0, nups=1 for _ENV) and level 2
// is past the coroutine's base (pushfail nil). gethook/traceback on the
// thread report the same structure.
func TestDebugThreadForms(t *testing.T) {
	got := runBehaviors(t, `
local co = coroutine.create(function() coroutine.yield() end)
coroutine.resume(co)
local info = debug.getinfo(co, 1, "nSlu")
print(info ~= nil, info and info.what, info and info.currentline > 0, info and info.nups)
print(debug.gethook(co))
local tb = debug.traceback(co, "m")
print(type(tb), tb:sub(1, 1))
print(debug.getinfo(co, 2, "n"))
`)
	want := "true\tLua\ttrue\t1\n" +
		"nil\n" + // the coroutine has no hook
		"string\tm\n" + // the message prefix rides the thread traceback
		"nil\n"
	if got != want {
		t.Errorf("thread forms mismatch:\ngot:\n%q\nwant:\n%s", got, want)
	}
}

// TestDebugRepl pins the REPL exit shapes. The official loops: prompt to
// stderr, fgets a line, exit on EOF or "cont\n" (ldblib.c db_debug). A clean
// EOF stdin is a no-op on both sides — the prompt is written and the call
// returns nothing. A command line is the REGISTERED DEVIATION: the official
// load+pcall's it; golua54's stdlib has no compile+execute path for the live
// state and refuses explicitly (funcs.go dbDebug) rather than faking success.
func TestDebugRepl(t *testing.T) {
	t.Run("eof-exits-cleanly", func(t *testing.T) {
		out, err := runBehaviorsStdin(t, "\ndebug.debug()\n", "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if out != "lua_debug> " {
			t.Errorf("output = %q, want the bare prompt %q", out, "lua_debug> ")
		}
	})
	t.Run("cont-exits-cleanly", func(t *testing.T) {
		out, err := runBehaviorsStdin(t, "\ndebug.debug()\n", "cont\n")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if out != "lua_debug> " {
			t.Errorf("output = %q, want the bare prompt %q", out, "lua_debug> ")
		}
	})
	t.Run("command-line-refused", func(t *testing.T) {
		_, err := runBehaviorsStdin(t, "\ndebug.debug()\n", "print(1)\n")
		if err == nil {
			t.Fatal("expected the refusal error, got nil")
		}
		if !harness.IsLuaError(err) {
			t.Fatalf("not a Lua error: %v", err)
		}
		// The decoration comes from the main chunk frame (Where(1)).
		want := "debug_behaviors.lua:2: interactive command evaluation is not supported"
		if got := harness.LuaError(err).Error(); got != want {
			t.Errorf("error = %q, want %q", got, want)
		}
	})
}

// TestDebugTypeErrorNames pins the checktype error channel's type-name arms
// (lauxlib.go typeName): a table __name override wins ("custom"), the default
// table/string names follow, the io handle renders through its FILE* userdata
// metatable __name, a coroutine renders "thread", the upvalue-id token renders
// "light userdata" (the error channel's own rendering — the base type() reports
// "userdata" for both userdata tags per luaT_typenames_), and a userdata
// __name override wins ("ud"). All captured from the official.
func TestDebugTypeErrorNames(t *testing.T) {
	got := runBehaviors(t, `
print(pcall(debug.getupvalue, setmetatable({}, {__name="custom"}), 1))
print(pcall(debug.getupvalue, {}, 1))
print(pcall(debug.getupvalue, "x", 1))
print(pcall(debug.getupvalue, io.tmpfile(), 1))
print(pcall(debug.getupvalue, coroutine.create(function() end), 1))
local function outer()
  local x = 1
  return function() return x end
end
local h = outer()
print(pcall(debug.getupvalue, debug.upvalueid(h, 1), 1))
local fh = io.tmpfile()
debug.setmetatable(fh, {__name="ud"})
print(pcall(debug.getupvalue, fh, 1))
`)
	want := "false\tbad argument #1 to 'debug.getupvalue' (function expected, got custom)\n" +
		"false\tbad argument #1 to 'debug.getupvalue' (function expected, got table)\n" +
		"false\tbad argument #1 to 'debug.getupvalue' (function expected, got string)\n" +
		"false\tbad argument #1 to 'debug.getupvalue' (function expected, got FILE*)\n" +
		"false\tbad argument #1 to 'debug.getupvalue' (function expected, got thread)\n" +
		"false\tbad argument #1 to 'debug.getupvalue' (function expected, got light userdata)\n" +
		"false\tbad argument #1 to 'debug.getupvalue' (function expected, got ud)\n"
	if got != want {
		t.Errorf("type names mismatch:\ngot:\n%q\nwant:\n%s", got, want)
	}
}

// TestDebugCoercions pins the official's argument coercions: checkinteger
// accepts an integral float (3.0 → 3) and a numeric string ("42" → 42), and
// checkstring coerces a number (42 → "42"). The sethook(fn, 42) case is the
// decisive one: "42" carries no c/r/l characters, so makemask yields mask 0
// and the hook is disarmed — gethook reports nil (the official's mask-0
// sethook path, ldebug.c lua_sethook).
func TestDebugCoercions(t *testing.T) {
	got := runBehaviors(t, `
print(debug.setcstacklimit(3.0))
print(debug.setcstacklimit("42"))
debug.sethook(function() end, 42)
print(debug.gethook())
`)
	want := "200\n200\nnil\n"
	if got != want {
		t.Errorf("coercions mismatch:\ngot:\n%q\nwant:\n%s", got, want)
	}
}

// TestDebugMethodArm pins the method-call error arm: debug:getupvalue(42, 1)
// routes the debug table as the hidden self argument, so the failing check is
// checktype on arg 1 (self is a table, not a function) and the message takes
// the "calling '<name>' on bad self" shape (lauxlib.c argerror's method arm —
// no "#N" number) decorated with the Lua caller's src:line. Captured from the
// official with the same decoration.
func TestDebugMethodArm(t *testing.T) {
	got := runBehaviors(t, `
print(pcall(function() return debug:getupvalue(42, 1) end))
`)
	want := "false\tdebug_behaviors.lua:2: calling 'getupvalue' on bad self (function expected, got table)\n"
	if got != want {
		t.Errorf("method arm mismatch:\ngot:\n%q\nwant:\n%s", got, want)
	}
}

// TestDebugTracebackFrames pins the three frame-rendering arms beyond the
// golden battery: the namewhat arm (a local function frame renders "local 'f'"),
// the tail-call marker (tail recursion reuses frames — no depth growth, so no
// skipping marker — and the traceback carries "(...tail calls...)"), and the
// skipping marker (NON-tail deep(30) exceeds the 21-frame threshold →
// "(skipping N levels)"). Both marker arms were captured separately: the
// official's tail calls reuse frames in both implementations, so the skipping
// arm requires store-into-local recursion.
func TestDebugTracebackFrames(t *testing.T) {
	got := runBehaviors(t, `
local function f()
  return debug.traceback()
end
print((f()):match("local 'f'") ~= nil)
local function t(n)
  if n > 0 then return t(n - 1) end
  return debug.traceback()
end
local tb2 = t(3)
print((tb2):match("skipping") ~= nil, (tb2):match("tail calls") ~= nil)
local function deep(n)
  if n > 0 then
    local r = deep(n - 1)
    return r
  end
  return debug.traceback()
end
local tb3 = deep(30)
print((tb3):match("skipping") ~= nil, (tb3):match("tail calls") ~= nil)
`)
	want := "true\n" +
		"false\ttrue\n" + // tail recursion: frames reused -> no skip, tail marker present
		"true\tfalse\n" // non-tail deep(30): skip marker, no tail marker
	if got != want {
		t.Errorf("traceback frames mismatch:\ngot:\n%q\nwant:\n%s", got, want)
	}
}

// TestDebugTracebackNameArms pins the pushglobalfuncname arms through the
// harness-populated package.loaded (the luaL_openlibs requiref mirror,
// linit.c:41-57): a C frame whose function is found in LOADED renders "in
// function 'pcall'", and a user entry (package.loaded["direct"]) names the
// frame "in function 'direct'" — the LOADED hit takes precedence over the
// local-function naming. Both captures ran against the official with the same
// populated table.
func TestDebugTracebackNameArms(t *testing.T) {
	got := runBehaviors(t, `
local ok, tb = pcall(function() return debug.traceback() end)
print(ok, tb:match("in function 'pcall'") ~= nil)
local function target() return debug.traceback() end
package.loaded["direct"] = target
local ok2, tb2 = pcall(target)
print(ok2, tb2:match("in function 'direct'") ~= nil)
`)
	want := "true\ttrue\n" +
		"true\ttrue\n"
	if got != want {
		t.Errorf("traceback name arms mismatch:\ngot:\n%q\nwant:\n%s", got, want)
	}
}

// TestDebugHookFiring pins the hook dispatch shapes: the call hook fires on
// the sethook() call itself BEFORE disarming (so #log == 2 — the g() call and
// the sethook() call; hook recursion is prevented), the return hook fires on
// function return, and the line hook fires on the assignment. Captured from
// the official (the sethook self-fire is deterministic in both).
func TestDebugHookFiring(t *testing.T) {
	got := runBehaviors(t, `
local log = {}
local function h(event, line)
  log[#log + 1] = event
end
debug.sethook(h, "c")
local function g() end
g()
debug.sethook()
print(log[1], #log)
local log2 = {}
local function h2(event)
  log2[#log2 + 1] = event
end
debug.sethook(h2, "r")
local function g2() return 1 end
g2()
debug.sethook()
print(log2[1])
local log3 = {}
local function h3(event, line)
  log3[#log3 + 1] = event
end
debug.sethook(h3, "l")
local x = 1
debug.sethook()
print(log3[1] ~= nil, log3[1])
`)
	want := "call\t2\n" +
		"return\n" +
		"true\tline\n"
	if got != want {
		t.Errorf("hook firing mismatch:\ngot:\n%q\nwant:\n%s", got, want)
	}
}

// TestDebugThreadLocals pins getlocal/setlocal across a coroutine suspension:
// the suspended body frame is queryable from the main thread (level 1 — the
// yield C frame is the coroutine's current frame), the local reads back
// ("secret\t42"), and setlocal's mutation is visible when the coroutine
// resumes ("true\t99"). Captured from the official.
func TestDebugThreadLocals(t *testing.T) {
	got := runBehaviors(t, `
local co = coroutine.create(function()
  local secret = 42
  coroutine.yield()
  return secret
end)
coroutine.resume(co)
print(debug.getlocal(co, 1, 1))
debug.setlocal(co, 1, 1, 99)
print(coroutine.resume(co))
`)
	want := "secret\t42\n" +
		"true\t99\n"
	if got != want {
		t.Errorf("thread locals mismatch:\ngot:\n%q\nwant:\n%s", got, want)
	}
}

// TestDebugThreadInfoForms pins getinfo's function form against a thread and
// the 'f'/'L' arms on a suspended body: the function form reports the func
// field and a NULL name for an anonymous closure, and the level form on the
// suspended body reports the body function plus its activelines table.
// Captured from the official.
func TestDebugThreadInfoForms(t *testing.T) {
	got := runBehaviors(t, `
local co = coroutine.create(function() coroutine.yield() end)
coroutine.resume(co)
local fn = function() end
local tinfo = debug.getinfo(co, fn, "fn")
print(type(tinfo.func), tinfo.name == nil)
local tinfo2 = debug.getinfo(co, 1, "fL")
print(type(tinfo2.func), type(tinfo2.activelines))
`)
	want := "function\ttrue\n" +
		"function\ttable\n"
	if got != want {
		t.Errorf("thread info forms mismatch:\ngot:\n%q\nwant:\n%s", got, want)
	}
}
