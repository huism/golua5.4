package oslib_test

// STD-008 native-behavior battery: the os library surfaces the smoke test does
// not reach — the date/time/difftime/exit error channels, the getfield field
// errors, the strftime specifier engine (one-char + E/O two-char blocks), the
// int32 tm_year representability boundary, the os.time isdst deviation, and the
// os.exit exit-code channel (subprocess re-exec, since a successful os.exit
// terminates the process). Expected values follow the official loslib.c contract
// (captures o4/o5/o6/o7/o8/o13/o15/o16/o17/o18); the arg-name channel decorates
// C-boundary errors as 'os.<name>' while the getfield field errors are bare
// luaL_error.

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	stdruntime "runtime"
	"testing"
	"time"

	"github.com/huism/golua54/internal/platform"
	"github.com/huism/golua54/tests/harness"
)

// gmtimeStandardOffset renders what the quirk hosts' gmtime arm answers for
// os.date's "!%z": the process zone's standard-time offset (macOS AND the
// Windows MSVC CRT strftime fall back to the C `timezone` global when
// tm_gmtoff == 0 — the quirk platform.DateGmtimeOffsetIsZero documents;
// C probe 2026-12-20, EST5EDT summer probe 2026-12-21). The oracle is
// deliberately independent of the implementation's two-probe sampling
// (internal/stdlib/os standardTimeOffsetSeconds): it scans every month of
// the year at noon and takes the numerically smallest offset — DST advances
// the clock by exactly one hour, so the smallest is the standard side in
// either hemisphere, and noon sampling avoids transition instants. The
// exact value is cross-checked by the differential battery (o2/o4/o6/o16),
// which runs both binaries on the same host/TZ.
func gmtimeStandardOffset(t *testing.T) string {
	t.Helper()
	year := time.Now().Year()
	minOff, first := 0, true
	for m := time.January; m <= time.December; m++ {
		_, off := time.Date(year, m, 1, 12, 0, 0, 0, time.Local).Zone()
		if first || off < minOff {
			minOff, first = off, false
		}
	}
	sign := "+"
	if minOff < 0 {
		sign = "-"
		minOff = -minOff
	}
	return fmt.Sprintf("%s%02d%02d", sign, minOff/3600, (minOff%3600)/60)
}

// gmtimeZoneOffset renders the official's gmtime-arm %z for the current
// host: "+0000" where DateGmtimeOffsetIsZero holds (glibc); the zone's
// standard-time offset on the quirk hosts (macOS, Windows).
func gmtimeZoneOffset(t *testing.T) string {
	t.Helper()
	if platform.DateGmtimeOffsetIsZero {
		return "+0000"
	}
	return gmtimeStandardOffset(t)
}

func runOSB(t *testing.T, src string) string {
	t.Helper()
	var out bytes.Buffer
	if err := harness.Run("os_behaviors.lua", src, &out); err != nil {
		t.Fatalf("run: %v\noutput so far:\n%s", err, out.String())
	}
	return out.String()
}

func TestOSDateErrors(t *testing.T) {
	// o6: the invalid-specifier message carries ALL remaining format chars after
	// the bad '%'; the representability error is bare (no arg decoration) under
	// pcall; a float/string time argument rides the checkinteger channel.
	got := runOSB(t, `
print(pcall(os.date, "!%Q", 1700000000))
print(pcall(os.date, "%c", 2^62))
print(pcall(os.date, "%c", -2^62))
print(pcall(os.date, "%c", "notanumber"))
print(pcall(os.date, "%c", 1.5))
print(pcall(os.date, "!", 1700000000))   -- empty format after '!' -> ""
`)
	want := "false\tbad argument #1 to 'os.date' (invalid conversion specifier '%Q')\n" +
		"false\tdate result cannot be represented in this installation\n" +
		"false\tdate result cannot be represented in this installation\n" +
		"false\tbad argument #2 to 'os.date' (number expected, got string)\n" +
		"false\tbad argument #2 to 'os.date' (number has no integer representation)\n" +
		"true\t\n"
	if got != want {
		t.Errorf("date errors mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestOSTimeFieldErrors(t *testing.T) {
	// o7/o13: month is required (getfield d=-1); a non-table arg is a type error;
	// a non-integer field is a BARE field error (no arg decoration).
	got := runOSB(t, `
print(pcall(os.time, {year=2023}))
print(pcall(os.time, 42))
print(pcall(os.time, {year="x", month=1, day=1}))
print(pcall(os.time, {year=2023, month=1, day=1, hour="z", min=0, sec=0}))
`)
	want := "false\tfield 'month' missing in date table\n" +
		"false\tbad argument #1 to 'os.time' (table expected, got number)\n" +
		"false\tfield 'year' is not an integer\n" +
		"false\tfield 'hour' is not an integer\n"
	if got != want {
		t.Errorf("time field errors mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

// TestOSLightUserdataArm pins the official luaL_typeerror's light-userdata
// special case (lauxlib.c:199-200) for the os package's string checks —
// debug.upvalueid's token must render "light userdata", not the public
// type() name "userdata". Goldens: official 5.4.9 capture 2026-12-20
// (byte-exact, both shapes). Pre-convergence golua54 rendered "userdata" —
// the divergence STD-011's sweep exposed (the os package's private typeName
// lacked the official special arm); fixed by delegating to
// runtime.TypeArgName (the single source).
func TestOSLightUserdataArm(t *testing.T) {
	got := runOSB(t, `
print(pcall(os.date, debug.upvalueid(math.random, 1)))
print(pcall(os.getenv, debug.upvalueid(math.random, 1)))
`)
	want := "false\tbad argument #1 to 'os.date' (string expected, got light userdata)\n" +
		"false\tbad argument #1 to 'os.getenv' (string expected, got light userdata)\n"
	if got != want {
		t.Errorf("light userdata arm mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestOSTimeMutatesTable(t *testing.T) {
	// o14: os.time writes the normalized fields BACK into the input table
	// (setallfields); month 13 normalizes to next January.
	got := runOSB(t, `
local t = {year=2023, month=13, day=1, hour=0, min=0, sec=0}
local r = os.time(t)
print(t.year, t.month, t.day, t.hour, t.min, t.sec, t.yday, t.wday, t.isdst)
print(type(r))
`)
	// 2024-01-01: yday=1, wday=2 (Monday -> tm_wday+1), isdst=false. The
	// returned time_t is host-zone dependent; pin only its type here (the exact
	// value is pinned by the differential / golden battery on this host).
	wantPrefix := "2024\t1\t1\t0\t0\t0\t1\t2\tfalse\nnumber\n"
	if got != wantPrefix {
		t.Errorf("time mutation mismatch:\ngot:\n%q\nwant:\n%q", got, wantPrefix)
	}
}

func TestOSTimeIsdstIgnored(t *testing.T) {
	// Registered deviation: golua54's os.time reads isdst (getboolfield) but
	// DISCARDS it — Go's time.Date resolves DST from the location only, while
	// glibc's mktime forces the DST offset from tm_isdst. So in golua54 the
	// isdst field never changes the result: true/false/absent all agree. (In a
	// DST zone the official's isdst=true diverges by the DST offset; on this
	// no-DST host the official's isdst=false/absent agree with golua54.)
	got := runOSB(t, `
local base = {year=2023, month=1, day=1, hour=0, min=0, sec=0}
local truthy = os.time({year=2023, month=1, day=1, hour=0, min=0, sec=0, isdst=true})
local falsy  = os.time({year=2023, month=1, day=1, hour=0, min=0, sec=0, isdst=false})
local absent = os.time({year=2023, month=1, day=1, hour=0, min=0, sec=0})
print(truthy == falsy, falsy == absent)
`)
	want := "true\ttrue\n"
	if got != want {
		t.Errorf("isdst deviation mismatch:\ngot:\n%q\nwant:\n%s", got, want)
	}
}

func TestOSDifftimeErrors(t *testing.T) {
	// o8: missing arg / string / non-integral float all ride the checkinteger
	// channel ("number expected, got X" / "number has no integer representation").
	got := runOSB(t, `
print(pcall(os.difftime, 100))
print(pcall(os.difftime, "x", 50))
print(pcall(os.difftime, 1.5, 50))
`)
	want := "false\tbad argument #2 to 'os.difftime' (number expected, got no value)\n" +
		"false\tbad argument #1 to 'os.difftime' (number expected, got string)\n" +
		"false\tbad argument #1 to 'os.difftime' (number has no integer representation)\n"
	if got != want {
		t.Errorf("difftime errors mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestOSMiscErrorChannel(t *testing.T) {
	// o13: getenv/remove/execute reject a boolean; rename with a missing arg 2;
	// setlocale with a non-string locale / invalid category.
	got := runOSB(t, `
print(pcall(os.getenv, true))
print(pcall(os.remove, true))
print(pcall(os.rename, "a"))
print(pcall(os.execute, true))
print(pcall(os.setlocale, true))
`)
	want := "false\tbad argument #1 to 'os.getenv' (string expected, got boolean)\n" +
		"false\tbad argument #1 to 'os.remove' (string expected, got boolean)\n" +
		"false\tbad argument #2 to 'os.rename' (string expected, got no value)\n" +
		"false\tbad argument #1 to 'os.execute' (string expected, got boolean)\n" +
		"false\tbad argument #1 to 'os.setlocale' (string expected, got boolean)\n"
	if got != want {
		t.Errorf("misc error channel mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestOSExitErrorChannel(t *testing.T) {
	// o18: every failing os.exit form RAISES before the exit (pcall catches it,
	// in-process safe); a successful exit terminates the process (subprocess-only,
	// pinned by TestOSExitCodes below).
	got := runOSB(t, `
print(pcall(os.exit, "x"))
print(pcall(os.exit, {}))
print(pcall(os.exit, 1.5))
`)
	want := "false\tbad argument #1 to 'os.exit' (number expected, got string)\n" +
		"false\tbad argument #1 to 'os.exit' (number expected, got table)\n" +
		"false\tbad argument #1 to 'os.exit' (number has no integer representation)\n"
	if got != want {
		t.Errorf("exit error channel mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestOSStrftimeSpecs(t *testing.T) {
	if stdruntime.GOOS == "windows" {
		testOSWindowsStrftimeCaliber(t)
		return
	}
	// o4/o5 spot-checks: the one-char block + the E/O two-char blocks (identity
	// with the base in the C locale). 1700000000 = 2023-11-14 22:13:20 UTC.
	got := runOSB(t, `
local t = 1700000000
io.write(os.date("!%a|%A|%b|%B|%c", t), "\n")
io.write(os.date("!%C|%d|%D|%e|%F", t), "\n")
io.write(os.date("!%g|%G|%H|%I|%j", t), "\n")
io.write(os.date("!%m|%M|%p|%R|%S", t), "\n")
io.write(os.date("!%T|%u|%U|%V|%w", t), "\n")
io.write(os.date("!%W|%x|%X|%y|%Y|%z|%Z", t), "\n")
io.write(os.date("!%Ec|%EC|%Ex|%EX|%Ey|%EY", t), "\n")
io.write(os.date("!%Od|%Oe|%OH|%OI|%Om|%OM|%OS", t), "\n")
io.write(os.date("!%Ou|%OU|%OV|%Ow|%OW|%Oy", t), "\n")
`)
	// The gmtime arm's %z/%Z follow the host convention: glibc answers
	// "+0000"/"GMT"; the quirk hosts (macOS, Windows) answer the zone's
	// standard-time offset (the strftime quirk — gmtimeZoneOffset/
	// gmtimeStandardOffset) and DateGmtimeZoneName ("UTC" on macOS).
	want := "Tue|Tuesday|Nov|November|Tue Nov 14 22:13:20 2023\n" +
		"20|14|11/14/23|14|2023-11-14\n" +
		"23|2023|22|10|318\n" +
		"11|13|PM|22:13|20\n" +
		"22:13:20|2|46|46|2\n" +
		"46|11/14/23|22:13:20|23|2023|" + gmtimeZoneOffset(t) + "|" + platform.DateGmtimeZoneName + "\n" +
		"Tue Nov 14 22:13:20 2023|20|11/14/23|22:13:20|23|2023\n" +
		"14|14|22|10|11|13|20\n" +
		"2|46|46|2|46|23\n"
	if got != want {
		t.Errorf("strftime specs mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

// testOSWindowsStrftimeCaliber pins the official Windows strftime caliber
// (MSVC-reference captures, 2026-12-21): the C89-era option block rejects
// the C99-only specifiers with checkoption's message, and the '#' two-char
// family renders in the UCRT caliber (unpadded numerics; full-name c/x
// long forms). The differential's o4/o5 die at the first C99-only
// specifier on the official side, so this battery is the only place the
// Windows renderings are pinned.
func testOSWindowsStrftimeCaliber(t *testing.T) {
	got := runOSB(t, `
local t = 1700000000 -- 2023-11-14 22:13:20 UTC
io.write(os.date("!%a|%A|%b|%B|%c", t), "\n")
io.write(os.date("!%d|%H|%I|%j|%m|%M|%p|%S|%U|%w|%W|%x|%X|%y|%Y|%z|%Z", t), "\n")
print(pcall(os.date, "!%C", t))
print(pcall(os.date, "!%e", t))
print(pcall(os.date, "!%V", t))
print(pcall(os.date, "!%Ec", t))
`)
	// The %z cell follows the quirk-host caliber (the zone's standard-time
	// offset); the %Z cell pins golua54's registered "GMT" caliber — the
	// official Windows CRT answers the system zone's localized display name,
	// not mirrorable in pure Go (KI-058; the differential never reaches a
	// %Z line on Windows: o2 dies at %e first).
	want := "Tue|Tuesday|Nov|November|Tue Nov 14 22:13:20 2023\n" +
		"14|22|10|318|11|13|PM|20|46|2|46|11/14/23|22:13:20|23|2023|" +
		gmtimeZoneOffset(t) + "|" + platform.DateGmtimeZoneName + "\n" +
		"false\tbad argument #1 to 'os.date' (invalid conversion specifier '%C')\n" +
		"false\tbad argument #1 to 'os.date' (invalid conversion specifier '%e')\n" +
		"false\tbad argument #1 to 'os.date' (invalid conversion specifier '%V')\n" +
		"false\tbad argument #1 to 'os.date' (invalid conversion specifier '%Ec')\n"
	if got != want {
		t.Errorf("windows strftime caliber mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}

	// The '#' family renderings — MSVC captures (t = 1699142400 =
	// 2023-11-05 00:00:00 UTC, Sunday, day 5; t2 = 1673740800 = 2023-01-15
	// Sunday, yday 15; t3 = 978307200 = 2001-01-01 Monday).
	got = runOSB(t, `
local t = 1699142400
io.write(os.date("!%#c", t), "\n")
io.write(os.date("!%#x", t), "\n")
io.write(os.date("!%#d|%#m|%#H|%#I|%#j|%#M|%#S|%#U|%#w|%#W|%#y|%#Y", t), "\n")
local t2 = 1673740800
io.write(os.date("!%#d|%#j|%#U|%#W", t2), "\n")
local t3 = 978307200
io.write(os.date("!%#y|%#U|%#W", t3), "\n")
print(pcall(os.date, "!%#n", t))
`)
	want = "Sunday, November 05, 2023 00:00:00\n" +
		"Sunday, November 05, 2023\n" +
		"5|11|0|12|309|0|0|45|0|44|23|2023\n" +
		"15|15|3|2\n" +
		"1|0|1\n" +
		"false\tbad argument #1 to 'os.date' (invalid conversion specifier '%#n')\n"
	if got != want {
		t.Errorf("windows '#' family mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestOSRepresentability(t *testing.T) {
	// o17: the representability boundary. glibc hosts: the int32 tm_year
	// window — 6.5e16 -> year 2059769972 (tm_year 2059768072 < INT_MAX,
	// OK); 6.8e16 overflows; -6e16 -> -1901322341 (OK); -7e16 overflows.
	// Windows hosts: the MSVC CRT window is far narrower (UTC arm
	// [-43200, 32536850399] — probe-bisected 2026-12-21) — every value
	// here errors.
	if stdruntime.GOOS == "windows" {
		got := runOSB(t, `
for _, tc in ipairs({
  {6.5e16, false}, {6.8e16, false}, {-6e16, false}, {-7e16, false},
}) do
  local t, okWant = tc[1], tc[2]
  local ok, r = pcall(os.date, "!%Y", math.floor(t))
  print(ok == okWant, ok and r or r)
end
`)
		want := "true\tdate result cannot be represented in this installation\n" +
			"true\tdate result cannot be represented in this installation\n" +
			"true\tdate result cannot be represented in this installation\n" +
			"true\tdate result cannot be represented in this installation\n"
		if got != want {
			t.Errorf("windows representability mismatch:\ngot:\n%q\nwant:\n%q", got, want)
		}
		return
	}
	got := runOSB(t, `
for _, tc in ipairs({
  {6.5e16, true}, {6.8e16, false}, {-6e16, true}, {-7e16, false},
}) do
  local t, okWant = tc[1], tc[2]
  local ok, r = pcall(os.date, "!%Y", math.floor(t))
  print(ok == okWant, ok and r or r)
end
`)
	// The boolean + the rendered year (or the bare representability error).
	want := "true\t2059769972\n" +
		"true\tdate result cannot be represented in this installation\n" +
		"true\t-1901322341\n" +
		"true\tdate result cannot be represented in this installation\n"
	if got != want {
		t.Errorf("representability mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

// TestOSExitCodes pins the os.exit exit-code channel via subprocess re-exec (a
// successful os.exit terminates the process, so it cannot run in-process). The
// expected codes are the official reference build's own (EXIT_SUCCESS=0,
// EXIT_FAILURE=1, and the (int)luaL_optinteger value for the numeric forms),
// captured from the 5.4.9 binary. This keeps the exit coverage independent of
// the differential's reference-binary availability.
func TestOSExitCodes(t *testing.T) {
	forms := []struct {
		script string
		want   int
	}{
		{"os.exit()", 0},
		{"os.exit(true)", 0},
		{"os.exit(false)", 1},
		{"os.exit(3)", 3},
		{"os.exit(3, true)", 3},
		{"os.exit(255)", 255},
	}
	for _, f := range forms {
		t.Run(f.script, func(t *testing.T) {
			if got := runOSExitChild(t, f.script+"\n"); got != f.want {
				t.Errorf("os.exit %s: exit %d, want %d", f.script, got, f.want)
			}
		})
	}
}

// TestOSExitUnitChild is the CHILD side of TestOSExitCodes (re-exec'd with the
// marker env): it runs the exit probe through the harness so os.exit fires for
// real. The parent reads the child's exit code.
func TestOSExitUnitChild(t *testing.T) {
	script := os.Getenv("GOLUA54_OS_EXIT_UNIT_SCRIPT")
	if script == "" {
		t.Skip("subprocess helper: not re-exec'd")
	}
	var out bytes.Buffer
	_ = harness.Run("os_exit.lua", script, &out)
	t.Fatalf("os.exit probe did not terminate the child; harness buffer: %q", out.String())
}

func runOSExitChild(t *testing.T, script string) int {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=TestOSExitUnitChild")
	cmd.Env = append(os.Environ(), "GOLUA54_OS_EXIT_UNIT_SCRIPT="+script)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	switch e := err.(type) {
	case nil:
		return 0
	case *exec.ExitError:
		return e.ExitCode()
	default:
		t.Fatalf("os.exit child: %v\nstdout: %s\nstderr: %s", err, stdout.String(), stderr.String())
		return -1
	}
}
