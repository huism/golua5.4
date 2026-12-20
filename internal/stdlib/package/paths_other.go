//go:build !windows

package pkglib

// The official non-Windows-branch path constants — luaconf.h v5.4.9, the
// #else arms. Values unchanged from the original hardcode; this branch is
// empirically verified against the official 5.4.9 Linux reference build
// (probe p01 golden, STD-006 battery).
const (
	// LUA_DIRSEP is "/" on every non-_WIN32 target (luaconf.h).
	dirSep = "/"

	// LUA_PATH_DEFAULT (luaconf.h non-Windows arm): LUA_ROOT "/usr/local/",
	// LUA_LDIR LUA_ROOT "share/lua/" LUA_VDIR "/", LUA_CDIR LUA_ROOT
	// "lib/lua/" LUA_VDIR "/" (LUA_VDIR "5.4"); entries
	// LUA_LDIR"?.lua;" LUA_LDIR"?/init.lua;" LUA_CDIR"?.lua;"
	// LUA_CDIR"?/init.lua;" "./?.lua;" "./?/init.lua".
	pathDefault = "/usr/local/share/lua/5.4/?.lua;/usr/local/share/lua/5.4/?/init.lua;" +
		"/usr/local/lib/lua/5.4/?.lua;/usr/local/lib/lua/5.4/?/init.lua;" +
		"./?.lua;./?/init.lua"

	// LUA_CPATH_DEFAULT (luaconf.h non-Windows arm): LUA_CDIR"?.so;"
	// LUA_CDIR"loadall.so;" "./?.so".
	cpathDefault = "/usr/local/lib/lua/5.4/?.so;/usr/local/lib/lua/5.4/loadall.so;./?.so"
)
