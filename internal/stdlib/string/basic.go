package string

// The simple functions of lstrlib.c (str_len, str_sub, str_reverse,
// str_lower, str_upper, str_rep, str_byte, str_char, str_dump), ported
// function by function. Byte semantics throughout: Lua strings are
// binary-safe; case mapping is C-locale ASCII only (bytes >= 0x80 pass
// through unchanged — golden t01 line 8, "a\230b").

import (
	"strings"

	"golua54/internal/runtime"
	"golua54/internal/value"
)

// maxSize mirrors MAXSIZE for a 64-bit size_t (lstrlib.c:49-51): INT_MAX —
// the largest total length str_rep will attempt.
const maxSize = 1<<31 - 1

// LenNative mirrors str_len (lstrlib.c:55-60): the byte length, not a rune
// count.
func LenNative(L *runtime.State) (int, error) {
	const fname = "len"
	s, err := checkString(L, 1, fname)
	if err != nil {
		return 0, err
	}
	return 1, L.Push(value.Int(int64(len(s))))
}

// SubNative mirrors str_sub (lstrlib.c:98-108): start through posrelatI,
// end through getendpos with default -1; start > end yields the empty
// string. The slice s[start-1:end] is exactly the C pushlstring window
// (s + start - 1, (end - start) + 1).
func SubNative(L *runtime.State) (int, error) {
	const fname = "sub"
	s, err := checkString(L, 1, fname)
	if err != nil {
		return 0, err
	}
	startArg, err := checkInteger(L, 2, fname)
	if err != nil {
		return 0, err
	}
	end, err := getendpos(L, 3, -1, len(s), fname)
	if err != nil {
		return 0, err
	}
	start := posrelatI(startArg, len(s))
	if start <= end {
		return 1, L.Push(value.Str(s[start-1 : end]))
	}
	return 1, L.Push(value.Str(""))
}

// ReverseNative mirrors str_reverse (lstrlib.c:110-120): byte reversal.
func ReverseNative(L *runtime.State) (int, error) {
	const fname = "reverse"
	s, err := checkString(L, 1, fname)
	if err != nil {
		return 0, err
	}
	b := []byte(s)
	for i, j := 0, len(b)-1; i < j; i, j = i+1, j-1 {
		b[i], b[j] = b[j], b[i]
	}
	return 1, L.Push(value.Str(string(b)))
}

// toLowerByte / toUpperByte mirror C tolower/toupper applied to uchar in the
// C locale: only ASCII letters map; every other byte (including >= 0x80)
// passes through unchanged.
func toLowerByte(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + ('a' - 'A')
	}
	return c
}

func toUpperByte(c byte) byte {
	if c >= 'a' && c <= 'z' {
		return c - ('a' - 'A')
	}
	return c
}

// LowerNative mirrors str_lower (lstrlib.c:122-132).
func LowerNative(L *runtime.State) (int, error) {
	const fname = "lower"
	s, err := checkString(L, 1, fname)
	if err != nil {
		return 0, err
	}
	b := []byte(s)
	for i := range b {
		b[i] = toLowerByte(b[i])
	}
	return 1, L.Push(value.Str(string(b)))
}

// UpperNative mirrors str_upper (lstrlib.c:134-144).
func UpperNative(L *runtime.State) (int, error) {
	const fname = "upper"
	s, err := checkString(L, 1, fname)
	if err != nil {
		return 0, err
	}
	b := []byte(s)
	for i := range b {
		b[i] = toUpperByte(b[i])
	}
	return 1, L.Push(value.Str(string(b)))
}

// RepNative mirrors str_rep (lstrlib.c:146-172): n <= 0 yields the empty
// string; the overflow guard is the official "l + lsep < l || l + lsep >
// MAXSIZE / n" check ("resulting string too large"); the last copy carries no
// separator.
func RepNative(L *runtime.State) (int, error) {
	const fname = "rep"
	s, err := checkString(L, 1, fname)
	if err != nil {
		return 0, err
	}
	n, err := checkInteger(L, 2, fname)
	if err != nil {
		return 0, err
	}
	sep, err := optString(L, 3, "", fname)
	if err != nil {
		return 0, err
	}
	if n <= 0 {
		return 1, L.Push(value.Str(""))
	}
	l, lsep := len(s), len(sep)
	if l+lsep < l || int64(l+lsep) > int64(maxSize)/n {
		return 0, libError(L, "resulting string too large")
	}
	totallen := int(n*int64(l) + (n-1)*int64(lsep))
	var b strings.Builder
	b.Grow(totallen)
	for i := int64(0); i < n-1; i++ {
		b.WriteString(s)
		b.WriteString(sep)
	}
	b.WriteString(s) // last copy (not followed by separator)
	return 1, L.Push(value.Str(b.String()))
}

// ByteNative mirrors str_byte (lstrlib.c:174-190): the positional window
// [posi, pose] (1-based, inclusive) as one integer per byte; posi > pose
// yields no values; the slice longer than INT_MAX and the stack check both
// report "string slice too long". Note getendpos's default is pi — the
// UN-relativized start argument, exactly as the C reads it.
func ByteNative(L *runtime.State) (int, error) {
	const fname = "byte"
	s, err := checkString(L, 1, fname)
	if err != nil {
		return 0, err
	}
	pi, err := optInteger(L, 2, 1, fname)
	if err != nil {
		return 0, err
	}
	posi := posrelatI(pi, len(s))
	pose, err := getendpos(L, 3, pi, len(s), fname)
	if err != nil {
		return 0, err
	}
	if posi > pose {
		return 0, nil // empty interval; return no values
	}
	if int64(pose-posi) >= int64(maxSize) { // arithmetic overflow?
		return 0, libError(L, "string slice too long")
	}
	n := pose - posi + 1
	if err := L.CheckStack(n); err != nil {
		return 0, err
	}
	for i := 0; i < n; i++ {
		if err := L.Push(value.Int(int64(s[posi-1+i]))); err != nil {
			return 0, err
		}
	}
	return n, nil
}

// CharNative mirrors str_char (lstrlib.c:192-204): each argument is an
// integer code point coerced through checkInteger; values above UCHAR_MAX
// (negatives wrap to huge unsigned values) report "value out of range"; the
// bytes are concatenated into one result.
func CharNative(L *runtime.State) (int, error) {
	const fname = "char"
	n := L.GetTop()
	b := make([]byte, n)
	for i := 1; i <= n; i++ {
		c, err := checkInteger(L, i, fname)
		if err != nil {
			return 0, err
		}
		cu := uint64(c) // (lua_Unsigned) cast: negatives wrap
		if cu > 255 {
			return 0, argError(L, i, fname, "value out of range")
		}
		b[i-1] = byte(cu)
	}
	return 1, L.Push(value.Str(string(b)))
}

// DumpNative is the str_dump entry (lstrlib.c:230-247): the official reads
// the strip flag BEFORE the function check (the order is observable in the
// error shape) and then serializes the function. The serializer is BC-001
// (bytecode interop); until then the argument checks run first — the golden
// t09 shape "bad argument #1 to 'string.dump' (function expected, got
// number)" is preserved — and the dump itself reports ErrUnimplemented
// (CLAUDE.md §6: unimplemented features error explicitly and are registered
// in TASKS.md).
func DumpNative(L *runtime.State) (int, error) {
	const fname = "dump"
	_ = toBoolean(L, 2) // strip: read before the type check (official order)
	v, ok := stackArg(L, 1)
	if !ok || v.Kind() != value.KindFunction {
		got := "no value"
		if ok {
			got = v.TypeName()
		}
		return 0, typeError(L, 1, fname, "function", got)
	}
	return 0, &runtime.ErrUnimplemented{What: "string.dump"}
}
