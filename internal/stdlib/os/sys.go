package oslib

// The remaining loslib.c surface: os_execute/os_exit/os_getenv/os_setlocale/
// os_remove/os_rename/os_tmpname (loslib.c:141-197, 382-410). os_execute spawns
// "sh -c cmd" with the parent's stdio inherited (system(3) inherits; Go's exec
// defaults the child's descriptors to /dev/null) and maps the wait status
// through the same l_inspectstat/execresult channel io's popen uses. os.exit
// computes the status, optionally closes the State (the arg2 lua_close arm),
// then os.Exit. os_setlocale validates the category but golua54 has no locale
// layer — only the C locale exists (a registered deviation).

import (
	"errors"
	"os"
	"os/exec"
	"syscall"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// osExecuteNative mirrors os_execute (loslib.c:141-152): optstring(1, NULL) cmd,
// system(cmd). A NULL cmd probes shell availability (system(NULL)); a present cmd
// runs "sh -c cmd" and maps the result through luaL_execresult.
func osExecuteNative(L *runtime.State) (int, error) {
	v, ok := stackArg(L, 1)
	if !ok || v.IsNil() {
		// cmd == NULL: system(NULL) -> true iff a shell is available.
		if _, err := exec.LookPath("sh"); err != nil {
			return 1, L.Push(value.Bool(false))
		}
		return 1, L.Push(value.Bool(true))
	}
	cmd, err := checkString(L, 1, "os.execute")
	if err != nil {
		return 0, err
	}
	// system(cmd): the child inherits the parent's stdio (Go's exec.Cmd defaults
	// stdin/stdout/stderr to /dev/null — system(3) does not).
	c := exec.Command("sh", "-c", cmd)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	if runErr := c.Run(); runErr != nil {
		var ee *exec.ExitError
		if !errors.As(runErr, &ee) {
			// system() itself failed to run the command (the stat != 0 &&
			// errno != 0 arm) -> fileresult(0, NULL).
			return fileResult(L, false, "", errnoOf(runErr))
		}
		return execResult(L, ee)
	}
	return execResultStat(L, 0, "exit")
}

// execResult maps a completed-but-failed child through l_inspectstat:
// WIFEXITED -> the exit code ("exit"), WIFSIGNALED -> the signal number
// ("signal"), then execresult's tail.
func execResult(L *runtime.State, ee *exec.ExitError) (int, error) {
	stat, what := ee.ExitCode(), "exit"
	if ws, ok := ee.Sys().(syscall.WaitStatus); ok {
		switch {
		case ws.Exited():
			stat, what = ws.ExitStatus(), "exit"
		case ws.Signaled():
			stat, what = int(ws.Signal()), "signal"
		}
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

// osExitNative mirrors os_exit (loslib.c:398-410): a boolean status maps to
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

// osGetenvNative mirrors os_getenv (loslib.c:180-183): getenv(checkstring(1));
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

// localeCategories mirrors os_setlocale's catnames[] (loslib.c:384-387).
var localeCategories = []string{"all", "collate", "ctype", "monetary", "numeric", "time"}

// osSetlocaleNative mirrors os_setlocale (loslib.c:382-396): optstring(1, NULL)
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

// osRemoveNative mirrors os_remove (loslib.c:154-158): checkstring(1), remove,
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
	if err := os.Remove(filename); err != nil {
		return fileResult(L, false, filename, errnoOf(err))
	}
	return fileResult(L, true, "", 0)
}

// osRenameNative mirrors os_rename (loslib.c:161-166): two checkstrings, rename,
// fileresult with NULL (the failure message is the bare strerror, no prefix —
// probe o9/o13).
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
	if err := os.Rename(from, to); err != nil {
		return fileResult(L, false, "", errnoOf(err))
	}
	return fileResult(L, true, "", 0)
}

// osTmpnameNative mirrors os_tmpname (loslib.c:169-177): the POSIX mkstemp arm
// creates "/tmp/lua_XXXXXX" and closes the fd (the file remains). golua54's
// os.CreateTemp yields the same prefix + location with a longer random suffix
// (a registered shape deviation); a failure raises the official's message.
func osTmpnameNative(L *runtime.State) (int, error) {
	f, err := os.CreateTemp("", "lua_")
	if err != nil {
		return 0, raiseError(L, "unable to generate a unique filename")
	}
	name := f.Name()
	_ = f.Close() // the official closes the fd; the file remains
	return 1, L.Push(L.NewString(name))
}
