package integration

// STD-007 — the io library end-to-end through the REAL compiler + VM +
// harness. The probes (testdata/scripts/io_lib/i01..i13) are the official
// Lua 5.4.9 captures taken BEFORE the implementation ran (/tmp/std007p,
// golden discipline CLAUDE.md §6); the repo copies are md5-guarded below so
// any drift between the testdata and the canonical capture fails loudly
// rather than passing silently. The capture batch was re-run fresh against
// the reference build before this battery was written (the re-run reproduces
// every saved golden byte-for-byte except zz5 — see the exclusions).
//
// The probes run with cwd = a temp fixture copy (the probes open relative
// fixture paths AND create side-effect files — wo.txt..wo6.txt — which must
// not dirty the repo tree; t.TempDir owns the cleanup). The fixture contents
// are self-guarding: any drift changes the golden comparison.
//
// Probes deliberately NOT in this battery (each a capture/harness constraint
// rather than a golua54 gap — the shapes stay pinned elsewhere):
//
//   - i10_popen: the spawned children's fd 1 is the test binary's stdout,
//     not the harness buffer (the official capture shares one descriptor —
//     e.g. "cat" echoes "piped" into the golden). The popen semantics are
//     pinned byte-exactly-against-shape by TestIOPopen/TestIOPopenEdges
//     (internal/stdlib/io, capture-derived); the fd-placement question is
//     closed by STD-010 (2026-12-20): TestPopenCLIDifferential (the CLI
//     differential battery) controls both processes' descriptors against
//     official goldens — it caught the r-mode stdin inheritance divergence
//     (fixed with the battery, stream.go lPopen).
//   - zz5: the official's pairs order over the FILE* metatable is
//     non-deterministic (Lua 5.4 randomizes the string-hash seed per state —
//     the two capture runs disagree), and its huge-n "not enough memory"
//     line is machine-dependent (registered deviation: golua54 streams
//     instead of OOMing). The metatable shape is pinned by TestIOMetatable
//     (sorted keys).
//   - zz6: the official's io.stdout seek result depends on whether stdout is
//     a pipe or a regular file (ESPIPE vs the position) — context-dependent
//     in the official itself. The harness host-channel shape is pinned by
//     TestIOSeekErrno.
//   - zz7/rf: interactive probes without saved goldens; their shapes (the
//     handle-as-value typeerror, the read(0)+read(100) pushback interaction)
//     are pinned by the A2/A3 unit tests.

import (
	"bytes"
	"crypto/md5"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huism/golua54/tests/harness"
)

// ioLibDir is the canonical battery location (the testdata/scripts/<lib>_lib
// convention shared with the STD-003..006 batteries). Resolved to an absolute
// path at init (tests run from the package directory) because the battery
// chdirs into the temp fixture dir — a relative ioLibDir would no longer
// resolve after that chdir.
var ioLibDir = func() string {
	d, err := filepath.Abs(filepath.Join("..", "..", "testdata", "scripts", "io_lib"))
	if err != nil {
		panic("ioLibDir: " + err.Error()) // the test binary always runs from the package dir
	}
	return d
}()

// ioScriptMD5 are the canonical probe-script hashes (the /tmp/std007p capture
// of the official 5.4.9 reference build, re-verified fresh). Drift fails the
// test — the decorated error messages pin chunk names AND line numbers.
var ioScriptMD5 = map[string]string{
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
}

// ioGoldenMD5 are the canonical golden-output hashes (the capture's pure
// stdout — the re-capture runs without the capture.sh "exit=N" trailer).
var ioGoldenMD5 = map[string]string{
	"i01_surface.out":  "de6c909c8908af9adc5a3f81faa1b0ab",
	"i02_open.out":     "2fcaa762a2791a3ca795cceead92935c",
	"i03_read.out":     "d07ca03162995d2656c21ddac0e65d02",
	"i04_num.out":      "703dc20f7be0d60a2d22f51f42d61198",
	"i05_lines.out":    "793a873fe2e8c0055549d895a4915fac",
	"i06_write.out":    "8481ca5bb9fa61bec479e80a48d96fbb",
	"i07_seek.out":     "de2efa37d0565032d99fb00c21694e4a",
	"i08_defaults.out": "34eca714ebe3a9fab5a39ff8dfe4e45b",
	"i09_misc.out":     "d20c90beb59ac451615a7c5dfd909fca",
	"i11_modes.out":    "769cd97ca7edf3695203fc99ad739780",
	"i12_stdin.out":    "da4c8967cb9c4dcb3a22305269525a2b",
	"i13_funcname.out": "a34fcbb29d1d10c8175fb02a1595fa66",
}

// ioFixtures are the capture-directory files the probes open by relative
// name (plus adir/, the directory the EISDIR probe reads).
var ioFixtures = []string{"data.txt", "nums.txt", "nums2.txt", "one.txt", "two.txt"}

// wantIOHash asserts data's md5 matches want (the provenance-guard shape of
// std006_golden_test.go's wantPkgHash).
func wantIOHash(t *testing.T, what, name string, data []byte, want string) {
	t.Helper()
	if sum := fmt.Sprintf("%x", md5.Sum(data)); sum != want {
		t.Fatalf("%s %s md5 = %s, want %s — the repo copy diverged from the canonical capture; re-copy from the md5-verified source before continuing",
			what, name, sum, want)
	}
}

// chdirIOLibFixture copies the fixtures into a fresh temp dir and chdirs
// there (the probes' relative opens AND their wo*.txt side effects live in
// the temp dir — the repo tree stays clean). Restored on cleanup; the
// battery tests are sequential (no t.Parallel), so the process-wide cwd is
// safe.
func chdirIOLibFixture(t *testing.T) {
	t.Helper()
	orig, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	dir := t.TempDir()
	for _, name := range ioFixtures {
		data, err := os.ReadFile(filepath.Join(ioLibDir, name))
		if err != nil {
			t.Fatalf("read fixture %s: %v", name, err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0644); err != nil {
			t.Fatalf("write fixture %s: %v", name, err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "adir"), 0755); err != nil {
		t.Fatalf("mkdir adir: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir %s: %v", dir, err)
	}
	t.Cleanup(func() { _ = os.Chdir(orig) })
}

// readIOProbe returns the md5-guarded probe source and golden.
func readIOProbe(t *testing.T, name string) (src, golden string) {
	t.Helper()
	script := name + ".lua"
	raw, err := os.ReadFile(filepath.Join(ioLibDir, script))
	if err != nil {
		t.Fatalf("read script %s: %v", script, err)
	}
	wantIOHash(t, "script", script, raw, ioScriptMD5[script])
	goldenName := name + ".out"
	gold, err := os.ReadFile(filepath.Join(ioLibDir, goldenName))
	if err != nil {
		t.Fatalf("read golden %s: %v", goldenName, err)
	}
	wantIOHash(t, "golden", goldenName, gold, ioGoldenMD5[goldenName])
	return string(raw), string(gold)
}

// ioStdin is the pipe content the i12 capture driver fed the official's
// stdin (the re-capture reproduces the saved golden byte-for-byte with it).
const ioStdin = "first\nsecond\nthird\n"

func TestStd007GoldenProbes(t *testing.T) {
	chdirIOLibFixture(t)
	probes := []string{
		"i01_surface", "i02_open", "i03_read", "i04_num", "i05_lines",
		"i06_write", "i07_seek", "i08_defaults", "i09_misc", "i11_modes",
		"i12_stdin", "i13_funcname",
	}
	for _, name := range probes {
		t.Run(name, func(t *testing.T) {
			// Windows divergences (interop ground truth 2026-12-20;
			// KI-053 registered boundary) — each fixture below pins a
			// POSIX-only arm:
			//   i02_open: the directory arm fails at OPEN with win32 1
			//     (no "Is a directory" read arm) and the write-only-file
			//     mode arms carry win32 renderings;
			//   i07_seek: the negative-offset arm surfaces win32 131
			//     (not EINVAL 22 "Invalid argument");
			//   i11_modes: the mismatched read/write-handle arms carry
			//     win32 renderings (not the POSIX EBADF family).
			// The ENOENT family coincides with win32 2 and stays pinned
			// in the probes that only touch it.
			switch name {
			case "i02_open", "i07_seek", "i11_modes":
				windowsErrnoSkip(t)
			}
			src, golden := readIOProbe(t, name)
			var out bytes.Buffer
			var err error
			if name == "i12_stdin" {
				// The default input is the process stdin: the capture driver
				// fed it a pipe; RunWithStdin swaps the State's channel the
				// same way (the io library resolves host channels at access
				// time).
				err = harness.RunWithStdin(name+".lua", src, strings.NewReader(ioStdin), &out)
			} else {
				err = harness.Run(name+".lua", src, &out)
			}
			if err != nil {
				t.Fatalf("harness error: %v", err)
			}
			// The host-NaN sign fold (nanhost_test.go) applies to both sides:
			// goldens are x86-64 official captures; an ARM host renders the
			// ARM-native sign (the official on that host does the same).
			got := adjustNaNForHost(out.String())
			wantS := adjustNaNForHost(golden)
			if got != wantS {
				diffLines(t, got, wantS)
			}
		})
	}
}
