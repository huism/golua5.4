package loader

// Unit battery for the loader's pure helpers and file-error arms — the
// coverage the end-to-end probe battery cannot reach (internal permission
// states, the shebang-to-EOF branch, the binary-signature mode rejection, the
// LoadFile read-error arm). Each expectation traces to the official source
// cited in the function docs; the file-error shapes are the errfile rendering
// (lauxlib.c:750-759) verified against the reference build's strerror strings.

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	stdruntime "runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/huism/golua54/internal/platform"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

func TestInitialPortion(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		// No BOM, no shebang: the source is kept verbatim.
		{"no-comment", "return 1", "return 1"},
		// Shebang line collapses to a single '\n' placeholder so the code stays
		// on its original FILE line (loadfilex:814-815).
		{"shebang", "#!/usr/bin/lua\nreturn 1", "\nreturn 1"},
		// Shebang that runs to EOF (no trailing '\n'): just the placeholder.
		{"shebang-EOF", "#!/usr/bin/lua", "\n"},
		// A comment line ending exactly at the newline: c = EOF, placeholder
		// only (loadfilex:825-826 drops the EOF character).
		{"comment-newline-EOF", "#!/x\n", "\n"},
		// A complete UTF-8 BOM is stripped (skipBOM, lauxlib.c:768-774).
		{"bom", "\xEF\xBB\xBFreturn 1", "return 1"},
		// BOM followed by a shebang: both are consumed.
		{"bom-shebang", "\xEF\xBB\xBF#!/x\ny", "\ny"},
		// An INCOMPLETE BOM is left in place so the parser rejects it (no chunk
		// can start with a bare 0xEF).
		{"incomplete-bom-2", "\xEF\xBB", "\xEF\xBB"},
		{"incomplete-bom-1", "\xEF", "\xEF"},
		{"empty", "", ""},
		// Binary file with NO comment: the signature is the first valid
		// character (loadfilex:816) — kept verbatim.
		{"binary-no-comment", "\x1bLuaT\r\n\x1a", "\x1bLuaT\r\n\x1a"},
		// files.lua:572-579 ("loading binary file with initial comment",
		// CONF-001): the comment line is dropped and the source starts at the
		// signature — the '\n' placeholder never survives into a binary chunk
		// (loadfilex:816-817). The official comment carries a NUL before its
		// newline; the scan stops at the '\n' regardless.
		{"binary-after-comment", "#c\x00\n\x1bLuaT\r\n\x1a", "\x1bLuaT\r\n\x1a"},
		{"bom-binary-after-comment", "\xEF\xBB\xBF#!/x\n\x1bLua", "\x1bLua"},
		// An ESC INSIDE the comment line is not the signature: c is the byte
		// AFTER the comment (loadfilex:814), so the file stays text.
		{"esc-inside-comment", "#\x1bnot-the-signature\nreturn 1", "\nreturn 1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := string(initialPortion([]byte(c.in))); got != c.want {
				t.Errorf("initialPortion(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

func TestCheckmode(t *testing.T) {
	cases := []struct {
		name    string
		mode    string
		kind    byte
		kindNam string
		wantMsg string
		wantBad bool
	}{
		// NULL mode (ModeNil) skips the check entirely (ldo.c:1010).
		{"null-mode", ModeNil, 't', "text", "", false},
		// "bt" accepts both kinds.
		{"default-text", ModeDefault, 't', "text", "", false},
		{"default-binary", ModeDefault, 'b', "binary", "", false},
		// A mode lacking the wanted kind character is rejected.
		{"text-rejects-binary", "t", 'b', "binary", "attempt to load a binary chunk (mode is 't')", true},
		{"binary-rejects-text", "b", 't', "text", "attempt to load a text chunk (mode is 'b')", true},
		// The empty string is NOT the NULL sentinel: strchr("", 't') == NULL
		// rejects it (the ModeNil doc's pathological edge).
		{"empty-rejects-text", "", 't', "text", "attempt to load a text chunk (mode is '')", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			msg, bad := checkmode(c.mode, c.kind, c.kindNam)
			if bad != c.wantBad || msg != c.wantMsg {
				t.Errorf("checkmode(%q, %q) = (%q, %v), want (%q, %v)",
					c.mode, string(c.kind), msg, bad, c.wantMsg, c.wantBad)
			}
		})
	}
}

// TestLoadBinaryModeRejection covers the binary-signature + mode check that
// runs BEFORE the undump: a chunk carrying 0x1b with a text-only mode is
// rejected by checkmode (ldo.c:1021-1029 checks the mode first), never
// reaching bytecode.Undump.
func TestLoadBinaryModeRejection(t *testing.T) {
	L := runtime.NewState()
	src := "\x1bLua\x0d" // binary signature + junk
	fn, errObj, gerr := Load(L, src, "=test", "t", L.Globals().Wrap())
	if gerr != nil {
		t.Fatalf("Load: %v", gerr)
	}
	if !fn.IsNil() {
		t.Errorf("binary chunk with mode 't' loaded a function (%v); want nil", fn)
	}
	want := "attempt to load a binary chunk (mode is 't')"
	if got := errObj.Str(); got != want {
		t.Errorf("mode-rejection message = %q, want %q", got, want)
	}
}

// TestLoadFileErrorArms covers the errfile shapes (lauxlib.c:750-759, 833) and
// the strerror rendering for the open/read failure paths.
// windowsErrnoSkip guards the arms whose goldens pin POSIX errno
// renderings. Go surfaces raw win32 codes on Windows and the official
// MSVC CRT caliber differs (no ENAMETOOLONG/EISDIR/ENOTDIR; divergent
// message text) — no verifiable official Windows capture exists
// (registered boundary: docs/compatibility/platform.md, KI-053).
// Interop ground truth 2026-12-20 (windows builds under WSL interop):
// dir-read fails at OPEN with win32 1, file-component 3, over-length
// name 123, symlink-loop 1921 on the CI runner, a chmod-0 file opens
// for reading (read-only does not block reads), geteuid is -1 — while
// the ENOENT family coincidentally matches win32 2 and stays pinned.
func windowsErrnoSkip(t *testing.T) {
	t.Helper()
	if stdruntime.GOOS == "windows" {
		t.Skip("platform-specific error scenario pinned on linux/darwin (KI-053 registered boundary); Windows win32 caliber has no verifiable official capture")
	}
}

func TestLoadFileErrorArms(t *testing.T) {
	L := runtime.NewState()
	env := L.Globals().Wrap()

	t.Run("missing-file", func(t *testing.T) {
		name := filepath.Join(t.TempDir(), "no_such_file.lua")
		fn, errObj, gerr := LoadFile(L, name, ModeNil, env)
		if gerr != nil {
			t.Fatalf("LoadFile: %v", gerr)
		}
		if !fn.IsNil() {
			t.Errorf("missing file loaded a function (%v); want nil", fn)
		}
		want := "cannot open " + name + ": No such file or directory"
		if got := errObj.Str(); got != want {
			t.Errorf("errfile = %q, want %q", got, want)
		}
	})

	t.Run("directory-read-error", func(t *testing.T) {
		// The two hosts fail a directory target at different points
		// (official captures: POSIX probe 2026-12-18, MSVC-built Windows
		// reference 2026-12-21). POSIX: os.Open on a directory SUCCEEDS;
		// io.ReadAll then fails with EISDIR (a PathError-carrying
		// syscall.Errno 21), hitting the errfile("read") arm
		// (lauxlib.c:833) and the table's glibc string — the official
		// renders "cannot read <dir>: Is a directory" the same way (fopen
		// succeeds on a directory, fread fails EISDIR). Windows: the
		// official's fopen fails at OPEN with the CRT EACCES 13
		// "Permission denied"; golua54 mirrors it through the platform
		// directory arm (opentarget_windows.go) before the Go open.
		dir := t.TempDir()
		fn, errObj, gerr := LoadFile(L, dir, ModeNil, env)
		if gerr != nil {
			t.Fatalf("LoadFile: %v", gerr)
		}
		if !fn.IsNil() {
			t.Errorf("directory loaded a function (%v); want nil", fn)
		}
		var want string
		if stdruntime.GOOS == "windows" {
			want = "cannot open " + dir + ": Permission denied"
		} else {
			want = "cannot read " + dir + ": Is a directory"
		}
		if got := errObj.Str(); got != want {
			t.Errorf("errfile = %q, want %q", got, want)
		}
	})

	t.Run("permission-denied", func(t *testing.T) {
		windowsErrnoSkip(t)
		if os.Geteuid() == 0 {
			t.Skip("root bypasses file permission bits")
		}
		f, err := os.CreateTemp(t.TempDir(), "noperm")
		if err != nil {
			t.Fatalf("create temp: %v", err)
		}
		name := f.Name()
		f.WriteString("x =\n")
		f.Close()
		if err := os.Chmod(name, 0); err != nil {
			t.Fatalf("chmod: %v", err)
		}
		fn, errObj, gerr := LoadFile(L, name, ModeNil, env)
		if gerr != nil {
			t.Fatalf("LoadFile: %v", gerr)
		}
		if !fn.IsNil() {
			t.Errorf("unreadable file loaded a function (%v); want nil", fn)
		}
		want := "cannot open " + name + ": Permission denied"
		if got := errObj.Str(); got != want {
			t.Errorf("errfile = %q, want %q", got, want)
		}
	})

	// The rare-errno errfile arms (KI-032 closure) pin the full official
	// message shape end to end (reference-build captures 2026-12-18).
	t.Run("symlink-loop", func(t *testing.T) {
		windowsErrnoSkip(t)
		dir := t.TempDir()
		loop := filepath.Join(dir, "loop")
		if err := os.Symlink("loop", loop); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		fn, errObj, gerr := LoadFile(L, loop, ModeNil, env)
		if gerr != nil {
			t.Fatalf("LoadFile: %v", gerr)
		}
		if !fn.IsNil() {
			t.Errorf("symlink loop loaded a function (%v); want nil", fn)
		}
		want := "cannot open " + loop + ": Too many levels of symbolic links"
		if got := errObj.Str(); got != want {
			t.Errorf("errfile = %q, want %q", got, want)
		}
	})

	t.Run("not-dir-component", func(t *testing.T) {
		windowsErrnoSkip(t)
		dir := t.TempDir()
		regular := filepath.Join(dir, "regular")
		if err := os.WriteFile(regular, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		name := regular + "/sub"
		fn, errObj, gerr := LoadFile(L, name, ModeNil, env)
		if gerr != nil {
			t.Fatalf("LoadFile: %v", gerr)
		}
		if !fn.IsNil() {
			t.Errorf("ENOTDIR path loaded a function (%v); want nil", fn)
		}
		want := "cannot open " + name + ": Not a directory"
		if got := errObj.Str(); got != want {
			t.Errorf("errfile = %q, want %q", got, want)
		}
	})

	t.Run("name-too-long", func(t *testing.T) {
		windowsErrnoSkip(t)
		name := filepath.Join(t.TempDir(), strings.Repeat("a", 300))
		fn, errObj, gerr := LoadFile(L, name, ModeNil, env)
		if gerr != nil {
			t.Fatalf("LoadFile: %v", gerr)
		}
		if !fn.IsNil() {
			t.Errorf("ENAMETOOLONG path loaded a function (%v); want nil", fn)
		}
		want := "cannot open " + name + ": File name too long"
		if got := errObj.Str(); got != want {
			t.Errorf("errfile = %q, want %q", got, want)
		}
	})
}

func TestStrerror(t *testing.T) {
	t.Run("not-exist", func(t *testing.T) {
		_, err := os.Open(filepath.Join(t.TempDir(), "no_such_file"))
		if got := strerror(err); got != "No such file or directory" {
			t.Errorf("strerror(not-exist) = %q, want %q", got, "No such file or directory")
		}
	})

	t.Run("is-dir", func(t *testing.T) {
		windowsErrnoSkip(t)
		dir := t.TempDir()
		f, err := os.Open(dir)
		if err != nil {
			t.Fatalf("open dir: %v", err)
		}
		_, rerr := io.ReadAll(f)
		f.Close()
		if rerr == nil {
			t.Fatal("expected a read error on a directory")
		}
		if got := strerror(rerr); got != "Is a directory" {
			t.Errorf("strerror(is-dir) = %q, want %q", got, "Is a directory")
		}
	})

	t.Run("permission", func(t *testing.T) {
		windowsErrnoSkip(t)
		if os.Geteuid() == 0 {
			t.Skip("root bypasses file permission bits")
		}
		f, err := os.CreateTemp(t.TempDir(), "noperm")
		if err != nil {
			t.Fatalf("create temp: %v", err)
		}
		name := f.Name()
		f.Close()
		if err := os.Chmod(name, 0); err != nil {
			t.Fatalf("chmod: %v", err)
		}
		_, oerr := os.Open(name)
		if oerr == nil {
			t.Fatal("expected an open error on a 0-permission file")
		}
		if got := strerror(oerr); got != "Permission denied" {
			t.Errorf("strerror(permission) = %q, want %q", got, "Permission denied")
		}
	})

	// The rare-errno arms (KI-032 closure) pin the official capture set: the
	// reference build's errfile renderings, probed 2026-12-18 (symlink loop /
	// file-component path / 300-char component) and the host glibc's C
	// strerror(3) strings for the table range.
	t.Run("eloop", func(t *testing.T) {
		windowsErrnoSkip(t)
		dir := t.TempDir()
		loop := filepath.Join(dir, "loop")
		if err := os.Symlink("loop", loop); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		_, err := os.Open(loop)
		if err == nil {
			t.Fatal("expected an open error on a symlink loop")
		}
		if got := strerror(err); got != "Too many levels of symbolic links" {
			t.Errorf("strerror(eloop) = %q, want %q", got, "Too many levels of symbolic links")
		}
	})

	t.Run("not-dir", func(t *testing.T) {
		windowsErrnoSkip(t)
		dir := t.TempDir()
		regular := filepath.Join(dir, "regular")
		if err := os.WriteFile(regular, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := os.Open(regular + "/sub")
		if err == nil {
			t.Fatal("expected an open error through a file component")
		}
		if got := strerror(err); got != "Not a directory" {
			t.Errorf("strerror(not-dir) = %q, want %q", got, "Not a directory")
		}
	})

	t.Run("name-too-long", func(t *testing.T) {
		windowsErrnoSkip(t)
		_, err := os.Open(filepath.Join(t.TempDir(), strings.Repeat("a", 300)))
		if err == nil {
			t.Fatal("expected an open error on a 300-char component")
		}
		if got := strerror(err); got != "File name too long" {
			t.Errorf("strerror(name-too-long) = %q, want %q", got, "File name too long")
		}
	})

	t.Run("unknown-errno", func(t *testing.T) {
		// A number outside the table takes the host's own fallback
		// rendering (platform.UnknownErrno — C probes: glibc strerror(999)
		// = "Unknown error 999", macOS = "Unknown error: 999" with the
		// colon, the UCRT = a bare "Unknown error", 2026-12-18/20/21).
		want := platform.UnknownErrno(999)
		if got := strerror(syscall.Errno(999)); got != want {
			t.Errorf("strerror(999) = %q, want %q", got, want)
		}
	})

	t.Run("synthetic-fallback", func(t *testing.T) {
		// A synthetic Go error (no Errno) has no official counterpart — the
		// loader's file operations always carry one — and keeps its Go text
		// (documented caliber, docs/compatibility/package.md).
		err := errors.New("synthetic failure")
		if got := strerror(err); got != "synthetic failure" {
			t.Errorf("strerror(synthetic) = %q, want %q", got, "synthetic failure")
		}
	})
}

// chunkReader builds a native reader that hands out the queued chunks in
// order (EOF pushes nil after the queue is exhausted) and counts the calls —
// the generic_reader protocol (lbaselib.c:370-384) on the Go side.
func chunkReader(chunks ...string) (value.Value, *int) {
	calls := 0
	i := 0
	fn := runtime.WrapFunction(&runtime.Function{
		Native: func(L *runtime.State) (int, error) {
			calls++
			if i >= len(chunks) {
				_ = L.Push(value.Nil())
				return 1, nil
			}
			c := chunks[i]
			i++
			_ = L.Push(value.Str(c))
			return 1, nil
		},
	})
	return fn, &calls
}

// TestLoadReaderStreamed covers the incremental reader pump (the KI-031
// closure): the fill call counts around a parse error and EOF, the
// empty-string EOZ arm, the number coercion, the reader raise unwinding
// (balanced state — the p31 discipline), the Go-level failure recording,
// the bad-kind rejection, and the first-byte binary dispatch through the
// reader path. The end-to-end shapes are pinned by the p36/p31 batteries.
func TestLoadReaderStreamed(t *testing.T) {
	newState := func() *runtime.State {
		return runtime.NewState()
	}

	t.Run("well-formed-count", func(t *testing.T) {
		L := newState()
		reader, calls := chunkReader("return ", "42")
		top, frames := L.Top(), L.FrameCount()
		fn, errObj, gerr := LoadReader(L, reader, "(load)", ModeDefault, L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("LoadReader: %v", gerr)
		}
		if fn.IsNil() {
			t.Errorf("fn = nil, errObj = %v; want a loaded program", errObj)
		}
		if *calls != 3 { // two chunks + the nil EOF call
			t.Errorf("reader calls = %d, want 3", *calls)
		}
		if L.Top() != top || L.FrameCount() != frames {
			t.Errorf("state not balanced: top %d/%d, frames %d/%d", L.Top(), top, L.FrameCount(), frames)
		}
	})

	t.Run("empty-string-is-eof", func(t *testing.T) {
		// The official lzio.c:31-32 maps size==0 to EOZ: an empty first
		// chunk ends the stream — the reader is never called again (probe
		// p36 s2) and the empty program loads.
		L := newState()
		reader, calls := chunkReader("")
		fn, errObj, gerr := LoadReader(L, reader, "(load)", ModeDefault, L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("LoadReader: %v", gerr)
		}
		if fn.IsNil() {
			t.Errorf("fn = nil, errObj = %v; want the empty program", errObj)
		}
		if *calls != 1 {
			t.Errorf("reader calls = %d, want 1 (empty = EOZ)", *calls)
		}
	})

	t.Run("parse-error-stops-reader", func(t *testing.T) {
		// A never-nil reader whose FIRST chunk ends in a parse error: the
		// erroring token's two-char check peeks past the chunk end (one more
		// fill runs), then the error stops the reader at once (probe p36
		// s5 / p22 case 1 — drain-then-parse kept draining and hung).
		L := newState()
		reader, calls := chunkReader("x = =", "return 1", "return 1", "return 1", "return 1")
		// "=(load)" is the official load() default chunkname (the '=' marker
		// makes luaO_chunkid render it as "(load)"; a bare "(load)" would
		// render "[string \"(load)\"]" — the official's unmarked-string form).
		fn, errObj, gerr := LoadReader(L, reader, "=(load)", ModeDefault, L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("LoadReader: %v", gerr)
		}
		if !fn.IsNil() {
			t.Errorf("fn = %v; want nil on a parse error", fn)
		}
		want := "(load):1: unexpected symbol near '='"
		if got := errObj.Str(); got != want {
			t.Errorf("errObj = %q, want %q", got, want)
		}
		if *calls != 2 {
			t.Errorf("reader calls = %d, want 2 (the error stops the pump)", *calls)
		}
	})

	t.Run("reader-raise-unwinds", func(t *testing.T) {
		// A raise from the reader becomes the load error object and unwinds
		// through the parse to the protection boundary with the state
		// balanced (the p31 discipline; the official's longjmp from inside
		// luaZ_fill to luaD_protectedparser).
		L := newState()
		top, frames := L.Top(), L.FrameCount()
		reader := runtime.WrapFunction(&runtime.Function{
			Native: func(L *runtime.State) (int, error) {
				return 0, &runtime.Error{Value: value.Str("late")}
			},
		})
		fn, errObj, gerr := LoadReader(L, reader, "(load)", ModeDefault, L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("LoadReader: %v", gerr)
		}
		if !fn.IsNil() {
			t.Errorf("fn = %v; want nil on a reader raise", fn)
		}
		if !errObj.IsString() || errObj.Str() != "late" {
			t.Errorf("errObj = %v, want the string \"late\" (the object passes through unchanged)", errObj)
		}
		if L.Top() != top || L.FrameCount() != frames {
			t.Errorf("state not balanced: top %d/%d, frames %d/%d", L.Top(), top, L.FrameCount(), frames)
		}
	})

	t.Run("go-failure-recorded", func(t *testing.T) {
		// A Go-level failure from the reader has no official counterpart
		// (internal caliber): it is recorded, the truncated parse's result is
		// discarded, and the Go error surfaces.
		L := newState()
		goErr := errors.New("go-fail")
		reader := runtime.WrapFunction(&runtime.Function{
			Native: func(L *runtime.State) (int, error) { return 0, goErr },
		})
		fn, errObj, gerr := LoadReader(L, reader, "(load)", ModeDefault, L.Globals().Wrap())
		if !fn.IsNil() {
			t.Errorf("fn = %v; want nil on a Go failure", fn)
		}
		if !errObj.IsNil() {
			t.Errorf("errObj = %v; want nil (a Go failure is not a Lua value)", errObj)
		}
		if gerr == nil || gerr.Error() != "go-fail" {
			t.Errorf("gerr = %v, want the recorded Go failure", gerr)
		}
	})

	t.Run("number-coerced", func(t *testing.T) {
		// lua_isstring is true for numbers; lua_tolstring coerces them (the
		// p10c/p32 arms): the number chunk joins "return " into "return 42"
		// — a valid program (a bare "42" is NOT one: the official rejects
		// "unexpected symbol near '42'", probe-verified 2026-12-18).
		L := newState()
		calls := 0
		reader := runtime.WrapFunction(&runtime.Function{
			Native: func(L *runtime.State) (int, error) {
				calls++
				if calls == 1 {
					_ = L.Push(value.Str("return "))
					return 1, nil
				}
				if calls == 2 {
					_ = L.Push(value.Int(42))
					return 1, nil
				}
				_ = L.Push(value.Nil())
				return 1, nil
			},
		})
		fn, errObj, gerr := LoadReader(L, reader, "=(load)", ModeDefault, L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("LoadReader: %v", gerr)
		}
		if fn.IsNil() {
			t.Errorf("fn = nil, errObj = %v; want the coerced program", errObj)
		}
	})

	t.Run("bad-kind-rejected", func(t *testing.T) {
		// Any other kind raises "reader function must return a string"
		// (lbaselib.c:381); the decoration depends on the caller's frames —
		// asserted by containment here (the p10d battery pins the shape).
		L := newState()
		reader := runtime.WrapFunction(&runtime.Function{
			Native: func(L *runtime.State) (int, error) {
				_ = L.Push(value.Bool(true))
				return 1, nil
			},
		})
		fn, errObj, gerr := LoadReader(L, reader, "(load)", ModeDefault, L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("LoadReader: %v", gerr)
		}
		if !fn.IsNil() {
			t.Errorf("fn = %v; want nil on a bad-kind reader", fn)
		}
		if !errObj.IsString() || !strings.Contains(errObj.Str(), "reader function must return a string") {
			t.Errorf("errObj = %v, want a string containing %q", errObj, "reader function must return a string")
		}
	})

	t.Run("text-mode-rejected", func(t *testing.T) {
		// The checkmode order (ldo.c:1021-1029): a TEXT chunk under mode "b"
		// fails the text check (the official's second checkmode arm) — the
		// pumped path reports it like Load does.
		L := newState()
		reader, _ := chunkReader("return 1")
		fn, errObj, gerr := LoadReader(L, reader, "=(load)", "b", L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("LoadReader: %v", gerr)
		}
		if !fn.IsNil() {
			t.Errorf("fn = %v; want nil on a mode rejection", fn)
		}
		want := "attempt to load a text chunk (mode is 'b')"
		if got := errObj.Str(); got != want {
			t.Errorf("errObj = %q, want %q", got, want)
		}
	})

	t.Run("compiler-error-decoration", func(t *testing.T) {
		// A codegen error from the compiler carries the chunk decoration
		// (formatError's compiler.Error branch): 201 locals exceed the
		// official's 200 limit. golua54 renders the official capture
		// verbatim (2026-12-18 probe): "too many local variables (limit is
		// 200) in main function near <eof>".
		L := newState()
		names := make([]string, 201)
		for i := range names {
			names[i] = "v" + strconv.Itoa(i)
		}
		reader, _ := chunkReader("local " + strings.Join(names, ","))
		fn, errObj, gerr := LoadReader(L, reader, "=(load)", ModeDefault, L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("LoadReader: %v", gerr)
		}
		if !fn.IsNil() {
			t.Errorf("fn = %v; want nil on a codegen error", fn)
		}
		want := "(load):1: too many local variables (limit is 200) in main function near <eof>"
		if got := errObj.Str(); got != want {
			t.Errorf("errObj = %q, want %q", got, want)
		}
	})

	t.Run("lexer-error-decoration", func(t *testing.T) {
		// A lexical error reaches formatError raw (parser.go's setErr keeps
		// the *lexer.Error — the official lexerror decorates at the throw,
		// llex.c:111-112, so no parser layer wraps it): the
		// chunkID:LINE: MSG[ near X] composition applies (formatError's
		// lexer.Error branch, the CLI-001 fix). Official captures
		// 2026-12-19 (lex_eoz/lex_nl probes): the EOF arm renders
		// "near <eof>" (lexerror's TK_EOS token, llex.c:386-388); the
		// newline arm raises TK_STRING (llex.c:389-391) and txtToken
		// renders the buffer content — delimiter kept by the leading
		// save_and_next (llex.c:383) — single-quoted ("near '\"abc'").
		L := newState()
		reader, _ := chunkReader("print(\"abc")
		fn, errObj, gerr := LoadReader(L, reader, "=(load)", ModeDefault, L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("LoadReader: %v", gerr)
		}
		if !fn.IsNil() {
			t.Errorf("fn = %v; want nil on a lexical error", fn)
		}
		if want := "(load):1: unfinished string near <eof>"; errObj.Str() != want {
			t.Errorf("errObj = %q, want %q", errObj.Str(), want)
		}

		L2 := newState()
		reader2, _ := chunkReader("print(\"abc\n")
		_, errObj2, gerr2 := LoadReader(L2, reader2, "=(load)", ModeDefault, L2.Globals().Wrap())
		if gerr2 != nil {
			t.Fatalf("LoadReader: %v", gerr2)
		}
		if want := "(load):1: unfinished string near '\"abc'"; errObj2.Str() != want {
			t.Errorf("errObj = %q, want %q", errObj2.Str(), want)
		}
	})

	t.Run("binary-signature-dispatch", func(t *testing.T) {
		// The first-byte dispatch runs through the pumped path too: a
		// signature chunk reaches the undumper (BC-004), whose checkHeader
		// reports the version mismatch (byte 4 = 0x0d != 0x54) decorated
		// with the chunkname, and a text-only mode rejects it before the
		// undump (the official's checkmode order, ldo.c:1021-1029).
		L := newState()
		reader, _ := chunkReader("\x1bLua\r\x1a\njunk")
		fn, errObj, gerr := LoadReader(L, reader, "(load)", ModeDefault, L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("LoadReader: %v", gerr)
		}
		if !fn.IsNil() {
			t.Errorf("fn = %v; want nil on a corrupted binary chunk", fn)
		}
		want := "(load): bad binary format (version mismatch)"
		if got := errObj.Str(); got != want {
			t.Errorf("errObj = %q, want %q", got, want)
		}

		L2 := newState()
		reader2, _ := chunkReader("\x1bLua\r\x1a\njunk")
		_, errObj2, gerr2 := LoadReader(L2, reader2, "(load)", "t", L2.Globals().Wrap())
		if gerr2 != nil {
			t.Fatalf("LoadReader: %v", gerr2)
		}
		want2 := "attempt to load a binary chunk (mode is 't')"
		if got := errObj2.Str(); got != want2 {
			t.Errorf("errObj = %q, want %q", got, want2)
		}
	})
}
