package oslib

// The lauxlib check/error helpers the os library mirrors (STD-008), with the
// STD-007 A1 name channel shared with io: the official luaL_argerror
// (lauxlib.c:176-192) derives the function name from lua_getinfo(L, "n") — the
// A1 resolver seam (L.ArgName) answers that query. The os functions are
// reached as fields of the global `os` table, so the official's
// pushglobalfuncname (lauxlib.c:79-100) resolves them to "os.<name>"; the NULL
// arm takes that same qualified-name fallback here (the os library has no
// method-style C functions, so the "method" arm of argerror is unreachable —
// kept for structural fidelity with the io mirror).

import (
	"errors"
	"fmt"
	"syscall"

	"golua54/internal/runtime"
	"golua54/internal/table"
	"golua54/internal/value"
)

// stackArg reads argument arg (1-based, official C-API indexing) — ok is false
// for a missing argument (the official's lua_isnone channel).
func stackArg(L *runtime.State, arg int) (value.Value, bool) {
	if arg > L.GetTop() {
		return value.Nil(), false
	}
	return L.Get(L.Ci().Func + arg), true
}

// raiseError raises with the official luaL_error decoration (lauxlib.c:
// 226-234): luaL_where(L, 1) + message, concatenated. Where(1) from the
// native's C frame resolves the caller frame — a Lua caller decorates
// "src:line: ", a C caller (the pcall boundary) leaves it bare (the os error
// captures: field/representation errors are bare under pcall).
func raiseError(L *runtime.State, msg string) error {
	return L.RaiseRunError(L.Where(1) + msg)
}

// argError mirrors luaL_argerror (lauxlib.c:176-192) with the name channel:
// the A1 seam for the method arm (arg-- / "on bad self"), the os topology
// fallback for the NULL arm. The official's "no stack frame" arm
// (lauxlib.c:178-179) is dead here — the base sentinel frame always exists.
func argError(L *runtime.State, arg int, fallback, extra string) error {
	name, kind := L.ArgName()
	if kind == "method" {
		arg-- // "do not count 'self'"
		if arg == 0 {
			return raiseError(L, fmt.Sprintf("calling '%s' on bad self (%s)", name, extra))
		}
	}
	if name == "" {
		name = fallback
	}
	return raiseError(L, fmt.Sprintf("bad argument #%d to '%s' (%s)", arg, name, extra))
}

// typeError mirrors luaL_typeerror (lauxlib.c:194-205): the metatable __name
// arm first, then the standard type name; a missing argument reads "no value".
func typeError(L *runtime.State, arg int, fallback, want string) error {
	v, ok := stackArg(L, arg)
	got := "no value"
	if ok {
		got = typeName(L, v)
	}
	return argError(L, arg, fallback, want+" expected, got "+got)
}

// typeName mirrors the typeerror "got X" rendering: the value's metatable
// __name when a string (luaL_getmetafield's default arm), else the standard
// name (luaL_typename).
func typeName(L *runtime.State, v value.Value) string {
	var mt *table.Table
	switch v.Kind() {
	case value.KindTable:
		if t, ok := table.AsTable(v); ok {
			mt = t.Metatable()
		}
	case value.KindUserdata:
		mt = runtime.UserdataMetatable(v)
	case value.KindString:
		mt = L.StringMetatable()
	}
	if mt != nil {
		if nm := mt.Get(L.NewString("__name")); nm.IsString() {
			return nm.Str()
		}
	}
	return v.TypeName()
}

// checkString mirrors luaL_checkstring == luaL_checklstring(L, n, NULL)
// (lauxlib.h:139 -> lauxlib.c:405-409): a string passes; a number coerces
// through NumberToString; anything else is "string expected, got X". (Probe
// o15: os.setlocale(42) coerces to "42", os.setlocale(true) is a type error.)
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

// optString mirrors luaL_optstring (lauxlib.c:417-421): a missing or nil
// argument takes the default; otherwise checkString. (os.date's format defaults
// to "%c".)
func optString(L *runtime.State, arg int, def, fallback string) (string, error) {
	v, ok := stackArg(L, arg)
	if !ok || v.IsNil() {
		return def, nil
	}
	return checkString(L, arg, fallback)
}

// checkInteger mirrors luaL_checkinteger (lauxlib.c:445-453): integers pass,
// floats need an exact integral representation, numeric strings coerce. The os
// time arguments (l_gettime, loslib.c:60) and difftime operands ride this.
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
// argument takes the default; otherwise checkInteger. (os.exit's status defaults
// to EXIT_SUCCESS.)
func optInteger(L *runtime.State, arg int, def int64, fallback string) (int64, error) {
	v, ok := stackArg(L, arg)
	if !ok || v.IsNil() {
		return def, nil
	}
	return checkInteger(L, arg, fallback)
}

// checkTable mirrors luaL_checktype(L, 1, LUA_TTABLE) (os_time, loslib.c:352):
// a table passes; anything else is "table expected, got X" (probe o7).
func checkTable(L *runtime.State, arg int, fallback string) (*table.Table, error) {
	v, ok := stackArg(L, arg)
	if ok {
		if t, isTable := table.AsTable(v); isTable {
			return t, nil
		}
	}
	return nil, typeError(L, arg, fallback, "table")
}

// checkOption mirrors luaL_checkoption (lauxlib.c:361-373): with a default the
// missing/nil argument takes it; otherwise checkstring. The match is
// strcmp-exact; failure: "invalid option '<name>'" (os.setlocale's category).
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

// fileResult mirrors luaL_fileresult (lauxlib.c:245-262): success -> one result
// (true); failure -> three (nil, "fname: msg" or the bare msg when fname is
// empty, errno). os.remove passes the filename; os.rename passes NULL (the
// bare msg — probe o9: "No such file or directory" with no prefix). en == 0
// renders "(no extra info)".
func fileResult(L *runtime.State, ok bool, fname string, en int) (int, error) {
	if ok {
		return 1, L.Push(value.Bool(true))
	}
	msg := strerror(en)
	if en == 0 {
		msg = "(no extra info)"
	}
	if fname != "" {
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

// errnoOf extracts the errno from a Go filesystem error (the official's
// `errno = 0; op(); errno` pattern — golua54 carries the error's syscall.Errno).
func errnoOf(err error) int {
	if err == nil {
		return 0
	}
	var e syscall.Errno
	if errors.As(err, &e) {
		return int(e)
	}
	return 0
}

// strerror renders the errno through the glibc C-locale table (strerror(3)).
// The strings are the host glibc's authoritative rendering (verified against
// the reference build's toolchain for the errnos a file operation raises);
// unknown numbers take glibc's "Unknown error %d" fallback.
func strerror(en int) string {
	if msg, ok := errnoMessages[en]; ok {
		return msg
	}
	return fmt.Sprintf("Unknown error %d", en)
}

// errnoMessages is the glibc C-locale strerror table for the errno range a
// remove/rename operation can raise (errno.h, Linux/glibc — the strings are
// the host glibc's own, captured authoritatively).
var errnoMessages = map[int]string{
	1:  "Operation not permitted",           // EPERM
	2:  "No such file or directory",         // ENOENT
	13: "Permission denied",                 // EACCES
	16: "Device or resource busy",           // EBUSY
	17: "File exists",                       // EEXIST
	18: "Invalid cross-device link",         // EXDEV
	20: "Not a directory",                   // ENOTDIR
	21: "Is a directory",                    // EISDIR
	22: "Invalid argument",                  // EINVAL
	28: "No space left on device",           // ENOSPC
	30: "Read-only file system",             // EROFS
	39: "Directory not empty",               // ENOTEMPTY
	40: "Too many levels of symbolic links", // ELOOP
}
