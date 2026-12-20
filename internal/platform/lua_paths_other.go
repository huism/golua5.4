//go:build !windows

package platform

// The official Lua path constants — luaconf.h v5.4.9, the #else arms. The
// POSIX branch is empirically verified against the official 5.4.9 Linux
// reference build (probe p01 golden, STD-006 battery). ADR-0009 discipline:
// the platform-conditional constants live here so the consuming library
// (stdlib/package) keeps a branch-free common path.
const (
	// LuaDirSep is LUA_DIRSEP: "/" on every non-_WIN32 target (luaconf.h).
	LuaDirSep = "/"

	// LuaPathDefault is LUA_PATH_DEFAULT (luaconf.h non-Windows arm):
	// LUA_ROOT "/usr/local/", LUA_LDIR LUA_ROOT "share/lua/" LUA_VDIR "/",
	// LUA_CDIR LUA_ROOT "lib/lua/" LUA_VDIR "/" (LUA_VDIR "5.4"); entries
	// LUA_LDIR"?.lua;" LUA_LDIR"?/init.lua;" LUA_CDIR"?.lua;"
	// LUA_CDIR"?/init.lua;" "./?.lua;" "./?/init.lua".
	LuaPathDefault = "/usr/local/share/lua/5.4/?.lua;/usr/local/share/lua/5.4/?/init.lua;" +
		"/usr/local/lib/lua/5.4/?.lua;/usr/local/lib/lua/5.4/?/init.lua;" +
		"./?.lua;./?/init.lua"

	// LuaCpathDefault is LUA_CPATH_DEFAULT (luaconf.h non-Windows arm):
	// LUA_CDIR"?.so;" LUA_CDIR"loadall.so;" "./?.so".
	LuaCpathDefault = "/usr/local/lib/lua/5.4/?.so;/usr/local/lib/lua/5.4/loadall.so;./?.so"
)
