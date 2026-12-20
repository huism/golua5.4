package integration

// STD-005 — the utf8 library end-to-end through the REAL compiler + VM +
// harness: the official utf8 probe battery u00-u07 + err1
// (testdata/scripts/utf8_lib/ — derived from the /tmp/std005p captures of
// the official Lua 5.4.9 reference build, md5-verified in place; the guards
// below fail loudly on any drift between the repo copies and the canonical
// capture log GOLDENS.md5). Every program ends with exit 0 (all error probes
// are pcall-wrapped), so no WantErr field is needed.
//
// What this battery pins beyond the package unit tests
// (internal/stdlib/utf8/library_test.go):
//
//   - the harness env wiring: u00 pins the luaopen_utf8 registration shape
//     end to end (the five function names present as functions, the
//     14-byte charpattern constant with its embedded NUL, and the pattern
//     matching exactly one character through gsub/match);
//   - error decoration through REAL Lua caller frames: err1's (A) section
//     surfaces the "err1.lua:N: " Where(1) decoration + the registered name
//     ('char', 'len', ...) that only a Lua caller frame yields — the unit
//     tests see the undecorated "utf8.X" C-boundary fallback shape instead.
//     err1's (B) section (pcall(utf8.X, ...) direct) pins the 'utf8.X'
//     names; err1's (C) section pins the bare luaL_error shapes (invalid
//     UTF-8 code, continuation byte — no name in either channel) and the
//     iterator's unnamed "?" checkstring at the C boundary;
//   - TFORCALL line attribution: u05's mid-iteration errors are decorated
//     with the for-statement line ("u05.lua:37/39/45: invalid UTF-8 code") —
//     the iterator raises inside a C function called from a real Lua frame,
//     which only the end-to-end path reproduces;
//   - the pattern engine gate: u06 routes charpattern (NUL + high-byte class
//     ranges) through gmatch/gsub/find/match — the STD-002 engine's handling
//     of embedded-NUL patterns and the C3-FD/80-BF class bytes, plus the
//     conditional-gsub roundtrip (caído -> caîdo);
//   - the iterator protocol end to end: u05's generic for + manual
//     f(s, control) calls + control coercion (integral strings, failed
//     conversions restarting at 0) through real VM closures;
//   - the wide-form decoder: u07's five/six-byte lax decodes (0xFC/0xFD/
//     0xF8/0xF5 leads), the MAXUTF roundtrip (char(0x7FFFFFFF) -> six bytes
//     -> lax codes), the float coercions (math.huge/NaN), and the checkstack
//     guard (the 1.1M-codepoint slice vs the 1000-codepoint success).
//
// Golden discipline (CLAUDE.md §6): every expectation here is the official
// capture, taken BEFORE the implementation ran; the copies are md5-guarded
// against GOLDENS.md5 (the capture log) rather than retyped. Function VALUES
// are never printed by the battery (the official renders them as pointer
// addresses — nondeterministic); the protocol is pinned through type() and
// select("#") instead.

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

// utf8LibDir is the canonical battery location.
var utf8LibDir = filepath.Join("..", "..", "testdata", "scripts", "utf8_lib")

// utf8Names is the official probe battery in capture order.
var utf8Names = []string{
	"u00.lua", "u01.lua", "u02.lua", "u03.lua", "u04.lua",
	"u05.lua", "u06.lua", "u07.lua", "err1.lua",
}

// utf8ScriptMD5 are the canonical script hashes (GOLDENS.md5, recorded
// 2026-12-16 when the battery was captured from the official 5.4.9
// reference build). Any drift between the repo copies and the canonical
// captures fails the test — never a silent pass.
var utf8ScriptMD5 = map[string]string{
	"u00.lua":  "b9da324b864f27a5105607dd37ddcfcb",
	"u01.lua":  "1aa9a3760f066c3fa0834689cbea6ea3",
	"u02.lua":  "2d61999106bc3b1752a2c20d093a5f8b",
	"u03.lua":  "fb46f29a1c236bb8a469d7eadaa34e9d",
	"u04.lua":  "eed22e26234d2fea32a44e4ae67b8a32",
	"u05.lua":  "9974cd773456b29f0df8992f0249ee81",
	"u06.lua":  "10f80699a2bc488bc92b677c1db625ba",
	"u07.lua":  "1657e4663b6f6d1c5bc412ed80ffa06d",
	"err1.lua": "c348839ff6f34948d4451c281dbf7006",
}

// utf8GoldenMD5 are the canonical golden-output hashes (same capture log).
var utf8GoldenMD5 = map[string]string{
	"u00.out":  "2516e7dda1e5d6b68d31e396fac1dace",
	"u01.out":  "acb929142a4d318b22558f2f392c25b2",
	"u02.out":  "6fe3587659848f6475bd938665477c15",
	"u03.out":  "c762fc5beaca62d3e3d4f171b58d108a",
	"u04.out":  "ebe720b1eba5d136ef569660804eec5f",
	"u05.out":  "aa584123ee64388108b009ebc61a2dd2",
	"u06.out":  "3aee50abe960b82180d17dafecb468ec",
	"u07.out":  "ff8d1223227bc5cef24dcd1419021db6",
	"err1.out": "22640d543041fc0e6b844d145441e49e",
}

// wantUTF8Hash asserts data's md5 matches want (the provenance-guard shape of
// std004_math_test.go's wantMathHash).
func wantUTF8Hash(t *testing.T, what, name string, data []byte, want string) {
	t.Helper()
	if sum := fmt.Sprintf("%x", md5.Sum(data)); sum != want {
		t.Fatalf("%s %s md5 = %s, want %s — the repo copy diverged from the canonical capture; re-copy from the md5-verified source before continuing",
			what, name, sum, want)
	}
}

func TestUTF8LibraryPrograms(t *testing.T) {
	for _, name := range utf8Names {
		t.Run(name, func(t *testing.T) {
			src, err := os.ReadFile(filepath.Join(utf8LibDir, name))
			if err != nil {
				t.Fatalf("read script: %v", err)
			}
			wantUTF8Hash(t, "script", name, src, utf8ScriptMD5[name])
			goldenName := strings.TrimSuffix(name, ".lua") + ".out"
			want, err := os.ReadFile(filepath.Join(utf8LibDir, goldenName))
			if err != nil {
				t.Fatalf("read golden: %v", err)
			}
			wantUTF8Hash(t, "golden", goldenName, want, utf8GoldenMD5[goldenName])

			var out bytes.Buffer
			if err := harness.Run(name, string(src), &out); err != nil {
				t.Fatalf("harness error: %v", err)
			}
			got := out.String()
			if got != string(want) {
				// First differing line for diagnosis — never dump whole batteries.
				gl, wl := strings.Split(got, "\n"), strings.Split(string(want), "\n")
				t.Errorf("stdout differs from the official golden (%d vs %d bytes)",
					len(got), len(want))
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
