package differential

// STD-006 live differential: the package library + chunk-loading surfaces run
// against BOTH the official Lua 5.4.9 binary (refLua, ~/code/lua-ref) and
// golua54's real compiler+VM+harness, over the SAME canonical probe battery
// the integration battery guards (testdata/scripts/package_lib — twin md5 map
// follows the utf8_lib_diff precedent). Coverage: the package surface shape
// (p01), require preload/cache/true-fill/lua_toboolean-false semantics
// (p02/p03/p16/p18), the "module not found" search-message chain (p04/p17),
// circular require's C-call-budget overflow (p05), the load family
// string/reader/chunkname/mode (p09), the reader "must return a string"
// catch (p10d), env binding (p11), the file-based require/loadfile/dofile/
// searchpath with per-probe temp-dir fixtures (p06/p12/p13), loadfile() from
// stdin incl. the shebang line-number correction (p14), and the LUA_PATH
// environment resolution (p15).
//
// Three comparison channels:
//
//  1. TestPackageLibraryDifferential — the 14 probes where the official and
//     golua54 must agree byte-for-byte (exit 0 -> stdout equal, first-
//     differing-line diagnosis; the uncaught-error backstop exists for
//     honesty, not expectation — every probe is pcall-wrapped or scalar-only).
//
//  2. TestPackageLibraryDifferentialCBoundary — the KI-001 / ADR-0010
//     registered divergence channel. The official dlopen/LoadLibrary paths
//     (searcher_C finding a real .so, package.loadlib) report the dlopen
//     failure; golua54 reports the explicit boundary message in the official's
//     checkload shape. This test pins BOTH sides live: the official stdout
//     must still equal its stored golden (reference-build drift detection),
//     and golua54 must report the registered boundary — never a fake success.
//
//  3. TestPackageLibraryDifferentialStdinEnv — the stdin/process-env channel
//     harness probes cannot express: p14 feeds the official a stdin pipe and
//     swaps golua54's os.Stdin for the same content (loadfile() -> "=stdin");
//     p15 sets LUA_PATH="./env/?.lua;;" on both sides (versioned variable
//     resolution + the ";;" default splice).
//
// Probes deliberately NOT run here (each a harness/capture constraint, not a
// golua54 gap — full adjudication in tests/integration/std006_golden_test.go):
// p10_reader/p10a/p10e/p10f (never-nil reader OOMs the official capture),
// p19_binary (prints a function VALUE — address-based, not comparable),
// p20_errfunc (golden internally inconsistent + function value), p21_mainsyn
// (uncaught traceback needs the CLI msghandler — Phase 10, KI-026),
// p23/p24 (empty golden captures; funcnamefromcode is Phase 10).
// (p22_interleave WAS excluded on the drain-then-parse hang — resolved by
// the KI-031 closure, 2026-12-18; STILL excluded because case 2's golden
// carries the official CLI msghandler's traceback appended at the raise
// site (lua.c:135-165), which the golua54 side (harness, no errfunc) does
// not reproduce — a Phase 10 CLI concern, KI-026 family. Its geometries are
// pinned by p36's s5/s6 arms instead.)
//
// p35_fserrno (KI-032 closure, 2026-12-18) pins the loadfile errfile
// renderings for the reachable rare errnos on BOTH sides live: the official
// renders C strerror(errno) (host glibc), golua54 renders the same strings
// through its Errno table (loader.go). The probe is read-only (fixtures
// fl.lua + sub/ from the battery set); the ELOOP/permission arms live in the
// loader unit battery's t.TempDir fixtures.
//
// The file-based probes run with cwd = a fresh temp dir holding the script +
// the fixture set (sub/, fl.lua, fserr.lua, cmod.so), so their relative
// package.path / loadfile targets resolve exactly as the capture did; the
// harness side chdirs into the same dir (tests in a package run sequentially,
// no t.Parallel, so the process-wide cwd is safe). Function values are never
// printed on either side.

import (
	"bytes"
	"crypto/md5"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/huism/golua54/tests/harness"
)

// pkgDiffDir is the canonical battery location (twin of the integration
// battery's pkgLibDir).
var pkgDiffDir = filepath.Join("..", "..", "testdata", "scripts", "package_lib")

// pkgDiffScriptMD5 are the canonical probe-script hashes (the /tmp/std006p
// capture of the official 5.4.9 reference build) — the provenance guard
// against silent drift between this copy and the integration twin.
var pkgDiffScriptMD5 = map[string]string{
	"p01_surface.lua":        "516e0048e1104edbb41016ad96047956",
	"p02_preload.lua":        "c9b5b6fecc8617ebba359dc797ef1ac3",
	"p03_truefalse.lua":      "72caef45cbf5ed4da61d8b5f5cdbfb27",
	"p04_missing.lua":        "091a43ae8f7dd2e9a703c4ce37d23846",
	"p05_circular.lua":       "b20ae1af20732a2756065c5fe5ee1bad",
	"p06_file.lua":           "2b8501efc704e0147ba11f707511b4c3",
	"p07_csearch.lua":        "ad8e17abee1c0b3d53973dd2f601b7fa",
	"p08_loadlib.lua":        "29c467241b0c1867cb4222eedad3e0c5",
	"p09_load.lua":           "077a8eee6340369d9eeaa0f6fdc15d0d",
	"p10d.lua":               "bb60ca371c97db5016be99c74a97fe97",
	"p11_env.lua":            "668dcd49b799c5463d8cb4c2fc9c400f",
	"p12_file.lua":           "eaec65cb6bc8cc071878f3f6b3e3cb56",
	"p13_searchpath.lua":     "a3bae81c33c0c433bc80e513eb516dcf",
	"p14_stdin.lua":          "de66f10554f9cdae99b806665a9a3845",
	"p15_envvar.lua":         "15492948ef5515f7a795da9fecbd4dda",
	"p16_customsearcher.lua": "87aadaf97e21434ebb07c78ada1f6ba2",
	"p17_badname.lua":        "633db8e923e1266bf982c756fe7616d0",
	"p18_loaderdata.lua":     "5135bf5690715bc05f0145795f666037",
	"p19_binary.lua":         "cdefa720fcab39d97becfaf0fe034fa5",
	"p20_errfunc.lua":        "688ab6439130260fc02e9177d8e5ab3f",
	"p23_argname.lua":        "999a0aa0b30fe673e8c347fa9348964b",
	"p24_argname2.lua":       "51e2e7fa4157217466c4a7d9d28a5738",
	"p25_checkload.lua":      "97e229e73092fbd95d6dd7b4dea1dbe3",
	"p26_croot.lua":          "51a1d691331a86280981776391eecceb",
	"p27_crootfound.lua":     "9849f571668fb92158b19b21ef19b793",
	"p28_pathkind.lua":       "72157b150eb6fe1a636fbb9154d65b19",
	"p29_reqbool.lua":        "af4e62c43f1ec827aec10e7d8e4bc37a",
	"p30_separgs.lua":        "605417b7814b3846a1df71c59bebdc3c",
	"p31_reader_raise.lua":   "187ff96c5abc5d89eff71d700014145c",
	"p32_reader_number.lua":  "935f04c2a1f294497101cc848a1184f5",
	"p33_pathnum.lua":        "5bc7cf2bef2973b0d927e6e3086165fb",
	"p34_searchersbad.lua":   "69aca99da45a2e26d6ecf811cebb2668",
	"p35_fserrno.lua":        "0a134ea5771fdbcdf04b3c2d7e7ebdd6", // KI-032 closure capture
	"p36_stream.lua":         "fd2a0e7c809ceaaa95fc61329239406e", // KI-031 closure capture
	"p37_binary_load.lua":    "c0500a3f3d0afb76120274fbb1f7cf01", // BC-004 capture
}

// pkgDiffGoldenMD5 are the stored stdout goldens the C-boundary channel
// re-verifies the official against (pure official stdout, the "exit=N" line
// the capture appended stripped — the testdata golden shape).
var pkgDiffGoldenMD5 = map[string]string{
	"p07_csearch.out": "b76cac397aecc7443a00f780615b0315",
	"p08_loadlib.out": "c2e7744be186db3194210ed3cd7e00c3",
}

// pkgDiffFixtures are copied into every probe's temp dir: the file-based
// probes' relative targets (sub/hello.lua, sub/dir/mod.lua, fl.lua, fserr.lua),
// the 0-byte cmod.so searcher_C needs to find for the boundary channel, and
// the p37 binary-load fixtures (t1/t2/t4/t5/t6luac.bin are md5-verified
// copies of the official t1/t2/t4/t5/t6 luac captures — the corpusMD5 set;
// t7env.bin is the official luac output over "return x" —
// 2f8d0395a567c29f3ba0d5d72c7d5758).
var pkgDiffFixtures = []string{
	"sub/hello.lua",
	"sub/dir/mod.lua",
	"fl.lua",
	"fserr.lua",
	"cmod.so",
	"t1luac.bin",
	"t2luac.bin",
	"t4luac.bin",
	"t5luac.bin",
	"t6luac.bin",
	"t7env.bin",
}

// pkgDiffComparable are the probes where the official and golua54 must agree
// byte-for-byte (the golden battery's matching set, run live here).
var pkgDiffComparable = []string{
	"p01_surface", "p02_preload", "p03_truefalse", "p04_missing",
	"p05_circular", "p06_file", "p09_load", "p10d", "p11_env",
	"p12_file", "p13_searchpath", "p16_customsearcher", "p17_badname",
	"p18_loaderdata",
	// Verification-expansion batch (the byte-exact subset of p23-p34; p23/p27
	// diverge at the KI-001 C-boundary and are not live-comparable).
	"p24_argname2", "p25_checkload", "p26_croot", "p28_pathkind",
	"p29_reqbool", "p30_separgs", "p31_reader_raise", "p32_reader_number",
	"p33_pathnum", "p34_searchersbad",
	"p35_fserrno", // KI-032 closure (2026-12-18): the rare-errno errfile renderings
	// KI-031 closure (2026-12-18): the reader-interleaving geometry — p36
	// (the EOF/empty-chunk/mid-chunk-error/split-token call counts, the
	// chunk-end parse-error stop with a never-nil reader, and the
	// pcall-wrapped raise shape).
	"p36_stream",
	// BC-004 (2026-12-18): the binary-chunk loading battery — loadfile /
	// function-reader / string-path arms over the official .luac captures,
	// the checkmode membership semantics, the lundump error decorations
	// ("=bad" -> "bad", "=(load)" -> "(load)", binary-data default ->
	// "binary string"), and the load() env binding (slot-0 _ENV override).
	"p37_binary_load",
}

// pkgDiffSetup writes the md5-guarded probe script + the fixture set into a
// fresh temp dir and returns the source and the dir.
func pkgDiffSetup(t *testing.T, name string) (src, dir string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(pkgDiffDir, name+".lua"))
	if err != nil {
		t.Fatalf("read battery script %s.lua: %v", name, err)
	}
	if sum := fmt.Sprintf("%x", md5.Sum(raw)); sum != pkgDiffScriptMD5[name+".lua"] {
		t.Fatalf("%s.lua md5 = %s, want %s — this copy diverged from the canonical capture; re-copy from the md5-verified source before continuing",
			name, sum, pkgDiffScriptMD5[name+".lua"])
	}
	dir = t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name+".lua"), raw, 0o644); err != nil {
		t.Fatalf("write official script: %v", err)
	}
	for _, f := range pkgDiffFixtures {
		data, ferr := os.ReadFile(filepath.Join(pkgDiffDir, f))
		if ferr != nil {
			t.Fatalf("read fixture %s: %v", f, ferr)
		}
		dst := filepath.Join(dir, f)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatalf("mkdir fixture dir: %v", err)
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			t.Fatalf("write fixture %s: %v", f, err)
		}
	}
	return string(raw), dir
}

// chdirDiff runs the rest of the test with the working directory set to dir
// (the harness side of the file-based probes resolves their relative targets
// from cwd). Restored on cleanup.
func chdirDiff(t *testing.T, dir string) {
	t.Helper()
	orig, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir %s: %v", dir, err)
	}
	t.Cleanup(func() { _ = os.Chdir(orig) })
}

// runOfficial executes the reference binary over the probe in dir, returning
// stdout/stderr/exit code. stdin ("" = none) and an explicit env (nil =
// inherit) feed the p14/p15 channel.
func runOfficial(t *testing.T, lua, name, dir, stdin string, env []string) (string, string, int) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(lua, name+".lua")
	cmd.Dir = dir
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	if env != nil {
		cmd.Env = env
	}
	runErr := cmd.Run()
	exitCode := 0
	switch e := runErr.(type) {
	case nil:
	case *exec.ExitError:
		exitCode = e.ExitCode()
	default:
		t.Fatalf("official run: %v\n%s", runErr, stderr.String())
	}
	// The official CLI writes through the host CRT's text-mode stdio
	// (CRLF on Windows); fold onto '\n' so the harness-side (LF)
	// comparisons line up — the same caliber the vm_prog/value batteries
	// apply to the official side (hostadapt_test.go).
	return normalizeEOL(stdout.String()), normalizeEOL(stderr.String()), exitCode
}

// luaEnvWithoutLUA returns the process environment with every LUA_* variable
// stripped (LUA_INIT would run at interpreter startup and perturb p15), for
// the caller to append the channel-specific variables to.
func luaEnvWithoutLUA() []string {
	env := []string{}
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "LUA_") {
			env = append(env, e)
		}
	}
	return env
}

func TestPackageLibraryDifferential(t *testing.T) {
	lua := refLua(t)
	// The Windows defaults expand the "!" anchor (LUA_EXEC_DIR) with each
	// interpreter's own executable directory (loadlib.c setprogdir;
	// golua54's platform.ExpandExecDir off the test binary in-process):
	// fold both anchors onto a shared token so the template shapes compare
	// (rewriteExeDir, hostadapt_test.go — the POSIX arm carries fixed
	// /usr/local defaults, no fold happens).
	officialExeDir := filepath.Dir(lua)
	goluaExeDir := selfExeDir(t)
	for _, name := range pkgDiffComparable {
		t.Run(name, func(t *testing.T) {
			src, dir := pkgDiffSetup(t, name)

			stdout, stderr, exitCode := runOfficial(t, lua, name, dir, "", nil)

			// golua54 side: same source through the real compiler+VM+harness,
			// cwd = the probe dir so the relative targets resolve.
			chdirDiff(t, dir)
			var out bytes.Buffer
			gotErr := harness.Run(name+".lua", src, &out)
			if gotErr != nil && !harness.IsLuaError(gotErr) {
				t.Fatalf("harness/compile error: %v", gotErr)
			}

			if exitCode == 0 {
				if gotErr != nil {
					t.Fatalf("golua54 errored, official did not: %v", gotErr)
				}
				got, want := rewriteExeDir(out.String(), goluaExeDir), rewriteExeDir(stdout, officialExeDir)
				if got != want {
					t.Errorf("stdout differs from the official output (%d vs %d bytes)",
						len(got), len(want))
					gl, wl := strings.Split(got, "\n"), strings.Split(want, "\n")
					for i := 0; i < len(gl) && i < len(wl); i++ {
						if gl[i] != wl[i] {
							t.Errorf("first difference at line %d:\n golua54: %q\n official: %q",
								i+1, gl[i], wl[i])
							break
						}
					}
				}
				return
			}
			// Uncaught-error backstop (no battery probe expects it): the
			// decorated first stderr line (the "<binary>: " prefix stripped)
			// vs golua54's boundary error — the utf8_lib_diff shape.
			if gotErr == nil {
				t.Fatalf("official exited %d, golua54 did not error", exitCode)
			}
			wantMsg := firstLine(stderr)
			wantMsg = strings.TrimPrefix(wantMsg, lua+": ")
			if got := harness.LuaError(gotErr).Error(); got != wantMsg {
				t.Errorf("error = %q, want %q", got, wantMsg)
			}
		})
	}
}

func TestPackageLibraryDifferentialCBoundary(t *testing.T) {
	lua := refLua(t)
	// cBoundaryMsg mirrors internal/stdlib/package's KI-001 / ADR-0010
	// boundary message (package.go) — hardcoded here so drift between the
	// library and this expectation fails the test rather than passing
	// silently (the same policy as the integration battery).
	const cBoundaryMsg = "C extension loading is not supported in pure-Go golua54"

	t.Run("p07_csearch", func(t *testing.T) {
		src, dir := pkgDiffSetup(t, "p07_csearch")

		// Official side: live drift detection — the dlopen-era behavior must
		// still reproduce the stored golden (searcher_C finds the 0-byte
		// cmod.so; dlopen fails "file too short"; pcall catches, exit 0).
		stdout, stderr, exitCode := runOfficial(t, lua, "p07_csearch", dir, "", nil)
		wantGolden := readPkgGolden(t, "p07_csearch.out")
		if exitCode != 0 {
			t.Fatalf("official exited %d (stderr: %s), want 0", exitCode, stderr)
		}
		// The goldens are linux captures; the official's dlopen-failure text
		// is host-bound and non-deterministic elsewhere (macOS dyld verbose
		// messages carry the TempDir path), so the live drift check cannot
		// run on those hosts. The golua54-side boundary assertion below —
		// the registered KI-001 contract — still does.
		if runtime.GOOS == "linux" {
			if stdout != wantGolden {
				t.Errorf("official stdout drifted from the stored golden:\n live:    %q\n golden:  %q", stdout, wantGolden)
			}
		} else {
			t.Logf("official-side golden drift check skipped on %s (host-bound dlopen text)", runtime.GOOS)
		}

		// golua54 side: the registered boundary in the official's checkload
		// shape ("error loading module '%s' from file '%s':\n\t%s",
		// loadlib.c:388-390) — never a fake success, never the dlopen text.
		chdirDiff(t, dir)
		var out bytes.Buffer
		if err := harness.Run("p07_csearch.lua", src, &out); err != nil {
			t.Fatalf("harness error: %v", err)
		}
		want := "false\nerror loading module 'cmod' from file './cmod.so':\n\t" + cBoundaryMsg + "\n"
		if got := out.String(); got != want {
			t.Errorf("golua54 boundary output = %q, want %q", got, want)
		}
	})

	t.Run("p08_loadlib", func(t *testing.T) {
		src, dir := pkgDiffSetup(t, "p08_loadlib")

		stdout, stderr, exitCode := runOfficial(t, lua, "p08_loadlib", dir, "", nil)
		wantGolden := readPkgGolden(t, "p08_loadlib.out")
		if exitCode != 0 {
			t.Fatalf("official exited %d (stderr: %s), want 0", exitCode, stderr)
		}
		// Host-bound dlopen text — the linux-golden drift check runs on
		// linux only (see p07_csearch above).
		if runtime.GOOS == "linux" {
			if stdout != wantGolden {
				t.Errorf("official stdout drifted from the stored golden:\n live:    %q\n golden:  %q", stdout, wantGolden)
			}
		} else {
			t.Logf("official-side golden drift check skipped on %s (host-bound dlopen text)", runtime.GOOS)
		}

		// golua54: package.loadlib returns (nil, <boundary>, "absent") — the
		// official no-DL fallback caliber (loadlib.c:225 LIB_FAIL "absent";
		// ll_loadlib shape 402-410) with the KI-001 message in place of
		// DLMSG. The official dlopen build returns "open" (loadlib.c:55 — the
		// p08 golden capture above); the token divergence is the registered
		// KI-001 C-boundary channel, and "absent" is the canonical
		// loadlib-unavailable signal per the official suite probe
		// (attrib.lua:269-272).
		chdirDiff(t, dir)
		var out bytes.Buffer
		if err := harness.Run("p08_loadlib.lua", src, &out); err != nil {
			t.Fatalf("harness error: %v", err)
		}
		want := "nil\t" + cBoundaryMsg + "\tabsent\n"
		if got := out.String(); got != want {
			t.Errorf("golua54 boundary output = %q, want %q", got, want)
		}
	})
}

// readPkgGolden returns the md5-guarded stored golden.
func readPkgGolden(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(pkgDiffDir, name))
	if err != nil {
		t.Fatalf("read golden %s: %v", name, err)
	}
	if sum := fmt.Sprintf("%x", md5.Sum(data)); sum != pkgDiffGoldenMD5[name] {
		t.Fatalf("%s md5 = %s, want %s — the repo golden diverged from the canonical capture", name, sum, pkgDiffGoldenMD5[name])
	}
	return string(data)
}

func TestPackageLibraryDifferentialStdinEnv(t *testing.T) {
	lua := refLua(t)

	t.Run("p14_stdin", func(t *testing.T) {
		src, dir := pkgDiffSetup(t, "p14_stdin")
		// The official reads the chunk text from the stdin pipe (loadfile()
		// with no filename, lauxlib.c:803-806); golua54 swaps os.Stdin for the
		// same content (loader.LoadStdin reads it at call time).
		const chunk = "return 9\n"
		stdout, stderr, exitCode := runOfficial(t, lua, "p14_stdin", dir, chunk, nil)
		if exitCode != 0 {
			t.Fatalf("official exited %d (stderr: %s), want 0", exitCode, stderr)
		}
		withStdinDiff(t, chunk)
		var out bytes.Buffer
		if err := harness.Run("p14_stdin.lua", src, &out); err != nil {
			t.Fatalf("harness error: %v", err)
		}
		if got := out.String(); got != stdout {
			t.Errorf("golua54 stdout = %q, official = %q", got, stdout)
		}
	})

	t.Run("p15_envvar", func(t *testing.T) {
		src, dir := pkgDiffSetup(t, "p15_envvar")
		// setpath (loadlib.c:288-318): the ";;" marker splices the default
		// path in at that point; both sides resolve LUA_PATH at library-open
		// time. The official env is explicit (LUA_* stripped, LUA_INIT cannot
		// perturb); golua54's setPath reads the process env via t.Setenv.
		env := append(luaEnvWithoutLUA(), "LUA_PATH=./env/?.lua;;")
		stdout, stderr, exitCode := runOfficial(t, lua, "p15_envvar", dir, "", env)
		if exitCode != 0 {
			t.Fatalf("official exited %d (stderr: %s), want 0", exitCode, stderr)
		}
		t.Setenv("LUA_PATH", "./env/?.lua;;")
		var out bytes.Buffer
		if err := harness.Run("p15_envvar.lua", src, &out); err != nil {
			t.Fatalf("harness error: %v", err)
		}
		got := rewriteExeDir(out.String(), selfExeDir(t))
		want := rewriteExeDir(stdout, filepath.Dir(lua))
		if got != want {
			t.Errorf("golua54 package.path = %q, official = %q", got, want)
		}
	})
}

// withStdinDiff swaps the process stdin for a pipe carrying content,
// restoring it on cleanup (the differential twin of the integration battery's
// withStdin — loader.LoadStdin reads os.Stdin at call time).
func withStdinDiff(t *testing.T, content string) {
	t.Helper()
	orig := os.Stdin
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	if _, werr := w.WriteString(content); werr != nil {
		t.Fatalf("write stdin content: %v", werr)
	}
	if cerr := w.Close(); cerr != nil {
		t.Fatalf("close stdin writer: %v", cerr)
	}
	os.Stdin = r
	t.Cleanup(func() {
		os.Stdin = orig
		_ = r.Close()
	})
}
