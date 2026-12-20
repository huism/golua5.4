//go:build windows

package platform

import (
	"errors"
	"os"
	"strings"
)

// ErrModuleFileName is the official setprogdir failure message (loadlib.c,
// the LUA_DL_DLL arm: luaL_error "unable to get ModuleFileName"). The arm is
// defensive in Go — os.Executable succeeds for a running process and its
// path carries a separator — so it surfaces through the caller's error
// channel (the official's longjmp has no Go counterpart at library-open
// time; KI-054 channel note).
var ErrModuleFileName = errors.New("unable to get ModuleFileName")

// execDirMarker is LUA_EXEC_DIR (luaconf.h): the "!" root marker the
// Windows-branch default paths carry, expanded at library-open time.
const execDirMarker = "!"

// ExpandExecDir mirrors the official Windows-arm setprogdir (loadlib.c):
// replace every LUA_EXEC_DIR ("!") occurrence in path with the executable's
// directory — the official reads GetModuleFileNameA and truncates at the
// last backslash, then luaL_gsub's the marker. The caller (stdlib/package
// setPath) runs it on the resolved value before storing, so environment-
// supplied values are expanded too, not just the defaults.
//
// Registered divergences (KI-054):
//   - the official fails when the exe path reaches MAX_PATH (260 chars —
//     a C buffer artifact of GetModuleFileNameA's fixed buffer); Go's
//     os.Executable has no such limit, so golua54 succeeds there;
//   - the official reads the ANSI codepage conversion
//     (GetModuleFileNameA); Go returns the Unicode path, so non-ASCII exe
//     directories render correctly here and codepage-mangled officially.
func ExpandExecDir(path string) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", ErrModuleFileName
	}
	i := strings.LastIndex(exe, `\`)
	if i < 0 {
		return "", ErrModuleFileName
	}
	return strings.ReplaceAll(path, execDirMarker, exe[:i]), nil
}
