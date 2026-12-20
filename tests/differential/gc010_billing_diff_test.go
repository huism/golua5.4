package differential

// GC-010 live differential: behavioral parity of the string-creation charge
// wiring (docs/TASKS.md GC-010: 全部字符串创建站点经计费路径). Billing is
// accounting-only — Ledger.Add charges the collector debt, it must not
// change ANY observable. This battery runs one embedded probe script under
// BOTH the official Lua 5.4.9 binary and golua54's real compiler+VM+harness
// and requires byte-identical stdout (the script exits 0 on both sides;
// every probe is deterministic, so the completion path is the live path).
//
// The probes cover the wired creation sites per package family:
//
//	base.type (TypeNative), math.type (MathTypeNative), utf8.char (CharNative,
//	both arms incl. the 4-byte emoji buffer arm), utf8.len's tolstring slot
//	replacement (checkString -> NewString), table.concat (the luaL_pushresult
//	arm), string.format/upper/rep/method-call, the error raise message
//	(RaiseRunError -> NewString, pcall-wrapped at level 0), the "attempt to
//	call a X value" family (call.go ObjTypeName __name probes + message),
//	coroutine.status (CoStateName), package.searchpath (notFound message),
//	os.date (UTC epoch — deterministic), io.type (ioTypeNative literals over
//	a real tmpfile lifecycle), and debug.getinfo (charged field-name keys).
//	The utf8.codes iterator is pinned too: it is deliberately UNWIRED (it
//	pushes the ORIGINAL string — lua_pushvalue, lutf8lib.c:265 — zero
//	creation zero charge), and its output must be identical anyway.
//
// Determinism discipline: no clocks (only os.date with an explicit epoch +
// "!" UTC format), no addresses, no env dependence; collectgarbage
// ("incremental") is pinned up front because the official main starts
// GENERATIONAL (lua.c:645-646) — parity here is behavioral, not pacing.
//
// The chunk name is the bare file name on both sides ("gc010_billing.lua"),
// so the decorated error messages ("...:38: attempt to call a nil value
// (local 'f')") are comparable byte-for-byte — verified against the official
// reference build on 2026-12-20 (stdout byte-identical modulo nothing; the
// only chunk-name-bearing line matches exactly).
//
// Boundaries of this battery (honest scope): exact charge DELTAS per site are
// pinned by tests/integration/gc010_billing_test.go (unit battery); the
// billing-pacing regression pin (a GC step inside the OP_VARARG MultRet
// growth must not clobber the running expression's registers) is
// tests/integration/TestVarargGCRaise. This file pins BEHAVIOR ONLY.
//
// The script is embedded (not testdata + md5): the golden output is computed
// live from the official binary on every run, so there is no canonical
// capture to drift from — the script itself is the pin.

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huism/golua54/tests/harness"
)

// gc010BillingScript is the differential probe battery (embedded — see the
// file header for why no md5 guard applies).
const gc010BillingScript = `-- GC-010 differential battery: behavioral parity of the string-creation
-- charge wiring. Billing is accounting-only — the wiring must not change
-- any observable. Deterministic: no clocks, no addresses, no env dependence
-- (UTC epoch dates only). Run by BOTH the official 5.4.9 and golua54;
-- stdout and the exit class must match.
collectgarbage("incremental")

-- base.type: charged TypeName strings (TypeNative -> NewString)
print(type(1), type(nil), type(true), type("s"), type(print), type({}))

-- math.type: charged literals (MathTypeNative)
print(math.type(1), math.type(1.5))

-- utf8.char: charged creation (CharNative, single-codepoint and buffer arms)
print(utf8.char(65), utf8.char(72, 105), utf8.char(0x1F600))

-- utf8.len: tolstring slot replacement on numbers (checkString -> NewString)
print(utf8.len(42), utf8.len("hello"))

-- utf8.codes: deliberately UNWIRED — the iterator pushes the ORIGINAL
-- string (lua_pushvalue, lutf8lib.c:265): zero creation, zero charge
local parts = {}
for p, c in utf8.codes("hello") do parts[#parts + 1] = p .. ":" .. c end
print(table.concat(parts, ","))

-- table.concat: charged result string (the luaL_pushresult arm)
print(table.concat({"a", "b", "c"}, "-"))

-- string library: charged renderings
print(string.format("%d-%s", 42, "x"), string.upper("hello"), string.rep("ab", 3))
print(("hello"):upper(), #"hello", string.byte("hello", 1, 3))

-- error message paths: charged raise strings (level 0: no decorations)
print(pcall(error, "boom", 0))

-- call errors: "attempt to call a X value" — ObjTypeName's __name probe
-- and the message string both charge (pcall.go / call.go / error.go)
print(pcall(function() local f = nil; f() end))
print(pcall(42))

-- coroutine.status: charged CoStateName literal
local co = coroutine.create(function() end)
print(coroutine.status(co))

-- package.searchpath: charged notFound message
print(package.searchpath("nomod", "/nonexistent-dir"))

-- os.date: charged formatted string (UTC + epoch: deterministic)
print(os.date("!%Y-%m-%d", 0))

-- io.type: charged literals (ioTypeNative); tmpfile is a real temp file
local tf = io.tmpfile()
print(io.type(tf))
tf:close()
print(io.type(tf))
print(io.type(42))

-- debug.getinfo: charged field-name keys (debug wiring)
print(debug.getinfo(print, "f").what)
`

func TestGC010BillingDifferential(t *testing.T) {
	const name = "gc010_billing.lua"
	lua := refLua(t)

	// Official side: bare file name in the program's directory (the
	// math_lib_diff precedent) so the chunk-name decorations match.
	dir := t.TempDir()
	script := filepath.Join(dir, name)
	if err := os.WriteFile(script, []byte(gc010BillingScript), 0o644); err != nil {
		t.Fatalf("write official script: %v", err)
	}
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(lua, name)
	cmd.Dir = dir
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	exitCode := 0
	switch e := runErr.(type) {
	case nil:
	case *exec.ExitError:
		exitCode = e.ExitCode()
	default:
		t.Fatalf("official run: %v\n%s", runErr, stderr.String())
	}

	// golua54 side: same source through the real compiler+VM+harness, chunk
	// named the bare file name so the decorations match.
	var out bytes.Buffer
	gotErr := harness.Run(name, gc010BillingScript, &out)
	if gotErr != nil && !harness.IsLuaError(gotErr) {
		t.Fatalf("harness/compile error: %v", gotErr)
	}

	if exitCode == 0 {
		if gotErr != nil {
			t.Fatalf("golua54 errored, official did not: %v", gotErr)
		}
		got, want := out.String(), normalizeEOL(stdout.String()) // CRT text-mode stdio
		if got != want {
			t.Errorf("stdout differs from the official output (%d vs %d bytes)",
				len(got), len(want))
			// First differing line, for diagnosis — never dump whole batteries.
			gl, wl := strings.Split(got, "\n"), strings.Split(want, "\n")
			for i := 0; i < len(gl) && i < len(wl); i++ {
				if gl[i] != wl[i] {
					t.Errorf("first difference at line %d:\n golua54: %q\n official: %q",
						i+1, gl[i], wl[i])
					break
				}
			}
		}
		return
	}
	// Uncaught-error backstop (the battery is fully pcall-guarded, so this
	// branch exists for honesty, not expectation):
	if gotErr == nil {
		t.Fatalf("official exited %d, golua54 did not error", exitCode)
	}
	wantMsg := firstLine(stderr.String())
	wantMsg = strings.TrimPrefix(wantMsg, lua+": ")
	if got := harness.LuaError(gotErr).Error(); got != wantMsg {
		t.Errorf("error = %q, want %q", got, wantMsg)
	}
}
