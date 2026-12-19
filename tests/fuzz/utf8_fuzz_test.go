package fuzz

// FuzzUTF8 drives the utf8 library surface (utf8.len/offset/codes/
// char — the official lutf8lib.c grammar) with arbitrary byte strings:
//
//   - no unrecovered panic;
//   - no unclassified failure (the runner contract: every operation is
//     pcall-wrapped, so DoString must return nil);
//   - determinism: the same input yields the identical digest in two
//     fresh States.
//
// Shapes probed against official 5.4.9 and golua54 2026-12-19:
// utf8.codes raises "invalid UTF-8 code" on the first invalid byte
// (pcall-captured); utf8.len returns (nil, pos) instead of raising;
// utf8.char accepts any integer (surrogate and over-range values
// included — both sides encode identically). Only counts, lengths and
// short messages reach print — encoded binaries never pollute the
// digest.

import (
	"strings"
	"testing"
)

func FuzzUTF8(f *testing.F) {
	for _, s := range utf8Seeds() {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s []byte) {
		src := utf8Script(luaQuoted(s))
		runTwiceEqual(t, "utf8 run", []string{"_G", "string", "utf8"}, nil, src)
	})
}

// utf8Script builds the probe script: len, offset at both ends, the
// codes iteration count (error-captured), and char probes derived from
// the input (first byte via string.byte, plus an over-range value).
func utf8Script(s string) string {
	return `local s = "` + s + `"
print(pcall(utf8.len, s))
print(pcall(utf8.offset, s, 1))
print(pcall(utf8.offset, s, -1))
do
  local ok, n = pcall(function()
    local c = 0
    for _ in utf8.codes(s) do c = c + 1 end
    return c
  end)
  if ok then print("codes", n) else print("codes-err", n) end
end
do
  local ok, r = pcall(utf8.char, string.byte(s, 1) or 65)
  if ok then print("char", #r) else print("char-err", r) end
end
do
  local ok, r = pcall(utf8.char, #s + 1114111)
  if ok then print("char-big", #r) else print("char-big-err", r) end
end
`
}

// utf8Seeds covers the validity corners: empty, pure ASCII, valid
// multi-byte (2/3/4-byte, U+FFFD, U+10FFFF max), truncated sequences,
// overlong encodings, surrogate encodings, out-of-range lead bytes,
// lone continuation bytes, NUL and control bytes, mixed valid/invalid
// runs, and scale shapes.
func utf8Seeds() [][]byte {
	return [][]byte{
		[]byte(""),
		[]byte("abc"),
		[]byte("a\x00b"),
		[]byte("\r\n\t"),
		[]byte("héllo wörld"), // valid 2-byte Latin-1 supplement
		[]byte("中文测试"),        // valid 3-byte CJK
		[]byte("😀 emoji"),     // valid 4-byte
		[]byte("\xff"),        // invalid lead
		[]byte("\x80"),        // lone continuation
		[]byte("\x80\x80"),
		[]byte("\xc3"),             // truncated 2-byte
		[]byte("\xc3\x28"),         // bad continuation
		[]byte("\xe5\xad"),         // truncated 3-byte
		[]byte("\xf0\x9f\x98"),     // truncated 4-byte
		[]byte("\xc0\x80"),         // overlong 2-byte
		[]byte("\xed\xa0\x80"),     // surrogate encoding
		[]byte("\xf5\x80\x80\x80"), // > U+10FFFF
		[]byte("\xf4\x8f\xbf\xbf"), // max valid U+10FFFF
		[]byte("\xef\xbf\xbd"),     // U+FFFD replacement char
		[]byte("ok\xFFbad"),        // mixed valid/invalid
		[]byte(strings.Repeat("a", 100)),
		[]byte(strings.Repeat("é", 50)),
		[]byte(strings.Repeat("\xff", 10)),
	}
}
