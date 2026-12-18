package bytecode

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"math"
	"os"
	"testing"
)

// The goldens below are official Lua 5.4.9 artifacts: `luac -o` captures
// taken 2026-12-18 from the reference build (scripts/setup-reference.sh,
// lua-5.4.9-src); the source chunks live beside them as .lua files.
// Byte-level identity with these captures is the BC acceptance criterion;
// the md5 guards pin golden integrity (house convention).

const officialDir = "../../testdata/bytecode/official"

// goldenMD5s records the md5 of each official capture at capture time.
var goldenMD5s = map[string]string{
	"t1.luac": "e91fb3e36934a9cf48ad5130cedb0229", // return 1
	"t2.luac": "7087e36a779a93a48b845852a6ea36ef", // mixed-type constants
	"t3.luac": "2d8b5a4ca0ee5f7cf878b1577827b4e5", // big int + 45-char string
	"t4.luac": "4722339f0d56c96a7177895399e24ea8", // nested function
}

func readGolden(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(officialDir + "/" + name)
	if err != nil {
		t.Fatalf("read official golden %s: %v", name, err)
	}
	sum := md5.Sum(data)
	if got := hex.EncodeToString(sum[:]); got != goldenMD5s[name] {
		t.Fatalf("golden %s md5 = %s, want %s (golden corrupted or tampered)",
			name, got, goldenMD5s[name])
	}
	return data
}

// collector accumulates writer blocks and counts the calls. The official
// dumpBlock skips zero-size blocks and latches on first writer failure
// (ldump.c:41-47); the counts in these tests verify both mirrors.
type collector struct {
	buf   bytes.Buffer
	calls int
}

func (c *collector) write(data []byte) error {
	c.calls++
	_, err := c.buf.Write(data)
	return err
}

// Sentinel decode failures — the official reason strings (lundump.c
// loadUnsigned/loadByte). BC-003 formalizes them as the undump error set.
var (
	errTruncated = errors.New("truncated chunk")
	errOverflow  = errors.New("integer overflow")
)

// loadUnsignedMirror decodes the dumpSize base-128 encoding, mirroring
// lundump.c loadUnsigned: `do { b = loadByte; if (x >= limit) overflow;
// x = (x<<7)|(b&0x7f); } while ((b & 0x80) == 0);` — the limit is shifted
// right by 7 once up front, and the mark byte ENDS the sequence.
func loadUnsignedMirror(data []byte, limit uint64) (uint64, error) {
	limit >>= 7
	x := uint64(0)
	for i := 0; ; i++ {
		if i >= len(data) {
			return 0, errTruncated
		}
		b := data[i]
		if x >= limit {
			return 0, errOverflow
		}
		x = (x << 7) | uint64(b&0x7f)
		if b&0x80 != 0 {
			return x, nil
		}
	}
}

// TestDumpHeaderGolden checks the 31-byte chunk preamble against every
// official capture: signature(4) + version(1) + format(1) + LUAC_DATA(6)
// + three sizeof bytes(3) + LUAC_INT int64 LE(8) + LUAC_NUM float64 LE(8).
// The header is capture-independent, so all four goldens must agree.
func TestDumpHeaderGolden(t *testing.T) {
	var c collector
	if err := DumpHeader(c.write); err != nil {
		t.Fatalf("DumpHeader: %v", err)
	}
	want := c.buf.String()
	for _, name := range []string{"t1.luac", "t2.luac", "t3.luac", "t4.luac"} {
		data := readGolden(t, name)
		if len(data) < 31 {
			t.Fatalf("%s: capture shorter than the 31-byte header", name)
		}
		if string(data[:31]) != want {
			t.Errorf("%s header mismatch:\ngot:  %x\nwant: %x", name, want, data[:31])
		}
	}
	if c.calls != 9 {
		t.Errorf("DumpHeader writer calls = %d, want 9 (one per dumpBlock)", c.calls)
	}
}

// TestDumpSizeEncoding pins the base-128 encoding: most-significant group
// first, 0x80 mark on the LAST byte, x == 0 as the single byte 0x80. The
// single-byte rows are official captures (offsets noted); the multi-byte
// rows are computed and mirror-decoder verified.
func TestDumpSizeEncoding(t *testing.T) {
	cases := []struct {
		name string
		x    uint64
		want []byte
	}{
		{"zero", 0, []byte{0x80}},       // official: t1.luac 0x28 linedefined dumpInt(0)
		{"one", 1, []byte{0x81}},        // official: t3.luac 0x93 sizeupvalues
		{"eight", 8, []byte{0x88}},      // official: t1.luac 0x20 "@t1.lua" string size
		{"forty-six", 46, []byte{0xae}}, // official: t3.luac 0x65 45-char string size
		{"max-7bit", 127, []byte{0xff}},
		{"two-groups", 128, []byte{0x01, 0x80}},
		{"two-groups-hi", 1088, []byte{0x08, 0xc0}},
		{"three-groups", 16384, []byte{0x01, 0x00, 0x80}},
		{"int-max", math.MaxInt32, []byte{0x07, 0x7f, 0x7f, 0x7f, 0xff}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var c collector
			d := &dumpState{w: c.write}
			d.dumpSize(tc.x)
			if c.calls != 1 {
				t.Errorf("dumpSize(%d) writer calls = %d, want 1", tc.x, c.calls)
			}
			if !bytes.Equal(c.buf.Bytes(), tc.want) {
				t.Errorf("dumpSize(%d) = %x, want %x", tc.x, c.buf.Bytes(), tc.want)
			}
			if got, err := loadUnsignedMirror(c.buf.Bytes(), math.MaxUint64); err != nil || got != tc.x {
				t.Errorf("mirror decode round-trip = %d, err %v, want %d", got, err, tc.x)
			}
		})
	}
	// Ten-group encoding: 2^63 is the largest shape the official loader
	// still decodes (see the MaxUint64 asymmetry subtest below).
	t.Run("ten-groups", func(t *testing.T) {
		var c collector
		d := &dumpState{w: c.write}
		d.dumpSize(1 << 63)
		want := []byte{0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x80}
		if !bytes.Equal(c.buf.Bytes(), want) {
			t.Errorf("dumpSize(2^63) = %x, want %x", c.buf.Bytes(), want)
		}
		if got, err := loadUnsignedMirror(c.buf.Bytes(), math.MaxUint64); err != nil || got != 1<<63 {
			t.Errorf("2^63 round-trip = %d, err %v", got, err)
		}
	})
	// The official loader REJECTS decoding MaxUint64's ten-group encoding:
	// loadUnsigned(SIZE_MAX) shifts the limit to 2^57-1, and at the tenth
	// iteration the accumulated x (the value >> 7) equals the limit exactly,
	// tripping "integer overflow". Every x in [2^64-128, 2^64-1] hits the
	// same wall. A benign asymmetry — no such size exists in a real chunk —
	// but BC-003's undump mirrors the guard verbatim and rejects the same
	// inputs.
	t.Run("uint64-max-official-asymmetry", func(t *testing.T) {
		var c collector
		d := &dumpState{w: c.write}
		d.dumpSize(math.MaxUint64)
		want := []byte{0x01, 0x7f, 0x7f, 0x7f, 0x7f, 0x7f, 0x7f, 0x7f, 0x7f, 0xff}
		if !bytes.Equal(c.buf.Bytes(), want) {
			t.Errorf("dumpSize(MaxUint64) = %x, want %x", c.buf.Bytes(), want)
		}
		// The mirror decoder reproduces the official rejection.
		if _, err := loadUnsignedMirror(c.buf.Bytes(), math.MaxUint64); err != errOverflow {
			t.Errorf("MaxUint64 decode err = %v, want integer overflow", err)
		}
	})
	// Round-trip sweep: every power-of-two boundary decodes back exactly.
	for _, x := range []uint64{0, 1, 127, 128, 16255, 16256, 1 << 21, math.MaxInt32, 1 << 32, 1 << 63} {
		var c collector
		d := &dumpState{w: c.write}
		d.dumpSize(x)
		if got, err := loadUnsignedMirror(c.buf.Bytes(), math.MaxUint64); err != nil || got != x {
			t.Errorf("round-trip %d = %d, err %v", x, got, err)
		}
	}
}

// TestDumpStringEncoding pins dumpString: NULL → dumpSize(0); a string →
// dumpSize(len+1) + raw bytes (NUL counted, never written); the empty
// string emits the size byte only (the official dumpVector skips the
// zero-size payload, ldump.c:36,41).
func TestDumpStringEncoding(t *testing.T) {
	t.Run("null", func(t *testing.T) {
		var c collector
		d := &dumpState{w: c.write}
		d.dumpString("", true)
		if !bytes.Equal(c.buf.Bytes(), []byte{0x80}) {
			t.Errorf("dumpString(NULL) = %x, want 80", c.buf.Bytes())
		}
	})
	t.Run("short-official", func(t *testing.T) {
		var c collector
		d := &dumpState{w: c.write}
		d.dumpString("@t1.lua", false)
		want := append([]byte{0x88}, "@t1.lua"...)
		if !bytes.Equal(c.buf.Bytes(), want) {
			t.Errorf("dumpString(@t1.lua) = %x, want %x", c.buf.Bytes(), want)
		}
	})
	t.Run("empty-string", func(t *testing.T) {
		var c collector
		d := &dumpState{w: c.write}
		d.dumpString("", false)
		// dumpSize(1) = 0x81; the zero-length payload block is skipped.
		if !bytes.Equal(c.buf.Bytes(), []byte{0x81}) || c.calls != 1 {
			t.Errorf("dumpString(\"\") = %x calls=%d, want 81 calls=1", c.buf.Bytes(), c.calls)
		}
	})
	t.Run("long-official", func(t *testing.T) {
		s := string(bytes.Repeat([]byte("x"), 45))
		var c collector
		d := &dumpState{w: c.write}
		d.dumpString(s, false)
		want := append([]byte{0xae}, []byte(s)...)
		if !bytes.Equal(c.buf.Bytes(), want) {
			t.Errorf("dumpString(45 x) = %x, want %x", c.buf.Bytes(), want)
		}
	})
	// The long capture itself, byte-for-byte (t3.luac 0x64-0x92: tag-free
	// string payload — the tag byte is BC-002's dumpConstants concern).
	t.Run("long-official-capture", func(t *testing.T) {
		data := readGolden(t, "t3.luac")
		payload := data[0x65:0x93] // size byte + 45 raw bytes
		if payload[0] != 0xae || len(payload) != 46 {
			t.Fatalf("capture framing changed: %x", payload[:2])
		}
		var c collector
		d := &dumpState{w: c.write}
		d.dumpString(string(payload[1:]), false)
		if !bytes.Equal(c.buf.Bytes(), payload) {
			t.Errorf("dumpString vs capture mismatch")
		}
	})
}

// TestDumpIntegerNumberGolden pins the raw payloads against the official
// header capture (t1.luac 0x0f-0x1e) and round-trips edge values through
// the little-endian bit patterns.
func TestDumpIntegerNumberGolden(t *testing.T) {
	data := readGolden(t, "t1.luac")
	t.Run("luac-int", func(t *testing.T) {
		var c collector
		d := &dumpState{w: c.write}
		d.dumpInteger(luacInt)
		want := data[0x0f:0x17]
		if !bytes.Equal(c.buf.Bytes(), want) {
			t.Errorf("dumpInteger(0x5678) = %x, want %x", c.buf.Bytes(), want)
		}
	})
	t.Run("luac-num", func(t *testing.T) {
		var c collector
		d := &dumpState{w: c.write}
		d.dumpNumber(luacNum)
		want := data[0x17:0x1f]
		if !bytes.Equal(c.buf.Bytes(), want) {
			t.Errorf("dumpNumber(370.5) = %x, want %x", c.buf.Bytes(), want)
		}
	})
	t.Run("round-trip", func(t *testing.T) {
		for _, x := range []int64{0, 1, -1, math.MaxInt64, math.MinInt64, luacInt} {
			var c collector
			d := &dumpState{w: c.write}
			d.dumpInteger(x)
			if got := int64(le64(c.buf.Bytes())); got != x {
				t.Errorf("dumpInteger round-trip %d = %d", x, got)
			}
		}
		// Bit-exact comparison: NaN and ±0.0 round-trip through the raw
		// payload unchanged (the official dumpVar writes sizeof bytes).
		// math.Copysign(0, -1) is a true negative zero — Go's -0.0 literal
		// folds to +0.0 (constant negation of zero).
		for _, x := range []float64{0, math.Copysign(0, -1), 1.5, 370.5, -2.5, math.Inf(1), math.Inf(-1), math.NaN(), math.MaxFloat64, math.SmallestNonzeroFloat64} {
			var c collector
			d := &dumpState{w: c.write}
			d.dumpNumber(x)
			if got := math.Float64frombits(le64(c.buf.Bytes())); math.Float64bits(got) != math.Float64bits(x) {
				t.Errorf("dumpNumber round-trip %v = %v (bits %x)", x, got, c.buf.Bytes())
			}
		}
	})
}

// le64 reads a little-endian uint64 out of an 8-byte slice.
func le64(b []byte) uint64 {
	v := uint64(0)
	for i := 7; i >= 0; i-- {
		v = v<<8 | uint64(b[i])
	}
	return v
}

// TestDumpBlockStatusLatch mirrors the official dumpBlock guards
// (ldump.c:41-47): the first writer failure latches the status, every
// later write is skipped, and the entry point reports the first error.
func TestDumpBlockStatusLatch(t *testing.T) {
	t.Run("fail-on-third-call", func(t *testing.T) {
		boom := errTest("boom")
		calls := 0
		d := &dumpState{w: func(data []byte) error {
			calls++
			if calls == 3 {
				return boom
			}
			return nil
		}}
		d.dumpHeader()
		if d.status != boom {
			t.Errorf("status = %v, want the first writer error", d.status)
		}
		if calls != 3 {
			t.Errorf("writer calls after latch = %d, want 3 (writes skipped)", calls)
		}
	})
	t.Run("error-surfaces-from-entry", func(t *testing.T) {
		boom := errTest("boom")
		err := DumpHeader(func(data []byte) error { return boom })
		if err != boom {
			t.Errorf("DumpHeader err = %v, want the writer error", err)
		}
	})
	t.Run("nil-status-when-clean", func(t *testing.T) {
		var c collector
		if err := DumpHeader(c.write); err != nil {
			t.Fatalf("DumpHeader: %v", err)
		}
		if c.calls != 9 {
			t.Errorf("calls = %d, want 9", c.calls)
		}
	})
}

// errTest is a sentinel error for the latch tests.
type errTest string

func (e errTest) Error() string { return string(e) }
