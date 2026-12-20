//go:build !windows

package platform

// The POSIX shell channel arms (the official's LUA_USE_POSIX macros:
// l_popen = fflush(NULL) + popen(c, m), l_pclose = pclose(file)
// (liolib.c:55-60), l_checkmodep = exactly "r"/"w" (liolib.c:87-89), and
// system(3) for os_execute (loslib.c:137)).

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// posixProc is the exec.Cmd arm of Proc: the wait maps the Go wait
// channel through l_inspectstat (lauxlib.c:276-277): WIFEXITED -> the
// exit code ("exit"), WIFSIGNALED -> the signal number ("signal").
type posixProc struct{ cmd *exec.Cmd }

func (p *posixProc) Wait() (int, string, error) {
	err := p.cmd.Wait()
	if err == nil {
		return 0, "exit", nil
	}
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return 0, "", err
	}
	stat, what := inspectStat(ee)
	return stat, what, nil
}

// inspectStat is l_inspectstat over Go's wait channel: a clean wait is
// exit 0; *exec.ExitError maps WIFEXITED -> the exit code ("exit") and
// WIFSIGNALED -> the signal number ("signal").
func inspectStat(ee *exec.ExitError) (int, string) {
	stat, what := ee.ExitCode(), "exit"
	if ws, ok := ee.Sys().(syscall.WaitStatus); ok {
		switch {
		case ws.Exited():
			stat, what = ws.ExitStatus(), "exit"
		case ws.Signaled():
			stat, what = int(ws.Signal()), "signal"
		}
	}
	return stat, what
}

// System runs cmd through the host shell with the parent's stdio
// inherited (the official system(3) inherits; Go's exec.Cmd defaults the
// child's descriptors to /dev/null — wired explicitly). The returned
// status is what luaL_execresult consumes via l_inspectstat. err != nil
// is the spawn failure (the official's stat == (unsigned)-1 arm —
// fileresult(0, NULL)).
func System(cmd string) (stat int, what string, err error) {
	c := exec.Command("sh", "-c", cmd)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	if runErr := c.Run(); runErr != nil {
		var ee *exec.ExitError
		if !errors.As(runErr, &ee) {
			return 0, "", runErr
		}
		stat, what = inspectStat(ee)
		return stat, what, nil
	}
	return 0, "exit", nil
}

// ShellAvail answers the system(NULL) availability probe (loslib.c:146-151:
// true iff a shell exists): sh on PATH.
func ShellAvail() bool {
	_, err := exec.LookPath("sh")
	return err == nil
}

// PopenModeValid mirrors l_checkmodep (liolib.c:87-89): exactly "r" or "w".
func PopenModeValid(mode string) bool {
	return mode == "r" || mode == "w"
}

// Popen runs cmd through the host shell with one pipe end wired per mode
// (the official's popen). golua54 spawns "sh -c cmd" and keeps one end of
// a pipe (the *os.File the caller carries; the ro flag marks the read end
// so a write fails with EBADF exactly like the official's read-only popen
// FILE* — probe popenbuf Q1); the child holds the dup'd other end, which
// the parent closes right after Start (the official's popen never holds
// both ends). The child's stdio inherits the parent's the POSIX way:
// stderr always, stdout too in "w" mode (Go's exec discards unset ends,
// so both are wired explicitly — probe: files.lua's "Hangup" and the
// shell's "not found" message). Mode "r" reads the child's stdout; "w"
// writes to the child's stdin (l_checkmodep admits exactly these two).
// err != nil is the spawn failure (the official's popen NULL —
// fileresult(0, filename)).
func Popen(cmd, mode string) (*os.File, Proc, error) {
	c := exec.Command("sh", "-c", cmd)
	r, w, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	c.Stderr = os.Stderr
	if mode[0] == 'r' {
		c.Stdin = os.Stdin
		c.Stdout = w
	} else {
		c.Stdin = r
		c.Stdout = os.Stdout
	}
	if err := c.Start(); err != nil {
		r.Close()
		w.Close()
		return nil, nil, err
	}
	if mode[0] == 'r' {
		w.Close() // the child holds the write end; the parent reads r
		return r, &posixProc{cmd: c}, nil
	}
	r.Close() // the child holds the read end; the parent writes w
	return w, &posixProc{cmd: c}, nil
}
