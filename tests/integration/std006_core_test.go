package integration

// STD-006 end-to-end coverage for the chunk-loading + package surfaces
// (commit A core). Each program runs through the REAL compiler + VM via
// harness.Run; the expectations trace to the official 5.4.9 probe goldens
// captured before implementation (/tmp/std006p/goldens) and the cited
// official sources:
//
//   - load (string + reader): luaB_load (lbaselib.c:386-408); the reader case
//     uses a nil-terminating reader (the official main chunk needs EOF too —
//     a never-nil reader hangs both; the registered drain-then-parse deviation
//     only diverges on parse-error interleaving, internal/loader doc).
//   - loadfile / dofile: luaB_loadfile (lbaselib.c:410-419) / luaB_dofile
//     (lbaselib.c:421-430) against a real file.
//   - require true-semantics + loaderdata: a nil-returning loader yields
//     (true, ":preload:") — searcher_preload (loadlib.c) pushes the literal
//     ":preload:"; golden p03 confirms the two-value return shape.
//   - require caching: the loader runs once (package.loaded, ll_require
//     loadlib.c:648-675).
//   - package.loadlib C boundary: the KI-001 / ADR-0010 registered message
//     (never a fake success).
//   - package.config: loadlib.c:743-745 (LUA_DIRSEP\nLUA_PATH_SEP\n...).
//   - require missing module: "module '%s' not found:%s" (findloader
//     loadlib.c:610-616).
//   - require circular: no cycle detection in the official — the C-call budget
//     (LUAI_MAXCCALLS=200) overflows to "C stack overflow" (lstate.c:172,
//     ldo.c:656-658); golden p05_circular confirms.
//   - package.searchpath: ll_searchpath (loadlib.c:499-520) found path.
//
// The full golden-driven battery (p01-p24 probes, stricter goldens) lands in
// commit B; this is the commit-A end-to-end sanity layer.

import (
	"bytes"
	"os"
	"path/filepath"
	stdruntime "runtime"
	"strings"
	"testing"

	"github.com/huism/golua54/tests/harness"
)

func std006Run(t *testing.T, src string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := harness.Run("smoke", src, &out)
	return out.String(), err
}

func TestStd006Smoke(t *testing.T) {
	dir := t.TempDir()
	// mod is embedded into Lua source strings (the loadfile/dofile cases
	// below): slash form — a Windows backslash path breaks the Lua
	// literal (invalid escape `\U`). Go's Windows APIs accept "/" too.
	mod := filepath.ToSlash(filepath.Join(dir, "mod.lua"))
	if err := os.WriteFile(mod, []byte("return 40+2\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// package.config: the official builds it from LUA_DIRSEP + the marker
	// constants (loadlib.c:743-745); LUA_DIRSEP is "\" on the _WIN32 branch
	// and "/" otherwise (luaconf.h v5.4.9). Both arms are pinned from the
	// official source — the Windows arm has no official binary capture
	// (lua.org ships source only; KI-054).
	configWant := "/\n;\n?\n!\n-\n\n"
	if stdruntime.GOOS == "windows" {
		configWant = "\\\n;\n?\n!\n-\n\n"
	}

	cases := []struct {
		name string
		src  string
		want string
	}{
		{"load-string", `print(load("return 1+1")())`, "2\n"},
		// A well-behaved reader terminates with nil (the official main chunk
		// needs EOF too — a never-nil reader hangs both, the registered
		// drain-then-parse deviation only diverges on parse-error interleaving).
		{"load-reader", `local i=0; print(load(function() i=i+1; if i<=1 then return "return 7" end end)())`, "7\n"},
		{"loadfile", `print(loadfile("` + mod + `")())`, "42\n"},
		{"dofile", `print(dofile("` + mod + `"))`, "42\n"},
		{"require-preload", `package.preload["m"] = function() return {v=42} end; local m = require("m"); print(m.v)`, "42\n"},
		// require returns TWO values (module result, loader data); print expands
		// both. A nil-returning loader -> true + the preload searcher's
		// ":preload:" loaderdata (loadlib.c searcher_preload).
		{"require-true", `package.preload["t"] = function() end; print(require("t"))`, "true\t:preload:\n"},
		{"require-cache", `local n=0; package.preload["c"]=function() n=n+1; return n end; require("c"); require("c"); print(require("c"), n)`, "1\t1\n"},
		// loadlib boundary caliber (CONF-001, 2026-12-19): golua54 mirrors the
		// official NO-DL fallback branch (loadlib.c:218-232 — LIB_FAIL "absent",
		// lsys_load stub pushes DLMSG; ll_loadlib shape 402-410) with the KI-001
		// message in place of DLMSG. The official dlopen build returns "open"
		// (loadlib.c:55) — the token divergence is the registered KI-001
		// C-boundary channel; the official suite's own loadlib probe
		// (attrib.lua:269-272) defines "absent" as the canonical
		// loadlib-unavailable signal, which golua54 (a no-DL implementation by
		// construction) must honor to run the suite's skip path.
		{"loadlib-boundary", `local a,b,c = package.loadlib("x","y"); print(a,b,c)`, "nil\tC extension loading is not supported in pure-Go golua54\tabsent\n"},
		{"config", `print(package.config)`, configWant},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := std006Run(t, c.src)
			if err != nil {
				t.Fatalf("run: %v (out=%q)", err, got)
			}
			if got != c.want {
				t.Errorf("output = %q, want %q", got, c.want)
			}
		})
	}

	// require of a missing module: pcall catches false + "not found" message.
	t.Run("require-missing", func(t *testing.T) {
		got, err := std006Run(t, `print(pcall(require, "nosuchmod_xyz"))`)
		if err != nil {
			t.Fatalf("run: %v (out=%q)", err, got)
		}
		if !strings.HasPrefix(got, "false\tmodule 'nosuchmod_xyz' not found:") {
			t.Errorf("output = %q, want false + not-found message", got)
		}
	})

	// Numeric searcher result (review C1, 2026-12-20): official findloader
	// accepts a number via lua_isstring (cvt2str, lapi.c:316-319) and appends
	// the converted value as a message line (loadlib.c:636-638). A boolean
	// result adds no line (prefix-drop arm, loadlib.c:640-642). Probe:
	// /tmp/lua-review/numsearcher.lua — official carries a trailing "\t42".
	t.Run("require-numeric-searcher", func(t *testing.T) {
		got, err := std006Run(t, `package.searchers[#package.searchers+1] = function() return 42 end
print(pcall(require, "nosuchmod_num"))`)
		if err != nil {
			t.Fatalf("run: %v (out=%q)", err, got)
		}
		if !strings.Contains(got, "\n\t42\n") {
			t.Errorf("output = %q, want the numeric searcher result appended as a message line", got)
		}
		got2, err2 := std006Run(t, `package.searchers[#package.searchers+1] = function() return true end
print(pcall(require, "nosuchmod_bool"))`)
		if err2 != nil {
			t.Fatalf("run: %v (out=%q)", err2, got2)
		}
		if strings.Contains(got2, "\ttrue") {
			t.Errorf("output = %q, want no line for a boolean searcher result", got2)
		}
	})

	// circular require: the official overflows the C-call budget ("C stack
	// overflow"); golua54 mirrors that (no cycle detection — same as official).
	t.Run("require-circular", func(t *testing.T) {
		got, err := std006Run(t,
			`package.preload["ca"]=function() return require("cb") end;`+
				`package.preload["cb"]=function() return require("ca") end;`+
				`print(pcall(require, "ca"))`)
		if err != nil {
			t.Fatalf("run: %v (out=%q)", err, got)
		}
		if !strings.Contains(got, "C stack overflow") {
			t.Errorf("output = %q, want a C stack overflow", got)
		}
	})

	// searchpath found / not found.
	t.Run("searchpath", func(t *testing.T) {
		got, err := std006Run(t,
			`package.path = "`+filepath.ToSlash(dir)+`/?.lua;" .. package.path; print(package.searchpath("mod", package.path))`)
		if err != nil {
			t.Fatalf("run: %v (out=%q)", err, got)
		}
		if !strings.Contains(got, "mod.lua") {
			t.Errorf("searchpath output = %q, want the found path", got)
		}
	})
}
