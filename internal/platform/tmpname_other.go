//go:build !windows

package platform

import "os"

// TempName mirrors the official POSIX os.tmpname (loslib.c:104-118 — the
// LUA_USE_POSIX arm): mkstemp over "/tmp/lua_XXXXXX" — the file is created
// and the fd closed (the file remains; os.remove of the name succeeds).
// golua54's os.CreateTemp yields the same prefix and the host temp-dir
// location with a longer random suffix (registered shape deviation — the
// official hardcodes /tmp, golua54 follows the TMPDIR-aware os.TempDir
// convention).
func TempName() (string, error) {
	f, err := os.CreateTemp("", "lua_")
	if err != nil {
		return "", err
	}
	name := f.Name()
	_ = f.Close() // the official closes the fd; the file remains
	return name, nil
}
