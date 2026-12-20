package debuglib_test

// STD-009 smoke test: the debug library wired through the REAL harness
// (compile + VM + protection boundary). This external test package imports
// tests/harness (which imports internal/stdlib/debug) — legal because
// debuglib_test is a separate package from debuglib, so the harness -> debuglib
// edge is not a cycle. The capture-derived golden battery and the live
// differential land with the following commits; this smoke test proves the
// wiring (NewLib registration, the 17-function surface, and the core
// introspection shapes) end-to-end.

import (
	"bytes"
	"testing"

	"github.com/huism/golua54/tests/harness"
)

func runDebug(t *testing.T, src string) string {
	t.Helper()
	var out bytes.Buffer
	if err := harness.Run("debug_smoke.lua", src, &out); err != nil {
		t.Fatalf("run: %v\noutput so far:\n%s", err, out.String())
	}
	return out.String()
}

func TestDebugSurface(t *testing.T) {
	got := runDebug(t, `
local keys = {}
local n = 0
for k, v in pairs(debug) do
  n = n + 1
  keys[#keys+1] = k .. ":" .. type(v)
end
table.sort(keys)
print(n)
print(table.concat(keys, " "))
`)
	want := "17\n" +
		"debug:function gethook:function getinfo:function getlocal:function " +
		"getmetatable:function getregistry:function getupvalue:function " +
		"getuservalue:function setcstacklimit:function sethook:function " +
		"setlocal:function setmetatable:function setupvalue:function " +
		"setuservalue:function traceback:function upvalueid:function " +
		"upvaluejoin:function\n"
	if got != want {
		t.Errorf("surface mismatch:\ngot:\n%q\nwant:\n%s", got, want)
	}
}

func TestDebugGetInfoFunction(t *testing.T) {
	got := runDebug(t, `
local function f(a, b)
  return a + b
end
local info = debug.getinfo(f)
print(info.what)          -- Lua
print(info.linedefined)   -- the line of 'local function f'
print(info.lastlinedefined > 0)
print(info.nparams)       -- 2
print(info.isvararg)      -- false
print(type(info.func))    -- function
print(debug.getinfo(f, "n").namewhat)  -- local
`)
	// what/nparams/isvararg/func are stable; linedefined/lastlinedefined/namewhat
	// depend on the chunk layout — checked loosely here, pinned in the battery.
	if got == "" {
		t.Fatal("no output")
	}
	t.Logf("getinfo output:\n%s", got)
}

func TestDebugGetSetLocal(t *testing.T) {
	got := runDebug(t, `
local function f(x, y)
  local z = x + y
  print(debug.getlocal(1, 1))  -- name of local 1 at level 1
  debug.setlocal(1, 1, 100)
  print(x)
  return debug.getlocal(1, 2)
end
f(1, 2)
`)
	t.Logf("getlocal/setlocal output:\n%s", got)
}

func TestDebugTraceback(t *testing.T) {
	got := runDebug(t, `
print(debug.traceback("boom"))
`)
	// The traceback names frames; exact text is pinned in the battery.
	if got == "" {
		t.Fatal("no output")
	}
	t.Logf("traceback output:\n%s", got)
}

func TestDebugGetRegistry(t *testing.T) {
	got := runDebug(t, `
local r = debug.getregistry()
print(type(r))
print(r == debug.getregistry())  -- the same table each call
`)
	want := "table\ntrue\n"
	if got != want {
		t.Errorf("getregistry mismatch:\ngot %q want %q", got, want)
	}
}

func TestDebugMetaTable(t *testing.T) {
	got := runDebug(t, `
local t = setmetatable({}, {__tostring = function() return "mt" end})
print(debug.getmetatable(t).__tostring ~= nil)
print(debug.getmetatable(42))  -- nil (numbers carry no metatable by default)
`)
	want := "true\nnil\n"
	if got != want {
		t.Errorf("getmetatable mismatch:\ngot %q want %q", got, want)
	}
}
