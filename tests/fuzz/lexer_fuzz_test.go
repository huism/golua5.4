// Package fuzz holds fuzz targets for golua54 components (spec §20:
// fuzzing is a first-class test category). Targets use the public API of
// the package under test.
package fuzz

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/huism/golua54/internal/lexer"
	"github.com/huism/golua54/internal/token"
)

// FuzzLexer asserts the lexer never panics and never lies:
//   - every error is a *lexer.Error with a non-empty message;
//   - a clean run ends with exactly one EOS token;
//   - lexing is deterministic (same input -> same result), including the
//     error message, near fragment and line.
func FuzzLexer(f *testing.F) {
	seeds := []string{
		"",
		"x",
		"local x = 42",
		"1..2",              // malformed number
		"\"abc",             // unfinished string
		"'abc",              // unfinished string
		"[[abc",             // unfinished long string
		"--[[abc",           // unfinished long comment
		"[=x",               // invalid long string delimiter
		"\"\\q\"",           // invalid escape sequence
		"\"\\x4\"",          // hexadecimal digit expected
		"\"\\256\"",         // decimal escape too large
		"\"\\u{80000000}\"", // UTF-8 value too large
		"\"\\u0041\"",       // missing '{'
		"0x1p3 0x.8 0X1P-2",
		"1e999 -1e-999 .5 5. 00 0x0",
		"\"a\\z\n\nb\\\"c\"",
		"a\rb\r\nc\n\rd",
		"#!/usr/bin/lua\nprint('hi') --[==[x]=]b]==]",
		"\xef\xbb\xbflocal s = \"\xc3\xa9\000\001\"",
		"::lbl:: goto lbl",
		"function f(...) return ... end",
		"{1,2,3;4;5}",
		"a<b<=c>d>=e~=f==g<<h>>i//j%k^l&m|n~o",
		strings64(),
	}
	for _, s := range seeds {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		toks, err := lexer.New(data).All()
		if err != nil {
			var le *lexer.Error
			if !errors.As(err, &le) {
				t.Fatalf("error type %T, want *lexer.Error", err)
			}
			if le.Msg == "" {
				t.Fatal("empty error message")
			}
			if le.Line < 1 {
				t.Fatalf("error line %d < 1", le.Line)
			}
			// determinism: a fresh lexer must produce the identical error
			_, err2 := lexer.New(data).All()
			var le2 *lexer.Error
			if !errors.As(err2, &le2) {
				t.Fatalf("non-deterministic: first run errored (%T), second %T", err, err2)
			}
			if le.Msg != le2.Msg || le.Near != le2.Near || le.Line != le2.Line {
				t.Fatalf("non-deterministic error: %+v vs %+v", le, le2)
			}
			return
		}
		if len(toks) == 0 || toks[len(toks)-1].Kind != token.EOS {
			t.Fatalf("clean run must end with EOS, got %d tokens", len(toks))
		}
		// no token may appear before the first non-space byte... (positions
		// are monotonic per line); the strong invariant is determinism:
		toks2, err2 := lexer.New(data).All()
		if err2 != nil {
			t.Fatalf("non-deterministic: first run clean, second errored: %v", err2)
		}
		if len(toks) != len(toks2) {
			t.Fatalf("non-deterministic token count: %d vs %d", len(toks), len(toks2))
		}
		for i := range toks {
			if !sameToken(toks[i], toks2[i]) {
				t.Fatalf("non-deterministic token %d: %+v vs %+v", i, toks[i], toks2[i])
			}
		}
	})
}

func sameToken(a, b token.Token) bool {
	return a.Kind == b.Kind && a.Int == b.Int &&
		math.Float64bits(a.Float) == math.Float64bits(b.Float) &&
		a.Str == b.Str && a.Raw == b.Raw &&
		a.Pos.Line == b.Pos.Line && a.Pos.Col == b.Pos.Col
}

// strings64 returns a deterministic pseudo-random byte blob exercising
// high bytes, control characters and mixed token classes.
func strings64() string {
	var sb []byte
	x := uint32(0x12345678)
	for i := 0; i < 64; i++ {
		x = x*1664525 + 1013904223
		b := byte(x >> 16)
		switch i % 8 {
		case 0:
			b = 'a' + byte(x%26) // letters
		case 1:
			b = '0' + byte(x%10) // digits
		case 2:
			b = " \t\n\r\"'[]=-+*/%<>~:;,.#|&^!"[(x % 20)] // punctuation
		case 3:
			b = byte(x >> 24) // arbitrary byte (incl. >= 128)
		}
		sb = append(sb, b)
	}
	return string(sb)
}

// TestSeedCorpus runs every seed file in testdata/lexer through the lexer.
// Seeds are regression material for LEX-009 (fuzz corpus) and must never
// panic; errors must be well-formed *lexer.Error values.
func TestSeedCorpus(t *testing.T) {
	dir := filepath.Join("..", "..", "testdata", "lexer")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read seed dir %s: %v", dir, err)
	}
	ran := 0
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatalf("read %s: %v", name, err)
			}
			toks, err := lexer.New(data).All()
			if err != nil {
				var le *lexer.Error
				if !errors.As(err, &le) {
					t.Fatalf("error type %T", err)
				}
				if le.Msg == "" {
					t.Fatal("empty error message")
				}
				t.Logf("%s: error at line %d: %s", name, le.Line, le.Error())
				return
			}
			if len(toks) == 0 || toks[len(toks)-1].Kind != token.EOS {
				t.Fatalf("clean run must end with EOS")
			}
			t.Logf("%s: %d tokens", name, len(toks))
			ran++
		})
	}
	if ran == 0 {
		t.Error("no seed files ran")
	}
}
