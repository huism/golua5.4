// Bytecode stage benchmarks (PRJ-014): serializer (Dump), deserializer
// (Undump), and disassembler throughput over a representative compiled
// proto (functions, string/number/bool constants, line info).
package benchmark

import (
	"bytes"
	"io"
	"testing"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/compiler"
	"github.com/huism/golua54/internal/lexer"
	"github.com/huism/golua54/internal/parser"
)

// benchProto compiles the medium pipeline source into a proto with
// realistic content for dump/undump/disassemble work.
func benchProto(b *testing.B) *bytecode.Proto {
	b.Helper()
	src := pipelineSource(pipelineMedium)
	blk, err := parser.Parse(lexer.NewString(src))
	if err != nil {
		b.Fatal(err)
	}
	p, err := compiler.New(src).CompileMain(blk)
	if err != nil {
		b.Fatal(err)
	}
	return p
}

// dumpProto serializes p into a fresh byte slice.
func dumpProto(b *testing.B, p *bytecode.Proto, strip bool) []byte {
	b.Helper()
	var buf bytes.Buffer
	w := bytecode.Writer(func(data []byte) error {
		_, err := buf.Write(data)
		return err
	})
	if err := bytecode.Dump(p, w, strip); err != nil {
		b.Fatal(err)
	}
	out := make([]byte, buf.Len())
	copy(out, buf.Bytes())
	return out
}

// BenchmarkBytecodeDump measures chunk serialization throughput
// (proto → binary, debug info kept).
func BenchmarkBytecodeDump(b *testing.B) {
	p := benchProto(b)
	var buf bytes.Buffer
	w := bytecode.Writer(func(data []byte) error {
		_, err := buf.Write(data)
		return err
	})
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		buf.Reset()
		if err := bytecode.Dump(p, w, false); err != nil {
			b.Fatal(err)
		}
		if buf.Len() == 0 {
			b.Fatal("dump produced no bytes")
		}
	}
}

// BenchmarkBytecodeDumpStrip measures serialization with debug-info
// stripping (the luac -s path).
func BenchmarkBytecodeDumpStrip(b *testing.B) {
	p := benchProto(b)
	var buf bytes.Buffer
	w := bytecode.Writer(func(data []byte) error {
		_, err := buf.Write(data)
		return err
	})
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		buf.Reset()
		if err := bytecode.Dump(p, w, true); err != nil {
			b.Fatal(err)
		}
		if buf.Len() == 0 {
			b.Fatal("strip dump produced no bytes")
		}
	}
}

// BenchmarkBytecodeUndump measures chunk deserialization throughput
// (binary → validated proto; the BC-004 undump path). The Undump
// contract: the reader starts AFTER the ESC dispatch byte (the official
// f_parser consumes it via zgetc before entering the binary path — the
// load path and the corpus round-trip helper peel it the same way).
func BenchmarkBytecodeUndump(b *testing.B) {
	p := benchProto(b)
	data := dumpProto(b, p, false)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		got, err := bytecode.Undump(bytes.NewReader(data[1:]), "=bench")
		if err != nil {
			b.Fatal(err)
		}
		if got == nil {
			b.Fatal("undump returned nil proto")
		}
	}
}

// BenchmarkBytecodeDisassemble measures disassembly-to-string throughput.
func BenchmarkBytecodeDisassemble(b *testing.B) {
	p := benchProto(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s := bytecode.DisassembleString(p)
		if len(s) == 0 {
			b.Fatal("empty disassembly")
		}
	}
}

// BenchmarkBytecodeDisassembleListing measures the full listing format
// (headers + per-instruction lines, the luac -l -l path) into io.Discard
// — formatting CPU only, no I/O.
func BenchmarkBytecodeDisassembleListing(b *testing.B) {
	p := benchProto(b)
	disc := io.Discard
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := bytecode.DisassembleListing(p, disc, true); err != nil {
			b.Fatal(err)
		}
	}
}
