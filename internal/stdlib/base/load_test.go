package base

// STD-001 closure — the load-family unit battery (load.go): the load_aux
// argument-handling layer that sits on top of internal/loader. These tests run
// in the bare-state geometry (callBase/callBaseErr from library_test.go); the
// full frame geometry and the decorated error messages are pinned by the
// integration/differential batteries (the loader package pins the compile-error
// messages themselves). Coverage target: load.go was the package's dominant
// unit-coverage gap (0%) — the STD-001 closure lands it here.
//
// The stdin branches (LoadfileNative/DofileNative with no filename ->
// loader.LoadStdin) are NOT unit-tested here: LoadStdin reads the process
// os.Stdin (the faithful mirror of the official's C `stdin`, lauxlib.c:803-806),
// which a unit test cannot redirect deterministically; the io library's
// per-State L.Stdin() channel is a different seam. The file and string paths
// cover the argument-handling layer completely.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// ---- luaTolstring (load.go:28) ----

// tolstringOf pushes v and reads it back through luaTolstring at index 1.
func tolstringOf(t *testing.T, v value.Value) (string, bool) {
	t.Helper()
	L := runtime.NewState()
	if err := L.Push(v); err != nil {
		t.Fatal(err)
	}
	return luaTolstring(L, 1)
}

func TestLuaTolstring(t *testing.T) {
	cases := []struct {
		name string
		in   value.Value
		want string
		ok   bool
	}{
		{"string", value.Str("hi"), "hi", true},
		{"int", value.Int(42), "42", true},
		{"float", value.Float(1.5), "1.5", true},
		{"bool", value.Bool(true), "", false},
		{"nil", value.Nil(), "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, ok := tolstringOf(t, c.in)
			if ok != c.ok || s != c.want {
				t.Errorf("luaTolstring = (%q, %v), want (%q, %v)", s, ok, c.want, c.ok)
			}
		})
	}
	t.Run("missing", func(t *testing.T) {
		L := runtime.NewState() // nothing pushed: index 1 is LUA_TNONE
		if s, ok := luaTolstring(L, 1); ok || s != "" {
			t.Errorf("luaTolstring(missing) = (%q, %v), want (\"\", false)", s, ok)
		}
	})
}

// ---- optStringDefault (load.go:51) ----

func optStringOf(t *testing.T, v value.Value, def string) string {
	t.Helper()
	L := runtime.NewState()
	if err := L.Push(v); err != nil {
		t.Fatal(err)
	}
	return optStringDefault(L, 1, def)
}

func TestOptStringDefault(t *testing.T) {
	if s := optStringOf(t, value.Str("hi"), "DEF"); s != "hi" {
		t.Errorf("string = %q, want %q", s, "hi")
	}
	if s := optStringOf(t, value.Int(42), "DEF"); s != "42" {
		t.Errorf("int = %q, want %q", s, "42")
	}
	// A missing or non-string/number argument falls back to def (the official's
	// lua_tolstring returns NULL -> the default; see the load.go doc).
	for _, v := range []value.Value{value.Bool(true), value.Nil()} {
		if s := optStringOf(t, v, "DEF"); s != "DEF" {
			t.Errorf("%v = %q, want def %q", v.Kind(), s, "DEF")
		}
	}
	t.Run("missing", func(t *testing.T) {
		L := runtime.NewState()
		if s := optStringDefault(L, 1, "DEF"); s != "DEF" {
			t.Errorf("missing = %q, want def %q", s, "DEF")
		}
	})
}

// ---- envOrDefault (load.go:66) ----

func TestEnvOrDefault(t *testing.T) {
	t.Run("present", func(t *testing.T) {
		L := runtime.NewState()
		tbl := mkTable(t, value.Str("k"), value.Int(1))
		if err := L.Push(tbl.Wrap()); err != nil {
			t.Fatal(err)
		}
		got := envOrDefault(L, 1)
		if got.Kind() != value.KindTable {
			t.Errorf("present env kind = %v, want table", got.Kind())
		}
	})
	t.Run("present-nil-binds-nil", func(t *testing.T) {
		// The official uses lua_isnone: ONLY a MISSING argument is absent; a nil
		// argument is present and binds nil as the chunk's _ENV.
		L := runtime.NewState()
		if err := L.Push(value.Nil()); err != nil {
			t.Fatal(err)
		}
		if got := envOrDefault(L, 1); !got.IsNil() {
			t.Errorf("present nil env = %v, want nil", got.Kind())
		}
	})
	t.Run("missing-globals", func(t *testing.T) {
		L := runtime.NewState()
		got := envOrDefault(L, 1) // nothing pushed
		if got.Kind() != value.KindTable {
			t.Errorf("missing env kind = %v, want the global table", got.Kind())
		}
		if _, ok := table.AsTable(got); !ok {
			t.Errorf("missing env is not a table value")
		}
	})
}

// ---- loadAux (load.go:78) ----

func TestLoadAux(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		L := runtime.NewState()
		fn := runtime.WrapFunction(&runtime.Function{Native: func(L *runtime.State) (int, error) {
			return 0, nil
		}})
		n, err := loadAux(L, fn, value.Nil())
		if err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Errorf("nresults = %d, want 1", n)
		}
		if got := L.Get(L.Top() - 1); got.Kind() != value.KindFunction {
			t.Errorf("pushed = %v, want the function", got.Kind())
		}
	})
	t.Run("failure", func(t *testing.T) {
		L := runtime.NewState()
		n, err := loadAux(L, value.Nil(), value.Str("boom"))
		if err != nil {
			t.Fatal(err)
		}
		if n != 2 {
			t.Errorf("nresults = %d, want 2", n)
		}
		start := L.Top() - 2
		if first := L.Get(start); !first.IsNil() {
			t.Errorf("first result = %v, want nil", first.Kind())
		}
		if second := L.Get(start + 1); !second.IsString() || second.Str() != "boom" {
			t.Errorf("second result = %v, want \"boom\"", second.Kind())
		}
	})
}

// ---- luaB_load (load.go:100) ----

func TestLoadNativeStringPath(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		got := callBase(t, LoadNative, value.Str("return 1"))
		if len(got) != 1 {
			t.Fatalf("nresults = %d, want 1", len(got))
		}
		if got[0].Kind() != value.KindFunction {
			t.Errorf("load(\"return 1\") = %v, want a function", got[0].Kind())
		}
	})
	t.Run("number-source-coerces", func(t *testing.T) {
		// lua_tolstring coerces a number source to its string form; a bare
		// number is not a valid Lua statement, so the chunk fails to compile.
		// The error references the coerced source ("42"), proving the coercion
		// happened (the official: load(42) -> nil + "[string \"42\"]:1: ...").
		got := callBase(t, LoadNative, value.Int(42))
		if len(got) != 2 || !got[0].IsNil() {
			t.Fatalf("load(42) = %v, want (nil, error)", got)
		}
		if !got[1].IsString() || !strings.Contains(got[1].Str(), "42") {
			t.Errorf("error = %v, want a string referencing the coerced source \"42\"", got[1])
		}
	})
	t.Run("syntax-error", func(t *testing.T) {
		got := callBase(t, LoadNative, value.Str("local = !!"))
		if len(got) != 2 {
			t.Fatalf("nresults = %d, want 2 (nil + error)", len(got))
		}
		if !got[0].IsNil() {
			t.Errorf("first result = %v, want nil", got[0].Kind())
		}
		if !got[1].IsString() || got[1].Str() == "" {
			t.Errorf("second result = %v, want a non-empty error string", got[1].Kind())
		}
	})
}

func TestLoadNativeReaderPath(t *testing.T) {
	t.Run("valid-reader", func(t *testing.T) {
		// The generic-reader protocol: the reader returns the chunk string once,
		// then nil (EOF). LoadNative drains it through loader.LoadReader.
		calls := 0
		reader := runtime.WrapFunction(&runtime.Function{Native: func(L *runtime.State) (int, error) {
			calls++
			if calls == 1 {
				return 1, L.Push(value.Str("return 5"))
			}
			return 1, L.Push(value.Nil())
		}})
		got := callBase(t, LoadNative, reader)
		if len(got) != 1 || got[0].Kind() != value.KindFunction {
			t.Errorf("load(reader) = %v, want a function", got)
		}
		if calls != 2 {
			t.Errorf("reader called %d times, want 2 (chunk + EOF)", calls)
		}
	})
	t.Run("non-function-reader", func(t *testing.T) {
		// arg1 is neither string/number nor function -> luaL_checktype(FUNCTION).
		errMsg := callBaseErr(t, LoadNative, value.Bool(true))
		if !strings.Contains(errMsg, "bad argument #1 to 'load' (function expected, got boolean)") {
			t.Errorf("error = %q", errMsg)
		}
	})
	t.Run("non-string-result", func(t *testing.T) {
		// The generic-reader protocol violation: a reader returning a non-string,
		// non-number value raises the official "reader function must return a
		// string" (lbaselib.c:381). The raise is caught inside LoadReader's
		// protected parser region (the official luaD_protectedparser) and
		// converted to the (nil, errObj) pair — NOT propagated as a Go error.
		// Probe: pcall(load, function() return {} end) -> true, nil, "reader...".
		// A table result raises on the FIRST call (a number would be coerced and
		// the reader would loop forever — the official hangs too).
		reader := runtime.WrapFunction(&runtime.Function{Native: func(L *runtime.State) (int, error) {
			return 1, L.Push(table.New().Wrap())
		}})
		got := callBase(t, LoadNative, reader)
		if len(got) != 2 || !got[0].IsNil() {
			t.Fatalf("load(bad reader) = %v, want (nil, error)", got)
		}
		if !got[1].IsString() || !strings.Contains(got[1].Str(), "reader function must return a string") {
			t.Errorf("error = %v, want the reader-protocol violation", got[1])
		}
	})
}

// ---- luaB_loadfile (load.go:133) ----

func TestLoadfileNativeFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "chunk.lua")
	if err := os.WriteFile(path, []byte("return 7"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Run("valid", func(t *testing.T) {
		got := callBase(t, LoadfileNative, value.Str(path))
		if len(got) != 1 || got[0].Kind() != value.KindFunction {
			t.Errorf("loadfile(valid) = %v, want a function", got)
		}
	})
	t.Run("missing-file", func(t *testing.T) {
		got := callBase(t, LoadfileNative, value.Str(filepath.Join(dir, "nope.lua")))
		if len(got) != 2 || !got[0].IsNil() {
			t.Fatalf("loadfile(missing) = %v, want (nil, error)", got)
		}
		if !got[1].IsString() || !strings.HasPrefix(got[1].Str(), "cannot open ") {
			t.Errorf("error = %v, want a \"cannot open ...\" string", got[1])
		}
	})
}

// ---- luaB_dofile (load.go:171) ----

func TestDofileNative(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "chunk.lua")
	if err := os.WriteFile(path, []byte("return 7"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Run("valid-calls-chunk", func(t *testing.T) {
		got := callBase(t, DofileNative, value.Str(path))
		if len(got) != 1 || got[0].Kind() != value.KindInt || got[0].Int() != 7 {
			t.Errorf("dofile(valid) = %v, want 7", got)
		}
	})
	t.Run("missing-file-raises", func(t *testing.T) {
		// dofile RAISES the load-failure message (the official's lua_error(L),
		// lbaselib.c:418-419) — it does not return the (nil, error) pair.
		errMsg := callBaseErr(t, DofileNative, value.Str(filepath.Join(dir, "nope.lua")))
		if !strings.HasPrefix(errMsg, "cannot open ") {
			t.Errorf("error = %q, want a \"cannot open ...\" prefix", errMsg)
		}
	})
}
