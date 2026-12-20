package iolib

// The write family: g_write (liolib.c:664-688) and the io_write/f_write
// natives, plus the number formatting the g_write number path mirrors.

import (
	"math"
	"strconv"

	"github.com/huism/golua54/internal/platform"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// gWrite mirrors g_write (liolib.c:664-688). arg is the index of the first
// VALUE argument: io_write's handle sits above the arguments (gettop-1 counts
// them), f_write pushes self on top (gettop-2). Numbers format through the
// official's fprintf channels: lua_isinteger (STRICT ttisinteger — lapi.c:303;
// floats always take %.14g, probe zz5) -> %lld; else %.14g with the C
// library's inf/nan/-0 mappings. Strings go through checklstring + fwrite. On
// success the handle already on top is the single result; on failure
// fileresult reports (nil, msg, errno) keyed off the last write error.
func gWrite(L *runtime.State, s *Stream, arg int, fb string) (int, error) {
	nargs := L.GetTop() - arg
	status := true
	var lastErr error
	for i := range nargs {
		idx := arg + i
		v := L.Get(L.Ci().Func + idx)
		if v.IsNumber() {
			str := formatNumberValue(v)
			if _, err := s.write([]byte(str)); err != nil {
				status = false
				if lastErr == nil {
					lastErr = err
				}
			}
			continue
		}
		str, err := checkString(L, idx, fb)
		if err != nil {
			return 0, err
		}
		if _, err := s.write([]byte(str)); err != nil {
			status = false
			if lastErr == nil {
				lastErr = err
			}
		}
	}
	if status {
		return 1, nil // the handle is already on top — the official's "return 1"
	}
	return fileResultErr(L, lastErr)
}

// ioWriteNative mirrors io_write (liolib.c:691-693): getiofile pushes the
// default output handle above the arguments, then g_write with arg=1.
func ioWriteNative(L *runtime.State) (int, error) {
	s, err := getIoFile(L, ioOutput)
	if err != nil {
		return 0, err
	}
	return gWrite(L, s, 1, "io.write")
}

// fWriteNative mirrors f_write (liolib.c:696-700): tofile validates, then self
// is pushed on top (the value returned), then g_write with arg=2.
func fWriteNative(L *runtime.State) (int, error) {
	s, err := tofile(L, 1, "?")
	if err != nil {
		return 0, err
	}
	if err := L.Push(L.Get(L.Ci().Func + 1)); err != nil { // lua_pushvalue(L, 1)
		return 0, err
	}
	return gWrite(L, s, 2, "?")
}

// formatNumberValue mirrors the g_write number path (liolib.c:671-677):
// lua_isinteger (STRICT — only the integer subtype) -> LUA_INTEGER_FMT "%lld";
// else LUA_NUMBER_FMT "%.14g" with the C library's special-value renderings.
func formatNumberValue(v value.Value) string {
	switch v.Kind() {
	case value.KindInt:
		return strconv.FormatInt(v.Int(), 10)
	case value.KindFloat:
		return formatFloat(v.Float())
	default:
		return "" // unreachable: callers check IsNumber
	}
}

// formatFloat renders a float through the official's %.14g channel with the C
// library's special-value mappings (probe zz5): +Inf -> "inf", -Inf -> "-inf",
// NaN -> "nan"/"-nan" under the host printf convention (platform.NaNPrintfHasSign:
// glibc keeps the signbit's "-", macOS strips it — C probe 2026-12-20), -0.0
// -> "-0" (Signbit — Go's constant folding would lose the sign for a literal,
// so the guard is explicit).
func formatFloat(f float64) string {
	if math.IsInf(f, 1) {
		return "inf"
	}
	if math.IsInf(f, -1) {
		return "-inf"
	}
	if math.IsNaN(f) {
		// The host printf's NaN word (platform.PrintfNaN — see
		// value.NumberToString's caliber note).
		return platform.PrintfNaN(f)
	}
	if f == 0 && math.Signbit(f) {
		return "-0"
	}
	return strconv.FormatFloat(f, 'g', 14, 64)
}
