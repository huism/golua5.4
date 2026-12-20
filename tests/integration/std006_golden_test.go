package integration

// STD-006 — the package library + chunk-loading surfaces end-to-end through
// the REAL compiler + VM + harness. The probes (testdata/scripts/package_lib/
// p01..p20) are the official Lua 5.4.9 captures taken BEFORE the
// implementation ran (/tmp/std006p, golden discipline CLAUDE.md §6); the repo
// copies are md5-guarded below so any drift between the testdata and the
// canonical capture fails loudly rather than passing silently.
//
// The battery has three layers:
//
//  1. TestStd006GoldenProbes — the probes where golua54 matches the official
//     capture EXACTLY: the package surface (p01), require preload/cache/
//     true-fill/lua_toboolean-false semantics (p02/p03/p16/p18), the
//     "module not found" search-message chain (p04/p17), circular require's
//     C-call-budget overflow (p05), the load family string/reader/chunkname/
//     mode (p09), the reader "must return a string" catch (p10d), env binding
//     (p11), and the file-based require/loadfile/dofile/searchpath (p06/
//     p12/p13, run with cwd = the fixture dir so their relative package.path
//     resolves exactly as the capture did).
//
//  2. TestStd006CBoundary — the KI-001 / ADR-0010 registered boundary. The
//     official dlopen/LoadLibrary paths (searcher_C finding a real .so,
//     package.loadlib) report golua54's explicit boundary message in the
//     official's checkload shape — never a fake success. These assert
//     golua54's registered behavior, NOT the official golden (the official
//     golden for p07/p08 stays in testdata for the commit-C differential).
//
//  3. TestStd006BinaryBoundary — the BC-001 registered boundary: a chunk with
//     the binary signature (0x1b) hits golua54's explicit "no undumper" error
//     instead of the official's luaU_undump. Tested at the loader level
//     (p19's harness form prints a function VALUE — a nondeterministic
//     address the harness print refuses — so it is not a harness probe).
//
// Probes deliberately NOT in this battery (registered limitations, each a
// harness/capture constraint rather than a golua54 gap):
//
//   - p10_reader/p10a/p10e/p10f: a reader that never returns nil drives
//     unbounded growth — the official capture p10_reader exited 137 (OOM
//     kill); the caught reader-error shape is pinned by p10d instead.
//   - p14_stdin (loadfile() from stdin) and p15_envvar (LUA_PATH splice):
//     stdin/process-env control is not available through harness.Run's probe
//     scripts; both are pinned end-to-end by TestStd006StdinLoadfile /
//     TestStd006EnvPath (std006_io_test.go) instead.
//   - p21_mainsyn: an UNCAUGHT main-chunk syntax error — the official's
//     "file:line: " decoration + traceback come from the CLI msghandler
//     (lua.c:135, Phase 10; KI-026); the harness has no msghandler.
//   - p22_interleave (WAS excluded on the drain-then-parse hang — resolved
//     by the KI-031 closure, 2026-12-18; STILL excluded because case 2's
//     golden carries the official CLI msghandler's traceback appended at the
//     raise site (lua.c:135-165, the errfunc mechanism), which the harness
//     does not reproduce — a Phase 10 CLI concern, KI-026 family). Its
//     case-1 geometry (chunk-end parse error with a never-nil reader) and
//     its case-2 raise shape under pcall are pinned by p36's s5/s6 arms.
//   - p20_errfunc: case 1 (a load parse error inside xpcall) matches, but
//     case 2's golden is internally inconsistent with p10d's caught-reader
//     shape and the harness print refuses the function value it surfaces; the
//     load-error-decoration behavior is covered by p09.

import (
	"bytes"
	"crypto/md5"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/loader"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/tests/harness"
)

// pkgLibDir is the canonical battery location (the testdata/scripts/<lib>_lib
// convention shared with the STD-003/004/005 batteries). Resolved to an
// absolute path at init (tests run from the package directory) because the
// probes chdir into the fixture dir for their relative-path require/loadfile
// targets — a relative pkgLibDir would no longer resolve after that chdir.
var pkgLibDir = func() string {
	d, err := filepath.Abs(filepath.Join("..", "..", "testdata", "scripts", "package_lib"))
	if err != nil {
		panic("pkgLibDir: " + err.Error()) // the test binary always runs from the package dir
	}
	return d
}()

// pkgScriptMD5 are the canonical probe-script hashes (the /tmp/std006p
// capture of the official 5.4.9 reference build). Drift fails the test.
var pkgScriptMD5 = map[string]string{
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

// pkgGoldenMD5 are the canonical golden-output hashes (the capture's stdout
// with the "exit=N" line the capture harness appended stripped — pure
// official stdout, the STD-005 golden shape).
var pkgGoldenMD5 = map[string]string{
	"p01_surface.out":        "67f0442385c75645fa46b708c260177c",
	"p02_preload.out":        "0b24c5a485075a366012ae5479c14a4b",
	"p03_truefalse.out":      "5810ff79057dfa80ac9068211c8a4213",
	"p04_missing.out":        "d055c697a063bb06bd34c8755c370590",
	"p05_circular.out":       "3ce17b507729a7e56f21363003015dd1",
	"p06_file.out":           "60d1b17385fa67d227a75ffcf953b7b4",
	"p07_csearch.out":        "b76cac397aecc7443a00f780615b0315",
	"p08_loadlib.out":        "c2e7744be186db3194210ed3cd7e00c3",
	"p09_load.out":           "83797dc68844c127e3faaf62f48f55e1",
	"p10d.out":               "9e4d2ec8c8c4f8a57e3e7d578ef9ed77",
	"p11_env.out":            "734d036cd08a0452a1fd4c3b725f6403",
	"p12_file.out":           "7758cde08010bbd371f61d1060b3bf63",
	"p13_searchpath.out":     "b49e3de1fd1f0b7d55c2c8d76fe9ae74",
	"p16_customsearcher.out": "e658a3d2845e42e37510aaa3e311c093",
	"p17_badname.out":        "4dc8a70b13c1e00492af07ea047d8e42",
	"p18_loaderdata.out":     "272c41b3dcd4aa42ac596643c15a5f7f",
	"p19_binary.out":         "f0e10c89fa848221f05da22212088dd8",
	"p20_errfunc.out":        "9981e4cee88cd6f3fd54d0db00c7fd77",
	"p24_argname2.out":       "6a000329fd7aca8615d691d4f82b32a4",
	"p25_checkload.out":      "3ef911b01886c42f9f513519e632e14e",
	"p26_croot.out":          "27a364bf0afda91676453049e3f44e1c",
	"p28_pathkind.out":       "4bd06b2732f325aa44479a0175c0fdb1",
	"p29_reqbool.out":        "a048116ad90b8666181828adb87dce47",
	"p30_separgs.out":        "f73f8855a438d6b8796a7f3a331b2011",
	"p31_reader_raise.out":   "9a21643625a5c7fe81d4bbd892368f32",
	"p32_reader_number.out":  "a06e5fc840605b657f02afe5f36e07d6",
	"p33_pathnum.out":        "d310b1165f0fc4ce7a0cb8ee4bda5e15",
	"p34_searchersbad.out":   "714e190b518187ed6026d1d8f833f31a",
	"p35_fserrno.out":        "039720e30d88599209fc165c760a66ed", // KI-032 closure capture
	"p36_stream.out":         "af774238ac0c5cfe5b8a339dac1b5ee2", // KI-031 closure capture
	"p37_binary_load.out":    "362507aa87dc0c1e9c56640ffcdc01f5", // BC-004 capture
}

// wantPkgHash asserts data's md5 matches want (the provenance-guard shape of
// std005_utf8_test.go's wantUTF8Hash).
func wantPkgHash(t *testing.T, what, name string, data []byte, want string) {
	t.Helper()
	if sum := fmt.Sprintf("%x", md5.Sum(data)); sum != want {
		t.Fatalf("%s %s md5 = %s, want %s — the repo copy diverged from the canonical capture; re-copy from the md5-verified source before continuing",
			what, name, sum, want)
	}
}

// chdirPkgLib runs fn with the working directory set to the fixture dir (the
// file-based probes use relative package.path / loadfile targets that must
// resolve exactly as the official capture did). Restored on cleanup; the
// battery tests are sequential (no t.Parallel), so the process-wide cwd is
// safe.
func chdirPkgLib(t *testing.T) {
	t.Helper()
	orig, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	abs, err := filepath.Abs(pkgLibDir)
	if err != nil {
		t.Fatalf("abs pkgLibDir: %v", err)
	}
	if err := os.Chdir(abs); err != nil {
		t.Fatalf("chdir %s: %v", abs, err)
	}
	t.Cleanup(func() { _ = os.Chdir(orig) })
}

// readProbe returns the md5-guarded probe source and golden.
func readProbe(t *testing.T, name string) (src, golden string) {
	t.Helper()
	script := name + ".lua"
	raw, err := os.ReadFile(filepath.Join(pkgLibDir, script))
	if err != nil {
		t.Fatalf("read script %s: %v", script, err)
	}
	wantPkgHash(t, "script", script, raw, pkgScriptMD5[script])
	goldenName := name + ".out"
	gold, err := os.ReadFile(filepath.Join(pkgLibDir, goldenName))
	if err != nil {
		t.Fatalf("read golden %s: %v", goldenName, err)
	}
	wantPkgHash(t, "golden", goldenName, gold, pkgGoldenMD5[goldenName])
	return string(raw), string(gold)
}

// diffLines reports the first differing line (never dumps whole batteries).
func diffLines(t *testing.T, got, want string) {
	t.Helper()
	gl, wl := strings.Split(got, "\n"), strings.Split(want, "\n")
	t.Errorf("stdout differs from the official golden (%d vs %d bytes)", len(got), len(want))
	for i := 0; i < len(gl) && i < len(wl); i++ {
		if gl[i] != wl[i] {
			t.Errorf("first difference at line %d:\n golua54: %q\n official: %q", i+1, gl[i], wl[i])
			break
		}
	}
}

// goldenProbes are the probes where golua54 reproduces the official capture
// byte-for-byte.
var goldenProbes = []string{
	"p01_surface", "p02_preload", "p03_truefalse", "p04_missing",
	"p05_circular", "p06_file", "p09_load", "p10d", "p11_env",
	"p12_file", "p13_searchpath", "p16_customsearcher", "p17_badname",
	"p18_loaderdata",
	// Verification-expansion batch (p23-p34): the funcName-derivation arms
	// (p24), the require checkload error shape (p25), the Croot root-miss
	// search chain (p26), the package.path/cpath/searchers kind guards (p28/
	// p34), require's string check (p29), searchpath's separator replacement +
	// number coercion (p30), the reader-raise stack balance (p31), the reader
	// number coercion (p32), package.path number coercion (p33). p23/p27 are
	// NOT here: they diverge at the registered KI-001 C-boundary and live in
	// TestStd006CBoundary below.
	"p24_argname2", "p25_checkload", "p26_croot", "p28_pathkind",
	"p29_reqbool", "p30_separgs", "p31_reader_raise", "p32_reader_number",
	"p33_pathnum", "p34_searchersbad",
	// KI-032 closure (2026-12-18): the loadfile errfile renderings for the
	// reachable rare errnos (ENAMETOOLONG/ENOTDIR/EISDIR/ENOENT — read-only
	// arms; ELOOP/permission live in the loader unit battery's t.TempDir
	// fixtures).
	"p35_fserrno",
	// KI-031 closure (2026-12-18): the reader-interleaving geometry — p36
	// (the EOF/empty-chunk/mid-chunk-error/split-token call counts, the
	// chunk-end parse-error stop with a never-nil reader, and the
	// pcall-wrapped raise shape).
	"p36_stream",
	// BC-004 (2026-12-18): the binary-chunk loading battery — loadfile /
	// function-reader / string-path arms over the official .luac captures
	// (t1luac.bin/t4luac.bin/t7env.bin fixtures), the checkmode strchr
	// membership semantics ('t'/'b'/'tb'), the lundump error decorations
	// ("=bad" -> "bad", "=(load)" -> "(load)", binary-data default chunkname
	// -> "binary string"), and the load() env binding (slot-0 _ENV override:
	// the official-compiled "return x" reads env.x).
	"p37_binary_load",
}

func TestStd006GoldenProbes(t *testing.T) {
	chdirPkgLib(t) // the file-based probes (p06/p12/p13) need the fixture dir
	for _, name := range goldenProbes {
		t.Run(name, func(t *testing.T) {
			switch name {
			case "p35_fserrno":
				// Windows divergences (interop ground truth 2026-12-20;
				// KI-053): the ENAMETOOLONG arm surfaces win32 123 (not
				// ENAMETOOLONG), the file-component arm 3, and the
				// directory arm fails at OPEN with win32 1 — the MSVC CRT
				// caliber has no verifiable official capture. The ENOENT
				// arm coincides with win32 2, but the golden is one file
				// per probe, so the probe skips as a whole.
				windowsErrnoSkip(t)
			case "p01_surface", "p04_missing", "p06_file",
				"p17_badname", "p26_croot", "p33_pathnum":
				// Windows branch (KI-054): the goldens are official POSIX
				// captures embedding the default search-path templates or
				// the dirSep-substituted candidate form; the official
				// Windows branch renders those differently (LUA_DIRSEP
				// "\", "!" expanded with the executable directory) with
				// no official binary to capture against. The branch is
				// pinned by std006_platform_test.go instead.
				windowsHostPathSkip(t)
			}
			src, golden := readProbe(t, name)
			var out bytes.Buffer
			if err := harness.Run(name+".lua", src, &out); err != nil {
				t.Fatalf("harness error: %v", err)
			}
			if got := out.String(); got != golden {
				diffLines(t, got, golden)
			}
		})
	}
}

// cBoundaryMsg is the KI-001 / ADR-0010 registered boundary message (mirrored
// from internal/stdlib/package so a drift between the library and this
// expectation fails the test rather than passing silently).
const cBoundaryMsg = "C extension loading is not supported in pure-Go golua54"

func TestStd006CBoundary(t *testing.T) {
	chdirPkgLib(t) // p07 needs cmod.so in cwd for searcher_C to find it
	t.Run("p07_csearch", func(t *testing.T) {
		raw, err := os.ReadFile(filepath.Join(pkgLibDir, "p07_csearch.lua"))
		if err != nil {
			t.Fatalf("read script: %v", err)
		}
		wantPkgHash(t, "script", "p07_csearch.lua", raw, pkgScriptMD5["p07_csearch.lua"])
		var out bytes.Buffer
		if err := harness.Run("p07_csearch.lua", string(raw), &out); err != nil {
			t.Fatalf("harness error: %v", err)
		}
		// The official (loadlib.c findfile -> dlopen) reports the dlopen
		// failure ("./cmod.so: file too short"); golua54 reports the KI-001
		// boundary in the same checkload shape ("error loading module '%s'
		// from file '%s':\n\t%s", loadlib.c:388-390). Never a fake success.
		want := "false\nerror loading module 'cmod' from file './cmod.so':\n\t" + cBoundaryMsg + "\n"
		if got := out.String(); got != want {
			diffLines(t, got, want)
		}
	})
	t.Run("p08_loadlib", func(t *testing.T) {
		raw, err := os.ReadFile(filepath.Join(pkgLibDir, "p08_loadlib.lua"))
		if err != nil {
			t.Fatalf("read script: %v", err)
		}
		wantPkgHash(t, "script", "p08_loadlib.lua", raw, pkgScriptMD5["p08_loadlib.lua"])
		var out bytes.Buffer
		if err := harness.Run("p08_loadlib.lua", string(raw), &out); err != nil {
			t.Fatalf("harness error: %v", err)
		}
		// package.loadlib returns (nil, <boundary>, "absent") — the official
		// no-DL fallback caliber (loadlib.c:225 LIB_FAIL "absent"; ll_loadlib
		// shape 402-410) with the KI-001 message in place of DLMSG. The
		// official dlopen build returns "open" (loadlib.c:55; the p08 golden
		// capture) — registered KI-001 divergence; the official suite probe
		// (attrib.lua:269) defines "absent" as the loadlib-unavailable signal.
		want := "nil\t" + cBoundaryMsg + "\tabsent\n"
		if got := out.String(); got != want {
			diffLines(t, got, want)
		}
	})
	// p23 mixes the funcName-derivation arms with the C-boundary: line 1
	// (package.loadlib with a numeric libname) hits the KI-001 boundary where
	// the official dlopens ("42: cannot open shared object file"), while the
	// remaining lines (searchpath/require argument checks, the "module '42' not
	// found" chain, and the C-frame funcName "package.loadlib" decoration on
	// line 3) match the official byte-for-byte. The full expected stdout is
	// pinned here so ANY drift — boundary or funcName — fails loudly.
	t.Run("p23_argname", func(t *testing.T) {
		// The want below embeds the POSIX default-template miss chain; the
		// Windows branch renders it differently (KI-054 — no official
		// binary capture; the branch is pinned by std006_platform_test.go).
		windowsHostPathSkip(t)
		raw, err := os.ReadFile(filepath.Join(pkgLibDir, "p23_argname.lua"))
		if err != nil {
			t.Fatalf("read script: %v", err)
		}
		wantPkgHash(t, "script", "p23_argname.lua", raw, pkgScriptMD5["p23_argname.lua"])
		var out bytes.Buffer
		if err := harness.Run("p23_argname.lua", string(raw), &out); err != nil {
			t.Fatalf("harness error: %v", err)
		}
		want := "true\tnil\t" + cBoundaryMsg + "\tabsent\n" +
			"true\tnil\tno file 'x'\n" +
			"false\tbad argument #2 to 'package.loadlib' (string expected, got no value)\n" +
			"false\tbad argument #1 to 'require' (string expected, got no value)\n" +
			"false\tmodule '42' not found:\n" +
			"\tno field package.preload['42']\n" +
			"\tno file '/usr/local/share/lua/5.4/42.lua'\n" +
			"\tno file '/usr/local/share/lua/5.4/42/init.lua'\n" +
			"\tno file '/usr/local/lib/lua/5.4/42.lua'\n" +
			"\tno file '/usr/local/lib/lua/5.4/42/init.lua'\n" +
			"\tno file './42.lua'\n" +
			"\tno file './42/init.lua'\n" +
			"\tno file '/usr/local/lib/lua/5.4/42.so'\n" +
			"\tno file '/usr/local/lib/lua/5.4/loadall.so'\n" +
			"\tno file './42.so'\n" +
			"true\tnil\tno file '42'\n"
		if got := out.String(); got != want {
			diffLines(t, got, want)
		}
	})
	// p27: the Croot searcher FINDS the root (a.so present on a "./?.so;"
	// cpath), so require "a.b" reaches the load stage — the official dlopens the
	// 0-byte a.so ("./a.so: file too short"); golua54 reports the KI-001 boundary
	// in the same checkload shape. Never a fake success.
	t.Run("p27_crootfound", func(t *testing.T) {
		raw, err := os.ReadFile(filepath.Join(pkgLibDir, "p27_crootfound.lua"))
		if err != nil {
			t.Fatalf("read script: %v", err)
		}
		wantPkgHash(t, "script", "p27_crootfound.lua", raw, pkgScriptMD5["p27_crootfound.lua"])
		var out bytes.Buffer
		if err := harness.Run("p27_crootfound.lua", string(raw), &out); err != nil {
			t.Fatalf("harness error: %v", err)
		}
		want := "false\nerror loading module 'a.b' from file './a.so':\n\t" + cBoundaryMsg + "\n"
		if got := out.String(); got != want {
			diffLines(t, got, want)
		}
	})
}

func TestStd006BinaryBoundary(t *testing.T) {
	L := runtime.NewState()
	// BC-004: a chunk carrying the binary signature (0x1b) now goes through
	// the real undumper (bytecode.Undump). bin.lua ("\x1bLua\x00garbage")
	// has the correct signature but the wrong version byte (0x00 != 0x54),
	// so checkHeader reports the version mismatch decorated with the chunk
	// name (lundump.c error()) — the official p19 golden shape
	// ("bin.lua: bad binary format (version mismatch)"); here the chunk name
	// is the absolute fixture path the caller passed to LoadFile.
	binPath := filepath.Join(pkgLibDir, "bin.lua")
	fn, errObj, gerr := loader.LoadFile(L, binPath, loader.ModeNil, L.Globals().Wrap())
	if gerr != nil {
		t.Fatalf("LoadFile: %v", gerr)
	}
	if !fn.IsNil() {
		t.Errorf("corrupted binary chunk loaded a function (%v); want nil", fn)
	}
	want := binPath + ": bad binary format (version mismatch)"
	if got := errObj.Str(); got != want {
		t.Errorf("version-mismatch message = %q, want %q", got, want)
	}
}
