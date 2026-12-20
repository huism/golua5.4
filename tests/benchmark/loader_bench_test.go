// Loader benchmarks (PRJ-014): module load paths through internal/loader
// — text source, in-memory binary chunk, and file-backed load. The host
// state is a bare runtime.State (the public lua.State wraps the same
// machinery; Lua-side load()/dofile() take this path).
package benchmark

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/compiler"
	"github.com/huism/golua54/internal/lexer"
	"github.com/huism/golua54/internal/loader"
	"github.com/huism/golua54/internal/parser"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// loaderSrc is a small self-contained chunk (locals only — repeated
// loads on one state cannot collide through globals).
const loaderSrc = `
local function helper(x) return x * 2 + 1 end
local t = {}
for i = 1, 100 do t[i] = helper(i) end
local s = 0
for i = 1, #t do s = s + t[i] end
return s
`

// loaderHost builds the loader's host state + environment table (the
// loader test call shape: Load(L, src, name, mode, L.Globals().Wrap())).
func loaderHost(b *testing.B) (*runtime.State, value.Value) {
	b.Helper()
	L := runtime.NewState()
	return L, L.Globals().Wrap()
}

// BenchmarkLoaderSourceText measures the text-mode load path
// (collect source → lex → parse → compile → main wrapper).
func BenchmarkLoaderSourceText(b *testing.B) {
	L, env := loaderHost(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		fn, _, err := loader.Load(L, loaderSrc, "=bench", "t", env)
		if err != nil {
			b.Fatal(err)
		}
		if fn.IsNil() {
			b.Fatal("text load returned no function (error channel)")
		}
	}
}

// BenchmarkLoaderSourceBinary measures the binary-mode load path over an
// in-memory chunk (the ESC-signature prefix routes Load into undump;
// the BC-004 validation runs per load).
func BenchmarkLoaderSourceBinary(b *testing.B) {
	L, env := loaderHost(b)
	blk, err := parser.Parse(lexer.NewString(loaderSrc))
	if err != nil {
		b.Fatal(err)
	}
	proto, err := compiler.New(loaderSrc).CompileMain(blk)
	if err != nil {
		b.Fatal(err)
	}
	var buf bytes.Buffer
	w := bytecode.Writer(func(data []byte) error {
		_, err := buf.Write(data)
		return err
	})
	if err := bytecode.Dump(proto, w, false); err != nil {
		b.Fatal(err)
	}
	bin := buf.String()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		fn, _, err := loader.Load(L, bin, "=bench", "b", env)
		if err != nil {
			b.Fatal(err)
		}
		if fn.IsNil() {
			b.Fatal("binary load returned no function (error channel)")
		}
	}
}

// BenchmarkLoaderFile measures the file-backed load path. Honest note:
// the read is page-cache bound after the first iteration — the number
// covers the loader's read + parse + compile pipeline end to end, not
// raw disk I/O.
func BenchmarkLoaderFile(b *testing.B) {
	L, env := loaderHost(b)
	dir := b.TempDir()
	path := filepath.Join(dir, "bench.lua")
	if err := os.WriteFile(path, []byte(loaderSrc), 0o644); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		fn, _, err := loader.LoadFile(L, path, "t", env)
		if err != nil {
			b.Fatal(err)
		}
		if fn.IsNil() {
			b.Fatal("file load returned no function (error channel)")
		}
	}
}
