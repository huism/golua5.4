package string

// The simple functions of lstrlib.c (str_len, str_sub, str_reverse,
// str_lower, str_upper, str_rep, str_byte, str_char, str_dump), ported
// function by function. Byte semantics throughout: Lua strings are
// binary-safe; case mapping is C-locale ASCII only (bytes >= 0x80 pass
// through unchanged — golden t01 line 8, "a\230b").

import (
	"strings"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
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
		return 1, L.Push(L.NewString(s[start-1 : end])) // GC-008
	}
	return 1, L.Push(L.NewString("")) // GC-008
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
	return 1, L.Push(L.NewString(string(b))) // GC-008: creation-side charge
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
	return 1, L.Push(L.NewString(string(b))) // GC-008: creation-side charge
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
	return 1, L.Push(L.NewString(string(b))) // GC-008: creation-side charge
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
		return 1, L.Push(L.NewString("")) // GC-008
	}
	l, lsep := len(s), len(sep)
	if l+lsep < l || int64(l+lsep) > int64(maxSize)/n {
		return 0, libError(L, "resulting string too large")
	}
	if l == 0 && lsep == 0 {
		// STD-013 fast path: rep("", n) with no separator is "" for every
		// n ≥ 1 — the official loop (lstrlib.c str_rep) runs n-1
		// zero-length memcpys plus the final copy (measured 1.22s for
		// n = 10^9; the pre-fix Builder loop measured 2.27s — same O(n)
		// class, Go constant). Skipping identical no-op copies is
		// semantically exact; huge NON-empty reps keep the O(n) shape (the
		// official's too — the MAXSIZE ceiling above and the SEC-002
		// budget gate below bound them).
		return 1, L.Push(L.NewString(""))
	}
	totallen := int(n*int64(l) + (n-1)*int64(lsep))
	// SEC-002: the single-string ceiling + memory probe before the
	// allocation — CheckStringBuild projects the result length against the
	// configured ceiling (and the fresh-object estimate against the memory
	// budget). The official guard above is the MAX_SIZE caliber; this is
	// the budget caliber (registered in security.md).
	if err := L.CheckStringBuild(int64(totallen)); err != nil {
		return 0, err
	}
	var b strings.Builder
	b.Grow(totallen)
	for i := int64(0); i < n-1; i++ {
		b.WriteString(s)
		b.WriteString(sep)
	}
	b.WriteString(s) // last copy (not followed by separator)
	// GC-008: the suite's string-key weak-table battery (gc.lua:466-487)
	// charges through rep — the 4MB creations drive the count asserts.
	return 1, L.Push(L.NewString(b.String()))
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
	return 1, L.Push(L.NewString(string(b))) // GC-008: creation-side charge
}

// DumpNative mirrors str_dump (lstrlib.c:233-245): the official reads the
// strip flag with lua_toboolean BEFORE the function check (lstrlib.c:235 —
// the order is observable: strip truthiness decides the debug sections
// while a non-function first argument still reports "function expected"),
// truncates the stack to the function (lua_settop(L, 1), lstrlib.c:237, so
// lua_dump reads it at top-1 — lapi.c:1116; golua54 passes the proto
// explicitly and the result moveresults takes the last nres values, so
// extra arguments have no observable effect here and the truncation is not
// mirrored), and raises the bare "unable to dump given function" through
// libError (the luaL_error mirror: where(1) prefix when a Lua caller frame
// exists, bare through a pcall/C caller) exactly when lua_dump fails. The
// official lua_dump (lapi.c:1111-1123) returns status 1 for anything that
// is not an isLfunction closure — native functions included — because the
// str_dump collector writer always returns 0 (lstrlib.c:221-228).
//
// The serialization itself is bytecode.Dump (BC-002's luaU_dump mirror)
// over the closure's proto; the collector appends every block and returns
// nil unconditionally, so Dump's writer-failure channel stays empty — a
// non-nil error there is an internal invariant, surfaced not swallowed.
// The byte-identity goldens (official captures D1-D5) live in dump_test.go;
// the end-to-end shapes in tests/integration's s08 program.
func DumpNative(L *runtime.State) (int, error) {
	const fname = "dump"
	strip := toBoolean(L, 2) // read before the type check (official order)
	v, ok := stackArg(L, 1)
	if !ok || v.Kind() != value.KindFunction {
		got := "no value"
		if ok {
			// The official luaL_checktype -> tag_error -> luaL_typeerror
			// channel is __name-aware (lauxlib.c:194-205; CONF-001/B2).
			got = runtime.TypeArgName(L, v)
		}
		return 0, typeError(L, 1, fname, "function", got)
	}
	f, isFunc := runtime.AsFunction(v)
	if !isFunc {
		// Every KindFunction value wraps a *Function (WrapFunction is
		// the only constructor) — an internal invariant, not a
		// representable state.
		panic("string.dump: function value without a *Function payload")
	}
	if f.Closure == nil {
		// A native (the official CClosure/VLCF): lua_dump's
		// isLfunction is false -> status 1 -> the official's bare
		// "unable to dump given function".
		return 0, libError(L, "unable to dump given function")
	}
	proto, isProto := f.Closure.Proto.(*bytecode.Proto)
	if !isProto {
		// Every golua54 closure carries a *bytecode.Proto (compiler,
		// undumper, and VM construction sites) — internal invariant.
		panic("string.dump: closure proto is not a *bytecode.Proto")
	}
	var buf []byte
	collect := func(data []byte) error {
		buf = append(buf, data...)
		return nil // the official collector always returns 0 (lstrlib.c:227)
	}
	if err := bytecode.Dump(proto, collect, strip); err != nil {
		// Unreachable: the collector never fails and Dump's only error
		// channel is writer failure. Surfaced, not swallowed.
		return 0, err
	}
	return 1, L.Push(L.NewString(string(buf))) // GC-008
}
