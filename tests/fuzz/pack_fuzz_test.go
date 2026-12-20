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
//     digest in two fresh States;
//   - resource guard: 'c<N>' fields ≥ 100MB are skipped before the run
//     (STD-013 — the official getnum consumes sizes up to ~(int)MAXSIZE
//     and pack legitimately allocates+pads the field, official parity;
//     the two-run contract doubles the transient peak and aggregating
//     such fields across fuzz workers exhausts host memory — the
//     CI-002 worker-death class. The skipped range stays pinned by
//     golden t03, the STD-013 allocation test, and conformance.)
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
		// STD-013 resource guard: skip 'c' fields ≥ 100MB before the run
		// (charFieldHuge — official-parity allocation, two-run peak
		// doubling, worker aggregation; the class stays pinned by golden
		// t03, the allocation test, and conformance).
		if charFieldHuge(format) {
			t.Skip("huge 'c<N>' field >= 100MB (STD-013 guard)")
		}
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

// getnumLimit mirrors the official getnum stop bound ((int)MAXSIZE -
// 9)/10 (lstrlib.c getnum: `a = a*10 + digit; while (isdigit(next) &&
// a <= ((int)MAXSIZE - 9)/10)` — the digit crossing the bound is
// consumed, then consumption halts).
const getnumLimit = (1<<31 - 1 - 9) / 10

// charFieldGuardBytes is the STD-013 threshold: 'c' fields at or above
// 100MB are skipped by the FuzzPack guard. Below it a worker's worst
// case stays ≈ 2× the field (the two-run contract + GC lag), so 16
// workers aggregate ≈ 3GB — safe on constrained hosts and the weekly
// runner. The skipped class keeps its pinning elsewhere: golden t03
// (packsize shape), the STD-013 allocation-bound test (50MB field), and
// official conformance.
const charFieldGuardBytes = 100_000_000

// charFieldHuge reports whether the format carries a 'c' option whose
// getnum-consumed size is ≥ charFieldGuardBytes. The simulation mirrors
// the official consumption exactly (leading zeros count as digits but
// not as value; the limit stop consumes the crossing digit and halts).
// Only 'c' is checked: it is the sole option padding a field to the
// declared size regardless of the data length ('s' prefix widths and
// integer sizes are bounded by their own official checks).
func charFieldHuge(format []byte) bool {
	for i := 0; i < len(format); i++ {
		if format[i] != 'c' {
			continue
		}
		a := int64(0)
		j := i + 1
		for j < len(format) && format[j] >= '0' && format[j] <= '9' {
			a = a*10 + int64(format[j]-'0')
			j++
			if a > getnumLimit {
				break // official stop: the consumed value is final
			}
		}
		if a >= charFieldGuardBytes {
			return true
		}
	}
	return false
}

// packSeeds covers the option grammar (fixed/variable-width integer
// families, strings with and without prefixes, 'c' fixed strings,
// number families, padding/alignment), the option letters (endianness,
// '!'/size options), the registered error shapes (invalid option,
// missing 'c' size, variable-length packsize, short data), and a
// sub-threshold 'c' pad shape (the golden t03 huge-'c' packsize shape
// stays pinned in pack_test.go; the STD-013 guard skips 'c' fields
// ≥ 100MB — see charFieldHuge).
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
		{[]byte("c9999999"), []byte("x")}, // sub-threshold 'c' pad shape (9999999 bytes; the golden t03 huge packsize shape stays pinned in pack_test.go)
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

// TestCharFieldHuge pins the STD-013 guard's getnum simulation against
// the official consumption semantics (lstrlib.c getnum) and the
// threshold boundary.
func TestCharFieldHuge(t *testing.T) {
	tests := []struct {
		name   string
		format string
		want   bool
	}{
		{"nine-nines-stop-999999999", "c9999999999999999", true},    // CI-002 death shape: 9 digits consumed, 999999999 ≥ 1e8
		{"ten-digit-2e9", "c002000000000000000", true},              // 8ac8865d's consumed size (2e9)
		{"limit-stop-214748364", "c2147483647", true},               // 9th digit crosses the bound; consumed value ≥ 1e8
		{"boundary-1e8", "c100000000", true},                        // exactly at the threshold
		{"eight-nines-under", "c99999999", false},                   // 99999999 < 1e8 (max kept field ≈ 95MB)
		{"seed-shape-7-nines", "c9999999", false},                   // the corpus seed stays below
		{"leading-zeros", "c000000001", false},                      // 9 digits, value 1 — a digit-count guard would misjudge
		{"no-size", "c", false},                                     // official "missing size" error path
		{"zero-size", "c0", false},                                  // 'c0' legal (golden t15 shape)
		{"s-option-not-guarded", "s99999999", false},                // only 'c' pads to size
		{"int-family-not-guarded", "i999999999999999999999", false}, // bounded integer-size error
		{"c-later-in-format", "x4cc999999999", true},                // scan past other options
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := charFieldHuge([]byte(tc.format)); got != tc.want {
				t.Errorf("charFieldHuge(%q) = %v, want %v", tc.format, got, tc.want)
			}
		})
	}
}
