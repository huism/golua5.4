// Package oslib is the os library — a pure-Go mirror of the official loslib.c
// (Lua 5.4.9, STD-008): the os table (clock/date/difftime/execute/exit/getenv/
// remove/rename/setlocale/time/tmpname in the syslib[] order).
//
// The library is a set of standalone native functions — there is no userdata
// metatable family (unlike io's FILE*). The date/time core mirrors loslib.c's
// struct-tm layer: getfield/getboolfield/setallfields/checkoption/l_checktime,
// the strftime specifier engine (the C99 LUA_STRFTIMEOPTIONS set: 1-char
// "aAbBcCdDeFgGhHIjmMnprRStTuUVwWxXyYzZ%" plus the E/O two-char blocks), and
// the int32 tm_year representability boundary that backs the official's
// "date/time result cannot be represented in this installation" errors.
//
// Registered deviations (docs/KNOWN_ISSUES.md family):
//
//   - os.setlocale: golua54 has no locale layer — only the C locale exists.
//     A nil/"C" locale answers "C"; any other locale string cannot be honored
//     and answers nil (the official's setlocale-failure arm). The category is
//     still validated (checkoption) so the invalid-option errors match.
//   - os.time's isdst field: the official's mktime consumes tm_isdst (forcing
//     no-DST/DST in DST zones); golua54's time.Date resolves DST from the
//     location only. On a no-DST host the two agree; in a DST zone an explicit
//     isdst can diverge by the DST offset.
//   - os.tmpname's shape (platform.TempName): the official's POSIX mkstemp
//     yields "/tmp/lua_" + exactly 6 random chars (the file created);
//     golua54's os.CreateTemp yields "lua_" + a longer random suffix —
//     prefix + location + existence pinned, the exact suffix not (shape-class
//     match). The official's Windows CRT tmpnam yields "<TEMP>\s<3 random
//     [0-9a-z]>.<counter>" and creates NO file; golua54 mirrors that shape
//     empirically (probe captures 2026-12-21; the o9/o13 probes pin the
//     "lua" containment + the removal result).
//   - os.execute runs the host shell channel (platform.System): "sh -c cmd"
//     on POSIX, the verbatim "cmd /c cmd" command line on Windows — both
//     inheriting the parent's stdio and environment block (the official's
//     system(3) caliber); a host shell that cannot run the command fails
//     through the execresult/fileresult channel exactly like the official.
//
// The name channel for argument errors rides the STD-007 A1 seam
// (runtime.State.ArgName): the os functions are reached as fields of the global
// `os` table, so the official's pushglobalfuncname resolves them to "os.<name>";
// the field-level errors (getfield's "field '%s' is not an integer" / "missing
// in date table" / "is out-of-bound") are bare luaL_error (no arg decoration).
// See lauxlib.go and date.go.
package oslib

import (
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// regEntry is a luaL_Reg slot: the registration name + the native.
type regEntry struct {
	name string
	fn   runtime.NativeFunc
}

// osReg mirrors syslib[] (loslib.c:407-420) — registration order matters (the
// official luaL_newlib inserts in this order; pairs() iteration walks the hash
// layout, but the field set and insertion order are fidelity-relevant).
var osReg = []regEntry{
	{"clock", osClockNative},
	{"date", osDateNative},
	{"difftime", osDifftimeNative},
	{"execute", osExecuteNative},
	{"exit", osExitNative},
	{"getenv", osGetenvNative},
	{"remove", osRemoveNative},
	{"rename", osRenameNative},
	{"setlocale", osSetlocaleNative},
	{"time", osTimeNative},
	{"tmpname", osTmpnameNative},
}

// NewLib is luaopen_os (loslib.c:426-429): the os table (syslib[] order). The
// host registers the table on the global table (the official luaL_openlibs /
// the harness NewEnv). Unlike io there is no metatable family or registry slot.
func NewLib(L *runtime.State) (value.Value, error) {
	tbl := table.New()
	for _, r := range osReg {
		// SEC-003 surface trim (the os library table — see the io
		// constructor's note): os.execute/io.popen default off and
		// os.getenv opt-out resolve here at build time.
		v := runtime.WrapFunction(&runtime.Function{Native: r.fn})
		if L.TrimFunc("os", r.name) {
			v = runtime.TrimmedFuncValue("os", r.name)
		}
		if err := tbl.Set(L.NewString(r.name), v); err != nil {
			return value.Nil(), err
		}
	}
	return tbl.Wrap(), nil
}
