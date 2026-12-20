package differential

import (
	"os"
	"runtime"
	"testing"
)

// STD-010 — io.popen fd placement CLI-level differential battery.
// The fixtures reuse the CLI harness helpers (cliLuaBin/runCLI/
// writeCLIFixture/normCLI) from cli_diff_test.go in this package.
//
// Why process-level: the in-process io batteries (i10/zz8 —
// tests/integration/std007_io_test.go and tests/differential/
// io_lib_diff_test.go) deliberately skip the popen fd shapes: a spawned
// child's fd 1 rides the test binary's stdout (the harness buffer cannot
// capture it), and the stdin shape is not deterministically assertable
// in-process (the test binary's stdin is uncontrolled content). This
// battery closes that pin (io.md «刻意跳过的钉» #1): both implementations
// run as CLI processes (official 5.4.9 vs bin/lua, argv[0]="lua"), each
// with its own stdout/stderr pipes, so every child fd placement lands in
// captured bytes.
//
// fd placement shapes covered (one fixture each):
//
//   - pipe-echo: an r-mode child writes the popen pipe; the parent reads
//     and prints — plus the print/popen interleaving order (the official
//     flushes every stream before the spawn — l_popen = (fflush(NULL),
//     popen(c,m)), liolib.c:59; golua54's stdout rides the host channel
//     unbuffered, so program order holds on both sides).
//   - stderr-inherit (1>&2): the r-mode child's fd 2 rides the parent's
//     stderr — "to-stderr" lands in the process stderr; the popen pipe
//     closes at once, so read("*a") = "" (the official returns the empty
//     string at immediate EOF, golden-captured).
//   - stdin-inherit: the r-mode child's fd 0 rides the parent's stdin —
//     "cat" echoes the fed stdin pipe content back through the popen
//     pipe. THE shape the in-process tests could not pin: the official
//     POSIX popen child inherits fd 0 in both modes, while golua54's
//     lPopen wired c.Stderr/c.Stdout explicitly (Go's exec discards unset
//     ends) but left c.Stdin unset in r-mode — the child read /dev/null
//     and echoed nothing (the divergence this battery exposed, 2026-12-20;
//     fixed with the battery, stream.go lPopen).
//   - wmode-stdout: a "w"-mode child's fd 1 rides the parent's stdout
//     (only its stdin is the pipe) — "cat" echoes the written line
//     straight into captured stdout, ordered after the parent's print.
//   - exit-signal-status: the close shapes via luaL_execresult
//     (lauxlib.c:288-302 — true only for exit status 0, otherwise nil +
//     "exit"/"signal" + the status): exit 3 → (nil, "exit", 3);
//     kill -TERM $$ → (nil, "signal", 15).
//
// Goldens are official Lua 5.4.9 CLI captures (2026-12-20, byte-exact;
// stdin fed as a pipe — the /dev/null shapes for the non-stdin cases are
// indistinguishable from an empty pipe for these children). runCLI
// normalizes (banner/heap addresses) — a no-op for these fixtures; the
// goldens are stored normalized. The official side re-runs live when the
// reference is present (refLuaPath: no skip — the golden side always pins
// golua54, mirroring the TestCLISIGINT convention).

// --- fixtures (the five fd placement shapes) --------------------------------

const (
	p1PipeLua = "print(\"before-popen\")\n" +
		"local h = assert(io.popen(\"echo out-pipe\"))\n" +
		"local data = h:read(\"*a\")\n" +
		"print(\"read:\", data)\n" +
		"print(\"after-popen\")\n" +
		"local ok, why, code = h:close()\n" +
		"print(\"close:\", ok, why, code)\n"

	p2ErrLua = "local h = assert(io.popen(\"echo to-stderr >&2\"))\n" +
		"local data = h:read(\"*a\")\n" +
		"print(\"pipe-data:\", tostring(data))\n" +
		"h:close()\n" +
		"print(\"done\")\n"

	p3StdinLua = "local h = assert(io.popen(\"cat\"))\n" +
		"local data = h:read(\"*a\")\n" +
		"print(\"cat-echo:\", data)\n" +
		"local ok, why, code = h:close()\n" +
		"print(\"close:\", ok, why, code)\n"

	p3Stdin = "parent-stdin-line\nsecond-line\n"

	p4WmodeLua = "print(\"before-wpopen\")\n" +
		"local h = assert(io.popen(\"cat\", \"w\"))\n" +
		"h:write(\"w-mode-line\\n\")\n" +
		"local ok, why, code = h:close()\n" +
		"print(\"close:\", ok, why, code)\n"

	p5StatusLua = "local h1 = assert(io.popen(\"exit 3\"))\n" +
		"local ok, why, code = h1:close()\n" +
		"print(\"exit-shape:\", ok, why, code)\n" +
		"local h2 = assert(io.popen(\"kill -TERM $$\"))\n" +
		"local ok2, why2, code2 = h2:close()\n" +
		"print(\"signal-shape:\", ok2, why2, code2)\n"
)

// popenCLICase is one fd placement shape: fixture, fed stdin, and the
// official golden (normalized stdout/stderr/exit code).
type popenCLICase struct {
	name    string
	file    string
	src     string
	stdin   string
	wantOut string
	wantErr string
	wantRC  int
}

var popenCLIGoldens = []popenCLICase{
	{
		name: "pipe-echo", file: "p1_pipe_echo.lua", src: p1PipeLua,
		wantOut: "before-popen\nread:\tout-pipe\n\nafter-popen\nclose:\ttrue\texit\t0\n",
		wantErr: "", wantRC: 0,
	},
	{
		name: "stderr-inherit", file: "p2_stderr_inherit.lua", src: p2ErrLua,
		wantOut: "pipe-data:\t\ndone\n",
		wantErr: "to-stderr\n", wantRC: 0,
	},
	{
		name: "stdin-inherit", file: "p3_stdin_inherit.lua", src: p3StdinLua,
		stdin:   p3Stdin,
		wantOut: "cat-echo:\tparent-stdin-line\nsecond-line\n\nclose:\ttrue\texit\t0\n",
		wantErr: "", wantRC: 0,
	},
	{
		name: "wmode-stdout", file: "p4_wmode_stdout.lua", src: p4WmodeLua,
		wantOut: "before-wpopen\nw-mode-line\nclose:\ttrue\texit\t0\n",
		wantErr: "", wantRC: 0,
	},
	{
		name: "exit-signal-status", file: "p5_exit_signal.lua", src: p5StatusLua,
		wantOut: "exit-shape:\tnil\texit\t3\nsignal-shape:\tnil\tsignal\t15\n",
		wantErr: "", wantRC: 0,
	},
}

// refLuaPath resolves the official reference binary without skipping —
// an empty result means the reference is absent (the golden side of the
// battery still pins golua54 against the embedded official captures).
func refLuaPath() string {
	path := refBin("lua")
	if st, err := os.Stat(path); err != nil || st.IsDir() {
		return ""
	}
	return path
}

// TestPopenCLIDifferential runs each fd placement shape on bin/lua and
// (when present) the official interpreter, comparing stdout/stderr/exit
// against the embedded official goldens on both sides.
func TestPopenCLIDifferential(t *testing.T) {
	if runtime.GOOS == "windows" {
		// The embedded goldens are the official POSIX sh captures (the five
		// fd-placement shapes: pipe echo / stderr inherit / stdin inherit /
		// w-mode child stdout / exit-signal status). golua54's Windows
		// io.popen spawns the cmd.exe channel (cc0e8ce closed the KI-035
		// spawn gap), but those renderings carry none of the sh-caliber
		// content the goldens pin (and the exit-signal shape has no Windows
		// counterpart) — no Windows golden capture exists, so the shapes
		// skip as a whole. Registered: KI-035 family.
		t.Skip("goldens are POSIX sh captures; the Windows cmd.exe channel renders differently (KI-035 family)")
	}
	bin := cliLuaBin(t)
	ref := refLuaPath()

	for _, c := range popenCLIGoldens {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			writeCLIFixture(t, dir, c.file, c.src)

			mOut, mErr, mRC := runCLI(t, bin, dir, "", c.stdin, c.file)
			if mOut != c.wantOut {
				t.Errorf("golua54 stdout = %q, want %q", mOut, c.wantOut)
			}
			if mErr != c.wantErr {
				t.Errorf("golua54 stderr = %q, want %q", mErr, c.wantErr)
			}
			if mRC != c.wantRC {
				t.Errorf("golua54 exit code = %d, want %d", mRC, c.wantRC)
			}

			if ref == "" {
				return // reference absent: the embedded goldens pin this side
			}
			oOut, oErr, oRC := runCLI(t, ref, dir, "", c.stdin, c.file)
			if oOut != c.wantOut {
				t.Errorf("official stdout = %q, want golden %q (capture drifted?)",
					oOut, c.wantOut)
			}
			if oErr != c.wantErr {
				t.Errorf("official stderr = %q, want golden %q", oErr, c.wantErr)
			}
			if oRC != c.wantRC {
				t.Errorf("official exit code = %d, want %d", oRC, c.wantRC)
			}
		})
	}
}
