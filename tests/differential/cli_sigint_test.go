package differential

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// CLI-001 SIGINT differential battery: the official laction/lstop pair
// (lua.c:63-80, 120-129, 159-160 — signal handler -> lstop hook -> one-shot
// reset + luaL_error("interrupted!")) end to end through cmd/lua's
// installInterrupt seam (cmd/lua/signal.go).
//
// The goldens are official Lua 5.4.9 captures (2026-12-19, /tmp/cli001
// sig_probe.sh), normalized the same way normCLI does for the sweep: the
// progname renders "lua:" (argv[0] under this harness) and the banner line
// is BANNER. Nest/loop decorate with the CALL SITE line (the official
// hook fires at the interrupted frame's next instruction and luaL_where(L,
// 1) reads that frame's PARENT — the main chunk's savedpc); top-level and
// -e stay bare (the base sentinel / C-boundary parents). catch.lua pins
// the one-shot semantics: a pcall that catches the interruption continues
// running exactly like the official (lstop's hook reset) instead of
// re-firing.
//
// Timing: the marker case waits for the process to prove it is inside the
// loop (the poll granularity keeps the signal away from the call-site
// window); the markerless cases settle for a fixed delay — the official
// probe harness used the same 0.6s window.

const (
	sigNestLua  = "local function f()\n  while true do\n  end\nend\nprint(\"calling f\")\nf()\n"
	sigLoopLua  = "while true do end\n"
	sigInfnLua  = "local function f()\n  while true do end\nend\nf()\n"
	sigCatchLua = "local ok, msg = pcall(function() while true do end end)\n" +
		"print(\"caught:\", ok)\nprint(\"msg-type:\", type(msg))\nprint(\"continues\")\n"
)

type sigCase struct {
	name    string
	args    []string
	stdin   string
	marker  string // stdout substring proving the loop is running; "" = fixed delay
	wantOut string
	wantErr string
	wantRC  int
}

var sigGoldens = []sigCase{
	{
		name:    "sig-nest",
		args:    []string{"nest.lua"},
		marker:  "calling f",
		wantOut: "calling f\n",
		wantErr: "lua: nest.lua:6: interrupted!\nstack traceback:\n" +
			"\tnest.lua:2: in local 'f'\n" +
			"\tnest.lua:6: in main chunk\n\t[C]: in ?\n",
		wantRC: 1,
	},
	{
		name: "sig-top",
		args: []string{"loop.lua"},
		wantErr: "lua: interrupted!\nstack traceback:\n" +
			"\tloop.lua:1: in main chunk\n\t[C]: in ?\n",
		wantRC: 1,
	},
	{
		name:    "sig-repl",
		args:    []string{"-i"},
		stdin:   "while true do end\n",
		wantOut: "BANNER\n> > \n",
		// The REPL error path does not ride report()/l_message: no progname
		// prefix (the official capture's shape).
		wantErr: "interrupted!\nstack traceback:\n" +
			"\tstdin:1: in main chunk\n\t[C]: in ?\n",
		wantRC: 0,
	},
	{
		name: "sig-e",
		args: []string{"-e", "while true do end"},
		wantErr: "lua: interrupted!\nstack traceback:\n" +
			"\t(command line):1: in main chunk\n\t[C]: in ?\n",
		wantRC: 1,
	},
	{
		name: "sig-loop",
		args: []string{"infn.lua"},
		wantErr: "lua: infn.lua:4: interrupted!\nstack traceback:\n" +
			"\tinfn.lua:2: in local 'f'\n" +
			"\tinfn.lua:4: in main chunk\n\t[C]: in ?\n",
		wantRC: 1,
	},
	{
		// The one-shot caliber: pcall catches the interruption, the script
		// continues and exits 0 — lstop's hook reset (lua.c:65) means
		// no re-fire at the next check.
		name:    "sig-catch",
		args:    []string{"catch.lua"},
		wantOut: "caught:\tfalse\nmsg-type:\tstring\ncontinues\n",
		wantRC:  0,
	},
}

// syncBuf is a mutex-guarded bytes.Buffer for the pipe-copy goroutines.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// TestCLISIGINT runs each golden: launch cmd/lua (argv[0]="lua"), wait
// until the loop is provably running (marker) or the settle delay elapses,
// deliver SIGINT, and compare the normalized stdout/stderr/exit code.
func TestCLISIGINT(t *testing.T) {
	if runtime.GOOS == "windows" {
		// Go's Process.Signal(Interrupt) is not implemented on Windows
		// (os/exec.go: "Sending Interrupt on Windows is not
		// implemented"), and the console Ctrl-event model differs from
		// POSIX SIGINT delivery regardless (the registered SIGINT surface
		// deviation family: KI-044(5); the Windows caliber boundary:
		// KI-053). The goldens are POSIX captures and stay pinned there.
		t.Skip("POSIX SIGINT delivery; Windows console signal model differs (KI-053)")
	}
	bin := cliLuaBin(t)

	for _, c := range sigGoldens {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			writeCLIFixture(t, dir, "nest.lua", sigNestLua)
			writeCLIFixture(t, dir, "loop.lua", sigLoopLua)
			writeCLIFixture(t, dir, "infn.lua", sigInfnLua)
			writeCLIFixture(t, dir, "catch.lua", sigCatchLua)

			out, errOut, rc := runSIGINT(t, bin, dir, c)
			if got := normCLI(out); got != c.wantOut {
				t.Errorf("stdout = %q, want %q", got, c.wantOut)
			}
			if got := normCLI(errOut); got != c.wantErr {
				t.Errorf("stderr = %q, want %q", got, c.wantErr)
			}
			if rc != c.wantRC {
				t.Errorf("exit code = %d, want %d", rc, c.wantRC)
			}
		})
	}
}

// runSIGINT launches the interpreter, delivers SIGINT once the run is
// live, and returns the raw (unnormalized) stdout/stderr/exit code.
func runSIGINT(t *testing.T, bin, dir string, c sigCase) (string, string, int) {
	t.Helper()

	cmd := exec.Command(bin, c.args...)
	cmd.Args = append([]string{"lua"}, c.args...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(c.stdin)

	stdoutR, stdoutW := io.Pipe()
	stderrR, stderrW := io.Pipe()
	cmd.Stdout = stdoutW
	cmd.Stderr = stderrW

	var outBuf, errBuf syncBuf
	var copyWg sync.WaitGroup
	copyWg.Add(2)
	go func() { defer copyWg.Done(); io.Copy(&outBuf, stdoutR) }()
	go func() { defer copyWg.Done(); io.Copy(&errBuf, stderrR) }()

	if err := cmd.Start(); err != nil {
		t.Fatalf("start %s: %v", bin, err)
	}

	// Wait until the run is live: the marker proves the process reached
	// the loop (the poll granularity keeps the signal clear of the call
	// site); markerless cases settle for the official probe's window (a
	// process that died early surfaces through the Signal/Wait errors
	// below — exactly the failure signal this battery owes).
	deadline := time.Now().Add(10 * time.Second)
	if c.marker != "" {
		for !strings.Contains(outBuf.String(), c.marker) {
			if time.Now().After(deadline) {
				t.Fatalf("marker %q never appeared (stdout so far: %q)", c.marker, outBuf.String())
			}
			time.Sleep(25 * time.Millisecond)
		}
	} else {
		time.Sleep(700 * time.Millisecond)
	}

	// The signal: the first SIGINT installs the lstop-equivalent hook
	// (signal.go's window); the interpreter must die on it, not survive.
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatalf("SIGINT: %v", err)
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		stdoutW.Close()
		stderrW.Close()
		copyWg.Wait()
		rc := 0
		if err != nil {
			var ee *exec.ExitError
			if !errors.As(err, &ee) {
				t.Fatalf("wait: %v", err)
			}
			rc = ee.ExitCode()
		}
		return outBuf.String(), errBuf.String(), rc
	case <-time.After(15 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("interpreter survived SIGINT for 15s")
		return "", "", -1
	}
}
