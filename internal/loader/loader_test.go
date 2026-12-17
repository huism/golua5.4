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
	"testing"

	"golua54/internal/runtime"
)

func TestSkipComment(t *testing.T) {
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
		// A complete UTF-8 BOM is stripped (skipBOM, lauxlib.c:766-774).
		{"bom", "\xEF\xBB\xBFreturn 1", "return 1"},
		// BOM followed by a shebang: both are consumed.
		{"bom-shebang", "\xEF\xBB\xBF#!/x\ny", "\ny"},
		// An INCOMPLETE BOM is left in place so the parser rejects it (no chunk
		// can start with a bare 0xEF).
		{"incomplete-bom-2", "\xEF\xBB", "\xEF\xBB"},
		{"incomplete-bom-1", "\xEF", "\xEF"},
		{"empty", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := string(skipComment([]byte(c.in))); got != c.want {
				t.Errorf("skipComment(%q) = %q, want %q", c.in, got, c.want)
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
// runs BEFORE the BC-001 boundary: a chunk carrying 0x1b with a text-only mode
// is rejected by checkmode (ldo.c:1021-1029 checks the mode first), never
// reaching the "no undumper" boundary.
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
		// os.Open on a directory SUCCEEDS on Linux; io.ReadAll then fails with
		// EISDIR, hitting the errfile("read") arm (lauxlib.c:833) and strerror's
		// IsDir branch.
		dir := t.TempDir()
		fn, errObj, gerr := LoadFile(L, dir, ModeNil, env)
		if gerr != nil {
			t.Fatalf("LoadFile: %v", gerr)
		}
		if !fn.IsNil() {
			t.Errorf("directory loaded a function (%v); want nil", fn)
		}
		want := "cannot read " + dir + ": Is a directory"
		if got := errObj.Str(); got != want {
			t.Errorf("errfile = %q, want %q", got, want)
		}
	})

	t.Run("permission-denied", func(t *testing.T) {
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
}

func TestStrerror(t *testing.T) {
	t.Run("not-exist", func(t *testing.T) {
		_, err := os.Open(filepath.Join(t.TempDir(), "no_such_file"))
		if got := strerror(err); got != "No such file or directory" {
			t.Errorf("strerror(not-exist) = %q, want %q", got, "No such file or directory")
		}
	})

	t.Run("is-dir", func(t *testing.T) {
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

	t.Run("fallback", func(t *testing.T) {
		// A rare errno (or a synthetic error) falls back to the Go error text —
		// the registered deviation (docs/compatibility/package.md).
		err := errors.New("synthetic failure")
		if got := strerror(err); got != "synthetic failure" {
			t.Errorf("strerror(fallback) = %q, want %q", got, "synthetic failure")
		}
	})
}
