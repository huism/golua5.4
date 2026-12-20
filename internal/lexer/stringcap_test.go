package lexer

import (
	"testing"

	"github.com/huism/golua54/internal/token"
)

// SEC-002 string-ceiling battery (LimitStringLen): the single-string
// token cap fires when a string token completes — the decoded content
// (the token's Str caliber, not the raw source span) against the cap.
// The official has no such knob; the wording is registered in
// docs/compatibility/security.md. Comments are exempt (content
// discarded, never a token); 0 (the default) removes the cap.

// scanTokens drives the lexer to EOS, returning the first error and the
// first string token's decoded content ("" when the source has none).
func scanTokens(src string, strCap int) (string, error) {
	l := NewString(src)
	if strCap > 0 {
		l.LimitStringLen(strCap)
	}
	for {
		tok, err := l.Next()
		if err != nil {
			return "", err
		}
		if tok.Kind == token.EOS {
			return "", nil
		}
		if tok.Kind == token.String {
			return tok.Str, nil
		}
	}
}

func TestStringCapShort(t *testing.T) {
	t.Run("content-at-cap-passes", func(t *testing.T) {
		s, err := scanTokens(`local s = "0123456789"`, 10)
		if err != nil {
			t.Fatalf("content == cap: %v, want the token", err)
		}
		if s != "0123456789" {
			t.Errorf("Str = %q", s)
		}
	})
	t.Run("content-over-cap-fires", func(t *testing.T) {
		_, err := scanTokens(`local s = "01234567890"`, 10)
		if err == nil {
			t.Fatal("content > cap did not fire")
		}
		lerr, ok := err.(*Error)
		if !ok {
			t.Fatalf("err = %T, want *Error", err)
		}
		if lerr.Msg != "string length budget exhausted" {
			t.Errorf("Msg = %q", lerr.Msg)
		}
		if lerr.Near != "" || lerr.Line != 1 {
			t.Errorf("decoration = near %q line %d, want near \"\" line 1", lerr.Near, lerr.Line)
		}
	})
	t.Run("default-mode-unbounded", func(t *testing.T) {
		s, err := scanTokens(`local s = "01234567890"`, 0)
		if err != nil {
			t.Fatalf("no cap: %v, want the token", err)
		}
		if s != "01234567890" {
			t.Errorf("Str = %q", s)
		}
	})
	t.Run("line-2-string-reports-line-2", func(t *testing.T) {
		_, err := scanTokens("local a = 1\nlocal s = \"01234567890\"", 10)
		if err == nil {
			t.Fatal("did not fire")
		}
		lerr := err.(*Error)
		if lerr.Line != 2 {
			t.Errorf("Line = %d, want 2 (the token's line)", lerr.Line)
		}
	})
}

func TestStringCapLong(t *testing.T) {
	t.Run("content-at-cap-passes", func(t *testing.T) {
		s, err := scanTokens(`local s = [[0123456789]]`, 10)
		if err != nil {
			t.Fatalf("content == cap: %v, want the token", err)
		}
		if s != "0123456789" {
			t.Errorf("Str = %q", s)
		}
	})
	t.Run("content-over-cap-fires", func(t *testing.T) {
		_, err := scanTokens(`local s = [[01234567890]]`, 10)
		if err == nil {
			t.Fatal("content > cap did not fire")
		}
		if lerr, ok := err.(*Error); !ok || lerr.Msg != "string length budget exhausted" {
			t.Fatalf("err = %v, want the registered wording", err)
		}
	})
	t.Run("bracket-level-counts-content-only", func(t *testing.T) {
		// [==[...]==]: the separators are not content — cap 10 admits the
		// same 10-byte body as the level-0 bracket.
		s, err := scanTokens(`local s = [==[0123456789]==]`, 10)
		if err != nil {
			t.Fatalf("level-2 bracket at cap: %v, want the token", err)
		}
		if s != "0123456789" {
			t.Errorf("Str = %q", s)
		}
	})
	t.Run("multiline-counts-normalized", func(t *testing.T) {
		// "line1\nline2" normalizes to 11 bytes — over a cap of 10.
		if _, err := scanTokens("[[line1\nline2]]", 10); err == nil {
			t.Fatal("normalized content > cap did not fire")
		}
		s, err := scanTokens("[[line1\nline2]]", 11)
		if err != nil {
			t.Fatalf("normalized content == cap: %v, want the token", err)
		}
		if s != "line1\nline2" {
			t.Errorf("Str = %q", s)
		}
	})
}

func TestStringCapExemptions(t *testing.T) {
	t.Run("comments-are-exempt", func(t *testing.T) {
		// A long comment's content is discarded — never a token — so the
		// cap does not gate it.
		if _, err := scanTokens(`--[[0123456789]]
return 1`, 5); err != nil {
			t.Fatalf("a %d-byte long comment under cap 5: %v", 12, err)
		}
	})
	t.Run("escapes-count-decoded", func(t *testing.T) {
		// "\104\105\108\108\108" is a 20-byte source span but a 5-byte
		// token — the cap measures the decoded content (the Str caliber).
		s, err := scanTokens(`"\104\105\108\108\108"`, 10)
		if err != nil {
			t.Fatalf("decoded 5 bytes under cap 10: %v", err)
		}
		if s != "hilll" { // \104='h' \105='i' \108='l'
			t.Errorf("Str = %q, want %q", s, "hilll")
		}
		if _, err := scanTokens(`"\104\105\108\108\108"`, 4); err == nil {
			t.Fatal("decoded 5 bytes over cap 4 did not fire")
		}
	})
}
