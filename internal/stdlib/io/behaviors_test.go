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
	"os"
	"path/filepath"
	stdruntime "runtime"
	"testing"

	"github.com/huism/golua54/tests/harness"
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
	// io.popen validates arguments (the official l_checkmodep grammar —
	// platform.PopenModeValid: POSIX exactly "r"/"w" liolib.c:89; Windows
	// "[rw][bt]?" liolib.c:67-71 — the invalid cases below fail on both)
	// before spawning. The invalid-mode case raises a Lua argerror
	// (catchable under a C-boundary pcall); a valid mode spawns through the
	// host shell channel and returns the handle. The golden holds on both
	// hosts (official captures: POSIX 2026-12-19; Windows — the MSVC-built
	// reference, probe ps6 2026-12-21: "exit 0" closes true/exit/0 under
	// cmd.exe).
	got := runIO(t, `
print(pcall(io.popen, "ls", "bogus"))
print(pcall(io.popen, "ls", "a"))
local h = io.popen("exit 0")
print(io.type(h))
print(h:close())
`)
	want := "false\tbad argument #2 to 'io.popen' (invalid mode)\n" +
		"false\tbad argument #2 to 'io.popen' (invalid mode)\n" +
		"file\ntrue\texit\t0\n"
	if got != want {
		t.Errorf("popen validation mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestIOPopen(t *testing.T) {
	if stdruntime.GOOS == "windows" {
		// KI-057 (the conversion program pending): the spawn itself is
		// mirrored now (the platform shell channel — cmd.exe verbatim,
		// exit passthrough, the COMSPEC NULL arm, probe ps6 2026-12-21),
		// but this golden's commands are POSIX-shell specific (cat/printf)
		// and the official's _popen "r" end folds CRLF->LF (text mode)
		// while golua54's raw pipe end carries CRLF until the conversion
		// program lands.
		t.Skip("KI-057: popen text-mode conversion pending; POSIX command goldens")
	}
	// Capture i10 (official 5.4.9): read mode, write mode, the execresult
	// close results, invalid modes, a failing command and a stderr-only
	// command. Children's inherited stdout is NOT asserted (it rides the test
	// binary's fd 1, not the harness buffer — the official capture shares one
	// descriptor; e.g. "cat" echoes "piped" there officially).
	got := runIO(t, `
local p = io.popen("echo hello")
print(p ~= nil, io.type(p))
print(p:read("a"))
print(p:close())
local q = io.popen("cat", "w")
q:write("piped\n")
print(q:close())
print(pcall(io.popen, "echo x", "a"))
print(pcall(io.popen, "echo x", "rw"))
local r = io.popen("exit 3")
print(r:close())
local s = io.popen("echo err 1>&2")
print(s:read("a"))
print(s:close())
`)
	want := "true\tfile\n" +
		"hello\n" + // read("a") -> "hello\n" + print's newline
		"\n" +
		"true\texit\t0\n" +
		"true\texit\t0\n" + // cat consumed "piped" (echoed to the inherited stdout)
		"false\tbad argument #2 to 'io.popen' (invalid mode)\n" +
		"false\tbad argument #2 to 'io.popen' (invalid mode)\n" +
		"nil\texit\t3\n" +
		"\n" + // s:read("a") -> "" (stdout empty; "err" went to stderr)
		"true\texit\t0\n"
	if got != want {
		t.Errorf("popen mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestIOPopenEdges(t *testing.T) {
	if stdruntime.GOOS == "windows" {
		// KI-057 (the conversion program pending) + the POSIX-only arms:
		// the spawn itself is mirrored now (the platform shell channel —
		// probe ps6 2026-12-21), but this golden mixes signal termination
		// (POSIX WIFSIGNALED), sh-specific commands (kill/printf/read), the
		// ESPIPE seek caliber (the official Windows pipe seek answers
		// bookkeeping success instead — registered non-mirror) and the
		// CRLF-folding read end.
		t.Skip("KI-057/POSIX arms: conversion pending, sh goldens, seek caliber non-mirror")
	}
	// Probe zz8 (official 5.4.9): signal termination, the EBADF directions,
	// seek, tostring, closed-handle reads, lines and a failing command. The
	// "w"-mode interaction (the child sees what we write) uses a file
	// side-channel: the official probe let the child echo to the inherited
	// stdout, which the harness buffer does not capture.
	sink := filepath.Join(t.TempDir(), "got.txt")
	got := runIO(t, `
-- 1. signal termination (the shell kills itself -> WIFSIGNALED)
local p = io.popen("kill -TERM $$")
print(p:close())
-- 2. read from a "w" popen (EBADF latches through ferror -> fileresult)
local q = io.popen("cat", "w")
print(pcall(q.read, q, "a"))
print(io.type(q))
q:close()
-- 3. write to an "r" popen (the g_write status arm -> fileresult)
local r = io.popen("echo x")
print(pcall(r.write, r, "y"))
print(io.type(r))
r:close()
-- 4. seek on popen (ESPIPE — the pipe end is not seekable)
local s = io.popen("echo x")
print(pcall(s.seek, s))
s:close()
-- 5. tostring on popen handle (pointer normalized)
local t = io.popen("echo x")
print((getmetatable(t).__tostring(t):gsub("0x%x+", "PTR")))
t:close()
-- 6. read after close (the bare tofile raise)
local u = io.popen("echo x")
u:close()
print(pcall(u.read, u, "a"))
-- 7. lines on popen (f:lines does not close)
local v = io.popen("printf 'a\\nb\\n'")
for line in v:lines() do io.write(line, "|") end
print()
v:close()
-- 8. failing command exit code
local w = io.popen("false")
print(w:close())
-- 9. "w" mode: the child reads what we write (file side-channel)
local z = io.popen("read x; echo $x > `+sink+`", "w")
z:write("hello\n")
print(z:close())
`)
	want := "nil\tsignal\t15\n" +
		"true\tnil\tBad file descriptor\t9\n" +
		"file\n" +
		"true\tnil\tBad file descriptor\t9\n" +
		"file\n" +
		"true\tnil\tIllegal seek\t29\n" +
		"file (PTR)\n" +
		"false\tattempt to use a closed file\n" +
		"a|b|\n" +
		"nil\texit\t1\n" +
		"true\texit\t0\n"
	if got != want {
		t.Errorf("popen edges mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
	// The "w"-mode child saw the write (zz8 #9: "got hello" via the official's
	// inherited stdout; here the child echoed it to the sink file instead —
	// echo appends the newline).
	data, err := os.ReadFile(sink)
	if err != nil {
		t.Fatalf("read sink: %v", err)
	}
	if string(data) != "hello\n" {
		t.Errorf("w-mode child saw %q, want %q", data, "hello\n")
	}
}

func TestIOWriteOnlyReadDirection(t *testing.T) {
	// The official fails every read on a write-only stream (a bare "w"/"a"
	// file mode, the io.stdout handle, the popen write end) — with the
	// hosts' calibers, both official captures: POSIX glibc sets EBADF 9
	// (i11_modes golden + zz8's read-from-"w"-popen arm); the Windows CRT
	// fails the mode check without setting errno — (nil, "(no extra
	// info)", 0) (probes ps3/ps4/ps6, 2026-12-21). golua54 mirrors both
	// through Stream.wo + platform.WoReadErrno. The popen child is a
	// silent command (its inherited stdout rides the test binary's fd 1,
	// not the harness buffer — the TestIOPopen capture note).
	// Slash form: the path is embedded into a Lua source string — a Windows
	// backslash path breaks the literal (invalid escape `\U`; the
	// TestOSRemoveRename note). Go's Windows file APIs accept "/" too.
	f := filepath.ToSlash(filepath.Join(t.TempDir(), "wo.txt"))
	got := runIO(t, `
local f = io.open("`+f+`", "w")
print(pcall(f.read, f, "a"))
f:close()
local o = io.output()
print(pcall(o.read, o, "a"))
local w = io.popen("exit 0", "w")
print(pcall(w.read, w, "a"))
print(w:close())
`)
	msg, en := "Bad file descriptor", "9"
	if stdruntime.GOOS == "windows" {
		msg, en = "(no extra info)", "0"
	}
	want := "true\tnil\t" + msg + "\t" + en + "\n" +
		"true\tnil\t" + msg + "\t" + en + "\n" +
		"true\tnil\t" + msg + "\t" + en + "\n" +
		"true\texit\t0\n"
	if got != want {
		t.Errorf("write-only read direction mismatch:\ngot:\n%q\nwant:\n%s", got, want)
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

// TestIOLightUserdataArm pins the official luaL_typeerror's light-userdata
// special case (lauxlib.c:199-200 — the message channel's "light userdata"
// spelling, distinct from the public type() name "userdata", ltm.c:30):
// debug.upvalueid's token (a LUA_TLIGHTUSERDATA value, lapi.c:1432-1451)
// passed to a string check must render "light userdata". Golden discipline:
// official 5.4.9 capture 2026-12-20 (reference build, byte-exact):
//
//	false	bad argument #1 to 'io.open' (string expected, got light userdata)
//
// Pre-convergence golua54 rendered the public name "userdata" here — the
// divergence the STD-011 sweep exposed (the io package's private typeName
// lacked the official special arm; its "no golua54 counterpart" comment
// predated STD-009's upvalueid token). Fixed by delegating to
// runtime.TypeArgName (the single source).
func TestIOLightUserdataArm(t *testing.T) {
	got := runIO(t, `
print(pcall(io.open, debug.upvalueid(math.random, 1)))
`)
	want := "false\tbad argument #1 to 'io.open' (string expected, got light userdata)\n"
	if got != want {
		t.Errorf("light userdata arm mismatch:\ngot:\n%q\nwant:\n%q", got, want)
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

func TestIOLibErrorBranches(t *testing.T) {
	if stdruntime.GOOS == "windows" {
		// The directory-read arm's golden is a POSIX capture (the official
		// opens the dir and the read fails "Is a directory"). On Windows
		// the official now fails at OPEN with the CRT EACCES 13 (empirical
		// 2026-12-21, the MSVC-built reference) and golua54 mirrors it
		// through the platform directory arm — the branch's Windows
		// decoration shape needs a fresh capture before this battery runs
		// two-sided (test-redo batch; KI-053's premise is superseded).
		t.Skip("POSIX errno caliber pinned on linux/darwin; Windows capture pending")
	}
	// zz9 (official 5.4.9): the error branches the i01-i13 battery does not
	// reach — the lines-on-directory read error (io_readline's n>1 raise,
	// liolib.c:650, WITHOUT closing — the handle rides GC), the
	// iterator-on-closed-file arm, the flush-after-closed-default raise, the
	// read-size coercion arms (g_read's LUA_TNUMBER gate: a numeric string
	// is a FORMAT, not a size) and the MAXARGLINE 4-result protocol.
	dir := t.TempDir()
	fixture := filepath.Join(dir, "data.txt")
	if err := os.WriteFile(fixture, []byte("alpha\n"), 0644); err != nil {
		t.Fatal(err)
	}
	nums := filepath.Join(dir, "nums.txt")
	if err := os.WriteFile(nums, []byte("42\n"), 0644); err != nil {
		t.Fatal(err)
	}
	wo7 := filepath.Join(dir, "wo7.txt")
	got := runIO(t, `
local ok, err = pcall(function()
  for l in io.lines("`+dir+`") do end
end)
print(ok, err)
local f = io.open("`+fixture+`")
local it = f:lines()
f:close()
print(pcall(it))
io.output("`+wo7+`")
io.close()
print(pcall(io.flush))
io.output(io.stdout)
local g = io.open("`+nums+`")
print(pcall(g.read, g, 2.5))
print(pcall(g.read, g, "3"))
print(pcall(g.read, g, "abc"))
g:close()
local it2, st2, ctrl2, fh2 = io.lines("`+fixture+`", "l", "l", "l", "l", "l",
  "l", "l", "l", "l", "l", "l", "l", "l", "l", "l", "l", "l", "l", "l",
  "l", "l", "l", "l", "l", "l")
print(type(it2), st2, ctrl2, io.type(fh2))
fh2:close()
`)
	// The (a) decoration is the official's shape (zz9.lua:5: Is a directory —
	// the for statement's line under the chunk name runIO assigns); the exact
	// line number follows this source's layout.
	want := "false\tio_behaviors.lua:3: Is a directory\n" +
		"false\tfile is already closed\n" +
		"false\tdefault output file is closed\n" +
		"false\tbad argument #2 to '?' (number has no integer representation)\n" +
		"false\tbad argument #2 to '?' (invalid format)\n" +
		"true\t42\n" + // read("abc") -> "42\n" + print's newline
		"\n" +
		"function\tnil\tnil\tfile\n"
	if got != want {
		t.Errorf("error branches mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}
