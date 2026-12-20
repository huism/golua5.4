package iolib_test

// STD-007 commit A2 smoke test: the io library wired through the REAL harness
// (compile + VM + protection boundary). This external test package imports
// tests/harness (which imports internal/stdlib/io) — legal because iolib_test
// is a separate package from iolib, so the harness -> iolib edge is not a
// cycle. The full capture-derived battery (i01-i13) lands with commit B; this
// smoke test proves the A2 wiring (NewLib registration, stream channels,
// file handles, metatable, iteration) end-to-end.
//
// Fixtures use absolute temp paths (the program's cwd is the package dir; a
// process-global chdir would race parallel tests — B's testdata battery owns
// the chdir-based fixtures).

import (
	"bytes"
	"os"
	"path/filepath"
	stdruntime "runtime"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/platform"
	"github.com/huism/golua54/tests/harness"
)

// hwNegNaN is the expected rendering sign of a hardware invalid-operation
// NaN on this host: two host factors combine — the architecture's 0/0 NaN
// sign bit (x86/x86-64's QNaN indefinite carries the sign; ARM's default
// NaN does not; IEEE 754 leaves quiet-NaN payloads implementation-defined
// and the Lua manual is silent) AND the host printf's sign convention
// (glibc renders the signbit's "-", macOS strips it at every conversion —
// platform.NaNPrintfHasSign, C probe 2026-12-20). The token is "-nan" on
// x86-linux, "nan" on arm64-linux, and "nan" on macOS even where the
// hardware sets the sign bit (darwin/amd64 — a GOARCH-only rule
// mispredicts that cell). golua54 mirrors both factors faithfully, as an
// official build on the same host does. CI evidence 2026-12-20 (run
// 50625138111): linux/amd64 "-nan", macos/arm64 "nan". This external test
// package cannot reference the sibling helper in stream_test.go (package
// iolib) — the two copies are deliberate and carry the same rationale.
func hwNegNaN() string {
	z := 0.0
	// The hardware 0/0 NaN (x86: the sign-bit-set indefinite; arm64:
	// sign-clear) rendered through the host printf word channel —
	// platform.PrintfNaN (the glibc "-nan"/"nan" sign convention, macOS
	// stripped, the MSVC CRT "-nan(ind)" for the exact negative-indefinite
	// bits — the channel itself is pinned by the platform battery's
	// official captures, 2026-12-21).
	return platform.PrintfNaN(z / z)
}

// withFixture writes content to a temp file and returns its absolute path
// in slash form: the path is embedded into Lua source strings, and a
// Windows backslash path breaks the Lua literal (invalid escape `\U` — CI
// windows run 50626493169). Go's Windows file APIs accept "/" as well, so
// the slash form is safe on every consumer.
func withFixture(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "data.txt")
	if err := os.WriteFile(p, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return filepath.ToSlash(p)
}

func runIOLib(t *testing.T, src string) string {
	t.Helper()
	var out bytes.Buffer
	if err := harness.Run("io_smoke.lua", src, &out); err != nil {
		t.Fatalf("run: %v\noutput so far:\n%s", err, out.String())
	}
	return out.String()
}

func TestIOSmokeSurface(t *testing.T) {
	got := runIOLib(t, `
local keys = {}
for k, v in pairs(io) do keys[#keys+1] = k .. ":" .. type(v) end
table.sort(keys)
print(table.concat(keys, " "))
`)
	for _, h := range []string{"stdin:userdata", "stdout:userdata", "stderr:userdata"} {
		if !strings.Contains(got, h) {
			t.Errorf("%s missing from surface:\n%s", h, got)
		}
	}
	for _, name := range []string{"close", "flush", "input", "lines", "open", "output", "popen", "read", "tmpfile", "type", "write"} {
		if !strings.Contains(got, name+":function") {
			t.Errorf("io.%s missing from surface:\n%s", name, got)
		}
	}
}

func TestIOOpenReadWrite(t *testing.T) {
	p := withFixture(t, "alpha\nbeta\ngamma\ndelta\n")
	got := runIOLib(t, `
local f = io.open("`+p+`")
print(io.type(f))
print(f:read("l"))
local L = f:read("L")
print((L:gsub("\n", "|")))
local A = f:read("a")
print((A:gsub("\n", "|")))
print(io.type(f) == "file")
f:close()
print(io.type(f))
`)
	want := "file\nalpha\nbeta|\ngamma|delta|\ntrue\nclosed file\n"
	if got != want {
		t.Errorf("read/write mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestIOLines(t *testing.T) {
	p := withFixture(t, "alpha\nbeta\ngamma\ndelta\n")
	got := runIOLib(t, `
for line in io.lines("`+p+`") do io.write(line, "|") end
print()
`)
	if got != "alpha|beta|gamma|delta|\n" {
		t.Errorf("lines mismatch: got %q", got)
	}
}

func TestIOStdin(t *testing.T) {
	var out bytes.Buffer
	err := harness.RunWithStdin("io_stdin.lua", `
print(io.read("l"))
print(io.read("l"))
`, strings.NewReader("first\nsecond\n"), &out)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if out.String() != "first\nsecond\n" {
		t.Errorf("stdin mismatch: got %q", out.String())
	}
}

func TestIOMetatable(t *testing.T) {
	p := withFixture(t, "x\n")
	got := runIOLib(t, `
local f = io.open("`+p+`")
local mt = getmetatable(f)
print(mt.__name)
local mkeys = {}
for k in pairs(mt.__index) do mkeys[#mkeys+1] = k end
table.sort(mkeys)
print(table.concat(mkeys, ","))
print(mt.__gc ~= nil, mt.__close ~= nil, mt.__tostring ~= nil)
f:close()
`)
	want := "FILE*\nclose,flush,lines,read,seek,setvbuf,write\ntrue\ttrue\ttrue\n"
	if got != want {
		t.Errorf("metatable mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

// ---- A2 native behaviors (capture-derived: i06/i07/i08/i13) ----

func TestIONoclose(t *testing.T) {
	// i08: closing a standard handle yields the 2-result noclose arm (the
	// handle stays open — io_noclose restores closef).
	got := runIOLib(t, `
print(io.close(io.stdin))
print(io.close(io.stdout))
print(io.close(io.stderr))
print(io.type(io.stdout))
`)
	want := "nil\tcannot close standard file\n" +
		"nil\tcannot close standard file\n" +
		"nil\tcannot close standard file\n" +
		"file\n"
	if got != want {
		t.Errorf("noclose mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestIOWriteFormats(t *testing.T) {
	// zz5/i06: the g_write number path — integer %lld, float %.14g, and the
	// C special-value mappings (-0/inf/-inf/-nan). io.write routes to the
	// stdout handle -> the harness buffer (same channel print uses).
	got := runIOLib(t, `
io.write(-0.0, "|", 1/0, "|", 0/0, "|", -1/0, "|", 42, "|", 3.0, "|", 100/3, "|")
print()
`)
	// 0/0 renders through the two-factor oracle (hwNegNaN — hardware sign
	// AND host printf convention; this file's copy, rationale above);
	// every other field of this line is sign-stable.
	want := "-0|inf|" + hwNegNaN() + "|-inf|42|3|33.333333333333|\n"
	if got != want {
		t.Errorf("write formats mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestIOClosedHandle(t *testing.T) {
	// i07: using a closed handle raises the bare "attempt to use a closed
	// file" under a C-boundary pcall (no decoration).
	p := withFixture(t, "x\n")
	got := runIOLib(t, `
local f = io.open("`+p+`")
f:close()
print(pcall(f.read, f, "l"))
print(pcall(f.write, f, "x"))
print(pcall(f.lines, f))
`)
	want := "false\tattempt to use a closed file\n" +
		"false\tattempt to use a closed file\n" +
		"false\tattempt to use a closed file\n"
	if got != want {
		t.Errorf("closed handle mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestIOTypeNonFile(t *testing.T) {
	// i01/i13: io.type on non-files -> nil (pushfail); io.type() with no
	// argument raises "value expected" (the C-boundary fallback name).
	got := runIOLib(t, `
print(io.type("x"), io.type(42), io.type(nil))
print(pcall(io.type))
`)
	want := "nil\tnil\tnil\nfalse\tbad argument #1 to 'io.type' (value expected)\n"
	if got != want {
		t.Errorf("io.type mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestIOSeekErrno(t *testing.T) {
	// i07/zz5/zz6: negative offset -> EINVAL; a non-seekable (host) channel
	// -> ESPIPE. Both under a C-boundary pcall (bare 3-result fileresult).
	if stdruntime.GOOS == "windows" {
		// Windows surfaces win32 seek codes (interop ground truth
		// 2026-12-20: negative seek = 131, rendered "Unknown error 131");
		// the MSVC CRT caliber has no verifiable official capture
		// (KI-053 registered boundary).
		t.Skip("POSIX seek errno caliber (KI-053)")
	}
	p := withFixture(t, "0123456789")
	got := runIOLib(t, `
local f = io.open("`+p+`")
print(pcall(f.seek, f, "set", -1))
print(pcall(f.seek, f, "end"))
print(pcall(io.stdout.seek, io.stdout, "end"))
f:close()
`)
	// f:seek FAILURE returns the 3-result fileresult (it does not raise), so
	// pcall reports true + (nil, msg, errno); only the successful seek returns
	// the bare position.
	want := "true\tnil\tInvalid argument\t22\n" +
		"true\t10\n" +
		"true\tnil\tIllegal seek\t29\n"
	if got != want {
		t.Errorf("seek errno mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestIOArgError(t *testing.T) {
	// i13: the C-boundary pcall shapes — invalid mode and the number-to-string
	// filename coercion (io.open(42) tries "42"). The successful-open handle is
	// not printed (the harness print fixture refuses reference kinds).
	got := runIOLib(t, `
print(pcall(io.open, "no_such_file.txt", "bogus"))
print(pcall(io.open, 42))
local ok, h = pcall(io.open, "`+withFixture(t, "x\n")+`", "r")
print(ok, io.type(h))
h:close()
`)
	// The invalid-mode case RAISES (argcheck -> argerror), so pcall is false;
	// the ENOENT case RETURNS the 3-result fileresult (io_open's fopen-failed
	// arm), so pcall is true + (nil, msg, errno).
	want := "false\tbad argument #2 to 'io.open' (invalid mode)\n" +
		"true\tnil\t42: No such file or directory\t2\n" +
		"true\tfile\n"
	if got != want {
		t.Errorf("argerror mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}
