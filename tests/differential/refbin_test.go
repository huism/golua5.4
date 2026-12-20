package differential

// Official-reference binary resolution, shared by the differential
// batteries. The reference tree lives outside the repository
// (~/code/lua-ref, scripts/setup-reference.sh); the binaries are the
// fixed-version official 5.4.9 build for the host.
//
// Windows: lua.org distributes no official Windows binary, but the
// fixed-version source builds natively with the MSVC toolchain (the
// official Windows compiler — luaconf.h v5.4.9 auto-enables
// LUA_USE_WINDOWS for _WIN32): scripts/build-reference-msvc.ps1, invoked
// by setup-reference.sh on Windows hosts, produces lua.exe/luac.exe in
// the same src directory. The resolver appends the platform suffix to
// the DEFAULT-path form there; an explicit GOLUA54_REF_* value is used
// verbatim (the operator owns an explicit path).
//
// Per-tool Windows enablement is a fidelity decision, not a resolution
// one: luac listings are platform-neutral (bytecode structure + C
// printf numeric rendering — identical calibers on both CRTs), so the
// luac differential runs two-sided on Windows. The lua-interpreter
// batteries stay POSIX-only until the Windows text-conversion mirror
// lands (the official Windows stdout converts LF→CRLF at the CRT layer
// — a raw stdout comparison would diverge on line endings alone;
// registered boundary: KI-057). Callers gate accordingly.

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// refBin resolves the official reference binary for tool ("lua" or
// "luac"): the GOLUA54_REF_<TOOL> environment value verbatim when set,
// else the default checkout path under ~/code/lua-ref with the
// platform's executable suffix appended.
func refBin(tool string) string {
	if path := os.Getenv("GOLUA54_REF_" + strings.ToUpper(tool)); path != "" {
		return path
	}
	home, _ := os.UserHomeDir()
	name := tool
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(home, "code", "lua-ref",
		"lua-5.4.9-src", "lua-5.4.9", "src", name)
}
