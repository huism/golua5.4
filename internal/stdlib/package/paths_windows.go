//go:build windows

package pkglib

// The official Windows-branch path constants — luaconf.h v5.4.9, the
// #if defined(_WIN32) arms (the authoritative fixed-version source; lua.org
// distributes no Windows binary, so this branch has no empirical capture and
// the values are source-derived — KI-054).
//
// The "!" (LUA_EXEC_DIR) root markers in the defaults are expanded with the
// executable's directory at library-open time by setprogdir (loadlib.c, the
// LUA_DL_DLL arm) — see setprogdir_windows.go. The constants below are the
// RAW templates (pre-expansion), exactly as luaconf.h defines them.
const (
	// LUA_DIRSEP is "\" on _WIN32 (luaconf.h: the _WIN32 arm of the
	// #if !defined(LUA_DIRSEP) block).
	dirSep = "\\"

	// LUA_PATH_DEFAULT (luaconf.h _WIN32 arm), raw. The C literals:
	//   LUA_LDIR   "!\\lua\\"                 -> characters !\lua\
	//   LUA_CDIR   "!\\",                     -> characters !\
	//   LUA_SHRDIR "!\\..\\share\\lua\\" LUA_VDIR "\\"  (LUA_VDIR "5.4")
	// entries: LUA_LDIR"?.lua;" LUA_LDIR"?\\init.lua;" LUA_CDIR"?.lua;"
	//          LUA_CDIR"?\\init.lua;" LUA_SHRDIR"?.lua;" LUA_SHRDIR"?\\init.lua;"
	//          ".\\?.lua;" ".\\?\\init.lua"
	pathDefault = "!\\lua\\?.lua;!\\lua?\\init.lua;!?.lua;!?\\init.lua;" +
		"!\\..\\share\\lua\\5.4\\?.lua;!\\..\\share\\lua\\5.4?\\init.lua;" +
		".\\?.lua;.\\?\\init.lua"

	// LUA_CPATH_DEFAULT (luaconf.h _WIN32 arm), raw. The C literals:
	//   LUA_CDIR"?.dll;" LUA_CDIR"..\\lib\\lua\\" LUA_VDIR "\\?.dll;"
	//   LUA_CDIR"loadall.dll;" ".\\?.dll"
	cpathDefault = "!?.dll;!..\\lib\\lua\\5.4\\?.dll;!loadall.dll;.\\?.dll"
)
