package differential

// STD-008 live differential: the os library runs against BOTH the official
// Lua 5.4.9 binary (refLua, ~/code/lua-ref) and golua54's real
// compiler+VM+harness, over the canonical probe set (testdata/scripts/os_lib —
// twin md5 map follows the io_lib_diff precedent). Coverage: the surface shape
// (o1), UTC date table + key specifiers (o2), local date (o3), the full C99
// one-char strftime block (o4), the E/O two-char blocks (o5), the date error
// channel (o6), os.time field/normalization/defaults (o7), difftime (o8), the
// file/env/execute/tmpname misc shapes (o9), date edges (o12), the arg-name
// channel (o13), the os.time table mutation (o14), setlocale (o15), the
// specifier edges (o16), the int32 tm_year representability boundary (o17), and
// the os.exit error channel (o18).
//
// Two comparison channels:
//
//   - TestOSLibraryDifferential — every probe is pcall-wrapped or scalar-only,
//     so both sides must agree byte-for-byte with exit 0 (first-differing-line
//     diagnosis; the uncaught-error backstop exists for honesty, not
//     expectation).
//   - TestOSExitDifferential — a successful os.exit terminates the process, so
//     it cannot run in-process; the exit-CODE channel is compared by re-exec'ing
//     this test binary as a child that runs the exit probe through the harness
//     (os.exit fires for real) and reporting the child's exit code. The official
//     side runs the same probe through the reference binary. Both stdout channels
//     are silent (the probes print nothing before exiting), so the exit code is
//     the whole comparison.
//
// The probes run with cwd = a fresh temp dir per SIDE: o9 creates its own files
// (rmtest.txt, rn_a.txt -> rn_b.txt), so a shared dir would let one side's
// creates change the other's outcome (the io_lib_diff per-side-dir precedent).
// The dirs are empty (the os probes are self-creating); os.tmpname writes under
// /tmp and removes its own file, so the two sides never collide.
//
// o7's isdst arm: the battery pins isdst=false (standard time — both agree on
// this no-DST host). A truthy isdst diverges in DST zones (glibc's mktime forces
// the DST offset; golua54's time.Date resolves DST from the location only — a
// registered deviation); golua54's natural value is pinned by a unit test.

import (
	"bytes"
	"crypto/md5"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huism/golua54/tests/harness"
)

// osDiffDir is the canonical battery location (twin of the integration
// battery's osLibDir).
var osDiffDir = filepath.Join("..", "..", "testdata", "scripts", "os_lib")

// osDiffScriptMD5 are the canonical probe-script hashes (the /tmp/std008p
// research captures of the official 5.4.9 reference build; o7/o13 reshaped for
// determinism and o18 added — see the integration twin's header) — the
// provenance guard against silent drift between this copy and the integration
// twin.
var osDiffScriptMD5 = map[string]string{
	"o1_surface.lua":    "6b316bc8f35c162376cd0418580c20ac",
	"o2_date_utc.lua":   "7923ae7fed9950f0edf0f23412e6d394",
	"o3_date_local.lua": "9f1a2e3c24c24ba74c34c9e5a2d19749",
	"o4_spec1.lua":      "6f65dbb14455bbde4ee122e1926dc05b",
	"o5_spec2.lua":      "54fcffce75d60b2f574bbbe3a7dedb04",
	"o6_date_err.lua":   "ec858e110acffc334d7164bd16192c79",
	"o7_time.lua":       "7a0749c01eca8cbcf060cf1a513cab5f",
	"o8_difftime.lua":   "966ef03cbe440f836c9f19f643215009",
	"o9_misc.lua":       "9d459a4ef6c8d55a8782405999e78c9a",
	"o12_edges.lua":     "474de8ef80b9a2d9d036e448211a9278",
	"o13_names.lua":     "ed6a3da6e52b4f2b04e5b93a9b8bc628",
	"o14_mutate.lua":    "7afbc9354960824c2920c9392f8974a7",
	"o15_setlocale.lua": "a67372415249d11ac2be062ffee4fef8",
	"o16_specedge.lua":  "222b132ecf164270c25497d7579f4c2f",
	"o17_range.lua":     "f52e12c240fd47c44bc974b5689e9ea4",
	"o18_exit_err.lua":  "4df0a28f9e283b68b9b878cda4f159e8",
}

// osDiffSetup copies the probe into a fresh temp dir and returns the
// md5-guarded source + the dir. Each SIDE gets its own dir (o9's relative
// file side effects must not leak across the two runs).
func osDiffSetup(t *testing.T, name string) (src, dir string) {
	t.Helper()
	script := name + ".lua"
	raw, err := os.ReadFile(filepath.Join(osDiffDir, script))
	if err != nil {
		t.Fatalf("read script %s: %v", script, err)
	}
	if sum := fmt.Sprintf("%x", md5.Sum(raw)); sum != osDiffScriptMD5[script] {
		t.Fatalf("script %s md5 = %s, want %s — the repo copy diverged from the canonical capture",
			script, sum, osDiffScriptMD5[script])
	}
	dir = t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, script), raw, 0o644); err != nil {
		t.Fatalf("write script: %v", err)
	}
	return string(raw), dir
}

func TestOSLibraryDifferential(t *testing.T) {
	lua := refLua(t)
	probes := []string{
		"o1_surface", "o2_date_utc", "o3_date_local", "o4_spec1", "o5_spec2",
		"o6_date_err", "o7_time", "o8_difftime", "o9_misc", "o12_edges",
		"o13_names", "o14_mutate", "o15_setlocale", "o16_specedge", "o17_range",
		"o18_exit_err",
	}
	for _, name := range probes {
		t.Run(name, func(t *testing.T) {
			// Two independent dirs — the official run's side-effect files must
			// not leak into the golua54 run (and vice versa).
			src, offDir := osDiffSetup(t, name)
			_, goluaDir := osDiffSetup(t, name)

			// Official side: the reference binary over the probe.
			stdout, stderr, exitCode := runOfficial(t, lua, name, offDir, "", nil)

			// golua54 side: same source through the real compiler+VM+harness,
			// cwd = a fresh probe dir so the relative targets resolve.
			chdirDiff(t, goluaDir)
			var out bytes.Buffer
			runErr := harness.Run(name+".lua", src, &out)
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
			// Uncaught-error backstop (no os probe expects it): the decorated
			// first stderr line (the "<binary>: " prefix stripped) vs golua54's
			// boundary error — the package_lib_diff shape.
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

// osExitForms are the exit-code channel probes: each is a single silent
// os.exit call (the official prints nothing before exiting), so the exit code
// is the whole comparison. The expected codes are the official reference
// build's own (captured live below; EXIT_SUCCESS=0, EXIT_FAILURE=1, and the
// (int)luaL_optinteger truncation for the numeric forms).
var osExitForms = []string{
	"os.exit()",        // optinteger default EXIT_SUCCESS -> 0
	"os.exit(true)",    // boolean true -> EXIT_SUCCESS -> 0
	"os.exit(false)",   // boolean false -> EXIT_FAILURE -> 1
	"os.exit(3)",       // (int)optinteger 3 -> 3
	"os.exit(3, true)", // arg2 lua_close arm, then exit 3
	"os.exit(255)",     // 255
}

// TestOSExitSubprocess is the CHILD side of TestOSExitDifferential: when the
// marker env is set it runs the exit probe through the harness (os.exit fires
// for real, terminating the child); the parent reads the child's exit code.
func TestOSExitSubprocess(t *testing.T) {
	script := os.Getenv("GOLUA54_OS_EXIT_SCRIPT")
	if script == "" {
		t.Skip("subprocess helper: not re-exec'd")
	}
	var out bytes.Buffer
	_ = harness.Run("os_exit.lua", script, &out)
	// A successful os.exit terminates the process inside Run; reaching here
	// means the probe did not exit (a harness failure), which the parent
	// surfaces as a wrong exit code.
	t.Fatalf("os.exit probe did not terminate the child; harness buffer: %q", out.String())
}

// runOSExitChild re-execs this test binary as a child running the exit probe,
// returning the child's exit code (0 if it did not error).
func runOSExitChild(t *testing.T, script string) int {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=TestOSExitSubprocess")
	cmd.Env = append(os.Environ(), "GOLUA54_OS_EXIT_SCRIPT="+script)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	switch e := err.(type) {
	case nil:
		return 0
	case *exec.ExitError:
		return e.ExitCode()
	default:
		t.Fatalf("os.exit child: %v\nstdout: %s\nstderr: %s", err, stdout.String(), stderr.String())
		return -1
	}
}

func TestOSExitDifferential(t *testing.T) {
	lua := refLua(t)
	for _, script := range osExitForms {
		t.Run(script, func(t *testing.T) {
			// Official side: the reference binary over the one-line probe.
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "os_exit.lua"), []byte(script+"\n"), 0o644); err != nil {
				t.Fatalf("write probe: %v", err)
			}
			_, _, offCode := runOfficial(t, lua, "os_exit", dir, "", nil)

			// golua54 side: the subprocess re-exec (os.exit fires for real).
			golCode := runOSExitChild(t, script+"\n")

			if offCode != golCode {
				t.Errorf("os.exit %s: official exit %d, golua54 exit %d", script, offCode, golCode)
			}
		})
	}
}
