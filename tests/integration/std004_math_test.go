package integration

// STD-004 — the math library end-to-end through the REAL compiler + VM +
// harness: the official math probe battery m00-m08 + err1 VERBATIM
// (testdata/scripts/math_lib/ — byte-exact copies of the /tmp/std004
// captures from the official Lua 5.4.9 reference build, md5-verified in
// place; the guards below fail loudly on any drift between the repo copies
// and the canonical capture log GOLDENS.md5). Every program ends with
// exit 0 (all error probes are pcall-wrapped), so no WantErr field is
// needed.
//
// What this battery pins beyond the package unit tests
// (internal/stdlib/math/{library,lauxlib,rand}_test.go):
//
//   - the harness env wiring: m00 pins the luaopen_math registration shape
//     end to end (pi/huge/maxinteger/mininteger constants, all 31 function
//     names present as functions, math.type over the constants);
//   - error decoration through REAL Lua caller frames: err1's (A)/(C)
//     sections surface the "err1.lua:N: " Where(1) decoration + the bare
//     registered name ('abs', 'ult', ...) that only a Lua caller frame
//     yields — the unit tests see the undecorated "math.X" C-boundary
//     fallback shape instead. err1's (B) section (pcall(math.X, ...) direct)
//     and the min/max ordererror ("attempt to compare ...", undecorated in
//     BOTH frame contexts) match the unit-test shapes;
//   - the RNG end to end: m06's seeded streams (float %.17g, full-range
//     signed integers, every interval projection, extreme seeds, reseed
//     reproducibility, consume-before-switch) reproduce bit-exactly through
//     the REAL compiler+VM over the closure-captured RanState;
//   - the min/max metamethod dispatch: m03's __lt tables route through the
//     VM's Compare seam (the operand order, the error-in-__lt decoration
//     "m03.lua:24: from __lt", and the identity result) — only reachable
//     end to end, where the comparison runs inside a real Lua call frame;
//   - string.format over the RNG: m06's %.17g rendering of the float stream
//     exercises the STD-002 format engine against bit-exact doubles.
//
// Golden discipline (CLAUDE.md §6): every expectation here is the official
// capture, taken BEFORE the implementation ran; the copies are md5-guarded
// against GOLDENS.md5 (the capture log) rather than retyped.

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

// mathLibDir is the canonical battery location.
var mathLibDir = filepath.Join("..", "..", "testdata", "scripts", "math_lib")

// mathNames is the official probe battery in capture order.
var mathNames = []string{
	"m00.lua", "m01.lua", "m02.lua", "m03.lua", "m04.lua",
	"m05.lua", "m06.lua", "m07.lua", "m08.lua", "err1.lua",
	"m09.lua", // KI-030 closure (2026-12-18): the RNG upvalue structure
}

// mathScriptMD5 are the canonical script hashes (GOLDENS.md5, recorded
// 2026-12-16 when the battery was captured from the official 5.4.9
// reference build). Any drift between the repo copies and the canonical
// captures fails the test — never a silent pass.
var mathScriptMD5 = map[string]string{
	"m00.lua":  "52fdaf9a8bb654135138e810bcf9912d",
	"m01.lua":  "d4b996df39aa1c240d09130c0bfe5b4b",
	"m02.lua":  "4e4ec8e02263087bd32f14c9009d279c",
	"m03.lua":  "3e4a20560e6dbd9b16485059c6b79e43",
	"m04.lua":  "4e7151bf49c8139b38340b94d2b41df8",
	"m05.lua":  "abc65ab5921b72360763bd0da6d81fdd",
	"m06.lua":  "fbabc45eefb548750f59495a38c50314",
	"m07.lua":  "bcd225fd90b79057eb96bc447dfcab3b",
	"m08.lua":  "94562b2df2fedae8959e8e742d220ade",
	"err1.lua": "8075e9bd1088d13b8c87a26c4b89dcf6",
	"m09.lua":  "7d731e2806f579141657c31956ce81d5", // KI-030 closure capture
}

// mathGoldenMD5 are the canonical golden-output hashes (same capture log).
var mathGoldenMD5 = map[string]string{
	"m00.out":  "25fca2b17db3a6b652e91dc62ec98210",
	"m01.out":  "ddf60fec254f3806274b881951f61dfb",
	"m02.out":  "8516e956583c87b642d4061b8a393d0f",
	"m03.out":  "bfa6c385dd89ac1b20664f486fca2f0b",
	"m04.out":  "20362f17a2f55bbc0c2378be93bc8cc6",
	"m05.out":  "53dc0ef7bb5302a3bee079aeeb63b4a9",
	"m06.out":  "777c0b18725027e691fc08512655be27",
	"m07.out":  "442f72fee40e9fe4d2271f1d047e1b1c",
	"m08.out":  "e5041a51b73a28f1ace392b8f268f065",
	"err1.out": "310f21cdf2e287c5b6304482a01232dc",
	"m09.out":  "9458991f28d8f6d1864a72317c65bc55", // KI-030 closure capture
}

// wantMathHash asserts data's md5 matches want (the provenance-guard shape of
// tests/integration/std003_table_test.go's wantTBHash).
func wantMathHash(t *testing.T, what, name string, data []byte, want string) {
	t.Helper()
	if sum := fmt.Sprintf("%x", md5.Sum(data)); sum != want {
		t.Fatalf("%s %s md5 = %s, want %s — the repo copy diverged from the canonical capture; re-copy from the md5-verified source before continuing",
			what, name, sum, want)
	}
}

func TestMathLibraryPrograms(t *testing.T) {
	for _, name := range mathNames {
		t.Run(name, func(t *testing.T) {
			if name == "m08.lua" {
				// frexp(math.huge)'s exponent: glibc 0 (the golden's
				// caliber) vs the MSVC CRT -1 — the Windows host mirrors
				// the CRT; the differential covers m08 live (KI-059).
				windowsMathFrexpSkip(t)
			}
			src, err := os.ReadFile(filepath.Join(mathLibDir, name))
			if err != nil {
				t.Fatalf("read script: %v", err)
			}
			wantMathHash(t, "script", name, src, mathScriptMD5[name])
			goldenName := strings.TrimSuffix(name, ".lua") + ".out"
			want, err := os.ReadFile(filepath.Join(mathLibDir, goldenName))
			if err != nil {
				t.Fatalf("read golden: %v", err)
			}
			wantMathHash(t, "golden", goldenName, want, mathGoldenMD5[goldenName])

			var out bytes.Buffer
			if err := harness.Run(name, string(src), &out); err != nil {
				t.Fatalf("harness error: %v", err)
			}
			// The host-NaN sign fold (nanhost_test.go) applies to both sides:
			// goldens are x86-64 official captures; an ARM host renders the
			// ARM-native sign (the official on that host does the same).
			got := adjustNaNForHost(out.String())
			wantS := adjustNaNForHost(string(want))
			if got != wantS {
				// First differing line for diagnosis — never dump whole batteries.
				gl, wl := strings.Split(got, "\n"), strings.Split(wantS, "\n")
				t.Errorf("stdout differs from the official golden (%d vs %d bytes)",
					len(got), len(wantS))
				for i := 0; i < len(gl) && i < len(wl); i++ {
					if gl[i] != wl[i] {
						t.Errorf("first difference at line %d:\n golua54: %q\n official: %q",
							i+1, gl[i], wl[i])
						break
					}
				}
			}
		})
	}
}
