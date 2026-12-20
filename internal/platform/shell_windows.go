//go:build windows

package platform

// The Windows shell channel arms (the official's LUA_USE_WINDOWS macros:
// l_popen = _popen(c, m), l_pclose = _pclose(file) (liolib.c:62-65 — no
// leading fflush(NULL)), l_checkmodep = "[rw][bt]?" (liolib.c:67-71, the
// CRT _popen grammar), and the CRT system() for os_execute (loslib.c:137).
//
// Empirical grounding (the MSVC-built reference, 2026-12-21, probes
// ps1-ps5): system() ignores COMSPEC and resolves cmd.exe; the command
// rides verbatim after "cmd /c " (embedded quotes, '&' separators and
// redirections parse exactly as cmd.exe would); the exit code passes
// through (cmd /c exit 3 -> stat 3; an unresolvable command -> cmd's
// own not-found message on the inherited stderr and stat 1); system(NULL)
// answers the COMSPEC probe — false for empty, unset, or a nonexistent
// path, true for a present one. _popen redirects one end per mode and
// lets the rest ride the parent's (the "r" child's stderr reaches the
// parent's stderr; the "w" child's stdout reaches the parent's stdout).
//
// The spawn goes through syscall.StartProcess with SysProcAttr.CmdLine —
// the stdlib passes that field as the raw command line (exec_windows.go:
// "use attr.CmdLine if set, else the windows command line is built by
// escaping the arguments"), so the "cmd /c <cmd>" text reaches
// CreateProcess verbatim. StartProcess does NOT search PATH for argv0
// (a bare "cmd.exe" fails with ERROR_FILE_NOT_FOUND — probe
// 2026-12-21), so cmd.exe is resolved here via LookPath; the stdlib
// dups each Files handle inheritably for the child (DUPLICATE_SAME_ACCESS
// + the handle-list attribute) and leaves the parent's own handles open.
//
// The child inherits the parent's ENVIRONMENT block (the CRT system()/
// _popen caliber — probe 2026-12-21: the official's system("true")
// resolves Git's true.exe through the inherited PATH and exits 0, while
// %PATH% expands inside the child). syscall.StartProcess does NOT do
// this: an unset ProcAttr.Env reaches createEnvBlock, which hands the
// child an EMPTY block (exec_windows.go:121-124 — "\x00\x00"), breaking
// every PATH-resolved command (the child's cmd could not even resolve
// "true"; probe: os.execute("cmd /c where true") → not-found). The
// channel therefore passes os.Environ() explicitly.
//
// Registered divergence: a non-ASCII command string — the official's
// CRT system()/_popen interpret the bytes through the current ANSI code
// page, golua54 passes UTF-16 (Unicode-exact). The official suite issues
// no non-ASCII commands.

import (
	"os"
	"os/exec"
	"syscall"
)

// winProc is the StartProcess handle arm of Proc: the wait blocks until
// the child exits and the code passes through (the no-op l_inspectstat).
type winProc struct{ handle syscall.Handle }

func (p *winProc) Wait() (int, string, error) {
	syscall.WaitForSingleObject(p.handle, syscall.INFINITE)
	var code uint32
	syscall.GetExitCodeProcess(p.handle, &code)
	syscall.CloseHandle(p.handle)
	return int(code), "exit", nil
}

// cmdExe resolves cmd.exe the way the CRT's command-line resolution does
// (PATH search — StartProcess takes argv0 verbatim as the module name).
func cmdExe() (string, error) {
	return exec.LookPath("cmd.exe")
}

// shellAttr builds the ProcAttr: the verbatim "cmd /c <cmd>" command line,
// the three inherited stdio ends (the child's descriptor table), and the
// inherited environment block (the CRT caliber — see the file comment; an
// unset Env would hand the child an empty block through StartProcess).
func shellAttr(cmdline string, stdio [3]uintptr) *syscall.ProcAttr {
	return &syscall.ProcAttr{
		Files: stdio[:],
		Env:   os.Environ(),
		Sys:   &syscall.SysProcAttr{CmdLine: "cmd /c " + cmdline},
	}
}

// System runs cmd through cmd.exe with the parent's stdio inherited (the
// official system(3)): the child's descriptors ride the parent's process
// handles (Go-level os.Stdin/Stdout/Stderr — the test harnesses swap those
// the same way the POSIX arm's exec wiring does). The returned status is
// the exit code with what "exit" (the no-op l_inspectstat). err != nil is
// the spawn failure (the official's stat == (unsigned)-1 arm —
// fileresult(0, NULL)).
func System(cmd string) (stat int, what string, err error) {
	exe, err := cmdExe()
	if err != nil {
		return 0, "", err
	}
	attr := shellAttr(cmd, [3]uintptr{os.Stdin.Fd(), os.Stdout.Fd(), os.Stderr.Fd()})
	_, h, err := syscall.StartProcess(exe, nil, attr)
	if err != nil {
		return 0, "", err
	}
	return (&winProc{handle: syscall.Handle(h)}).Wait()
}

// ShellAvail answers the system(NULL) availability probe (loslib.c:146-151:
// true iff a shell exists) with the CRT's COMSPEC caliber (empirical
// 2026-12-21: empty, unset, or nonexistent-path answer false).
func ShellAvail() bool {
	spec := os.Getenv("COMSPEC")
	if spec == "" {
		return false
	}
	_, err := os.Stat(spec)
	return err == nil
}

// PopenModeValid mirrors the Windows l_checkmodep (liolib.c:67-71): the
// CRT _popen grammar "[rw][bt]?" — a bare "r"/"w" or with one trailing
// 'b'/'t' suffix.
func PopenModeValid(mode string) bool {
	if mode == "" {
		return false
	}
	switch mode[0] {
	case 'r', 'w':
	default:
		return false
	}
	rest := mode[1:]
	return rest == "" || (len(rest) == 1 && (rest[0] == 'b' || rest[0] == 't'))
}

// Popen runs cmd through cmd.exe with one pipe end wired per mode (the
// official _popen): "r" keeps the read end (the child's stdout rides the
// pipe; its stdin and stderr ride the parent's), "w" keeps the write end
// (the child's stdin rides the pipe; its stdout and stderr ride the
// parent's). The text-mode CRLF folding of the "r"/"rt"/"t" ends is the
// conversion program's business (KI-057) — this arm wires the raw pipe.
// err != nil is the spawn failure (the official's _popen NULL —
// fileresult(0, filename)).
func Popen(cmd, mode string) (*os.File, Proc, error) {
	exe, err := cmdExe()
	if err != nil {
		return nil, nil, err
	}
	r, w, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	stdio := [3]uintptr{os.Stdin.Fd(), os.Stdout.Fd(), os.Stderr.Fd()}
	if mode[0] == 'r' {
		stdio[1] = uintptr(w.Fd())
	} else {
		stdio[0] = uintptr(r.Fd())
	}
	_, h, err := syscall.StartProcess(exe, nil, shellAttr(cmd, stdio))
	if err != nil {
		r.Close()
		w.Close()
		return nil, nil, err
	}
	if mode[0] == 'r' {
		w.Close() // the child holds the dup'd write end; the parent reads r
		return r, &winProc{handle: syscall.Handle(h)}, nil
	}
	r.Close() // the child holds the dup'd read end; the parent writes w
	return w, &winProc{handle: syscall.Handle(h)}, nil
}
