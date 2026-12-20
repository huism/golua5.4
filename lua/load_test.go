package lua

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The load-surface batteries pin the official loadstring/loadfile caliber
// (lauxlib.c:797-867, lbaselib.c:387-404): chunkname conventions
// ("=name" renders the bare name, "@file" the bare path, plain source the
// "[string ...]" form), load-phase errors undecorated by the parse
// machinery's own wording, and execution-phase decoration by the
// chunkname. Official goldens were captured with probes mini5/mini6
// (2026-12-19) against the fixed Lua 5.4.9 reference build.

func TestLoadStringCompile(t *testing.T) {
	s := newExecState(t)
	chunk, err := s.LoadString("return 9")
	if err != nil {
		t.Fatalf("LoadString: %v", err)
	}
	out, err := s.PCall(chunk)
	if err != nil {
		t.Fatalf("PCall(chunk): %v", err)
	}
	if len(out) != 1 || out[0].Int() != 9 {
		t.Errorf("PCall(chunk) = %v, want [9]", out)
	}
	if s.Top() != 0 {
		t.Errorf("stack after compile+call = %d, want 0", s.Top())
	}
	// An empty source is a valid chunk with zero results (official probe
	// mini5: EMPTY true, no values).
	chunk, err = s.LoadString("")
	if err != nil {
		t.Fatalf("LoadString(\"\"): %v", err)
	}
	out, err = s.PCall(chunk)
	if err != nil {
		t.Fatalf("PCall(empty chunk): %v", err)
	}
	if len(out) != 0 {
		t.Errorf("PCall(empty chunk) = %v, want no results", out)
	}
}

func TestLoadStringSyntaxError(t *testing.T) {
	s := newExecState(t)
	_, err := s.LoadString("x =")
	le := asLuaError(t, err)
	// Official golden (probe mini5): the loadstring chunkname caliber
	// renders [string "src"]; the decoration is verbatim and the
	// Traceback empty (the parse phase has no execution frames).
	want := `[string "x ="]:1: unexpected symbol near <eof>`
	if le.Value.Str() != want {
		t.Errorf("load error = %q, want %q (official mini5 golden)", le.Value.Str(), want)
	}
	if le.Traceback != "" {
		t.Errorf("load-phase Traceback = %q, want empty", le.Traceback)
	}
	if s.Top() != 0 {
		t.Errorf("stack after load error = %d, want 0", s.Top())
	}
}

func TestLoadStringTruncation(t *testing.T) {
	s := newExecState(t)
	src := "x = " + strings.Repeat("(", 150)
	_, err := s.LoadString(src)
	le := asLuaError(t, err)
	// Official golden (probe mini6): the plain-source chunkname truncates
	// the content at LUA_IDSIZE - (PRE+RETS+POS+NUL) = 45 characters and
	// appends "..." (luaO_chunkid's else arm). Measured: 41 parens after
	// the "x = " prefix.
	want := `[string "x = ` + strings.Repeat("(", 41) + `..."]:1: unexpected symbol near <eof>`
	if le.Value.Str() != want {
		t.Errorf("truncated chunkname = %q,\nwant %q (official mini6 golden)", le.Value.Str(), want)
	}
}

func TestDoStringRuns(t *testing.T) {
	s := newExecState(t)
	if err := s.DoString(`_G.x = 1 + 1`); err != nil {
		t.Fatalf("DoString: %v", err)
	}
	v, err := s.Gets("x")
	if err != nil {
		t.Fatalf("Gets(x): %v", err)
	}
	if v.Int() != 2 {
		t.Errorf("x = %v, want 2", v)
	}
	if s.Top() != 0 {
		t.Errorf("stack after DoString = %d, want 0", s.Top())
	}
	// Results are discarded (the documented caliber): a chunk returning
	// values runs clean without leaving the MULTRET area behind.
	if err := s.DoString(`return 7`); err != nil {
		t.Fatalf("DoString(return 7): %v", err)
	}
	if s.Top() != 0 {
		t.Errorf("stack after DoString with results = %d, want 0", s.Top())
	}
	// An empty chunk runs clean (the official mini5 EMPTY caliber).
	if err := s.DoString(""); err != nil {
		t.Fatalf("DoString(\"\"): %v", err)
	}
}

func TestDoStringErrorDecoration(t *testing.T) {
	s := newExecState(t)
	err := s.DoString(`error("boom")`)
	le := asLuaError(t, err)
	// Execution-phase errors carry the chunkname decoration and a
	// non-empty frame-chain snapshot (the load phase has none). The
	// chunkname is the source string itself, quotes and all (the official
	// luaO_chunkid copies the source verbatim — no quote escaping).
	if want := `[string "error("boom")"]:1: boom`; le.Value.Str() != want {
		t.Errorf("DoString error = %q, want %q", le.Value.Str(), want)
	}
	if le.Traceback == "" {
		t.Error("execution-phase Traceback empty, want the frame-chain snapshot")
	}
	if !strings.Contains(le.Traceback, "in function 'error'") {
		t.Errorf("Traceback = %q, want the error frame", le.Traceback)
	}
	if s.Top() != 0 {
		t.Errorf("stack after DoString error = %d, want 0", s.Top())
	}
}

func TestDoFile(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "script.lua")
	if err := os.WriteFile(name, []byte(`_G.fromFile = "ran"`), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	s := newExecState(t)
	if err := s.DoFile(name); err != nil {
		t.Fatalf("DoFile: %v", err)
	}
	v, err := s.Gets("fromFile")
	if err != nil {
		t.Fatalf("Gets(fromFile): %v", err)
	}
	if v.Str() != "ran" {
		t.Errorf("fromFile = %v, want \"ran\"", v)
	}
	if s.Top() != 0 {
		t.Errorf("stack after DoFile = %d, want 0", s.Top())
	}
}

func TestDoFileError(t *testing.T) {
	// A short chunkname keeps the "@file" decoration under LUA_IDSIZE so
	// it renders the bare path (official probe mini6: ATRUN "short.lua:1:
	// boom"). The fixture must be host-independent: macOS temp dirs are
	// deep (/var/folders/td/<hash>/T/...), which overflows LUA_IDSIZE and
	// triggers the official truncated "@" arm ("..." + tail) instead of
	// the bare path this probe pins (CI macos failure 2026-12-20, run
	// 50625138111). chdir into the fixture dir and use the relative
	// name — the same short-chunkname caliber on every host.
	dir, err := os.MkdirTemp("", "glua")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	defer os.RemoveAll(dir)
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	defer os.Chdir(origWD)
	name := "bad.lua"
	if err := os.WriteFile(name, []byte(`error("boom")`), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	s := newExecState(t)
	err = s.DoFile(name)
	le := asLuaError(t, err)
	// The "@name" chunkname convention renders the bare path with the line
	// decoration — the fixture above keeps the name short on every host,
	// and the expectation additionally mirrors the official luaO_chunkid
	// '@' arm (lobject.c:567-600, LUA_IDSIZE=60): a source over the limit
	// becomes "..." + the last 56 characters, so the pin stays correct
	// even if the fixture path ever grows (the truncated arm is pinned
	// end-to-end by TestDoFileLongPathTruncation; the fits-case by the
	// runtime ChunkID unit battery and the official probe mini6: ATRUN
	// "short.lua:1: boom").
	const luaIDSize = 60
	src := "@" + name
	chunk := name
	if len(src) > luaIDSize {
		chunk = "..." + name[len(name)-(luaIDSize-3-1):]
	}
	if want := chunk + ":1: boom"; le.Value.Str() != want {
		t.Errorf("DoFile error = %q, want %q", le.Value.Str(), want)
	}
	if le.Traceback == "" {
		t.Error("execution-phase Traceback empty, want the frame-chain snapshot")
	}
	if s.Top() != 0 {
		t.Errorf("stack after DoFile error = %d, want 0", s.Top())
	}
}

// TestDoFileLongPathTruncation pins the official truncated "@" chunkname
// arm (luaO_chunkid, lobject.c; the ChunkID mirror in runtime/error.go)
// end-to-end through DoFile: a chunkname longer than LUA_IDSIZE (60)
// renders "..." plus the last 56 characters. The fixture path is a fixed
// segment structure, so the 56-character tail is host-independent (the
// random temp prefix never reaches the tail) and always overflows the
// limit (segments alone exceed 60). Caliber capture 2026-12-20 (probe
// /tmp/truncprobe): official 5.4.9 and golua54 byte-identical —
// "...0000001/seg_beta_0000000002/seg_gamma_0000000003/bad.lua:1: boom".
func TestDoFileLongPathTruncation(t *testing.T) {
	dir := t.TempDir()
	deep := filepath.Join(dir,
		"seg_alpha_0000000001", "seg_beta_0000000002", "seg_gamma_0000000003")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatalf("mkdir deep: %v", err)
	}
	name := filepath.Join(deep, "bad.lua")
	if err := os.WriteFile(name, []byte(`error("boom")`), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	s := newExecState(t)
	err := s.DoFile(name)
	le := asLuaError(t, err)
	// The tail uses the host path separator: the captured official literal
	// is Linux "/" (probe /tmp/truncprobe, 2026-12-20 — official and
	// golua54 byte-identical); the segment structure and the 56-character
	// tail are identical on Windows ("\" separators, each one character).
	sep := string(filepath.Separator)
	want := "...0000001" + sep + "seg_beta_0000000002" + sep +
		"seg_gamma_0000000003" + sep + "bad.lua" + ":1: boom"
	if le.Value.Str() != want {
		t.Errorf("DoFile error = %q, want %q", le.Value.Str(), want)
	}
}

// TestFileOpenErrorCaliber pins the official errfile caliber (lauxlib.c:
// 750-759, 811): an open failure surfaces as *Error with the wording
// "cannot open <name>: <reason>", the reason the glibc strerror string
// (the loader's authoritative C-table capture, probe 2026-12-18) — the
// official renders it through the Lua channel, not the Go host channel.
func TestFileOpenErrorCaliber(t *testing.T) {
	s := newExecState(t)
	missing := filepath.Join(string(os.PathSeparator), "golua54-no-such-file.lua")
	want := "cannot open " + missing + ": No such file or directory"
	for name, call := range map[string]func() error{
		"LoadFile": func() error { _, err := s.LoadFile(missing); return err },
		"DoFile":   func() error { return s.DoFile(missing) },
	} {
		err := call()
		le := asLuaError(t, err)
		if le.Value.Str() != want {
			t.Errorf("%s open error = %q, want %q (official errfile caliber)", name, le.Value.Str(), want)
		}
		if le.Traceback != "" {
			t.Errorf("%s open-error Traceback = %q, want empty", name, le.Traceback)
		}
		if s.Top() != 0 {
			t.Errorf("stack after %s failure = %d, want 0", name, s.Top())
		}
	}
}

func TestLoadReader(t *testing.T) {
	s := newExecState(t)
	chunk, err := s.LoadReader(strings.NewReader("return 9"), "=rd", ModeDefault)
	if err != nil {
		t.Fatalf("LoadReader: %v", err)
	}
	out, err := s.PCall(chunk)
	if err != nil {
		t.Fatalf("PCall(reader chunk): %v", err)
	}
	if len(out) != 1 || out[0].Int() != 9 {
		t.Errorf("PCall(reader chunk) = %v, want [9]", out)
	}
	if s.Top() != 0 {
		t.Errorf("stack after reader compile+call = %d, want 0", s.Top())
	}
	// An empty reader is a valid chunk with zero results (the pump's EOZ
	// arm — semantically identical to the official's empty first read).
	chunk, err = s.LoadReader(strings.NewReader(""), "=re", ModeDefault)
	if err != nil {
		t.Fatalf("LoadReader(empty): %v", err)
	}
	out, err = s.PCall(chunk)
	if err != nil {
		t.Fatalf("PCall(empty reader chunk): %v", err)
	}
	if len(out) != 0 {
		t.Errorf("PCall(empty reader chunk) = %v, want no results", out)
	}
}

func TestLoadReaderMode(t *testing.T) {
	s := newExecState(t)
	_, err := s.LoadReader(strings.NewReader("return 1"), "=m", "b")
	le := asLuaError(t, err)
	// Official golden (probe mini5: MODE-B): the mode check reports the
	// mismatch as an undecorated Lua error value — the parse machinery
	// never ran, so there is no chunkname decoration.
	want := "attempt to load a text chunk (mode is 'b')"
	if le.Value.Str() != want {
		t.Errorf("mode error = %q, want %q (official mini5 golden)", le.Value.Str(), want)
	}
	if le.Traceback != "" {
		t.Errorf("mode-error Traceback = %q, want empty", le.Traceback)
	}
	if s.Top() != 0 {
		t.Errorf("stack after mode error = %d, want 0", s.Top())
	}
}

// TestLoadReaderRunDecoration pins the "=name" chunkname convention at
// run time: the official renders the bare name (probe mini6: EQRUN
// "eqn:1: boom").
func TestLoadReaderRunDecoration(t *testing.T) {
	s := newExecState(t)
	chunk, err := s.LoadReader(strings.NewReader(`error("boom")`), "=eqn", ModeNil)
	if err != nil {
		t.Fatalf("LoadReader: %v", err)
	}
	_, err = s.PCall(chunk)
	le := asLuaError(t, err)
	if want := "eqn:1: boom"; le.Value.Str() != want {
		t.Errorf("run decoration = %q, want %q (official mini6 golden)", le.Value.Str(), want)
	}
	if s.Top() != 0 {
		t.Errorf("stack after run error = %d, want 0", s.Top())
	}
}

type failReader struct{}

func (failReader) Read([]byte) (int, error) { return 0, errors.New("disk on fire") }

// TestLoadReaderReadError pins the documented deviation: a mid-stream
// read failure is a Go-level error (the official streaming reader has no
// Go-error channel; the LoadStdin precedent governs).
func TestLoadReaderReadError(t *testing.T) {
	s := newExecState(t)
	_, err := s.LoadReader(failReader{}, "=fr", ModeDefault)
	if err == nil {
		t.Fatal("want read error")
	}
	var le *Error
	if errors.As(err, &le) {
		t.Errorf("read failure took the Lua error channel: %v", err)
	}
	if !strings.Contains(err.Error(), "disk on fire") {
		t.Errorf("error = %v, want the Go read failure passed through", err)
	}
	if s.Top() != 0 {
		t.Errorf("stack after read error = %d, want 0", s.Top())
	}
}
