package oslib_test

// STD-008 smoke test: the os library wired through the REAL harness (compile +
// VM + protection boundary). This external test package imports tests/harness
// (which imports internal/stdlib/os) — legal because oslib_test is a separate
// package from oslib, so the harness -> oslib edge is not a cycle. The
// capture-derived batteries (testdata/scripts/os_lib o1..o18) land with the
// integration/differential commits; this smoke test proves the wiring
// (NewLib registration, the 11-function surface, date/time/difftime, the file
// + env + execute + tmpname + clock + setlocale shapes) end-to-end.
//
// File side effects use absolute temp paths / t.TempDir (the program's cwd is
// the package dir; a process-global chdir would race parallel tests). Local-time
// probes are avoided except where the round trip is TZ-consistent (os.time ->
// os.date("*t") both read the local zone, so the fields survive regardless of
// the host zone).

import (
	"bytes"
	"os"
	"path/filepath"
	stdruntime "runtime"
	"testing"

	"github.com/huism/golua54/internal/platform"
	"github.com/huism/golua54/tests/harness"
)

func runOS(t *testing.T, src string) string {
	t.Helper()
	var out bytes.Buffer
	if err := harness.Run("os_smoke.lua", src, &out); err != nil {
		t.Fatalf("run: %v\noutput so far:\n%s", err, out.String())
	}
	return out.String()
}

func TestOSSurface(t *testing.T) {
	got := runOS(t, `
local keys = {}
for k, v in pairs(os) do keys[#keys+1] = k .. ":" .. type(v) end
table.sort(keys)
print(table.concat(keys, " "))
print(os.foo, os.notalso)
`)
	want := "clock:function date:function difftime:function execute:function " +
		"exit:function getenv:function remove:function rename:function " +
		"setlocale:function time:function tmpname:function\nnil\tnil\n"
	if got != want {
		t.Errorf("surface mismatch:\ngot:\n%q\nwant:\n%s", got, want)
	}
}

func TestOSDateUTC(t *testing.T) {
	// 1700000000 = 2023-11-14 22:13:20 UTC (the capture's canonical instant).
	got := runOS(t, `
print(os.date("!%Y-%m-%d %H:%M:%S", 1700000000))
print(os.date("!%A, %B %d, %Y", 1700000000))
local d = os.date("!*t", 1700000000)
print(d.year, d.month, d.day, d.hour, d.min, d.sec, d.yday, d.wday, d.isdst)
print(os.date("!%Z %z", 1700000000))
`)
	// The gmtime arm's %z/%Z follow the host convention (glibc "+0000"/
	// "GMT"; macOS the zone's standard-time offset + "UTC" — the strftime
	// quirk, see behaviors_test.go gmtimeZoneOffset/darwinGMTimeOffset).
	want := "2023-11-14 22:13:20\n" +
		"Tuesday, November 14, 2023\n" +
		"2023\t11\t14\t22\t13\t20\t318\t3\tfalse\n" +
		platform.DateGmtimeZoneName + " " + gmtimeZoneOffset(t) + "\n"
	if got != want {
		t.Errorf("date UTC mismatch:\ngot:\n%q\nwant:\n%s", got, want)
	}
}

func TestOSTimeRoundTrip(t *testing.T) {
	// os.time interprets the table as local time; os.date("*t") formats local —
	// the round trip returns the original fields regardless of the host zone.
	got := runOS(t, `
local t = os.time({year=2023, month=11, day=14, hour=22, min=13, sec=20})
print(type(t))
local d = os.date("*t", t)
print(d.year, d.month, d.day, d.hour, d.min, d.sec)
-- defaults: hour 12, min/sec 0
local d2 = os.date("*t", os.time({year=2023, month=1, day=1}))
print(d2.hour, d2.min, d2.sec)
-- normalization: month 13 -> next January
local d3 = os.date("*t", os.time({year=2023, month=13, day=1, hour=0, min=0, sec=0}))
print(d3.year, d3.month, d3.day)
`)
	want := "number\n2023\t11\t14\t22\t13\t20\n12\t0\t0\n2024\t1\t1\n"
	if got != want {
		t.Errorf("time round trip mismatch:\ngot:\n%q\nwant:\n%s", got, want)
	}
}

func TestOSDifftime(t *testing.T) {
	got := runOS(t, `
print(os.difftime(100, 50))
print(os.difftime(1700000000, 1699999999))
print(type(os.difftime(100, 50)))
`)
	// difftime pushes a lua_Number (float): 50.0 / 1.0.
	want := "50.0\n1.0\nnumber\n"
	if got != want {
		t.Errorf("difftime mismatch:\ngot:\n%q\nwant:\n%s", got, want)
	}
}

func TestOSGetenv(t *testing.T) {
	os.Setenv("GOLUA54_OS_SMOKE_VAR", "smoke-value")
	got := runOS(t, `
print(os.getenv("GOLUA54_OS_SMOKE_VAR"))
print(os.getenv("GOLUA54_DEFINITELY_NOT_SET_XYZ"))
print(os.getenv(42) == nil)  -- 42 coerces to "42", unset -> nil
`)
	want := "smoke-value\nnil\ntrue\n"
	if got != want {
		t.Errorf("getenv mismatch:\ngot:\n%q\nwant:\n%s", got, want)
	}
}

// TestOSRemoveRename pins the remove/rename success + failure channels: success
// -> true; failure -> the RETURNED 3-result fileresult (os.remove prefixes the
// filename, os.rename passes NULL so the message is bare). The failed calls
// RETURN (they do not raise), so the locals capture nil/msg/errno directly.
func TestOSRemoveRename(t *testing.T) {
	dir := t.TempDir()
	// Slash form: the paths are embedded into Lua source strings below —
	// a Windows backslash path breaks the Lua literal (invalid escape
	// `\U`; CI windows run 50628908208). Go's Windows file APIs accept
	// "/" as well, so the write side is safe.
	a := filepath.ToSlash(filepath.Join(dir, "a.txt"))
	b := filepath.ToSlash(filepath.Join(dir, "b.txt"))
	missing := filepath.ToSlash(filepath.Join(dir, "no_such_dir", "z.txt"))
	if err := os.WriteFile(a, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	src := "print(os.rename('" + a + "', '" + b + "'))\n" +
		"print(os.remove('" + b + "'))\n" +
		"-- the failed remove RETURNS (nil, \"fname: msg\", errno); it does not raise\n" +
		"local r1, r2, r3 = os.remove('" + b + "')\n" +
		"print(r1, r2, r3)\n" +
		"-- the failed rename RETURNS the bare msg (no prefix)\n" +
		"local s1, s2, s3 = os.rename('" + b + "', '" + missing + "')\n" +
		"print(s1, s2, s3)\n"
	got := runOS(t, src)
	want := "true\ntrue\nnil\t" + b + ": No such file or directory\t2\n" +
		"nil\tNo such file or directory\t2\n"
	if got != want {
		t.Errorf("remove/rename mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

// TestOSRenameDestExists pins the destination-exists verdict: the Windows
// CRT fails rename() with EEXIST 17 ("File exists") whenever the
// destination exists — file onto file, file onto a directory, directory
// onto a file alike — while a missing source outranks the verdict and a
// same-file rename is a no-op success (probes 2026-12-21). POSIX rename()
// overwrites the destination instead. The pre-check lives in
// osRenameNative (platform.RenameExistsErrno).
func TestOSRenameDestExists(t *testing.T) {
	dir := t.TempDir()
	a := filepath.ToSlash(filepath.Join(dir, "a.txt"))
	b := filepath.ToSlash(filepath.Join(dir, "b.txt"))
	sub := filepath.ToSlash(filepath.Join(dir, "sub"))
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	src := "local function mk(p, c) local f = io.open(p, \"w\"); f:write(c); f:close() end\n" +
		"mk('" + a + "', 'x'); mk('" + b + "', 'y')\n" +
		"-- case 1: file onto an existing file\n" +
		"print(os.rename('" + a + "', '" + b + "'))\n" +
		"-- the destination content: unchanged on Windows (verdict), overwritten on POSIX\n" +
		"print(io.open('" + b + "'):read(\"a\"))\n" +
		"mk('" + a + "', 'x')\n" +
		"-- case 2: same-file rename (no-op success on both)\n" +
		"print(os.rename('" + a + "', '" + a + "'))\n" +
		"mk('" + a + "', 'x')\n" +
		"-- case 3: a missing source outranks the destination verdict\n" +
		"local r1, r2, r3 = os.rename('" + filepath.ToSlash(filepath.Join(dir, "no_such_src")) + "', '" + b + "')\n" +
		"print(r1, r2, r3)\n"
	if stdruntime.GOOS == "windows" {
		src += "mk('" + a + "', 'x')\n" +
			"-- case 4: file onto an existing directory\n" +
			"print(os.rename('" + a + "', '" + sub + "'))\n" +
			"-- case 5: directory onto an existing file\n" +
			"print(os.rename('" + sub + "', '" + b + "'))\n"
	}
	got := runOS(t, src)
	if stdruntime.GOOS == "windows" {
		want := "nil\tFile exists\t17\n" +
			"y\n" +
			"true\n" +
			"nil\tNo such file or directory\t2\n" +
			"nil\tFile exists\t17\n" +
			"nil\tFile exists\t17\n"
		if got != want {
			t.Errorf("windows rename dest-exists mismatch:\ngot:\n%q\nwant:\n%q", got, want)
		}
		return
	}
	want := "true\nx\ntrue\nnil\tNo such file or directory\t2\n"
	if got != want {
		t.Errorf("posix rename overwrite mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestOSTmpname(t *testing.T) {
	if stdruntime.GOOS == "windows" {
		// The official Windows arm (ISO C tmpnam, loslib.c:120-126): the CRT
		// shape "<TEMP>\s<3 random>.<counter>" carries no "lua" and creates
		// NO file — the removal fails. Pin the boolean projection (the raw
		// failure form embeds the random name in the message) and match the
		// basename, so a temp path carrying "lua" cannot flip the verdict.
		got := runOS(t, `
local n = os.tmpname()
print(type(n))
print((n:match("[^\\]+$")):match("lua") ~= nil)
print(os.remove(n) ~= nil)
`)
		if want := "string\nfalse\nfalse\n"; got != want {
			t.Errorf("windows tmpname mismatch:\ngot:\n%q\nwant:\n%q", got, want)
		}
		return
	}
	got := runOS(t, `
local n = os.tmpname()
print(type(n))
print(n:match("lua") ~= nil)
print(os.remove(n))
`)
	// The official's mkstemp suffix is random; golua54's os.CreateTemp yields a
	// longer random suffix (registered shape deviation). Pin type + containment.
	want := "string\ntrue\ntrue\n"
	if got != want {
		t.Errorf("tmpname mismatch:\ngot:\n%q\nwant:\n%s", got, want)
	}
}

func TestOSClock(t *testing.T) {
	got := runOS(t, `print(type(os.clock()))`)
	if got != "number\n" {
		t.Errorf("clock type mismatch: got %q", got)
	}
}

func TestOSExecute(t *testing.T) {
	// Silent commands: the child inherits stdio but prints nothing through
	// the harness buffer (the child's output rides the test binary's fd 1 —
	// the capture note TestIOPopen documents). The 3-result execresult
	// channel: (true|nil, what, code). The goldens are official captures on
	// both hosts: POSIX 2026-12-19 (sh -c); Windows — the MSVC-built
	// reference, probe ps1/ps5 2026-12-21 ("exit 0" -> true/exit/0,
	// "exit 3" -> nil/exit/3, the NULL arm -> true under COMSPEC). The
	// Windows battery uses the cmd.exe-caliber silent commands; the
	// verbatim "cmd /c <cmd>" caliber (embedded quotes, '&' separators,
	// redirections) is pinned by the platform arm's grounding probes.
	var script, want string
	if stdruntime.GOOS == "windows" {
		script = `
print(os.execute("exit 0"))
print(os.execute("exit 3"))
print(os.execute())  -- NULL cmd -> shell availability (COMSPEC)
`
		want = "true\texit\t0\nnil\texit\t3\ntrue\n"
	} else {
		script = `
print(os.execute("true"))
print(os.execute("false"))
print(os.execute("exit 3"))
print(os.execute())  -- NULL cmd -> shell availability
`
		want = "true\texit\t0\nnil\texit\t1\nnil\texit\t3\ntrue\n"
	}
	got := runOS(t, script)
	if got != want {
		t.Errorf("execute mismatch:\ngot:\n%q\nwant:\n%s", got, want)
	}
}

func TestOSSetlocale(t *testing.T) {
	// golua54 has no locale layer — only the C locale exists. A nil/"C" locale
	// answers "C"; any other cannot be honored (answers nil). The category is
	// still validated.
	got := runOS(t, `
print(os.setlocale())           -- current locale -> "C"
print(os.setlocale("C"))        -- set+return C
print(os.setlocale("C", "time")) -- valid category
print(os.setlocale(42) == nil)  -- "42" cannot be honored -> nil
local ok, msg = pcall(os.setlocale, "C", "bogus")  -- invalid category RAISES
print(ok, msg)
`)
	want := "C\nC\nC\ntrue\nfalse\tbad argument #2 to 'os.setlocale' (invalid option 'bogus')\n"
	if got != want {
		t.Errorf("setlocale mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}
