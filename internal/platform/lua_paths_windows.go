//go:build windows

package platform

// The official Lua path constants — luaconf.h v5.4.9, the
// #if defined(_WIN32) arms (the authoritative fixed-version source; lua.org
// distributes no Windows binary, so this branch has no empirical capture and
// the values are source-derived — KI-054). The "!" (LUA_EXEC_DIR) root
// markers in the defaults are expanded with the executable's directory at
// library-open time by ExpandExecDir (loadlib.c setprogdir, the LUA_DL_DLL
// arm) — the constants below are the RAW templates (pre-expansion), exactly
// as luaconf.h defines them. ADR-0009 discipline: the platform-conditional
// constants live here so the consuming library (stdlib/package) keeps a
// branch-free common path.
const (
	// LuaDirSep is LUA_DIRSEP: "\" on _WIN32 (luaconf.h: the _WIN32 arm of
	// the #if !defined(LUA_DIRSEP) block).
	LuaDirSep = "\\"

	// LuaPathDefault is LUA_PATH_DEFAULT (luaconf.h _WIN32 arm), raw. The
	// C literals:
	//   LUA_LDIR   "!\\lua\\"                 -> characters !\lua\
	//   LUA_CDIR   "!\\",                     -> characters !\
	//   LUA_SHRDIR "!\\..\\share\\lua\\" LUA_VDIR "\\"  (LUA_VDIR "5.4")
	// entries: LUA_LDIR"?.lua;" LUA_LDIR"?\\init.lua;" LUA_CDIR"?.lua;"
	//          LUA_CDIR"?\\init.lua;" LUA_SHRDIR"?.lua;" LUA_SHRDIR"?\\init.lua;"
	//          ".\\?.lua;" ".\\?\\init.lua"
	// The SHRDIR entries carry "!\\.." (the macro itself starts "!\\..")
	// while the CDIR-based entries carry "!.." (LUA_CDIR's trailing
	// backslash joins the ".." template) — the join difference caught a
	// first-draft transcription error via the platform pins (KI-054).
	LuaPathDefault = "!\\lua\\?.lua;!\\lua?\\init.lua;!?.lua;!?\\init.lua;" +
		"!\\..\\share\\lua\\5.4\\?.lua;!\\..\\share\\lua\\5.4?\\init.lua;" +
		".\\?.lua;.\\?\\init.lua"

	// LuaCpathDefault is LUA_CPATH_DEFAULT (luaconf.h _WIN32 arm), raw.
	// The C literals:
	//   LUA_CDIR"?.dll;" LUA_CDIR"..\\lib\\lua\\" LUA_VDIR "\\?.dll;"
	//   LUA_CDIR"loadall.dll;" ".\\?.dll"
	LuaCpathDefault = "!?.dll;!..\\lib\\lua\\5.4\\?.dll;!loadall.dll;.\\?.dll"
)
