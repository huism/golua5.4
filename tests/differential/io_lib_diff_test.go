package differential

// STD-007 live differential: the io library runs against BOTH the official
// Lua 5.4.9 binary (refLua, ~/code/lua-ref) and golua54's real
// compiler+VM+harness, over the canonical probe set (testdata/scripts/io_lib
// — twin md5 map follows the package_lib_diff precedent). Coverage: the
// surface shape (i01), open modes + EISDIR directory reads (i02), read
// formats (i03), numeral grammar (i04), the lines protocol incl. decorated
// errors (i05), write rendering (i06), seek errnos (i07), default-handle
// rebinding + noclose (i08), tmpfile/setvbuf/flush (i09), mode mismatches +
// method-table identity (i11), the stdin pipe (i12), the funcname channels
// (i13), the stdout-pipe seek (zz6) and the error-branch battery (zz9 —
// msgString raise, iterator-on-closed, MAXARGLINE arms).
//
// One comparison channel: TestIOLibraryDifferential — every probe is
// pcall-wrapped or scalar-only, so both sides must agree byte-for-byte with
// exit 0 (first-differing-line diagnosis; the uncaught-error backstop exists
// for honesty, not expectation).
//
// zz6's determinism note: the official's io.stdout seek result depends on
// whether stdout is a pipe or a regular file (ESPIPE vs the position — the
// probe's original capture ran with a seekable stdout). Both differential
// sides capture stdout through exec/harness buffers — pipes by construction —
// so both sides report ESPIPE deterministically.
//
// Probes deliberately NOT run here (each a harness/capture constraint, not a
// golua54 gap — full adjudication in tests/integration/std007_io_test.go):
//
//   - i10_popen / zz8: the spawned children's fd 1 is the test binary's
//     stdout, not the harness buffer (the official capture shares one
//     descriptor — "cat" echoes "piped" into the golden). The popen shapes
//     are pinned by TestIOPopen/TestIOPopenEdges (capture-derived, expected
//     values fixed BEFORE the A3 implementation ran); the fd-placement
//     question is closed by STD-010 (2026-12-20): TestPopenCLIDifferential
//     (tests/differential/popen_cli_diff_test.go) runs both sides as CLI
//     processes against official goldens — and caught the r-mode stdin
//     inheritance divergence (fixed with the battery, stream.go lPopen).
//   - zz5: the official's pairs order over the FILE* metatable is
//     nondeterministic (Lua 5.4 randomizes the string-hash seed per state —
//     two capture runs disagree), and its huge-n "not enough memory" line is
//     machine-dependent (registered deviation: golua54 streams instead of
//     OOMing). The metatable shape is pinned by TestIOMetatable (sorted).
//   - zz7/rf: interactive probes whose shapes the A2/A3 unit tests pin
//     (handle-as-value typeerror; the read(0)+read(100) pushback
//     interaction — the s.read pushback-slot fix).
//
// The probes run with cwd = a fresh temp dir holding the script + the
// fixture set (data.txt, nums.txt, nums2.txt, one.txt, two.txt, adir/), so
// their relative opens resolve exactly as the capture did and the wo*.txt
// side effects stay out of the repo tree; the harness side chdirs into the
// same dir (tests in a package run sequentially, no t.Parallel, so the
// process-wide cwd is safe).

import (
	"bytes"
	"crypto/md5"
	"fmt"
	"os"
	"path/filepath"
	stdruntime "runtime"
	"strings"
	"testing"

	"github.com/huism/golua54/tests/harness"
)

// ioDiffDir is the canonical battery location (twin of the integration
// battery's ioLibDir).
var ioDiffDir = filepath.Join("..", "..", "testdata", "scripts", "io_lib")

// ioDiffScriptMD5 are the canonical probe-script hashes (the /tmp/std007p
// capture of the official 5.4.9 reference build) — the provenance guard
// against silent drift between this copy and the integration twin.
var ioDiffScriptMD5 = map[string]string{
	"i01_surface.lua":  "907b2676ac7b83eb4b78a37b3e6ce514",
	"i02_open.lua":     "5b0cc214bb6dc122de60d02297300bac",
	"i03_read.lua":     "05d9a828bafd834a3ef0c1ee7879466e",
	"i04_num.lua":      "ef386391418d2a4131af8d15056ac83f",
	"i05_lines.lua":    "5af9965a66ce4b4d6b6ef8f5269000d5",
	"i06_write.lua":    "aca160d4973997ccf152b59236371bdc",
	"i07_seek.lua":     "9a2fe461d6fd9409ba1e757f5bb5d8bc",
	"i08_defaults.lua": "70bd4a879943be104a4169aeee6d9616",
	"i09_misc.lua":     "3bab3aeb5b750aa26e221688798e9572",
	"i11_modes.lua":    "aeb62d1accaaaf37ffcc7c18939c780c",
	"i12_stdin.lua":    "9377a7f2f54280b1d3c8fbc0925bf5e8",
	"i13_funcname.lua": "2aa553bad425bc61f833094a05b77b9e",
	"zz6.lua":          "6bb8ad1d12a1f225c6ab21efd0fcbe67",
	"zz9.lua":          "c45aef7f6ecaaabab67e5a7de58c305e",
}

// ioDiffFixtures are the capture-directory files the probes open by relative
// name (plus adir/, the directory the EISDIR probes read).
var ioDiffFixtures = []string{"data.txt", "nums.txt", "nums2.txt", "one.txt", "two.txt"}

// ioDiffStdin is the pipe content i12's capture driver fed the official's
// stdin (the saved golden reproduces byte-for-byte with it).
const ioDiffStdin = "first\nsecond\nthird\n"

// ioDiffSetup copies the probe + fixtures into a fresh temp dir and returns
// the md5-guarded source + the dir. Each SIDE of a probe gets its own dir:
// the probes' opens create side-effect files (wo.txt..wo7.txt), so a dir is
// stateful across runs — sharing one between the official and golua54 runs
// would let the official's "w"-mode creates change the golua54 outcome (the
// i02 "r" open of wo.txt, absent in a fresh dir, present after the first run).
func ioDiffSetup(t *testing.T, name string) (src, dir string) {
	t.Helper()
	script := name + ".lua"
	raw, err := os.ReadFile(filepath.Join(ioDiffDir, script))
	if err != nil {
		t.Fatalf("read script %s: %v", script, err)
	}
	if sum := fmt.Sprintf("%x", md5.Sum(raw)); sum != ioDiffScriptMD5[script] {
		t.Fatalf("script %s md5 = %s, want %s — the repo copy diverged from the canonical capture",
			script, sum, ioDiffScriptMD5[script])
	}
	dir = t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, script), raw, 0o644); err != nil {
		t.Fatalf("write script: %v", err)
	}
	for _, f := range ioDiffFixtures {
		data, ferr := os.ReadFile(filepath.Join(ioDiffDir, f))
		if ferr != nil {
			t.Fatalf("read fixture %s: %v", f, ferr)
		}
		if err := os.WriteFile(filepath.Join(dir, f), data, 0o644); err != nil {
			t.Fatalf("write fixture %s: %v", f, err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "adir"), 0o755); err != nil {
		t.Fatalf("mkdir adir: %v", err)
	}
	return string(raw), dir
}

func TestIOLibraryDifferential(t *testing.T) {
	lua := refLua(t)
	probes := []string{
		"i01_surface", "i02_open", "i03_read", "i04_num", "i05_lines",
		"i06_write", "i07_seek", "i08_defaults", "i09_misc", "i11_modes",
		"i12_stdin", "i13_funcname", "zz6", "zz9",
	}
	for _, name := range probes {
		t.Run(name, func(t *testing.T) {
			if stdruntime.GOOS == "windows" && (name == "i07_seek" || name == "zz6") {
				// Registered Windows CRT artifacts (docs/KNOWN_ISSUES.md;
				// probe 2026-12-21 against the MSVC-built official):
				//   i07_seek — the CRT's text-mode position tracking
				//     corrupts on LF-only files (seek("cur") walks the
				//     position down per call toward EINVAL; CRLF files
				//     track raw correctly — no consistent model exists
				//     to mirror);
				//   zz6 — the CRT's pipe seek answers success/0 where
				//     glibc answers ESPIPE.
				// golua54 keeps the POSIX-correct caliber (the goldens
				// pin the official POSIX value; std007's golden battery
				// already skips i07_seek on Windows).
				t.Skip("Windows CRT artifact — registered divergence")
			}
			// Two independent fixture dirs — the official run's side-effect
			// files must not leak into the golua54 run (and vice versa).
			src, offDir := ioDiffSetup(t, name)
			_, goluaDir := ioDiffSetup(t, name)
			stdin := ""
			if name == "i12_stdin" {
				stdin = ioDiffStdin
			}

			// Official side: the reference binary over the probe, stdout/stderr
			// captured through pipes (zz6's ESPIPE determinism depends on it).
			stdout, stderr, exitCode := runOfficial(t, lua, name, offDir, stdin, nil)

			// golua54 side: same source through the real compiler+VM+harness,
			// cwd = a fresh probe dir so the relative targets resolve.
			chdirDiff(t, goluaDir)
			var out bytes.Buffer
			var runErr error
			if stdin != "" {
				runErr = harness.RunWithStdin(name+".lua", src, strings.NewReader(stdin), &out)
			} else {
				runErr = harness.Run(name+".lua", src, &out)
			}
			if runErr != nil && !harness.IsLuaError(runErr) {
				t.Fatalf("harness/compile error: %v", runErr)
			}

			if exitCode == 0 {
				if runErr != nil {
					t.Fatalf("golua54 errored, official did not: %v", runErr)
				}
				got, want := out.String(), stdout
				if got != want {
					t.Errorf("stdout differs from the official output (%d vs %d bytes)",
						len(got), len(want))
					gl, wl := strings.Split(got, "\n"), strings.Split(want, "\n")
					for i := 0; i < len(gl) && i < len(wl); i++ {
						if gl[i] != wl[i] {
							t.Errorf("first difference at line %d:\n golua54: %q\n official: %q",
								i+1, gl[i], wl[i])
							break
						}
					}
				}
				return
			}
			// Uncaught-error backstop (no io probe expects it): the decorated
			// first stderr line (the "<binary>: " prefix stripped) vs
			// golua54's boundary error — the package_lib_diff shape.
			if runErr == nil {
				t.Fatalf("official exited %d, golua54 did not error", exitCode)
			}
			wantMsg := firstLine(stderr)
			wantMsg = strings.TrimPrefix(wantMsg, lua+": ")
			if got := harness.LuaError(runErr).Error(); got != wantMsg {
				t.Errorf("error = %q, want %q", got, wantMsg)
			}
		})
	}
}
