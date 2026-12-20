//go:build windows

package platform

// The official Lua path constants — luaconf.h v5.4.9, the
// #if defined(_WIN32) arms (the authoritative fixed-version source). The
// "!" (LUA_EXEC_DIR) root markers in the defaults are expanded with the
// executable's directory at library-open time by ExpandExecDir (loadlib.c
// setprogdir, the LUA_DL_DLL arm) — the constants below are the RAW
// templates (pre-expansion), exactly as luaconf.h defines them.
// Empirical capture: the MSVC-built official reference (2026-12-21,
// scripts/build-reference-msvc.ps1) renders these templates through the
// differential batteries (package p01 / CLI l-missing) — the KI-054
// "no Windows binary" premise is superseded. ADR-0009 discipline: the
// platform-conditional constants live here so the consuming library
// (stdlib/package) keeps a branch-free common path.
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
	// Every directory macro ends with a backslash, so each "?"-entry
	// inherits its separator: LUA_LDIR"?\\init.lua;" -> !\lua\?\init.lua,
	// LUA_CDIR"..\\lib\\lua\\" LUA_VDIR "\\?.dll;" ->
	// !\..\lib\lua\5.4\?.dll. The first-draft transcription dropped a
	// macro's trailing backslash in seven places (caught by the MSVC-built
	// official's differential capture, 2026-12-21: the package p01 / CLI
	// l-missing batteries — the require search then looked for fused
	// "luamod\init.lua"-style names); the std006_platform_test.go pins
	// carry the same correction.
	LuaPathDefault = "!\\lua\\?.lua;!\\lua\\?\\init.lua;!\\?.lua;!\\?\\init.lua;" +
		"!\\..\\share\\lua\\5.4\\?.lua;!\\..\\share\\lua\\5.4\\?\\init.lua;" +
		".\\?.lua;.\\?\\init.lua"

	// LuaCpathDefault is LUA_CPATH_DEFAULT (luaconf.h _WIN32 arm), raw.
	// The C literals:
	//   LUA_CDIR"?.dll;" LUA_CDIR"..\\lib\\lua\\" LUA_VDIR "\\?.dll;"
	//   LUA_CDIR"loadall.dll;" ".\\?.dll"
	LuaCpathDefault = "!\\?.dll;!\\..\\lib\\lua\\5.4\\?.dll;!\\loadall.dll;.\\?.dll"
)
