package fuzz

// FuzzPack drives the string pack/unpack surface (string.packsize/
// pack/unpack — the official lstrlib.c getoption grammar: option
// letters, size suffixes, endianness/alignment options, 'c'/'s'/'z'
// string families, 'f'/'n'/'d' number families) with arbitrary format
// and data bytes:
//
//   - no unrecovered panic;
//   - no unclassified failure (the runner contract: every operation is
//     pcall-wrapped, so DoString must return nil);
//   - determinism: the same (format, data) pair yields the identical
//     digest in two fresh States.
//
// The sample values (7, "s", 2.5, true) exercise the argument-checking
// families: integer options reject the float ("number has no integer
// representation"), string options reject the number/boolean, extra
// values are ignored by the official grammar (probed both sides
// 2026-12-19). Only lengths, counts and short messages reach print —
// packed binary never pollutes the digest.

import (
	"testing"
)

func FuzzPack(f *testing.F) {
	for _, sd := range packSeeds() {
		f.Add(sd.format, sd.data)
	}
	f.Fuzz(func(t *testing.T, format []byte, data []byte) {
		src := packScript(luaQuoted(format), luaQuoted(data))
		runTwiceEqual(t, "pack run", []string{"_G", "string"}, nil, src)
	})
}

// packScript builds the probe script: packsize, a pack of the sample
// values, a round-trip unpack of the packed result when pack succeeded,
// and unpacks of the arbitrary data at both default and explicit
// position 1.
func packScript(format, data string) string {
	return `local fmt = "` + format + `"
local data = "` + data + `"
print(pcall(string.packsize, fmt))
local okp, packed = pcall(string.pack, fmt, 7, "s", 2.5, true)
if okp then
  print("pack", #packed)
  local oku, v1, pos = pcall(string.unpack, fmt, packed, 1)
  if oku then print("rt", pos) else print("rt-err", pos) end
else
  print("pack-err", packed)
end
print(pcall(string.unpack, fmt, data))
print(pcall(string.unpack, fmt, data, 1))
`
}

// packSeeds covers the option grammar (fixed/variable-width integer
// families, strings with and without prefixes, 'c' fixed strings,
// number families, padding/alignment), the option letters (endianness,
// '!'/size options), the registered error shapes (invalid option,
// missing 'c' size, variable-length packsize, short data), and the
// golden t03 huge-'c' shape.
// packSeed is one (format, data) corpus entry.
type packSeed struct{ format, data []byte }

func packSeeds() []packSeed {
	four := []byte{0, 0, 0, 0}
	eight := make([]byte, 8)
	return []packSeed{
		{[]byte("i4"), four},
		{[]byte("i8"), eight},
		{[]byte("i2i2"), []byte{0, 1, 0, 2}},
		{[]byte("bB"), []byte{7, 8}},
		{[]byte("hH"), []byte{0, 1, 0, 2}},
		{[]byte("lL"), eight},
		{[]byte("jJ"), eight},
		{[]byte("T"), eight},
		{[]byte("f"), []byte{0, 0, 0, 0}},
		{[]byte("n"), eight},
		{[]byte("d"), eight},
		{[]byte("s4"), []byte("abcd")},
		{[]byte("s8"), eight},
		{[]byte("z"), []byte("ab\x00")},
		{[]byte("c3"), []byte("abc")},
		{[]byte("c0"), []byte("")},
		{[]byte("c999999999"), []byte("x")}, // golden t03 shape (packsize only)
		{[]byte("i"), four},
		{[]byte("i4i4"), []byte{0, 0, 0, 1, 0, 0, 0, 2}},
		{[]byte(">2i2"), []byte{0, 1, 0, 2}},
		{[]byte("<2i2"), []byte{0, 1, 0, 2}},
		{[]byte("=2i2"), []byte{0, 1, 0, 2}},
		{[]byte("!4i4i4"), []byte{0, 0, 0, 1, 0, 0, 0, 2}},
		{[]byte("X4i4"), eight},
		{[]byte("xXx"), []byte{0, 0, 0}},
		{[]byte("i4xz"), []byte{0, 0, 0, 1, 0}},
		{[]byte(""), four},
		{[]byte("%"), four},
		{[]byte("\xff\xfe"), four},
		{[]byte("i4"), []byte{0, 0}},           // short data
		{[]byte("i8"), []byte{}},               // empty data
		{[]byte("z"), []byte("no terminator")}, // unterminated zstr
		{[]byte("s4"), []byte{0, 0}},           // short size prefix
		{[]byte("i4"), []byte{0xff, 0, 0, 0}},
		{[]byte("c3z"), []byte("ab\x00cd")},
		{[]byte("i999999999999999999999"), four}, // size overflow family
		{[]byte(" i4"), four},                    // space option
		{[]byte("zz"), []byte("a\x00b\x00")},
	}
}
