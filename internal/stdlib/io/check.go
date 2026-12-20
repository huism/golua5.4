package iolib

// The lauxlib check/error helpers the io library mirrors, with the STD-007
// A1 name channel: the official luaL_argerror (lauxlib.c:176-191) derives the
// function name from lua_getinfo(L, "n") — the A1 resolver seam (L.ArgName)
// answers that query from the C function's own frame. The NULL-name arm takes
// the io topology fallback: the official's pushglobalfuncname (lauxlib.c:
// 79-98) scans package.loaded for the function — table functions resolve to
// "io.<name>", the file methods (the FILE* metatable's __index values) are
// unreachable from package.loaded -> "?".

import (
	"fmt"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// stackArg reads argument arg (1-based, official C-API indexing) — ok is
// false for a missing argument (the official's lua_isnone channel).
func stackArg(L *runtime.State, arg int) (value.Value, bool) {
	if arg > L.GetTop() {
		return value.Nil(), false
	}
	return L.Get(L.Ci().Func + arg), true
}

// raiseIoError raises with the official luaL_error decoration (lauxlib.c:
// 238-243): luaL_where(L, 1) + message. Where(1) from the native's C frame
// resolves the caller frame — a Lua caller decorates "src:line: ", a C caller
// (the pcall boundary) leaves it bare (probe i13). RaiseRunError adds no
// second decoration (the native frame is not Lua).
func raiseIoError(L *runtime.State, msg string) error {
	return L.RaiseRunError(L.Where(1) + msg)
}

// argError mirrors luaL_argerror (lauxlib.c:176-191) with the full name
// channel: the A1 seam for the method arm (arg-- / "on bad self"), the io
// topology fallback for the NULL arm. The official's "no stack frame" arm
// (lauxlib.c:178-179) is dead here — the base sentinel frame always exists.
func argError(L *runtime.State, arg int, fallback, extra string) error {
	name, kind := L.ArgName()
	if kind == "method" {
		arg-- // "do not count 'self'"
		if arg == 0 {
			return raiseIoError(L, fmt.Sprintf("calling '%s' on bad self (%s)", name, extra))
		}
	}
	if name == "" {
		name = fallback
	}
	return raiseIoError(L, fmt.Sprintf("bad argument #%d to '%s' (%s)", arg, name, extra))
}

// typeError mirrors luaL_typeerror (lauxlib.c:194-205): the metatable __name
// arm first (the FILE* metatable carries __name — luaL_newmetatable,
// lauxlib.c:320 — so a file handle argument reads "FILE*", probe zz7), then
// the standard type name; a missing argument reads "no value". The official's
// light-userdata special case (lauxlib.c:199-200 — "light userdata") is
// reached through the delegation below (debug.upvalueid tokens exist since
// STD-009; pinned by TestIOLightUserdataArm, STD-011).
func typeError(L *runtime.State, arg int, fallback, want string) error {
	v, ok := stackArg(L, arg)
	got := "no value"
	if ok {
		got = typeName(L, v)
	}
	return argError(L, arg, fallback, want+" expected, got "+got)
}

// typeName delegates to runtime.TypeArgName (STD-011 — the single source
// for the official luaL_typeerror's "got X" rendering, lauxlib.c:194-205:
// the metatable __name arm first, the light-userdata special case
// (lauxlib.c:199-200 — "light userdata"; the replica lacked it, rendering
// the public "userdata" instead — fixed by this delegation, the official
// capture pin is TestIOLightUserdataArm), else the standard name).
func typeName(L *runtime.State, v value.Value) string {
	return runtime.TypeArgName(L, v)
}

// checkString mirrors luaL_checkstring == luaL_checklstring(L, n, NULL)
// (lauxlib.h:139 -> lauxlib.c:405-409): a string passes; a number coerces
// through the official's lua_tolstring rendering (tostringbuff, lobject.c:
// 360-367 — the ".0" append for integer-looking floats; probe: io.open(3.0)
// tries "3.0"); anything else is "string expected, got X". The coerced string
// replaces the slot (lua_tolstring's setsvalue).
func checkString(L *runtime.State, arg int, fallback string) (string, error) {
	v, ok := stackArg(L, arg)
	if !ok {
		return "", typeError(L, arg, fallback, "string")
	}
	return checkStringVal(L, arg, fallback, v)
}

func checkStringVal(L *runtime.State, arg int, fallback string, v value.Value) (string, error) {
	switch v.Kind() {
	case value.KindString:
		return v.Str(), nil
	case value.KindInt, value.KindFloat:
		s := value.NumberToString(v)
		L.Set(L.Ci().Func+arg, L.NewString(s))
		return s, nil
	default:
		return "", typeError(L, arg, fallback, "string")
	}
}

// optString mirrors luaL_optstring (lauxlib.h:140 -> lauxlib.c:412-420): a
// missing or nil
// argument takes the default; otherwise checkString.
func optString(L *runtime.State, arg int, def, fallback string) (string, error) {
	v, ok := stackArg(L, arg)
	if !ok || v.IsNil() {
		return def, nil
	}
	return checkString(L, arg, fallback)
}

// checkInteger mirrors luaL_checkinteger (lauxlib.c:445-452 -> lua_tointegerx
// -> luaV_tointeger lvm.c:154-159): integers pass, floats need an exact
// integral representation, numeric strings coerce through the full-consumption
// Str2Num. The error messages are the official's (probe VM-009 / the base
// library's ErrorNative doc, stdlib/base/protect.go).
func checkInteger(L *runtime.State, arg int, fallback string) (int64, error) {
	v, ok := stackArg(L, arg)
	if !ok {
		return 0, typeError(L, arg, fallback, "number")
	}
	return checkIntegerVal(L, arg, fallback, v)
}

func checkIntegerVal(L *runtime.State, arg int, fallback string, v value.Value) (int64, error) {
	switch v.Kind() {
	case value.KindInt:
		return v.Int(), nil
	case value.KindFloat:
		if i, ok := v.ToInt(value.F2Ieq); ok {
			return i, nil
		}
		return 0, argError(L, arg, fallback, "number has no integer representation")
	case value.KindString:
		nv, ok := value.Str2Num(v.Str())
		if !ok {
			return 0, typeError(L, arg, fallback, "number")
		}
		return checkIntegerVal(L, arg, fallback, nv)
	default:
		return 0, typeError(L, arg, fallback, "number")
	}
}

// optInteger mirrors luaL_optinteger (lauxlib.c:455-458): a missing or nil
// argument takes the default; otherwise checkInteger.
func optInteger(L *runtime.State, arg int, def int64, fallback string) (int64, error) {
	v, ok := stackArg(L, arg)
	if !ok || v.IsNil() {
		return def, nil
	}
	return checkInteger(L, arg, fallback)
}

// checkOption mirrors luaL_checkoption (lauxlib.c:363-373): with a default the
// missing/nil argument takes it (optstring); without, checkstring. The match is
// strcmp-exact; failure: "invalid option '<name>'".
func checkOption(L *runtime.State, arg int, def string, hasDef bool, opts []string, fallback string) (int, error) {
	var name string
	var err error
	if hasDef {
		name, err = optString(L, arg, def, fallback)
	} else {
		name, err = checkString(L, arg, fallback)
	}
	if err != nil {
		return 0, err
	}
	for i, o := range opts {
		if o == name {
			return i, nil
		}
	}
	return 0, argError(L, arg, fallback, fmt.Sprintf("invalid option '%s'", name))
}

// checkAny mirrors luaL_checkany (lauxlib.c:399-402): fails ONLY on a missing
// argument ("value expected") — nil passes (probe i01: io.type(nil) is fine,
// io.type() raises).
func checkAny(L *runtime.State, arg int, fallback string) error {
	if _, ok := stackArg(L, arg); !ok {
		return argError(L, arg, fallback, "value expected")
	}
	return nil
}

// checkFile mirrors the tolstream macro (liolib.c:158) = luaL_checkudata
// (lauxlib.c:348-352 -> testudata 333-345): the argument must be a userdata
// whose metatable IS the registry's FILE* table (rawequal identity) and whose
// payload a *Stream. Failure: typeerror "FILE* expected, got X".
func checkFile(L *runtime.State, arg int, fallback string) (*Stream, error) {
	v, ok := stackArg(L, arg)
	if ok {
		if s, isFile := filePayload(L, v); isFile {
			return s, nil
		}
	}
	return nil, typeError(L, arg, fallback, fileHandle)
}

// tofile mirrors tofile (liolib.c:187-193): checkFile then the closed test.
func tofile(L *runtime.State, arg int, fallback string) (*Stream, error) {
	s, err := checkFile(L, arg, fallback)
	if err != nil {
		return nil, err
	}
	if s.isClosed() {
		return nil, raiseIoError(L, "attempt to use a closed file")
	}
	return s, nil
}

// filePayload is the luaL_testudata equivalent (lauxlib.c:333-345) without the
// error channel: the userdata whose metatable IS the registry's FILE* table
// (rawequal identity) and whose payload is a *Stream. ok is false for anything
// else (io.type's "not a file" arm, getIoFile's defensive arm).
func filePayload(L *runtime.State, v value.Value) (*Stream, bool) {
	if v.Kind() != value.KindUserdata || v.Object() == nil {
		return nil, false
	}
	if runtime.UserdataMetatable(v) != fileMetatable(L) {
		return nil, false
	}
	u, ok := runtime.UserDataObjOf(v)
	if !ok {
		return nil, false
	}
	s, ok := u.Data.(*Stream)
	return s, ok
}

// fileResult mirrors luaL_fileresult (lauxlib.c:246-263): success -> one result
// (true); failure -> three (nil, "fname: msg" or the bare msg, errno). The
// fname argument carries the official's NULL-vs-string distinction through
// the "" sentinel: "" renders the bare msg (the official's NULL arm —
// io_tmpfile liolib.c:307, the handle-channel fileresults), a non-empty name
// takes the "%s: %s" prefix. Calls whose official arm ALWAYS passes a
// filename (io_open liolib.c:277, io_popen liolib.c:299) use fileResultNamed:
// the official's fname is a C string, so an EMPTY filename still takes the
// prefix (probe 2026-12-21: io.open("", "r") -> (nil, ": Invalid argument",
// 22) — the CRT's EINVAL arm). en == 0 renders "(no extra info)" (the
// official's arm).
func fileResult(L *runtime.State, ok bool, fname string, en int) (int, error) {
	return fileresult(L, ok, fname, fname != "", en)
}

// fileResultNamed is the official's non-NULL-fname arm: the "%s: %s" prefix
// applies even when the filename is empty (see fileResult's note).
func fileResultNamed(L *runtime.State, ok bool, fname string, en int) (int, error) {
	return fileresult(L, ok, fname, true, en)
}

func fileresult(L *runtime.State, ok bool, fname string, named bool, en int) (int, error) {
	if ok {
		return 1, L.Push(value.Bool(true))
	}
	msg := strerror(en)
	if en == 0 {
		msg = "(no extra info)"
	}
	if named {
		msg = fname + ": " + msg
	}
	if err := L.Push(value.Nil()); err != nil {
		return 0, err
	}
	if err := L.Push(L.NewString(msg)); err != nil {
		return 0, err
	}
	return 3, L.Push(value.Int(int64(en)))
}

// fileResultErr is the fileresult failure arm keyed off a Go error (the
// official reads the process errno; golua54 carries the error's errno).
func fileResultErr(L *runtime.State, err error) (int, error) {
	return fileResult(L, false, "", errnoOf(err))
}

// msgString mirrors the lua_tostring the io_readline error arm applies to the
// second result (liolib.c:650): strings pass, numbers render through
// tostringbuff, anything else renders "(null)" (the official's pushfstring
// "%s" with a NULL pointer — glibc's rendering).
func msgString(v value.Value) string {
	switch v.Kind() {
	case value.KindString:
		return v.Str()
	case value.KindInt, value.KindFloat:
		return value.NumberToString(v)
	default:
		return "(null)"
	}
}
