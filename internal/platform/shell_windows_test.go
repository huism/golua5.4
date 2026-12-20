//go:build windows

package platform

// The shell channel's environment-inheritance pin (shell_windows): the CRT
// system()/_popen children inherit the parent's environment block; Go's
// syscall.StartProcess hands an unset ProcAttr.Env's child an EMPTY block
// (createEnvBlock — exec_windows.go:121-124), so the channel passes
// os.Environ() explicitly. Probe grounding 2026-12-21: the official's
// system("true") resolves Git's true.exe through the inherited PATH (exit
// 0, no cmd message), while the env-less child's cmd could not resolve even
// "true" (not-found message, exit 1) — the divergence the os9 battery line
// exposed.

import (
	"strings"
	"testing"
)

func TestSystemInheritsEnv(t *testing.T) {
	stat, what, err := System(`if defined PATH (exit 0) else (exit 1)`)
	if err != nil {
		t.Fatalf("System: %v", err)
	}
	if stat != 0 || what != "exit" {
		t.Errorf("child did not inherit the environment block: stat=%d what=%s (want exit 0 — PATH defined in the child)", stat, what)
	}
}

func TestPopenInheritsEnv(t *testing.T) {
	f, proc, err := Popen(`if defined PATH (echo haspath) else (echo nopath)`, "r")
	if err != nil {
		t.Fatalf("Popen: %v", err)
	}
	buf := make([]byte, 64)
	n, _ := f.Read(buf)
	_ = f.Close()
	_, _, _ = proc.Wait()
	if out := string(buf[:n]); !strings.Contains(out, "haspath") {
		t.Errorf("popen child did not inherit the environment block: output %q", out)
	}
}
