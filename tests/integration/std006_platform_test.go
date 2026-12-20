package integration

// Windows-branch fidelity pins for the package library's path constants and
// setprogdir expansion (KI-054; the 2026-12-20 Windows observation round).
//
// Every expected value below is derived verbatim from the authoritative
// fixed-version source — luaconf.h v5.4.9 (#if defined(_WIN32) arms) and
// loadlib.c (setprogdir / setpath / searchpath) — per the reference
// hierarchy (official manual > fixed-version official source > official test
// suite). The Windows branch gained its empirical capture on 2026-12-21
// (the MSVC-built official reference, scripts/build-reference-msvc.ps1):
// the differential batteries render the expanded defaults through the
// package p01 / CLI l-missing comparisons, and the first-draft
// transcription's seven dropped backslashes were caught there. The
// POSIX-branch pins stay in the md5-guarded golden battery (official Linux
// reference captures); the POSIX arms here guard the same values for branch
// symmetry.

import (
	"bytes"
	"os"
	stdruntime "runtime"
	"strings"
	"testing"

	"github.com/huism/golua54/tests/harness"
)

// The official raw templates (luaconf.h v5.4.9) — hardcoded here rather
// than imported from the library, so a drift between the implementation
// constants and the official source fails the test instead of passing
// silently (the golden discipline: expectations come from the official,
// never from golua54's own constants).
const (
	// LUA_PATH_DEFAULT — the _WIN32 arm (LUA_LDIR "!\\lua\\", LUA_CDIR
	// "!\\", LUA_SHRDIR "!\\..\\share\\lua\\5.4\\", LUA_VDIR "5.4") and
	// the #else arm (LUA_ROOT "/usr/local/"). Every directory macro ends
	// with a backslash, so each "?"-entry inherits its separator
	// (empirically confirmed against the MSVC-built official, 2026-12-21).
	winPathDefault = `!\lua\?.lua;!\lua\?\init.lua;!\?.lua;!\?\init.lua;` +
		`!\..\share\lua\5.4\?.lua;!\..\share\lua\5.4\?\init.lua;` +
		`.\?.lua;.\?\init.lua`
	posixPathDefault = "/usr/local/share/lua/5.4/?.lua;/usr/local/share/lua/5.4/?/init.lua;" +
		"/usr/local/lib/lua/5.4/?.lua;/usr/local/lib/lua/5.4/?/init.lua;" +
		"./?.lua;./?/init.lua"

	// LUA_CPATH_DEFAULT — both arms.
	winCpathDefault   = `!\?.dll;!\..\lib\lua\5.4\?.dll;!\loadall.dll;.\?.dll`
	posixCpathDefault = "/usr/local/lib/lua/5.4/?.so;/usr/local/lib/lua/5.4/loadall.so;./?.so"
)

// exeDir returns the running test binary's directory — the value the
// official setprogdir derives from GetModuleFileNameA (truncated at the
// last backslash). Callers are Windows-only.
func exeDir(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("executable path: %v", err)
	}
	i := strings.LastIndex(exe, `\`)
	if i < 0 {
		t.Fatalf("executable path %q has no directory separator", exe)
	}
	return exe[:i]
}

// TestPackagePathPlatformDefaults pins package.path / package.cpath against
// the official per-branch defaults: the POSIX branch verbatim (setprogdir
// is the no-op stub there), the Windows branch with the "!" markers
// expanded by the executable directory (loadlib.c setprogdir, called from
// setpath before lua_setfield).
func TestPackagePathPlatformDefaults(t *testing.T) {
	var out bytes.Buffer
	if err := harness.Run("platform-path-defaults",
		`print(package.path); print(package.cpath)`, &out); err != nil {
		t.Fatalf("harness: %v", err)
	}
	lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("want 2 lines (path, cpath), got %d: %q", len(lines), out.String())
	}
	var wantPath, wantCpath string
	if stdruntime.GOOS == "windows" {
		dir := exeDir(t)
		wantPath = strings.ReplaceAll(winPathDefault, "!", dir)
		wantCpath = strings.ReplaceAll(winCpathDefault, "!", dir)
	} else {
		wantPath = posixPathDefault
		wantCpath = posixCpathDefault
	}
	if lines[0] != wantPath {
		t.Errorf("package.path =\n%q\nwant\n%q", lines[0], wantPath)
	}
	if lines[1] != wantCpath {
		t.Errorf("package.cpath =\n%q\nwant\n%q", lines[1], wantCpath)
	}
}

// TestSetprogdirEnvExpansion pins that the official expands LUA_EXEC_DIR in
// environment-supplied path values too (setprogdir runs on the resolved
// value inside setpath, before lua_setfield — loadlib.c). POSIX: the no-op
// stub leaves "!" literal. Windows: expanded with the executable directory.
func TestSetprogdirEnvExpansion(t *testing.T) {
	t.Setenv("LUA_PATH", "A!B")
	var out bytes.Buffer
	if err := harness.Run("platform-setprogdir-env", `print(package.path)`, &out); err != nil {
		t.Fatalf("harness: %v", err)
	}
	got := strings.TrimRight(out.String(), "\n")
	var want string
	if stdruntime.GOOS == "windows" {
		want = "A" + exeDir(t) + "B"
	} else {
		want = "A!B"
	}
	if got != want {
		t.Errorf("package.path = %q, want %q", got, want)
	}
}

// TestSearchpathDefaultDirsep pins package.searchpath's default directory
// separator: ll_searchpath's fourth argument defaults to LUA_DIRSEP
// (loadlib.c: luaL_optstring(L, 4, LUA_DIRSEP)), and searchpath replaces the
// module name's separator character with it. A miss renders the substituted
// template in the "no file" message (pusherrornotfound, loadlib.c).
func TestSearchpathDefaultDirsep(t *testing.T) {
	var out bytes.Buffer
	if err := harness.Run("platform-searchpath-dirsep",
		`print(package.searchpath("a.b", "./?.lua"))`, &out); err != nil {
		t.Fatalf("harness: %v", err)
	}
	got := strings.TrimRight(out.String(), "\n")
	var want string
	if stdruntime.GOOS == "windows" {
		// LUA_LSUBSEP = LUA_DIRSEP = "\" on _WIN32: "a.b" -> "a\b"; the
		// probe-supplied template keeps its "./" prefix — the mixed form
		// is exactly what the official Windows build renders.
		want = "nil\tno file './a\\b.lua'"
	} else {
		want = "nil\tno file './a/b.lua'"
	}
	if got != want {
		t.Errorf("searchpath = %q, want %q", got, want)
	}
}

// TestSearcherLuaDirSepSubstitution pins the Lua searcher's module-name
// substitution (findfile -> searchpath with LUA_LSUBSEP = LUA_DIRSEP,
// loadlib.c): a dotted module name resolves through the substituted form,
// and require's loaderdata second result carries that candidate. This is
// the p06_file Windows equivalent — the golden battery's p06 skips on
// Windows (POSIX capture), the branch is pinned here from the official
// source.
func TestSearcherLuaDirSepSubstitution(t *testing.T) {
	chdirPkgLib(t) // the fixture dir holds sub/dir/mod.lua
	var out bytes.Buffer
	if err := harness.Run("platform-searcher-dirsep",
		`package.path = "./sub/?.lua;" print(require("dir.mod"))`, &out); err != nil {
		t.Fatalf("harness: %v", err)
	}
	got := strings.TrimRight(out.String(), "\n")
	var want string
	if stdruntime.GOOS == "windows" {
		want = "dir-mod\t./sub/dir\\mod.lua"
	} else {
		want = "dir-mod\t./sub/dir/mod.lua"
	}
	if got != want {
		t.Errorf("require loaderdata = %q, want %q", got, want)
	}
}
