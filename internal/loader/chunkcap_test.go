package loader

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// SEC-002 chunk-ceiling battery (Limits.MaxChunkSize): every load entry
// rejects a source past the ceiling on the load error channel — the
// official load shape (nil + message), never a Go error. The ceiling is
// a golua54 extension (the official loads unbounded); the calibers
// registered in docs/compatibility/security.md: the file/stdin reads are
// capped at lim+1 (measured as read, before initialPortion's strip), and
// the reader pump counts every pumped source byte whatever the reader's
// result kind (string or number coercion).

const chunkBudgetMsg = "chunk size budget exhausted"

// limitedState returns a state with only the chunk ceiling configured.
func limitedState(t *testing.T, maxChunk int64) *runtime.State {
	t.Helper()
	L := runtime.NewState()
	L.ApplyLimits(runtime.Limits{MaxChunkSize: maxChunk})
	return L
}

func TestLoadChunkCeiling(t *testing.T) {
	t.Run("over-cap-rejected-before-parse", func(t *testing.T) {
		L := limitedState(t, 16)
		// The content is invalid Lua on purpose: the ceiling check runs
		// before any dispatch — the budget message, not a syntax error.
		fn, errObj, gerr := Load(L, strings.Repeat("x", 17), "=t", ModeDefault, L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("Load: %v", gerr)
		}
		if !fn.IsNil() {
			t.Errorf("over-cap source loaded a function (%v); want nil", fn)
		}
		if got := errObj.Str(); got != chunkBudgetMsg {
			t.Errorf("errObj = %q, want %q", got, chunkBudgetMsg)
		}
	})
	t.Run("at-cap-passes", func(t *testing.T) {
		L := limitedState(t, 16)
		src := "return 1" + strings.Repeat(" ", 8) // exactly 16 bytes
		fn, errObj, gerr := Load(L, src, "=t", ModeDefault, L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("Load: %v", gerr)
		}
		if fn.IsNil() {
			t.Errorf("at-cap source: fn = nil, errObj = %v; want the program", errObj)
		}
	})
	t.Run("default-mode-unbounded", func(t *testing.T) {
		L := runtime.NewState()
		// Global assignments, not locals: 1000 `local x` statements would
		// hit the compiler's active-locals ceiling (LUAI_MAXVARS), a
		// different limit than the chunk one under test.
		src := strings.Repeat("x = 1\n", 1500) + "return 1" // ~9KB
		fn, errObj, gerr := Load(L, src, "=t", ModeDefault, L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("Load: %v", gerr)
		}
		if fn.IsNil() {
			t.Errorf("default mode rejected a 13KB chunk: %v", errObj)
		}
	})
}

func TestLoadFileChunkCeiling(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	t.Run("file-over-cap", func(t *testing.T) {
		L := limitedState(t, 16)
		p := write("big.lua", strings.Repeat("x", 100))
		fn, errObj, gerr := LoadFile(L, p, ModeNil, L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("LoadFile: %v", gerr)
		}
		if !fn.IsNil() {
			t.Errorf("over-cap file loaded a function; want nil")
		}
		if got := errObj.Str(); got != chunkBudgetMsg {
			t.Errorf("errObj = %q, want %q (the capped read fires before parsing)", got, chunkBudgetMsg)
		}
	})
	t.Run("file-within-cap", func(t *testing.T) {
		L := limitedState(t, 16)
		p := write("ok.lua", "return 1")
		fn, errObj, gerr := LoadFile(L, p, ModeNil, L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("LoadFile: %v", gerr)
		}
		if fn.IsNil() {
			t.Errorf("within-cap file: fn = nil, errObj = %v; want the program", errObj)
		}
	})
	t.Run("as-read-caliber-shebang", func(t *testing.T) {
		// The ceiling measures the file as read, BEFORE initialPortion: a file
		// whose shebang line alone exceeds the cap is over budget (the
		// registered caliber — the strip happens after the read).
		L := limitedState(t, 50)
		p := write("shebang.lua", "#!"+strings.Repeat("x", 100)+"\nreturn 1")
		_, errObj, gerr := LoadFile(L, p, ModeNil, L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("LoadFile: %v", gerr)
		}
		if got := errObj.Str(); got != chunkBudgetMsg {
			t.Errorf("errObj = %q, want %q", got, chunkBudgetMsg)
		}
	})
	t.Run("default-mode-reaches-parse", func(t *testing.T) {
		// No ceiling: the invalid content reaches the parser — a syntax
		// error, not the budget (the cap arms nothing by default).
		L := runtime.NewState()
		p := write("junk.lua", strings.Repeat(")", 100))
		fn, errObj, gerr := LoadFile(L, p, ModeNil, L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("LoadFile: %v", gerr)
		}
		if !fn.IsNil() {
			t.Fatal("invalid content loaded a function")
		}
		if strings.Contains(errObj.Str(), "budget") {
			t.Errorf("errObj = %q, want the parse diagnostic (no ceiling)", errObj.Str())
		}
	})
}

func TestLoadStdinChunkCeiling(t *testing.T) {
	// The stdin swap is process-wide: these tests run sequentially (no
	// t.Parallel in this battery) and restore os.Stdin via Cleanup.
	withStdin := func(t *testing.T, data string) {
		t.Helper()
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.WriteString(data); err != nil {
			t.Fatal(err)
		}
		w.Close()
		saved := os.Stdin
		os.Stdin = r
		t.Cleanup(func() {
			os.Stdin = saved
			r.Close()
		})
	}
	t.Run("over-cap", func(t *testing.T) {
		L := limitedState(t, 16)
		withStdin(t, strings.Repeat("x", 100))
		fn, errObj, gerr := LoadStdin(L, ModeNil, L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("LoadStdin: %v", gerr)
		}
		if !fn.IsNil() {
			t.Error("over-cap stdin loaded a function; want nil")
		}
		if got := errObj.Str(); got != chunkBudgetMsg {
			t.Errorf("errObj = %q, want %q", got, chunkBudgetMsg)
		}
	})
	t.Run("within-cap", func(t *testing.T) {
		L := limitedState(t, 16)
		withStdin(t, "return 1")
		fn, errObj, gerr := LoadStdin(L, ModeNil, L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("LoadStdin: %v", gerr)
		}
		if fn.IsNil() {
			t.Errorf("within-cap stdin: fn = nil, errObj = %v; want the program", errObj)
		}
	})
}

func TestLoadReaderChunkCeiling(t *testing.T) {
	t.Run("first-fill-over-cap", func(t *testing.T) {
		// One chunk past the cap: the pump ends the stream at the first
		// fill — the truncated (empty) source would parse as the empty
		// program, and the overflow check overrides that success.
		L := limitedState(t, 20)
		reader, _ := chunkReader(strings.Repeat("-- p\n", 4) + "return 1") // 24 bytes
		fn, errObj, gerr := LoadReader(L, reader, "(load)", ModeDefault, L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("LoadReader: %v", gerr)
		}
		if !fn.IsNil() {
			t.Error("overflowing stream loaded a function; want nil")
		}
		if got := errObj.Str(); got != chunkBudgetMsg {
			t.Errorf("errObj = %q, want %q", got, chunkBudgetMsg)
		}
	})
	t.Run("truncated-parse-diagnostics-do-not-mask", func(t *testing.T) {
		// "local x = " (10) fits the cap of 20; the second chunk (16)
		// pushes the total to 26 and is refused — the truncated source is
		// a syntax error, and the budget message must win (the stream
		// ended by decree, not by a syntax fault).
		L := limitedState(t, 20)
		reader, _ := chunkReader("local x = ", "1234567890123456")
		_, errObj, gerr := LoadReader(L, reader, "(load)", ModeDefault, L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("LoadReader: %v", gerr)
		}
		if got := errObj.Str(); got != chunkBudgetMsg {
			t.Errorf("errObj = %q, want %q (the budget outranks the truncated parse)", got, chunkBudgetMsg)
		}
	})
	t.Run("within-cap-loads", func(t *testing.T) {
		L := limitedState(t, 24)
		reader, _ := chunkReader("local x = 1", " return x") // 11 + 9 = 20 bytes
		fn, errObj, gerr := LoadReader(L, reader, "(load)", ModeDefault, L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("LoadReader: %v", gerr)
		}
		if fn.IsNil() {
			t.Errorf("within-cap stream: fn = nil, errObj = %v; want the program", errObj)
		}
	})
	t.Run("number-coercion-counts", func(t *testing.T) {
		// A reader answering numbers: the lua_tolstring coercion counts
		// toward the ceiling — every pumped source byte counts whatever
		// kind the reader returned ("123456" + "7890" = 12 > 10).
		L := limitedState(t, 10)
		i := 0
		nums := []int64{123456, 78901} // "123456" (6) + "78901" (5) = 11 > 10
		reader := runtime.WrapFunction(&runtime.Function{
			Native: func(L *runtime.State) (int, error) {
				if i >= len(nums) {
					_ = L.Push(value.Nil())
					return 1, nil
				}
				_ = L.Push(value.Int(nums[i]))
				i++
				return 1, nil
			},
		})
		_, errObj, gerr := LoadReader(L, reader, "(load)", ModeDefault, L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("LoadReader: %v", gerr)
		}
		if got := errObj.Str(); got != chunkBudgetMsg {
			t.Errorf("errObj = %q, want %q (the coerced bytes count too)", got, chunkBudgetMsg)
		}
	})
}

func TestLoadWiresStringAndDepthCeilings(t *testing.T) {
	t.Run("string-cap", func(t *testing.T) {
		L := runtime.NewState()
		L.ApplyLimits(runtime.Limits{MaxStringLen: 10})
		fn, errObj, gerr := Load(L, `local s = "01234567890"`, "=t", ModeDefault, L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("Load: %v", gerr)
		}
		if !fn.IsNil() {
			t.Error("over-cap string literal loaded a function; want nil")
		}
		if !strings.Contains(errObj.Str(), "string length budget exhausted") {
			t.Errorf("errObj = %q, want the registered string-cap wording", errObj.Str())
		}
	})
	t.Run("string-cap-within", func(t *testing.T) {
		L := runtime.NewState()
		L.ApplyLimits(runtime.Limits{MaxStringLen: 10})
		fn, errObj, gerr := Load(L, `local s = "0123456789"`, "=t", ModeDefault, L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("Load: %v", gerr)
		}
		if fn.IsNil() {
			t.Errorf("at-cap string literal: fn = nil, errObj = %v; want the program", errObj)
		}
	})
	t.Run("parse-depth", func(t *testing.T) {
		L := runtime.NewState()
		L.ApplyLimits(runtime.Limits{MaxParseDepth: 32})
		src := strings.Repeat("(", 100) + "1" + strings.Repeat(")", 100)
		fn, errObj, gerr := Load(L, src, "=t", ModeDefault, L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("Load: %v", gerr)
		}
		if !fn.IsNil() {
			t.Error("over-depth source loaded a function; want nil")
		}
		if !strings.Contains(errObj.Str(), "parse depth budget exhausted") {
			t.Errorf("errObj = %q, want the registered parse-depth wording", errObj.Str())
		}
	})
	t.Run("parse-depth-default-keeps-official", func(t *testing.T) {
		// The wiring must not change the default mode: no ceiling, the
		// official wording.
		L := runtime.NewState()
		src := strings.Repeat("(", 300) + "1" + strings.Repeat(")", 300)
		_, errObj, gerr := Load(L, src, "=t", ModeDefault, L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("Load: %v", gerr)
		}
		if !strings.Contains(errObj.Str(), "C stack overflow") {
			t.Errorf("errObj = %q, want the official overflow wording", errObj.Str())
		}
	})
}
