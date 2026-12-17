package iolib_test

// STD-007 commit A2 native-behavior battery: the io library surfaces the
// smoke test does not reach — tmpfile, flush, setvbuf, f:lines, the default
// handle channel (io.input/io.output rebinding + io.read/io.write), the read
// formats (a/n/0/multi), f:tostring, io.popen argument validation and the
// type-error channel. Expected values follow the official liolib.c contract
// (captures i02/i03/i08/i09/i11 + probes zz5/zz7); fileresult-based functions
// RETURN (nil, msg, errno) on failure while argcheck/opencheck RAISE.

import (
	"bytes"
	"strings"
	"testing"

	"golua54/tests/harness"
)

func runIO(t *testing.T, src string) string {
	t.Helper()
	var out bytes.Buffer
	if err := harness.Run("io_behaviors.lua", src, &out); err != nil {
		t.Fatalf("run: %v\noutput so far:\n%s", err, out.String())
	}
	return out.String()
}

func TestIOTmpfile(t *testing.T) {
	got := runIO(t, `
local t = io.tmpfile()
print(io.type(t))
t:write("hello")
t:seek("set")
print(t:read("a"))
t:close()
print(io.type(t))
`)
	want := "file\nhello\nclosed file\n"
	if got != want {
		t.Errorf("tmpfile mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestIOFlush(t *testing.T) {
	p := withFixture(t, "x\n")
	got := runIO(t, `
local f = io.open("`+p+`")
print(f:flush())
print(io.flush())
f:close()
`)
	// flush is a no-op success on golua54's unbuffered channels (filresult true).
	want := "true\ntrue\n"
	if got != want {
		t.Errorf("flush mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestIOSetvbuf(t *testing.T) {
	p := withFixture(t, "x\n")
	got := runIO(t, `
local f = io.open("`+p+`")
print(f:setvbuf("full"))
print(f:setvbuf("line", 100))
print(f:setvbuf("no"))
print(pcall(f.setvbuf, f, "bogus"))
print(pcall(f.setvbuf, f))
f:close()
`)
	// Valid modes succeed (record-only); an invalid option raises "invalid
	// option"; a missing mode is a string type error (C-boundary fallback '?').
	want := "true\ntrue\ntrue\n" +
		"false\tbad argument #2 to '?' (invalid option 'bogus')\n" +
		"false\tbad argument #2 to '?' (string expected, got no value)\n"
	if got != want {
		t.Errorf("setvbuf mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestIOFLines(t *testing.T) {
	p := withFixture(t, "a\nb\nc\n")
	got := runIO(t, `
local f = io.open("`+p+`")
for line in f:lines() do io.write(line, ";") end
print()
-- f:lines does NOT close the file (toclose=false): still open after the loop
print(io.type(f))
f:close()
print(io.type(f))
`)
	want := "a;b;c;\nfile\nclosed file\n"
	if got != want {
		t.Errorf("f:lines mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestIOInputOutputRebind(t *testing.T) {
	p := withFixture(t, "alpha\nbeta\n")
	got := runIO(t, `
io.input("`+p+`")
print(io.read("l"))
print(io.read("l"))
print(io.type(io.input()))
io.input(io.stdin)  -- restore
-- number arg coerced to string (lua_tostring): io.input(42) tries "42"
print(pcall(io.input, 42))
`)
	want := "alpha\nbeta\nfile\nfalse\tcannot open file '42' (No such file or directory)\n"
	if got != want {
		t.Errorf("input/output rebind mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestIOReadFormats(t *testing.T) {
	p := withFixture(t, "42 3.14 -7 0x1F 1e3\nrest\n")
	got := runIO(t, `
local f = io.open("`+p+`")
print(f:read("n"), f:read("n"), f:read("n"), f:read("n"), f:read("n"))
print(f:read("l"))
print(f:read("a"))
f:close()
-- read(0) probes (test_eof): content present -> "" (truthy)
local g = io.open("`+p+`")
print(g:read(3))
print(g:read(0) == "")
print(g:read(100))
g:close()
`)
	want := "42\t3.14\t-7\t31\t1000.0\n" +
		"\n" + // read("l") -> "" (the '\n' the last read("n") pushed back)
		"rest\n" + // read("a") -> the rest of the file
		"\n" + // print's newline
		"42 \n" + // read(3) -> "42 " (3 chars)
		"true\n" + // read(0) probes '3' -> "" (content present)
		"3.14 -7 0x1F 1e3\nrest\n" + // read(100) -> the rest (pushback '3' present)
		"\n" // print's newline
	if got != want {
		t.Errorf("read formats mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestIOToString(t *testing.T) {
	p := withFixture(t, "x\n")
	// The harness print fixture refuses reference kinds (no __tostring
	// dispatch in the fixtures), so call the metamethod directly — the same
	// path tostring(f) takes (B owns the print dispatch work).
	got := runIO(t, `
local f = io.open("`+p+`")
print((getmetatable(f).__tostring(f):gsub("0x%x+", "PTR")))
f:close()
print(getmetatable(f).__tostring(f))
`)
	want := "file (PTR)\nfile (closed)\n"
	if got != want {
		t.Errorf("tostring mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestIOPopenValidation(t *testing.T) {
	// A2: io.popen validates arguments (the official l_checkmodep grammar)
	// then raises the registered boundary (runtime.ErrUnimplemented — A3
	// replaces it with the exec spawn). The invalid-mode case raises a Lua
	// argerror BEFORE the boundary (catchable); a valid mode reaches the
	// boundary, which is a Go-level error that aborts the program (the
	// established unimplemented-surface pattern — string.dump and siblings).
	got := runIO(t, `
print(pcall(io.popen, "ls", "bogus"))
`)
	if got != "false\tbad argument #2 to 'io.popen' (invalid mode)\n" {
		t.Errorf("popen invalid-mode mismatch:\ngot:\n%q", got)
	}
	// A valid mode aborts with the registered boundary (a Go error, not a Lua
	// error — harness.Run surfaces it).
	var out bytes.Buffer
	err := harness.Run("io_popen.lua", `io.popen("echo hi")`, &out)
	if err == nil {
		t.Fatal("io.popen valid mode did not raise the unimplemented boundary")
	}
	if !strings.Contains(err.Error(), "io.popen") {
		t.Errorf("popen boundary error = %v, want it to name io.popen", err)
	}
}

func TestIOTypeErrors(t *testing.T) {
	got := runIO(t, `
print(pcall(io.open, true))
print(pcall(io.open, {}))
print(io.type(true))  -- checkany passes (arg present), testudata fails -> nil
`)
	// io.open(true) -> "string expected, got boolean" (C-boundary fallback);
	// io.open({}) -> table; io.type(true) -> nil (pushfail).
	want := "false\tbad argument #1 to 'io.open' (string expected, got boolean)\n" +
		"false\tbad argument #1 to 'io.open' (string expected, got table)\n" +
		"nil\n"
	if got != want {
		t.Errorf("type error mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestIOWriteMethodAndDefault(t *testing.T) {
	p := withFixture(t, "")
	got := runIO(t, `
-- f:write returns the handle (self); io.write returns the default output handle
local f = io.open("`+p+`", "w")
local r = f:write("x", 42, " ")
print(io.type(r) == "file", r == f)
f:close()
-- io.write to the default output (rebound to a file)
io.output("`+p+`")
io.write("bound ", 3.0, "\n")
io.close()
local g = io.open("`+p+`")
print(g:read("a"))
g:close()
io.output(io.stdout)
`)
	want := "true\ttrue\nbound 3\n\n"
	// f:write returns self (file); io.write writes "bound 3\n" to the rebound
	// output; reading it back yields "bound 3\n" (print adds the trailing newline
	// -> the blank line).
	if got != want {
		t.Errorf("write method/default mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}
