package integration

// STD-008 — the os library end-to-end through the REAL compiler + VM +
// harness. The probes (testdata/scripts/os_lib/o1..o17) are the official
// Lua 5.4.9 captures taken BEFORE the implementation ran (/tmp/std008p ->
// /tmp/std008gold, golden discipline CLAUDE.md §6); the repo copies are
// md5-guarded below so any drift between the testdata and the canonical
// capture fails loudly rather than passing silently.
//
// Two probes carry a documented reshaping (each a determinism/host constraint
// rather than a golua54 gap; the research originals stay in /tmp/std008p):
//
//   - o7_time: the research capture's last line used isdst="x" (truthy). A
//     truthy isdst diverges in DST zones — glibc's mktime forces the DST
//     offset while golua54's time.Date resolves DST from the location only
//     (registered deviation, docs/KNOWN_ISSUES.md). The battery pins the
//     isdst=false arm (standard time; both agree on this no-DST host,
//     1672502400) and a unit test pins golua54's natural truthy-isdst value.
//   - o13_names: the research capture's last line printed pcall(os.tmpname)
//     verbatim — the official's mkstemp suffix is random, so the golden could
//     not be byte-stable. The battery pins the deterministic shape (ok, type,
//     "lua" containment); o9 pins the prefix shape + the removal result
//     (reshaped 2026-12-21: the raw removal form embeds the random name —
//     the Windows CRT tmpnam arm fails it with the path in the message, so
//     the battery pins the boolean projection).
//
// Windows host caliber: the official Windows build's os.date diverges from
// the POSIX golden captures (the C89-era strftime option set kills the
// specifier probes at their first C99-only specifier; the MSVC CRT window
// is far narrower than the int32 tm_year bound; the CRT tmpnam carries no
// "lua" prefix and creates no file) — the affected probes skip via
// windowsDateCaliberSkip / windowsErrnoSkip, and the Windows caliber is
// pinned by the live differential (tests/differential against the MSVC
// reference build) + the internal/stdlib/os unit battery. Registered:
// KI-058.
//
// The probes run with cwd = a fresh temp dir: o9 creates its own files
// (rmtest.txt, rn_a.txt -> rn_b.txt) and os.tmpname writes under /tmp, so the
// repo tree stays clean and each probe's relative targets resolve. The fixture
// dir is empty (the probes are self-creating), unlike the io battery.
//
// os.exit's EXIT-CODE channel is NOT in this battery: a successful os.exit
// terminates the process (os.Exit), so it cannot run in-process. Its exit-code
// channel is pinned by the differential's subprocess re-exec
// (tests/differential/os_lib_diff_test.go). The in-process-safe ERROR channel
// (the failing argument forms raise before the exit) IS pinned here by
// o18_exit_err.

import (
	"bytes"
	"crypto/md5"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huism/golua54/internal/platform"
	"github.com/huism/golua54/tests/harness"
)

// osLibDir is the canonical battery location (the testdata/scripts/<lib>_lib
// convention shared with the STD-003..007 batteries). Resolved to an absolute
// path at init (tests run from the package directory) because the battery
// chdirs into the temp fixture dir.
var osLibDir = func() string {
	d, err := filepath.Abs(filepath.Join("..", "..", "testdata", "scripts", "os_lib"))
	if err != nil {
		panic("osLibDir: " + err.Error()) // the test binary always runs from the package dir
	}
	return d
}()

// osScriptMD5 are the canonical probe-script hashes (the /tmp/std008p research
// captures of the official 5.4.9 reference build; o7/o13 reshaped for
// determinism as documented above and re-captured). Drift fails the test — the
// decorated error messages pin chunk names AND line numbers.
var osScriptMD5 = map[string]string{
	"o1_surface.lua":    "6b316bc8f35c162376cd0418580c20ac",
	"o2_date_utc.lua":   "7923ae7fed9950f0edf0f23412e6d394",
	"o3_date_local.lua": "9f1a2e3c24c24ba74c34c9e5a2d19749",
	"o4_spec1.lua":      "6f65dbb14455bbde4ee122e1926dc05b",
	"o5_spec2.lua":      "54fcffce75d60b2f574bbbe3a7dedb04",
	"o6_date_err.lua":   "ec858e110acffc334d7164bd16192c79",
	"o7_time.lua":       "7a0749c01eca8cbcf060cf1a513cab5f",
	"o8_difftime.lua":   "966ef03cbe440f836c9f19f643215009",
	"o9_misc.lua":       "8ae2e2881bd32a1cff46caf239796b91",
	"o12_edges.lua":     "474de8ef80b9a2d9d036e448211a9278",
	"o13_names.lua":     "5b382320ac126dfeeb550e091bb49cf9",
	"o14_mutate.lua":    "7afbc9354960824c2920c9392f8974a7",
	"o15_setlocale.lua": "a67372415249d11ac2be062ffee4fef8",
	"o16_specedge.lua":  "222b132ecf164270c25497d7579f4c2f",
	"o17_range.lua":     "f52e12c240fd47c44bc974b5689e9ea4",
	"o18_exit_err.lua":  "4df0a28f9e283b68b9b878cda4f159e8",
}

// osGoldenMD5 are the canonical golden-output hashes (the capture's pure
// stdout — the reference build's exit code is 0 for every probe).
var osGoldenMD5 = map[string]string{
	"o1_surface.out":    "bd119e3ca28924d45450bb50d4c011da",
	"o2_date_utc.out":   "65528e9a16f28310f89cb2d035a4720f",
	"o3_date_local.out": "be84a3ed426044cafdd31ba733a27938",
	"o4_spec1.out":      "43dc2524001db00229a929c5ba59933c",
	"o5_spec2.out":      "5f4573aafd406f997a896e55241d0c80",
	"o6_date_err.out":   "9dde91642f324c32566f01867602635d",
	"o7_time.out":       "f0bf07e26cb6783dcdc928112107e57b",
	"o8_difftime.out":   "d687b5de6b49e9133a4028601b6ee283",
	"o9_misc.out":       "54fca1ca46dc01a338098b6b06e7aed3",
	"o12_edges.out":     "ddecb6974a5806bcf48370db50200651",
	"o13_names.out":     "17d32ec6855190afdd2df37f8421c12f",
	"o14_mutate.out":    "2945a875f444bd8fdd8c6583a53f7e1b",
	"o15_setlocale.out": "31188a3da6c5124af7fda882e8669e5c",
	"o16_specedge.out":  "d7036da4ad66551358a4ee284872f9a4",
	"o17_range.out":     "abf53079740c221ea56fae42921adead",
	"o18_exit_err.out":  "9c0afd2457a8c92daeeddb141c423603",
}

// wantOSHash asserts data's md5 matches want (the provenance-guard shape of
// std007_io_test.go's wantIOHash).
func wantOSHash(t *testing.T, what, name string, data []byte, want string) {
	t.Helper()
	if sum := fmt.Sprintf("%x", md5.Sum(data)); sum != want {
		t.Fatalf("%s %s md5 = %s, want %s — the repo copy diverged from the canonical capture; re-copy from the md5-verified source before continuing",
			what, name, sum, want)
	}
}

// chdirOSLibFixture copies nothing (the os probes are self-creating) but chdirs
// into a fresh temp dir so o9's relative file side effects (rmtest.txt,
// rn_a.txt -> rn_b.txt) stay out of the repo tree. Restored on cleanup; the
// battery tests are sequential (no t.Parallel), so the process-wide cwd is safe.
func chdirOSLibFixture(t *testing.T) {
	t.Helper()
	orig, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	dir := t.TempDir()
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir %s: %v", dir, err)
	}
	t.Cleanup(func() { _ = os.Chdir(orig) })
}

// readOSProbe returns the md5-guarded probe source and golden.
func readOSProbe(t *testing.T, name string) (src, golden string) {
	t.Helper()
	script := name + ".lua"
	raw, err := os.ReadFile(filepath.Join(osLibDir, script))
	if err != nil {
		t.Fatalf("read script %s: %v", script, err)
	}
	wantOSHash(t, "script", script, raw, osScriptMD5[script])
	goldenName := name + ".out"
	gold, err := os.ReadFile(filepath.Join(osLibDir, goldenName))
	if err != nil {
		t.Fatalf("read golden %s: %v", goldenName, err)
	}
	wantOSHash(t, "golden", goldenName, gold, osGoldenMD5[goldenName])
	return string(raw), string(gold)
}

// pinLocalZone pins the process-local zone to Asia/Shanghai (+08:00, no
// DST) for the battery's duration. The goldens are official-reference
// captures taken on a CST host, and o3/o7/o14 render local wall-clock and
// zone output (os.date("*t"/"%c"/"%Z"/"%z"), the os.time table round
// trips), so capture parity holds only under the capture zone — on a UTC
// host (CI runners; the package TestMain pins UTC) they would diverge by
// exactly the zone offset (2026-12-20 CI failure: o3 wday/yday, o7/o14
// epoch ±28800s). golua54 resolves the zone at call time (time.Date(...,
// time.Local), os/time.go:70; time.Unix(sec, 0), os/date.go:81), so
// assigning the package variable covers the in-process harness path.
// LoadLocation resolves via the system zoneinfo or GOROOT's zoneinfo.zip
// (present in every Go installation, CI setup-go included). Restored on
// cleanup; the battery runs sequentially (no t.Parallel).
func pinLocalZone(t *testing.T) {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatalf("load Asia/Shanghai: %v — tzdata required (system zoneinfo or GOROOT zoneinfo.zip)", err)
	}
	prev := time.Local
	time.Local = loc
	t.Cleanup(func() { time.Local = prev })
}

// gmtimeGoldensForHost rewrites the gmtime arm's zone tokens in a captured
// golden to the host platform's convention. The goldens are linux captures
// (glibc: gmtime %z => "+0000", %Z => "GMT" — platform.DateGmtimeZoneName /
// DateGmtimeOffsetIsZero); on macOS the official build answers the zone's
// standard-time offset and "UTC" (the strftime quirk — platform/date_darwin.go,
// golua54 reproduces it in stdlib/os/date.go renderSpec). Under the battery's
// pinned Asia/Shanghai zone (no DST, +08:00) the macOS convention is "+0800",
// verified byte-identical against the official macosx build run with
// TZ=Asia/Shanghai on 2026-12-20 (o2/o4/o6/o16, all four). The tokens occur
// only in gmtime %z/%Z contexts inside those four goldens (repo-wide grep), so
// the rewrite is context-safe; the exact-value parity gate on every host
// remains the live differential battery (tests/differential o2/o4/o6/o16,
// official and golua54 under the same host environment).
func gmtimeGoldensForHost(t *testing.T, golden string) string {
	t.Helper()
	if platform.DateGmtimeOffsetIsZero {
		return golden
	}
	// The pinned zone (Asia/Shanghai) has no DST, so any instant yields its
	// fixed offset; read it from the pinned time.Local, not from the
	// implementation's rendering path.
	_, off := time.Date(2023, time.November, 14, 12, 0, 0, 0, time.Local).Zone()
	sign := "+"
	if off < 0 {
		sign = "-"
		off = -off
	}
	wantOff := fmt.Sprintf("%s%02d%02d", sign, off/3600, (off%3600)/60)
	out := strings.ReplaceAll(golden, "+0000", wantOff)
	return strings.ReplaceAll(out, "GMT", platform.DateGmtimeZoneName)
}

func TestStd008GoldenProbes(t *testing.T) {
	pinLocalZone(t)
	chdirOSLibFixture(t)
	probes := []string{
		"o1_surface", "o2_date_utc", "o3_date_local", "o4_spec1", "o5_spec2",
		"o6_date_err", "o7_time", "o8_difftime", "o9_misc", "o12_edges",
		"o13_names", "o14_mutate", "o15_setlocale", "o16_specedge", "o17_range",
		"o18_exit_err",
	}
	for _, name := range probes {
		t.Run(name, func(t *testing.T) {
			switch name {
			case "o9_misc":
				// Windows divergences (interop ground truth 2026-12-20;
				// KI-053): the rename-into-missing-directory arm
				// surfaces win32 3 ("No such process", not ENOENT), and
				// the tmpname lines carry the CRT caliber (no "lua"
				// prefix, no file created — the removal result flips
				// against the POSIX golden). The os.execute lines agree
				// with the golden again since the shell channel's
				// environment-inheritance fix (the cmd child resolves
				// the same PATH commands the official's system() does),
				// but the golden is one file per probe, so the probe
				// skips as a whole.
				windowsErrnoSkip(t)
			case "o2_date_utc", "o4_spec1", "o5_spec2", "o12_edges",
				"o13_names", "o14_mutate", "o17_range":
				windowsDateCaliberSkip(t)
			}
			src, golden := readOSProbe(t, name)
			golden = gmtimeGoldensForHost(t, golden)
			var out bytes.Buffer
			if err := harness.Run(name+".lua", src, &out); err != nil {
				t.Fatalf("harness error: %v\noutput so far:\n%s", err, out.String())
			}
			if got := out.String(); got != golden {
				diffLines(t, got, golden)
			}
		})
	}
}
