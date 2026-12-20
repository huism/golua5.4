//go:build windows

package pkglib

import (
	"errors"
	"os"
	"strings"
)

// errModuleFileName is the official setprogdir failure message (loadlib.c,
// the LUA_DL_DLL arm: luaL_error "unable to get ModuleFileName"). The arm is
// defensive in Go — os.Executable() succeeds for a running process and its
// path carries a separator — so golua54 surfaces it through the NewLib error
// channel rather than a Lua raise (the official's longjmp has no Go
// counterpart at library-open time; KI-054 channel note).
var errModuleFileName = errors.New("unable to get ModuleFileName")

// setProgDir mirrors the official Windows-arm setprogdir (loadlib.c):
// replace every LUA_EXEC_DIR ("!") occurrence in the resolved path value
// with the executable's directory — the official reads GetModuleFileNameA
// and truncates at the last backslash, then luaL_gsub's the marker. setpath
// calls it once per field before lua_setfield, so environment-supplied
// values are expanded too, not just the defaults.
//
// Registered divergences (KI-054):
//   - the official fails when the exe path reaches MAX_PATH (260 chars — a
//     C buffer artifact of GetModuleFileNameA's fixed buffer); Go's
//     os.Executable has no such limit, so golua54 succeeds there;
//   - the official reads the ANSI codepage conversion
//     (GetModuleFileNameA); Go returns the Unicode path, so non-ASCII exe
//     directories render correctly here and codepage-mangled officially.
func setProgDir(path string) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", errModuleFileName
	}
	i := strings.LastIndex(exe, `\`)
	if i < 0 {
		return "", errModuleFileName
	}
	return strings.ReplaceAll(path, execDir, exe[:i]), nil
}
