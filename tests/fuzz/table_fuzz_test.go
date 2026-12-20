package fuzz

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"testing"

	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// FuzzTable asserts the table implementation never panics and never lies
// (ADR-0003 behavioral contract), over decoded operation sequences:
//
//   - error discipline: Set fails only with *table.Error carrying the two
//     official messages ("table index is nil" / "table index is NaN"),
//     exactly for nil and NaN keys; every other key/value succeeds;
//   - set/get round-trips: a successful non-nil Set is readable back;
//     a nil-value Set clears the key;
//   - border validity: after every operation, #t is n == 0 or
//     (t[n] live and t[n+1] absent), per the manual (MaxInt64 is its own
//     border case);
//   - traversal: chaining Next from nil visits distinct keys exactly,
//     each pair agrees with Get, and positional resume returns exactly
//     the following pair of the traversal sequence (the pairs() contract);
//   - determinism: the same input run twice over fresh tables produces
//     the same observable digest (no hidden global state).
//
// Malformed or truncated input stops decoding gracefully (the decoder is
// total); unknown opcodes terminate the stream.
func FuzzTable(f *testing.F) {
	for _, seed := range tableSeeds() {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		ops, _ := decodeTableOps(data)
		digest := runTableOps(t, ops)
		digest2 := runTableOps(t, ops)
		if digest != digest2 {
			t.Fatalf("table operations are not deterministic:\n%s\n%s", digest, digest2)
		}
	})
}

// --- operation encoding ---------------------------------------------------

// Op codes for the fuzz stream. Each op is a code byte plus fixed/length-
// prefixed operands (uvarint/zigzag from encoding/binary, little-endian
// float64s). Keys and values cover the adversarial space: huge and
// negative integers, NUL-bearing strings, floats incl. 2^63 and NaN,
// booleans, the table itself (reference keys), and the two error keys.
const (
	opSetIntKey   byte = 0x01 // zigzag int key, zigzag int value
	opSetStrKey   byte = 0x02 // len-prefixed string key, zigzag int value
	opSetBoolKey  byte = 0x03 // 1-byte bool key, 1-byte bool value
	opSetFloatKey byte = 0x04 // float64 key, float64 value (NaN key -> error)
	opSetNilKey   byte = 0x05 // nil key -> "table index is nil"; zigzag value
	opSetNanKey   byte = 0x06 // NaN key -> "table index is NaN"; zigzag value
	opSetSelfKey  byte = 0x07 // the table as key (reference identity), zigzag value
	opDelIntKey   byte = 0x08 // zigzag int key (delete = set nil)
	opDelStrKey   byte = 0x09 // len-prefixed string key (delete)
	opGetIntKey   byte = 0x0A // zigzag int key (read)
	opGetStrKey   byte = 0x0B // len-prefixed string key (read)
	opLen         byte = 0x0C // #t
	opNextNil     byte = 0x0D // next(t, nil)
	opNextIntKey  byte = 0x0E // zigzag int key (next)
	opNextStrKey  byte = 0x0F // len-prefixed string key (next)
	opNextFloatK  byte = 0x10 // float64 key (next)
)

type fuzzTableOp struct {
	code      byte
	key       value.Value
	val       value.Value
	expectErr string // non-empty: the Set must fail with this official message
}

// readZigzag/appendZigzag map int64 to/from uvarint with the standard
// zigzag encoding: u = (x << 1) ^ (x >> 63).
func readZigzag(r *bytes.Reader) (int64, bool) {
	u, err := binary.ReadUvarint(r)
	if err != nil {
		return 0, false
	}
	return int64(u>>1) ^ -int64(u&1), true
}

func appendZigzag(b []byte, x int64) []byte {
	return binary.AppendUvarint(b, uint64(x<<1)^uint64(x>>63))
}

func readFloat(r *bytes.Reader) (float64, bool) {
	var buf [8]byte
	if _, err := io.ReadFull(r, buf[:]); err != nil {
		return 0, false
	}
	return math.Float64frombits(binary.LittleEndian.Uint64(buf[:])), true
}

func appendFloat(b []byte, f float64) []byte {
	var buf [8]byte
	binary.LittleEndian.PutUint64(buf[:], math.Float64bits(f))
	return append(b, buf[:]...)
}

func readLenStr(r *bytes.Reader) (string, bool) {
	n, err := binary.ReadUvarint(r)
	if err != nil {
		return "", false
	}
	if n > uint64(r.Len()) {
		return "", false // truncated: stop decoding
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return "", false
	}
	return string(buf), true
}

func appendLenStr(b []byte, s string) []byte {
	b = binary.AppendUvarint(b, uint64(len(s)))
	return append(b, s...)
}

// decodeTableOps decodes the fuzz stream into operations. It is total:
// truncated input or an unknown opcode ends the stream and returns the
// ops decoded so far.
func decodeTableOps(data []byte) ([]fuzzTableOp, bool) {
	r := bytes.NewReader(data)
	var ops []fuzzTableOp
	for {
		code, err := r.ReadByte()
		if err != nil {
			return ops, true
		}
		op := fuzzTableOp{code: code}
		switch code {
		case opSetIntKey:
			k, ok := readZigzag(r)
			if !ok {
				return ops, true
			}
			v, ok := readZigzag(r)
			if !ok {
				return ops, true
			}
			op.key, op.val = value.Int(k), value.Int(v)
		case opSetStrKey:
			s, ok := readLenStr(r)
			if !ok {
				return ops, true
			}
			v, ok := readZigzag(r)
			if !ok {
				return ops, true
			}
			op.key, op.val = value.Str(s), value.Int(v)
		case opSetBoolKey:
			kb, ok := readByte(r)
			if !ok {
				return ops, true
			}
			vb, ok := readByte(r)
			if !ok {
				return ops, true
			}
			op.key, op.val = value.Bool(kb != 0), value.Bool(vb != 0)
		case opSetFloatKey:
			kf, ok := readFloat(r)
			if !ok {
				return ops, true
			}
			vf, ok := readFloat(r)
			if !ok {
				return ops, true
			}
			op.key, op.val = value.Float(kf), value.Float(vf)
			if math.IsNaN(kf) {
				op.expectErr = "table index is NaN"
			}
		case opSetNilKey:
			v, ok := readZigzag(r)
			if !ok {
				return ops, true
			}
			op.key, op.val = value.Nil(), value.Int(v)
			op.expectErr = "table index is nil"
		case opSetNanKey:
			v, ok := readZigzag(r)
			if !ok {
				return ops, true
			}
			op.key, op.val = value.Float(math.NaN()), value.Int(v)
			op.expectErr = "table index is NaN"
		case opSetSelfKey:
			v, ok := readZigzag(r)
			if !ok {
				return ops, true
			}
			op.val = value.Int(v) // key bound to the table itself at run time
		case opDelIntKey:
			k, ok := readZigzag(r)
			if !ok {
				return ops, true
			}
			op.key, op.val = value.Int(k), value.Nil()
		case opDelStrKey:
			s, ok := readLenStr(r)
			if !ok {
				return ops, true
			}
			op.key, op.val = value.Str(s), value.Nil()
		case opGetIntKey:
			k, ok := readZigzag(r)
			if !ok {
				return ops, true
			}
			op.key = value.Int(k)
		case opGetStrKey:
			s, ok := readLenStr(r)
			if !ok {
				return ops, true
			}
			op.key = value.Str(s)
		case opLen, opNextNil:
			// No operands.
		case opNextIntKey:
			k, ok := readZigzag(r)
			if !ok {
				return ops, true
			}
			op.key = value.Int(k)
		case opNextStrKey:
			s, ok := readLenStr(r)
			if !ok {
				return ops, true
			}
			op.key = value.Str(s)
		case opNextFloatK:
			kf, ok := readFloat(r)
			if !ok {
				return ops, true
			}
			op.key = value.Float(kf)
		default:
			return ops, true // unknown opcode: end of stream
		}
		ops = append(ops, op)
	}
}

func readByte(r *bytes.Reader) (byte, bool) {
	b, err := r.ReadByte()
	return b, err == nil
}

// runTableOps executes the op sequence over a fresh table, asserting the
// contract invariants after every operation, and returns a deterministic
// digest of the observable results (for the determinism check).
func runTableOps(t *testing.T, ops []fuzzTableOp) string {
	t.Helper()
	tb := table.New()
	var digest bytes.Buffer
	for i, op := range ops {
		where := fmt.Sprintf("op %d (%#x)", i, op.code)
		switch op.code {
		case opSetIntKey, opSetStrKey, opSetBoolKey, opSetFloatKey,
			opSetNilKey, opSetNanKey, opSetSelfKey:
			k := op.key
			if op.code == opSetSelfKey {
				k = tb.Wrap()
			}
			err := tb.Set(k, op.val)
			if op.expectErr != "" {
				var terr *table.Error
				if !errors.As(err, &terr) {
					t.Fatalf("%s: Set(%s, %s) = %v, want error %q", where,
						keyDigest(k), valDigest(op.val), err, op.expectErr)
				}
				if terr.Msg != op.expectErr {
					t.Fatalf("%s: error %q, want %q", where, terr.Msg, op.expectErr)
				}
				digest.WriteString("S!")
				continue
			}
			if err != nil {
				t.Fatalf("%s: Set(%s, %s) failed: %v", where, keyDigest(k), valDigest(op.val), err)
			}
			got := tb.Get(k)
			if !equalValueNaN(got, op.val) {
				t.Fatalf("%s: after Set(%s, %s), Get = %s, want %s", where,
					keyDigest(k), valDigest(op.val), valDigest(got), valDigest(op.val))
			}
			digest.WriteString("S")
		case opDelIntKey, opDelStrKey:
			if err := tb.Set(op.key, value.Nil()); err != nil {
				t.Fatalf("%s: delete %s failed: %v", where, keyDigest(op.key), err)
			}
			if got := tb.Get(op.key); !got.IsNil() {
				t.Fatalf("%s: after deleting %s, Get = %s, want nil", where,
					keyDigest(op.key), valDigest(got))
			}
			digest.WriteString("D")
		case opGetIntKey, opGetStrKey:
			got := tb.Get(op.key)
			digest.WriteString("G" + valDigest(got))
		case opLen:
			n := tb.Len()
			checkBorder(t, where, tb, n)
			digest.WriteString("L" + strconv.FormatInt(n, 10))
		case opNextNil, opNextIntKey, opNextStrKey, opNextFloatK:
			nk, nv, more, err := tb.Next(op.key)
			switch {
			case err != nil:
				var terr *table.Error
				if !errors.As(err, &terr) || terr.Msg != "invalid key to 'next'" {
					t.Fatalf("%s: Next(%s) bad error: %v", where, keyDigest(op.key), err)
				}
				digest.WriteString("N!")
			case !more:
				digest.WriteString("N0")
			default:
				if nk.IsNil() {
					t.Fatalf("%s: Next(%s) returned a nil key with more=true", where, keyDigest(op.key))
				}
				if got := tb.Get(nk); !equalValueNaN(got, nv) {
					t.Fatalf("%s: Next(%s) = (%s, %s) but Get(%s) = %s", where,
						keyDigest(op.key), keyDigest(nk), valDigest(nv), keyDigest(nk), valDigest(got))
				}
				digest.WriteString("N1" + keyDigest(nk) + "," + valDigest(nv))
			}
		}
		// Periodic + final traversal contract checks.
		if i%16 == 0 || i == len(ops)-1 {
			checkTraversal(t, where, tb)
		}
	}
	return digest.String()
}

// checkBorder asserts #t is a valid border: n == 0, or t[n] is live and
// t[n+1] is absent (MaxInt64 is its own border case per the official
// hash_search weird case).
func checkBorder(t *testing.T, where string, tb *table.Table, n int64) {
	t.Helper()
	if n == 0 {
		return
	}
	at := tb.Get(value.Int(n))
	if at.IsNil() {
		t.Fatalf("%s: #t = %d but t[%d] is nil", where, n, n)
	}
	if n == math.MaxInt64 {
		return // the maximum integer is its own border
	}
	if next := tb.Get(value.Int(n + 1)); !next.IsNil() {
		t.Fatalf("%s: #t = %d but t[%d] is live too", where, n, n+1)
	}
}

// checkTraversal chains Next from nil and asserts the pairs() contract:
// distinct keys, each pair consistent with Get, positional resume returns
// exactly the following pair, and the chain terminates.
func checkTraversal(t *testing.T, where string, tb *table.Table) {
	t.Helper()
	var keys []value.Value
	var vals []value.Value
	seen := make(map[string]bool)
	var k value.Value
	for {
		nk, nv, more, err := tb.Next(k)
		if err != nil {
			t.Fatalf("%s: traversal from nil: %v", where, err)
		}
		if !more {
			break
		}
		dk := keyDigest(nk)
		if seen[dk] {
			t.Fatalf("%s: traversal visited key %s twice", where, dk)
		}
		seen[dk] = true
		if got := tb.Get(nk); !equalValueNaN(got, nv) {
			t.Fatalf("%s: traversal pair (%s, %s) disagrees with Get: %s", where,
				dk, valDigest(nv), valDigest(got))
		}
		keys = append(keys, nk)
		vals = append(vals, nv)
		k = nk
	}
	// Positional resume: Next(seq[i]) must return seq[i+1] (the official
	// findindex/luaH_next strictly-after semantics).
	for i := 0; i < len(keys); i++ {
		nk, nv, more, err := tb.Next(keys[i])
		if err != nil {
			t.Fatalf("%s: Next(seq[%d]=%s): %v", where, i, keyDigest(keys[i]), err)
		}
		if i+1 < len(keys) {
			if !more || keyDigest(nk) != keyDigest(keys[i+1]) || !equalValueNaN(nv, vals[i+1]) {
				t.Fatalf("%s: Next(seq[%d]=%s) = (%s, %s), want (%s, %s)", where, i,
					keyDigest(keys[i]), keyDigest(nk), valDigest(nv),
					keyDigest(keys[i+1]), valDigest(vals[i+1]))
			}
		} else if more {
			t.Fatalf("%s: Next(seq[%d]=%s) at traversal end returned %s", where, i,
				keyDigest(keys[i]), keyDigest(nk))
		}
	}
}

// equalValueNaN is value.Equal with NaN floats treated as equal: NaN ~=
// NaN is correct Lua semantics for stored values (only KEYS reject NaN).
func equalValueNaN(a, b value.Value) bool {
	if value.Equal(a, b) {
		return true
	}
	return a.Kind() == value.KindFloat && b.Kind() == value.KindFloat &&
		math.IsNaN(a.Float()) && math.IsNaN(b.Float())
}

// keyDigest renders a key for the determinism digest. Reference values
// digest as "R" (Go pointers differ between the two runs; reference
// identity itself is covered by the traversal/Get checks).
func keyDigest(v value.Value) string { return valDigest(v) }

func valDigest(v value.Value) string {
	switch v.Kind() {
	case value.KindNil:
		return "nil"
	case value.KindBool:
		if v.Bool() {
			return "true"
		}
		return "false"
	case value.KindInt:
		return "i" + strconv.FormatInt(v.Int(), 10)
	case value.KindFloat:
		return "f" + strconv.FormatFloat(v.Float(), 'g', -1, 64)
	case value.KindString:
		return "s" + strconv.Quote(v.Str())
	default:
		return "R"
	}
}

// tableSeeds builds the seed corpus: targeted streams hitting each op
// code, the error keys, dense array growth, holes, and truncation. Code
// bytes are appended raw; only operands use the zigzag/length/float
// encodings.
func tableSeeds() [][]byte {
	seeds := [][]byte{}
	seeds = append(seeds, nil) // empty stream

	// Dense array build + LEN + traversal + tail deletes + insert (p34 shape).
	b := []byte{}
	for i := int64(1); i <= 8; i++ {
		b = append(b, opSetIntKey)
		b = appendZigzag(b, i)
		b = appendZigzag(b, i*10)
	}
	b = append(b, opLen)
	b = append(b, opNextNil)
	for i := int64(5); i <= 8; i++ { // delete the tail
		b = append(b, opDelIntKey)
		b = appendZigzag(b, i)
	}
	b = append(b, opLen)
	b = append(b, opNextNil)
	b = append(b, opSetIntKey) // insert 9
	b = appendZigzag(b, 9)
	b = appendZigzag(b, 90)
	b = append(b, opLen)
	b = append(b, opGetIntKey)
	b = appendZigzag(b, 9)
	seeds = append(seeds, b)

	// Hash keys: strings, bools, floats (incl. NaN), self key, NEXT.
	b = nil
	b = append(b, opSetStrKey)
	b = appendLenStr(b, "alpha")
	b = appendZigzag(b, 1)
	b = append(b, opSetStrKey)
	b = appendLenStr(b, "a\x00b")
	b = appendZigzag(b, 2)
	b = append(b, opSetBoolKey, 1, 1)
	b = append(b, opSetBoolKey, 0, 0)
	b = append(b, opSetFloatKey)
	b = appendFloat(b, 1.5)
	b = appendFloat(b, 0.25)
	b = append(b, opSetFloatKey) // NaN key -> error path
	b = appendFloat(b, math.NaN())
	b = appendFloat(b, 7)
	b = append(b, opSetSelfKey)
	b = appendZigzag(b, 42)
	b = append(b, opLen, opNextNil)
	b = append(b, opGetStrKey)
	b = appendLenStr(b, "alpha")
	b = append(b, opNextIntKey)
	b = appendZigzag(b, 2)
	seeds = append(seeds, b)

	// Error keys, absent-key deletes, huge sparse key.
	b = nil
	b = append(b, opSetNilKey)
	b = appendZigzag(b, 1)
	b = append(b, opSetNanKey)
	b = appendZigzag(b, 2)
	b = append(b, opDelIntKey)
	b = appendZigzag(b, 12345)
	b = append(b, opDelStrKey)
	b = appendLenStr(b, "ghost")
	b = append(b, opGetIntKey)
	b = appendZigzag(b, math.MaxInt64)
	b = append(b, opSetIntKey) // huge sparse key (hash part)
	b = appendZigzag(b, 1<<40)
	b = appendZigzag(b, 5)
	b = append(b, opLen, opNextNil)
	seeds = append(seeds, b)

	// Truncated streams (decoder must stop gracefully).
	full := []byte{}
	full = append(full, opSetIntKey)
	full = appendZigzag(full, 1)
	full = appendZigzag(full, 10)
	full = append(full, opLen)
	for cut := 0; cut < len(full); cut++ {
		seeds = append(seeds, full[:cut])
	}
	return seeds
}
