package fuzz

// Shared surface for the State-driven fuzz targets (FuzzPattern,
// FuzzPack, FuzzUTF8): arbitrary fuzz bytes ride into the generated
// script as Lua string literals, and the runner pins the
// unclassified-failure contract — the generated scripts are
// syntactically valid and every runtime operation is pcall-wrapped by
// the generator, so DoString must return nil; anything else (a Lua
// error escaping the pcalls, or a Go-level failure from the pure
// libraries) is a bug per ADR-0008 and fails the target.

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/huism/golua54/lua"
)

// luaQuoted renders b as the body of a Lua short-string literal:
// printable ASCII (0x20..0x7e) passes raw except '\' and '"' (escaped);
// every other byte becomes \xNN. The two-digit form is unambiguous:
// the lexer reads exactly two hex digits (probed official 5.4.9 and
// golua54 2026-12-19: "\x41a" is 'A' followed by 'a'). Bytes >= 0x80
// also pass raw — Lua strings are byte strings and both lexers accept
// arbitrary raw bytes inside short strings (probed: lone 0x80 and UTF-8
// sequences round-trip identically on both sides).
func luaQuoted(b []byte) string {
	var sb strings.Builder
	sb.Grow(len(b) + len(b)/4 + 16)
	for i := 0; i < len(b); i++ {
		c := b[i]
		switch {
		case c == '\\':
			sb.WriteString(`\\`)
		case c == '"':
			sb.WriteString(`\"`)
		case c >= 0x20 && c < 0x7f:
			sb.WriteByte(c)
		default:
			fmt.Fprintf(&sb, `\x%02x`, c)
		}
	}
	return sb.String()
}

// runStateScript runs src in a fresh State with the given libraries
// (and optional limits; nil = official defaults), capturing stdout and
// stderr into one digest. The returned digest must be deterministic
// across runs; see the package comment above for the failure contract.
func runStateScript(t *testing.T, libs []string, limits *lua.Limits, src string) string {
	t.Helper()
	var out bytes.Buffer
	opts := []lua.Option{lua.WithStdout(&out), lua.WithStderr(&out)}
	if limits != nil {
		opts = append(opts, lua.WithLimits(*limits))
	}
	s := lua.NewState(opts...)
	defer s.Close()
	if err := s.OpenLibs(libs...); err != nil {
		t.Fatalf("OpenLibs: %v", err)
	}
	if err := s.DoString(src); err != nil {
		t.Fatalf("unclassified failure (%T): %v\nscript: %s", err, err, preview([]byte(src)))
	}
	return out.String()
}

// runTwiceEqual runs the script in two fresh States and fails on any
// digest divergence (the determinism contract of the State-driven
// targets).
func runTwiceEqual(t *testing.T, what string, libs []string, limits *lua.Limits, src string) {
	t.Helper()
	d1 := runStateScript(t, libs, limits, src)
	d2 := runStateScript(t, libs, limits, src)
	if d1 != d2 {
		t.Fatalf("nondeterministic %s:\n  %q\n  %q", what, preview([]byte(d1)), preview([]byte(d2)))
	}
}

// stripDecoration removes the runtime chunk:line decoration from an
// error message captured inside a pcall closure. The decorated form is
// `<chunk>:<line>: <msg>` (the DoString chunk is `[string "..."]`); no
// registered pattern/utf8/pack message contains ": ", so the LAST
// ": " occurrence is always the decoration separator — robust against
// adversarial chunk content (fuzzed pattern bytes can contain ": "
// raw, but the message side cannot).
func stripDecoration(msg string) string {
	if i := strings.LastIndex(msg, ": "); i >= 0 {
		return msg[i+2:]
	}
	return msg
}
