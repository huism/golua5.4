//go:build !windows

package pkglib

// setProgDir is the official's non-Windows no-op stub (loadlib.c:
// #define setprogdir(L) ((void)0)). The "!" (LUA_EXEC_DIR) markers exist
// only in the Windows-branch default paths, so no expansion ever runs on
// the other branches — an environment-supplied "!" stays literal.
func setProgDir(path string) (string, error) { return path, nil }
