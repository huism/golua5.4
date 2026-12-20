package differential

import (
	"testing"
)

// VM-010 — the argument-error name channel CLI-level differential battery:
// the cross-library shape matrix of the official luaL_argerror naming
// (lauxlib.c:176-191) over the getfuncname -> funcnamefromcall ->
// funcnamefromcode -> getobjname chain (ldebug.c:324-329 / 664-678 /
// 617-660 / 575-611). The fixtures reuse the CLI harness helpers
// (cliLuaBin/runCLI/writeCLIFixture/normCLI) from cli_diff_test.go — both
// sides run as processes with argv[0]="lua", so the decorated first line
// ("lua: <file>:<line>: ...") and the full traceback are comparable bytes.
//
// Why CLI-level: the message/traceback arms land in the process stderr;
// the in-process harness compares the Lua error value only. The battery
// pins the KI-028 closure evidence (the Lua-frame arms reproduce since the
// STD-007 A1 seam wired the resolver; items (1)(2)(4) of KI-028 were
// registered against the pre-seam state and are stale — this battery is
// the closing evidence).
//
// Naming arms covered (one fixture each):
//
//   - n01 local alias: a Lua-frame local binding call names the binding
//     ("to 'f'") — the funcnamefromcode basicgetobjname local arm; the
//     traceback C frame names the function through the pushglobalfuncname
//     scan ("in function 'math.abs'") — single-registration value, no
//     alias global, so the scan is deterministic.
//   - n02 field call site: math.abs("x") directly — the GETFIELD key arm
//     ("to 'abs'"); the same scan name in the traceback.
//   - n03 upvalue: a closure calling its upvalue function — the
//     GETUPVAL/upvalname arm ("to 'f'"); the Lua frame in the traceback
//     renders "in local 'g'" (the closure is anonymous — the scan misses,
//     pushfuncname falls to the namewhat arm, lauxlib.c:106-107).
//   - n04 metamethod: __index = math.abs invoked by the index — the
//     funcnamefromcode metamethod arm: tmname[TM_INDEX]+2 renders
//     "index" ("to 'index'").
//   - n05 bad self: the method arm's adjusted index 0 — "calling 'find'
//     on bad self (...)" (lauxlib.c:181-186).
//   - n06 method arg--: a method call's failing argument is reported
//     without counting self ("s:byte(\"a\")" → "bad argument #1").
//   - n07 for iterator: the TFORCALL arm ("in for iterator 'for
//     iterator'" in the traceback; the message here is the VM type error,
//     the iterator's own checkstring shape is pinned by n09).
//   - n08 tail guard: a tail-called C frame resolves through the caller's
//     Lua frame at its TAILCALL instruction — the field-key arm ("to
//     'abs'"), NOT the registered/scan name; the CIST_TAIL guard does not
//     fire on the inspected C frame (the official's empirical semantics,
//     captured here byte-exact).
//   - n09 C-boundary '?': the anonymous iterator closure under pcall —
//     the scan misses, pushglobalfuncname fails, the "?" literal
//     (lauxlib.c:188 — the KI-028(4) C-boundary arm, u09's pin shape).
//   - n10 global alias (MESSAGE LINE ONLY): abs = math.abs; abs("x") —
//     the Lua-frame global arm names the binding ("to 'abs'",
//     deterministic). The traceback C frame scan is process-level
//     NONDETERMINISTIC on the official: loaded iteration reaches the
//     value either via math."abs" ("math.abs") or via loaded._G."abs"
//     ("_G." stripped → "abs") — observed {'abs','math.abs'} across
//     runs (the KI-028(3) family). golua54's scan mirrors the mechanism
//     (debug/traceback.go findField/pushGlobalFuncName) and picks one
//     key deterministically — a legitimate member of the official set,
//     never pinned beyond the message line.
//
// Exclusion discipline: every pinned shape uses single-registration
// functions with no alias globals, so both the call-site arms and the
// scan arm are deterministic on the official (verified: three capture
// runs each, byte-identical; 2026-12-20). Dual-registration shapes
// (math.atan/math.atan2 — KI-028(3)) and alias-global traceback scans
// stay out of the goldens by design (registered nondeterminism, not a
// golua54 gap).
//
// Goldens are official Lua 5.4.9 CLI captures (2026-12-20, byte-exact,
// argv[0]="lua" — runCLI's convention). runCLI normalizes banner/heap
// addresses (a no-op here). The official side re-runs live when the
// reference is present (refLuaPath — no skip; the golden side always
// pins golua54, mirroring TestPopenCLIDifferential).

// --- fixtures (the naming-arm shape matrix) ---------------------------------

const (
	n1LocalAliasLua = "local f = math.abs\n" +
		"f(\"x\")\n"

	n2FieldLua = "math.abs(\"x\")\n"

	n3UpvalueLua = "local function outer()\n" +
		"  local f = math.abs\n" +
		"  local function inner(x) return f(x) end\n" +
		"  return inner\n" +
		"end\n" +
		"local g = outer()\n" +
		"g(\"x\")\n"

	n4MetamethodLua = "local t = setmetatable({}, {__index = math.abs})\n" +
		"print(t.foo)\n"

	n5BadSelfLua = "local t = setmetatable({}, {__index = {find = string.find}})\n" +
		"print(pcall(function() return t:find(\"a\") end))\n"

	n6MethodArgLua = "local s = \"x\"\n" +
		"print(pcall(function() return s:find(1) end))\n" +
		"print(pcall(function() return s:byte(\"a\") end))\n"

	n7ForIteratorLua = "for k,v in ipairs(1) do print(k) end\n"

	n8TailLua = "local function wrap(a) return math.abs(a) end\n" +
		"print(pcall(wrap, \"x\"))\n"

	n9ScanQmarkLua = "local s = \"é\"\n" +
		"local it = utf8.codes(s)\n" +
		"print(pcall(it, true))\n"

	n10GlobalAliasLua = "abs = math.abs\n" +
		"abs(\"x\")\n"
)

// argnameCLICase is one naming-arm shape: fixture, official golden
// (normalized stdout/stderr/exit code), and the stderr comparison mode.
// errFull pins the whole stderr (message + traceback); errMsgLine pins
// only the decorated first line — for shapes whose official traceback
// scan is process-level nondeterministic (n10; the KI-028(3) family).
type argnameCLICase struct {
	name    string
	file    string
	src     string
	wantOut string
	wantErr string
	wantRC  int
	errFull bool
}

var argnameCLIGoldens = []argnameCLICase{
	{
		name: "local-alias", file: "n01_local_alias.lua", src: n1LocalAliasLua,
		wantOut: "", errFull: true, wantRC: 1,
		wantErr: "lua: n01_local_alias.lua:2: bad argument #1 to 'f' (number expected, got string)\n" +
			"stack traceback:\n" +
			"\t[C]: in function 'math.abs'\n" +
			"\tn01_local_alias.lua:2: in main chunk\n" +
			"\t[C]: in ?\n",
	},
	{
		name: "field-call-site", file: "n02_field.lua", src: n2FieldLua,
		wantOut: "", errFull: true, wantRC: 1,
		wantErr: "lua: n02_field.lua:1: bad argument #1 to 'abs' (number expected, got string)\n" +
			"stack traceback:\n" +
			"\t[C]: in function 'math.abs'\n" +
			"\tn02_field.lua:1: in main chunk\n" +
			"\t[C]: in ?\n",
	},
	{
		name: "upvalue-arm", file: "n03_upvalue.lua", src: n3UpvalueLua,
		wantOut: "", errFull: true, wantRC: 1,
		wantErr: "lua: n03_upvalue.lua:3: bad argument #1 to 'f' (number expected, got string)\n" +
			"stack traceback:\n" +
			"\t[C]: in function 'math.abs'\n" +
			"\tn03_upvalue.lua:3: in local 'g'\n" +
			"\tn03_upvalue.lua:7: in main chunk\n" +
			"\t[C]: in ?\n",
	},
	{
		name: "metamethod-arm", file: "n04_metamethod.lua", src: n4MetamethodLua,
		wantOut: "", errFull: true, wantRC: 1,
		wantErr: "lua: n04_metamethod.lua:2: bad argument #1 to 'index' (number expected, got table)\n" +
			"stack traceback:\n" +
			"\t[C]: in function 'math.abs'\n" +
			"\tn04_metamethod.lua:2: in main chunk\n" +
			"\t[C]: in ?\n",
	},
	{
		name: "bad-self", file: "n05_badself.lua", src: n5BadSelfLua,
		wantOut: "false\tn05_badself.lua:2: calling 'find' on bad self (string expected, got table)\n",
		wantErr: "", errFull: true, wantRC: 0,
	},
	{
		name: "method-arg-decrement", file: "n06_method_arg.lua", src: n6MethodArgLua,
		wantOut: "true\tnil\nfalse\tn06_method_arg.lua:3: bad argument #1 to 'byte' (number expected, got string)\n",
		wantErr: "", errFull: true, wantRC: 0,
	},
	{
		name: "for-iterator", file: "n07_for_iterator.lua", src: n7ForIteratorLua,
		wantOut: "", errFull: true, wantRC: 1,
		wantErr: "lua: attempt to index a number value\n" +
			"stack traceback:\n" +
			"\t[C]: in for iterator 'for iterator'\n" +
			"\tn07_for_iterator.lua:1: in main chunk\n" +
			"\t[C]: in ?\n",
	},
	{
		name: "tail-call-site", file: "n08_tail.lua", src: n8TailLua,
		wantOut: "false\tn08_tail.lua:1: bad argument #1 to 'abs' (number expected, got string)\n",
		wantErr: "", errFull: true, wantRC: 0,
	},
	{
		name: "c-boundary-qmark", file: "n09_scan_qmark.lua", src: n9ScanQmarkLua,
		wantOut: "false\tbad argument #1 to '?' (string expected, got boolean)\n",
		wantErr: "", errFull: true, wantRC: 0,
	},
	{
		// MESSAGE LINE ONLY: the official traceback scan over the aliased
		// global is process-level nondeterministic ({'abs', 'math.abs'} —
		// KI-028(3) family); the message arm (the Lua-frame global call
		// site) is deterministic and pinned.
		name: "global-alias-msgline", file: "n10_global_alias.lua", src: n10GlobalAliasLua,
		wantOut: "", errFull: false, wantRC: 1,
		wantErr: "lua: n10_global_alias.lua:2: bad argument #1 to 'abs' (number expected, got string)\n",
	},
}

// TestArgnameCLIDifferential runs each naming-arm shape on bin/lua and
// (when present) the official interpreter, comparing the golden on both
// sides (full stderr, or message line only for the nondeterministic-scan
// shape).
func TestArgnameCLIDifferential(t *testing.T) {
	bin := cliLuaBin(t)
	ref := refLuaPath()

	for _, c := range argnameCLIGoldens {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			writeCLIFixture(t, dir, c.file, c.src)

			out, errOut, rc := runCLI(t, bin, dir, "", "", c.file)
			checkArgnameSide(t, "golua54", out, errOut, rc, c)
			if ref == "" {
				return // reference absent: the embedded goldens pin this side
			}
			oOut, oErr, oRC := runCLI(t, ref, dir, "", "", c.file)
			checkArgnameSide(t, "official", oOut, oErr, oRC, c)
		})
	}
}

// checkArgnameSide compares one side's run against the golden.
func checkArgnameSide(t *testing.T, side, out, errOut string, rc int, c argnameCLICase) {
	t.Helper()
	if out != c.wantOut {
		t.Errorf("%s stdout = %q, want %q", side, out, c.wantOut)
	}
	if c.errFull {
		if errOut != c.wantErr {
			t.Errorf("%s stderr = %q, want %q", side, errOut, c.wantErr)
		}
	} else if got := firstLine(errOut); got+"\n" != c.wantErr {
		t.Errorf("%s stderr first line = %q, want %q (rest unpinned: the official scan is nondeterministic)",
			side, got, c.wantErr)
	}
	if rc != c.wantRC {
		t.Errorf("%s exit code = %d, want %d", side, rc, c.wantRC)
	}
}
