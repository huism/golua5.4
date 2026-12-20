package integration

// STD-003 — the table library end-to-end through the REAL compiler + VM +
// harness: the official table probe battery tb00-tb07 VERBATIM
// (testdata/scripts/table_lib/ — byte-exact copies of the /tmp/std003
// captures from the official Lua 5.4.9 reference build, md5-verified in
// place; the guards below fail loudly on any drift between the repo copies
// and the canonical capture log GOLDENS.md5). Every program ends with
// exit 0 (all error probes are pcall/coroutine.resume-wrapped), so no
// WantErr field is needed.
//
// What this battery pins beyond the package unit tests
// (internal/stdlib/table/{library,sort}_test.go):
//
//   - the harness env wiring: tb00 pins the luaopen_table registration
//     shape end to end (type(table) == "table", all seven functions
//     present, getmetatable(table) == nil — the official installs no
//     library metatable, rawget sees the plain-table surface);
//   - error decoration through REAL Lua caller frames: tb06's
//     error("boom") inside a comparator dies with its own "tb06.lua:108: "
//     decoration (the verbatim file guarantees both the chunk name and the
//     baked-in line number);
//   - the yield boundary: a coroutine.yield inside a comparator invoked
//     through sort_comp's lua_call (luaD_callnoyield) dies with "attempt
//     to yield across a C-call boundary", surfacing through
//     coroutine.resume's protection — the full coroutine machinery over
//     the C-call boundary;
//   - the library coexisting with the string library in one env (tb07's
//     record batteries use string.char);
//   - the unstable-sort goldens byte-exactly: the all-equal permutations,
//     the 22-comparison fingerprint and the LCG(42) n=100 order reproduce
//     through the REAL compiler+VM (comparators are Lua closures here, not
//     the unit tests' natives);
//   - err1 (the error-propagation battery): every C-API seam failure
//     (GetIndexed/SetIndexed/ObjLen/Compare through duck metatables) and
//     every argument-check arm surfaces with the official message — and the
//     Lua-caller-frame shapes only reachable end to end: the funcName
//     registered-name arm ("bad argument #1 to 'sort' ..." from a Lua
//     caller vs the pcall-boundary "table.sort" fallback) with its
//     "err1.lua:N: " Where(1) decoration, the move-on-string checktab
//     shapes (a string source with a table destination SUCCEEDS — the
//     official's nil-read + nil-store-noop semantics), and the unpack
//     loop-site vs final-element read sites.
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

// tbTableDir is the canonical battery location.
var tbTableDir = filepath.Join("..", "..", "testdata", "scripts", "table_lib")

// tbNames is the official probe battery in capture order.
var tbNames = []string{
	"tb00.lua", "tb01.lua", "tb02.lua", "tb03.lua", "tb04.lua",
	"tb05.lua", "tb06.lua", "tb07.lua", "err1.lua",
}

// tbScriptMD5 are the canonical script hashes (GOLDENS.md5, recorded
// 2026-12-16 when the battery was captured from the official 5.4.9
// reference build). Any drift between the repo copies and the canonical
// captures fails the test — never a silent pass.
var tbScriptMD5 = map[string]string{
	"tb00.lua": "41a7544f7b5db641c909f4785952b6c8",
	"tb01.lua": "2d6ff89b4fea54996de98b7fba045632",
	"tb02.lua": "6be60729eef3cfc194445638b01e500f",
	"tb03.lua": "0924b01ad169668d6a25eaa5f3b83196",
	"tb04.lua": "e49ac4330baaa9efa7944ddc4df8d45d",
	"tb05.lua": "d0a8ca6a7c1196988d7d066f3215866a",
	"tb06.lua": "598aef2b90781bd33547f801e621c115",
	"tb07.lua": "61c4089f19f482626294d3f54a0e0647",
	"err1.lua": "89d83e2751fb5c1fefdf40c8383864f1",
}

// tbGoldenMD5 are the canonical golden-output hashes (same capture log).
var tbGoldenMD5 = map[string]string{
	"tb00.out": "64706051694a623adaa277f103b22c56",
	"tb01.out": "5e0aa2fa80ccd79b896aa61976250603",
	"tb02.out": "638b9221642da378540f68e6a511175f",
	"tb03.out": "a87595d60879e54d664b2ee8ebcc01c7",
	"tb04.out": "a3e6076fff0d9e1554e8b56c9032586f",
	"tb05.out": "477d0af028b82854bb3bfcca7c5fa1c2",
	"tb06.out": "947c3ca9ce8088173fae96e455c7c90c",
	"tb07.out": "59a98cbf76ced6f8213105d13b7c8ab1",
	"err1.out": "ccfd25ea3935ceb63982c2e37704bb77",
}

// wantTBHash asserts data's md5 matches want (the provenance-guard shape of
// tests/differential/string_diff_test.go's t03Script guard).
func wantTBHash(t *testing.T, what, name string, data []byte, want string) {
	t.Helper()
	if sum := fmt.Sprintf("%x", md5.Sum(data)); sum != want {
		t.Fatalf("%s %s md5 = %s, want %s — the repo copy diverged from the canonical capture; re-copy from the md5-verified source before continuing",
			what, name, sum, want)
	}
}

func TestTableLibraryPrograms(t *testing.T) {
	for _, name := range tbNames {
		t.Run(name, func(t *testing.T) {
			src, err := os.ReadFile(filepath.Join(tbTableDir, name))
			if err != nil {
				t.Fatalf("read script: %v", err)
			}
			wantTBHash(t, "script", name, src, tbScriptMD5[name])
			goldenName := strings.TrimSuffix(name, ".lua") + ".out"
			want, err := os.ReadFile(filepath.Join(tbTableDir, goldenName))
			if err != nil {
				t.Fatalf("read golden: %v", err)
			}
			wantTBHash(t, "golden", goldenName, want, tbGoldenMD5[goldenName])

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
