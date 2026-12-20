package oslib

// The remaining loslib.c surface: os_execute/os_exit/os_getenv/os_setlocale/
// os_remove/os_rename/os_tmpname (loslib.c:142-185, 382-404). os_execute runs
// system(cmd) through the platform shell channel (the host spawn with the
// parent's stdio inherited) and maps the result through the same
// l_inspectstat/execresult channel io's popen uses. os.exit computes the
// status, optionally closes the State (the arg2 lua_close arm), then
// os.Exit. os_setlocale validates the category but golua54 has no locale
// layer — only the C locale exists (a registered deviation).

import (
	"os"

	"github.com/huism/golua54/internal/platform"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// osExecuteNative mirrors os_execute (loslib.c:142-153): optstring(1, NULL) cmd,
// system(cmd) through the platform shell channel (the host spawn — "sh -c cmd"
// on POSIX, the verbatim "cmd /c cmd" command line on Windows — with the
// parent's stdio inherited: system(3) inherits; Go's exec defaults the child's
// descriptors to /dev/null, so the arms wire them explicitly). A NULL cmd
// probes shell availability (ShellAvail — the CRT's COMSPEC caliber on
// Windows); a present cmd maps the result through luaL_execresult (the wait
// status caliber — l_inspectstat on POSIX, the exit-code passthrough on
// Windows — lives in the channel's arms).
func osExecuteNative(L *runtime.State) (int, error) {
	v, ok := stackArg(L, 1)
	if !ok || v.IsNil() {
		// cmd == NULL: system(NULL) -> true iff a shell is available.
		if platform.ShellAvail() {
			return 1, L.Push(value.Bool(true))
		}
		return 1, L.Push(value.Bool(false))
	}
	cmd, err := checkString(L, 1, "os.execute")
	if err != nil {
		return 0, err
	}
	stat, what, spawnErr := platform.System(cmd)
	if spawnErr != nil {
		// system() itself failed to run the command (the stat != 0 &&
		// errno != 0 arm) -> fileresult(0, NULL).
		return fileResult(L, false, "", errnoOf(spawnErr))
	}
	return execResultStat(L, stat, what)
}

// execResultStat is luaL_execresult's tail (lauxlib.c): exit-0 -> true, anything
// else -> fail (nil); then (true|nil, what, stat).
func execResultStat(L *runtime.State, stat int, what string) (int, error) {
	if what == "exit" && stat == 0 {
		if err := L.Push(value.Bool(true)); err != nil {
			return 0, err
		}
	} else {
		if err := L.Push(value.Nil()); err != nil {
			return 0, err
		}
	}
	if err := L.Push(L.NewString(what)); err != nil {
		return 0, err
	}
	return 3, L.Push(value.Int(int64(stat)))
}

// osExitNative mirrors os_exit (loslib.c:394-404): a boolean status maps to
// EXIT_SUCCESS/EXIT_FAILURE, otherwise optinteger (default EXIT_SUCCESS); a
// truthy arg2 closes the State (lua_close) before exit.
func osExitNative(L *runtime.State) (int, error) {
	var status int
	if v, ok := stackArg(L, 1); ok && v.Kind() == value.KindBool {
		if v.Bool() {
			status = 0 // EXIT_SUCCESS
		} else {
			status = 1 // EXIT_FAILURE
		}
	} else {
		s, err := optInteger(L, 1, 0, "os.exit")
		if err != nil {
			return 0, err
		}
		status = int(s)
	}
	if v, ok := stackArg(L, 2); ok && luaTruthy(v) {
		L.CloseState()
	}
	os.Exit(status)
	return 0, nil // unreachable
}

// luaTruthy mirrors lua_toboolean: only nil and false are falsy.
func luaTruthy(v value.Value) bool {
	switch v.Kind() {
	case value.KindNil:
		return false
	case value.KindBool:
		return v.Bool()
	default:
		return true
	}
}

// osGetenvNative mirrors os_getenv (loslib.c:182-185): getenv(checkstring(1));
// a NULL result pushes nil.
func osGetenvNative(L *runtime.State) (int, error) {
	name, err := checkString(L, 1, "os.getenv")
	if err != nil {
		return 0, err
	}
	if val, ok := os.LookupEnv(name); ok {
		return 1, L.Push(L.NewString(val))
	}
	return 1, L.Push(value.Nil())
}

// localeCategories mirrors os_setlocale's catnames[] (loslib.c:385-386).
var localeCategories = []string{"all", "collate", "ctype", "monetary", "numeric", "time"}

// osSetlocaleNative mirrors os_setlocale (loslib.c:382-391): optstring(1, NULL)
// locale + checkoption(2, "all") category. golua54 has no locale layer — only
// the C locale exists — so a nil/"C" locale answers "C" and any other locale
// string cannot be honored (answers nil, the official's setlocale-NULL arm). The
// category is still validated so the invalid-option errors match (probe o15).
func osSetlocaleNative(L *runtime.State) (int, error) {
	var locale string
	if v, ok := stackArg(L, 1); ok && !v.IsNil() {
		var err error
		locale, err = checkString(L, 1, "os.setlocale")
		if err != nil {
			return 0, err
		}
	}
	if _, err := checkOption(L, 2, "all", true, localeCategories, "os.setlocale"); err != nil {
		return 0, err
	}
	if locale == "" || locale == "C" {
		return 1, L.Push(L.NewString("C"))
	}
	return 1, L.Push(value.Nil())
}

// osRemoveNative mirrors os_remove (loslib.c:156-160): checkstring(1), remove,
// fileresult with the filename (the failure message is prefixed).
func osRemoveNative(L *runtime.State) (int, error) {
	filename, err := checkString(L, 1, "os.remove")
	if err != nil {
		return 0, err
	}
	// SEC-003 path jail (argument trim — registered).
	if err := L.CheckPath(filename); err != nil {
		return 0, err
	}
	// CRT erase-target arms (opentarget_*.go — empirical, the MSVC-built
	// official 2026-12-21): the official's remove() fails with EACCES 13
	// on directories (empty or not — DOS erase semantics) and on
	// read-only files. Go's os.Remove succeeds on both (DeleteFileW
	// ignores the read-only attribute; RemoveDirectoryW empties the
	// directory), and a non-empty-directory failure surfaces win32 145
	// with no CRT counterpart, so the arms precede the call. POSIX
	// leaves both to the native surface (the arms are inert).
	if platform.DirTargetErrno() != 0 || platform.ReadOnlyRemoveErrno() != 0 {
		if st, serr := os.Stat(filename); serr == nil {
			if st.IsDir() {
				return fileResult(L, false, filename, platform.DirTargetErrno())
			}
			if st.Mode().Perm()&0o222 == 0 {
				return fileResult(L, false, filename, platform.ReadOnlyRemoveErrno())
			}
		}
	}
	if err := os.Remove(filename); err != nil {
		return fileResult(L, false, filename, errnoOf(err))
	}
	return fileResult(L, true, "", 0)
}

// osRenameNative mirrors os_rename (loslib.c:163-168): two checkstrings, rename,
// fileresult with NULL (the failure message is the bare strerror, no prefix —
// probe o9/o13). The Windows CRT caliber fails an existing destination with
// EEXIST before the move (platform.RenameExistsErrno — the opentarget family's
// pre-check pattern); a missing source outranks that verdict (the native
// surface's ENOENT wins), and a same-file rename is a no-op success. The
// pre-check is not atomic with the move — the observable semantics match the
// official's internal check (registered edge).
func osRenameNative(L *runtime.State) (int, error) {
	from, err := checkString(L, 1, "os.rename")
	if err != nil {
		return 0, err
	}
	to, err := checkString(L, 2, "os.rename")
	if err != nil {
		return 0, err
	}
	// SEC-003 path jail: both endpoints must sit inside a root (the
	// rename must not move a file out of, or into, the jail unattended).
	if err := L.CheckPath(from); err != nil {
		return 0, err
	}
	if err := L.CheckPath(to); err != nil {
		return 0, err
	}
	if en := platform.RenameExistsErrno(); en != 0 {
		fi, serr := os.Lstat(from)
		ti, derr := os.Lstat(to)
		if serr == nil && derr == nil && !os.SameFile(fi, ti) {
			return fileResult(L, false, "", en)
		}
	}
	if err := os.Rename(from, to); err != nil {
		return fileResult(L, false, "", errnoOf(err))
	}
	return fileResult(L, true, "", 0)
}

// osTmpnameNative mirrors os_tmpname (loslib.c:171-179): the host's tmpname
// shape via platform.TempName — the POSIX mkstemp arm creates
// "/tmp/lua_XXXXXX" and closes the fd (the file remains); the Windows CRT
// tmpnam arm answers "<TEMP>\s<3 random>.<counter>" and creates NO file
// (each arm's registered deviations documented on the platform side). A
// failure raises the official's message.
func osTmpnameNative(L *runtime.State) (int, error) {
	name, err := platform.TempName()
	if err != nil {
		return 0, raiseError(L, "unable to generate a unique filename")
	}
	return 1, L.Push(L.NewString(name))
}
