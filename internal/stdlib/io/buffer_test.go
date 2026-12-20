package iolib_test

// CONF-001 io write-buffering battery: the C-stdio model golua54's file
// handles mirror (Stream.write/writeRaw/flushBuf/bufSize, the ro direction
// flag). The model was probe-verified against glibc on the reference host
// (2026-12-19 — the /tmp/setvbuf*, /tmp/popenbuf*, /tmp/updswitch* C
// batteries), and every expectation below is the official 5.4.9 binary's own
// output for the same program (/tmp/bufgold.lua, /tmp/iobuf_edges.lua —
// differential-identical under both binaries, rc=0; the official files.lua
// buffer block at :669-694 passes end-to-end).
//
// The overflow sections assert portable invariants instead of the exact
// width: the effective buffer width is st_blksize for regular files (4096 on
// the reference host) and BUFSIZ=8192 elsewhere (the Windows stat backend
// carries no block size — platform.FileBlksize's false arm), so the
// visible-before-close count is host-dependent; the exact 4096 is pinned by
// the differential golden run, not here. Any power-of-two width <= 5000
// flushes a multiple of itself and leaves 5000 mod width pending (< 5000
// visible); any width > 5000 leaves everything pending (0 visible).

import (
	"path/filepath"
	stdruntime "runtime"
	"strconv"
	"strings"
	"testing"
)

// bufPath returns a fresh path inside t.TempDir for the battery's files.
func bufPath(t *testing.T, name string) string {
	t.Helper()
	// Slash form: every buffer test embeds the path into Lua source
	// strings — a Windows backslash path breaks the Lua literal (invalid
	// escape `\U`; CI windows run 50626493169). Go's Windows file APIs
	// accept "/" as well.
	return filepath.ToSlash(filepath.Join(t.TempDir(), name))
}

// bufLineInt extracts the integer printed after a "TAG\t" line of the output.
func bufLineInt(t *testing.T, got, tag string) int {
	t.Helper()
	for _, line := range strings.Split(got, "\n") {
		parts := strings.SplitN(line, "\t", 2)
		if len(parts) == 2 && parts[0] == tag {
			n, err := strconv.Atoi(strings.TrimSpace(parts[1]))
			if err != nil {
				t.Fatalf("parse %s line %q: %v", tag, line, err)
			}
			return n
		}
	}
	t.Fatalf("%s line missing from output:\n%s", tag, got)
	return 0
}

func TestIOBufferDefaultFull(t *testing.T) {
	// Golden section 1: the default full buffering — a pending write is
	// invisible to a second handle until close flushes it (the files.lua:671
	// -678 shape: "full buffer; output not written yet").
	path := bufPath(t, "bg1")
	got := runIO(t, `
local f = assert(io.open("`+path+`", "w"))
local fr = assert(io.open("`+path+`", "r"))
f:write("x")
print("1a", "[" .. fr:read("a") .. "]")
f:close()
fr:seek("set")
print("1b", "[" .. fr:read("a") .. "]")
fr:close()
`)
	want := "1a\t[]\n1b\t[x]\n"
	if got != want {
		t.Errorf("default-full mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestIOBufferExplicitFull(t *testing.T) {
	// Golden section 2: an explicit setvbuf("full", 2000) still buffers —
	// the size argument never reaches the width (glibc ignores it with
	// buf == NULL; the official always passes NULL, liolib.c:731).
	path := bufPath(t, "bg2")
	got := runIO(t, `
local f = assert(io.open("`+path+`", "w"))
local fr = assert(io.open("`+path+`", "r"))
print("2set", f:setvbuf("full", 2000))
f:write("x")
print("2a", "[" .. fr:read("a") .. "]")
f:close()
fr:seek("set")
print("2b", "[" .. fr:read("a") .. "]")
fr:close()
`)
	want := "2set\ttrue\n2a\t[]\n2b\t[x]\n"
	if got != want {
		t.Errorf("explicit-full mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestIOBufferUnbuffered(t *testing.T) {
	// Golden section 3: setvbuf("no") — direct I/O, the write is on disk at
	// once (the files.lua:679-683 shape: "no buffer; output is ready").
	path := bufPath(t, "bg3")
	got := runIO(t, `
local f = assert(io.open("`+path+`", "w"))
local fr = assert(io.open("`+path+`", "r"))
print("3set", f:setvbuf("no"))
f:write("x")
fr:seek("set")
print("3a", "[" .. fr:read("a") .. "]")
f:close(); fr:close()
`)
	want := "3set\ttrue\n3a\t[x]\n"
	if got != want {
		t.Errorf("unbuffered mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestIOBufferLine(t *testing.T) {
	// Golden section 4 (the files.lua:685-691 shape): line mode. "x" stays
	// pending (no '\n'); fr:seek("set",1) parks the reader at EOF of the
	// one-byte file; write("a\n") line-flushes the ENTIRE accumulated buffer
	// ("x" + "a\n") in one O_APPEND write — the disk becomes "xxa\n"; the
	// reader at position 1 then sees "xa\n".
	path := bufPath(t, "bg4")
	got := runIO(t, `
local f0 = assert(io.open("`+path+`", "w")); f0:write("x"); f0:close()
local fr = assert(io.open("`+path+`", "r"))
local f = assert(io.open("`+path+`", "a"))
print("4set", f:setvbuf("line"))
f:write("x")
print("4seek", fr:seek("set", 1))
print("4a", "[" .. fr:read("a") .. "]")
f:write("a\n"); f:seek("set", 1)
print("4b", "[" .. fr:read("a") .. "]")
f:close(); fr:close()
`)
	want := "4set\ttrue\n4seek\t1\n4a\t[]\n4b\t[xa\n]\n"
	if got != want {
		t.Errorf("line-mode mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestIOBufferSeekFlush(t *testing.T) {
	// Golden section 5: glibc's fseek flushes the pending buffer before
	// repositioning (probe seekflush: buffered bytes reached the disk at the
	// seek, before any close).
	path := bufPath(t, "bg5")
	got := runIO(t, `
local f = assert(io.open("`+path+`", "w"))
local fr = assert(io.open("`+path+`", "r"))
f:setvbuf("full", 2000)
f:write("x")
print("5seek", f:seek("set", 0))
print("5a", "[" .. fr:read("a") .. "]")
f:close(); fr:close()
`)
	want := "5seek\t0\n5a\t[x]\n"
	if got != want {
		t.Errorf("seek-flush mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestIOBufferExplicitFlush(t *testing.T) {
	// Golden section 6: f:flush() writes the pending buffer (f_flush,
	// liolib.c:744-748 — the real fileresult(fflush) channel).
	path := bufPath(t, "bg6")
	got := runIO(t, `
local f = assert(io.open("`+path+`", "w"))
local fr = assert(io.open("`+path+`", "r"))
f:setvbuf("full", 2000)
f:write("x")
print("6flush", f:flush())
print("6a", "[" .. fr:read("a") .. "]")
f:close(); fr:close()
`)
	want := "6flush\ttrue\n6a\t[x]\n"
	if got != want {
		t.Errorf("explicit-flush mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestIOBufferOverflow(t *testing.T) {
	// Golden section 7: a 5000-byte write past the effective width. glibc's
	// fill loop flushes size-bounded chunks and keeps the remainder pending
	// (probe: 5000 into a 4096 width left 904 pending; 9000 left 808). The
	// exact visible count is host-dependent (st_blksize / BUFSIZ — see the
	// package note); the invariants are: the remainder keeps the
	// visible count under 5000 before close, and close flushes everything.
	path := bufPath(t, "bg7")
	got := runIO(t, `
local f = assert(io.open("`+path+`", "w"))
local fr = assert(io.open("`+path+`", "r"))
f:write(string.rep("z", 5000))
print("7a", #fr:read("a"))
f:close()
fr:seek("set")
print("7b", #fr:read("a"))
fr:close()
`)
	if n := bufLineInt(t, got, "7a"); !(n < 5000) {
		t.Errorf("7a = %d: the buffer held no remainder; want < 5000 visible "+
			"(the width flushes a multiple of itself, or nothing above 5000)\n%s", n, got)
	}
	if n := bufLineInt(t, got, "7b"); n != 5000 {
		t.Errorf("7b = %d, want 5000 (close flushes the remainder)\n%s", n, got)
	}
}

func TestIOBufferSwitchToNo(t *testing.T) {
	// Golden section 8: glibc's setvbuf flushes the pending buffer when the
	// switch moves a buffered handle to unbuffered (probe setvbufpend: a
	// pending "xy" was visible right after setvbuf(_IONBF)).
	path := bufPath(t, "bg8")
	got := runIO(t, `
local f = assert(io.open("`+path+`", "w"))
local fr = assert(io.open("`+path+`", "r"))
f:setvbuf("full", 2000)
f:write("x")
print("8set", f:setvbuf("no"))
print("8a", "[" .. fr:read("a") .. "]")
f:close(); fr:close()
`)
	want := "8set\ttrue\n8a\t[x]\n"
	if got != want {
		t.Errorf("switch-to-no mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestIOBufferSetvbufSizeIgnored(t *testing.T) {
	// Golden section 9: the size argument is behaviorally dead (glibc
	// ignores it with buf == NULL — the official's shape). A size-100
	// request still buffers at the st_blksize width: had the size been
	// honored, the 5000-byte write would have flushed everything (50
	// 100-byte chunks) and the visible count would read 5000.
	path := bufPath(t, "bg9")
	got := runIO(t, `
local f = assert(io.open("`+path+`", "w"))
local fr = assert(io.open("`+path+`", "r"))
print("9set", f:setvbuf("full", 100))
f:write(string.rep("z", 5000))
print("9a", #fr:read("a"))
f:close(); fr:close()
`)
	if n := bufLineInt(t, got, "9a"); !(n < 5000) {
		t.Errorf("9a = %d: the requested size reached the width (all 5000 "+
			"flushed); glibc's NULL-buf shape must ignore it\n%s", n, got)
	}
}

func TestIOBufferEdges(t *testing.T) {
	if stdruntime.GOOS == "windows" {
		// The A arm pins the POSIX EBADF caliber: a read-only handle's
		// write fails with 9 "Bad file descriptor". On Windows golua's
		// direction pre-check answers the Go platform constant
		// (syscall.EBADF = 536870921 — probe-verified 2026-12-20),
		// rendered "Unknown error 536870921"; the official MSVC CRT
		// caliber has no verifiable Windows capture (registered
		// boundary: KI-053). The B/C/D arms are platform-neutral but
		// share this single script and golden.
		t.Skip("POSIX EBADF caliber pinned on linux/darwin (KI-053)")
	}
	// The /tmp/iobuf_edges.lua golden (differential-identical under both
	// binaries): the direction rule (a read-only handle fails every write
	// immediately with EBADF — glibc probe popenbuf2), the print/stdout
	// separation under an io.output(file) rebind (print keeps the stdout
	// channel — the registered write-through simplification for standard
	// handles), the io.flush default-output channel, and the setvbuf
	// argument-error parity (lauxlib.c:372's "invalid option '%s'" and the
	// optinteger "number expected" arm).
	a := bufPath(t, "iobA")
	b := bufPath(t, "iobB")
	c := bufPath(t, "iobC")
	d := bufPath(t, "iobD")
	got := runIO(t, `
local f = assert(io.open("`+a+`", "w")); f:write("seed"); f:close()
local r = assert(io.open("`+a+`", "r"))
print("A", pcall(r.write, r, "x"))
r:close()

io.output(assert(io.open("`+b+`", "w")))
io.write("x")
print("y")
io.close()
local fb = assert(io.open("`+b+`", "r"))
print("B-file", "[" .. fb:read("a") .. "]")
fb:close()
print("B-stdout-end")

io.output(assert(io.open("`+c+`", "w")))
io.write("x")
print("C-flush", io.flush())
local fc = assert(io.open("`+c+`", "r"))
print("C-vis", "[" .. fc:read("a") .. "]")
io.close()
fc:close()

local fd = assert(io.open("`+d+`", "w"))
print("D1", pcall(fd.setvbuf, fd))
print("D2", pcall(fd.setvbuf, fd, nil))
print("D3", pcall(fd.setvbuf, fd, "x"))
print("D4", pcall(fd.setvbuf, fd, "full", 0))
print("D5", pcall(fd.setvbuf, fd, "full", "sz"))
fd:close()
print("edges-done")
`)
	want := "A\ttrue\tnil\tBad file descriptor\t9\n" +
		"y\n" +
		"B-file\t[x]\n" +
		"B-stdout-end\n" +
		"C-flush\ttrue\n" +
		"C-vis\t[x]\n" +
		"D1\tfalse\tbad argument #2 to '?' (string expected, got no value)\n" +
		"D2\tfalse\tbad argument #2 to '?' (string expected, got nil)\n" +
		"D3\tfalse\tbad argument #2 to '?' (invalid option 'x')\n" +
		"D4\ttrue\ttrue\n" +
		"D5\tfalse\tbad argument #3 to '?' (number expected, got string)\n" +
		"edges-done\n"
	if got != want {
		t.Errorf("edges mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

// TestIOBufferStdHandleWriteThrough pins the registered simplification: the
// standard host channels never buffer (Stream.write's host arm) — an io.write
// on the default stdout lands in the harness channel immediately, in order
// with print (both ride the State's stdout slot). The official's stdout FILE*
// is a host-owned stream golua54 cannot buffer on the host side; the capture
// ordering is conformance-observably identical. A buffering stdout would emit
// "dout\nst" instead (the pending "st" surfacing only at the exit flush).
func TestIOBufferStdHandleWriteThrough(t *testing.T) {
	got := runIO(t, `
io.write("st")
print("dout")
`)
	want := "stdout\n"
	if got != want {
		t.Errorf("write-through mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}
}
