package differential

// STD-002 differential (task line docs/TASKS.md STD-002, acceptance
// "验证 = 官方 string 探针电池 + pattern 边界 + 差分"): the t03.lua
// pack/packsize/unpack corpus run against BOTH the official Lua 5.4.9
// interpreter and golua54 (tests/harness — the real lexer+parser+
// compiler+VM), comparing
//   - stdout, byte for byte, for programs that complete (exit 0);
//   - the decorated first stderr line (minus the interpreter's own
//     "<binary>: " prefix) plus the exit class, for uncaught-error
//     programs. t03 wraps every error probe in pcall, so the completed
//     path is the live one and the error branch is a backstop.
//
// Same-host equivalence is the point: both sides observe the same
// platform facts LIVE (sizeof(long) for 'l'/'L', the nativeendian probe
// for '=' and bare options, hardware-division NaN payloads for 0/0), so
// unlike the golden-pinned e2e (tests/integration TestStringPackProgram —
// platform-guarded to the x86-64 LE LP64 capture host, skips elsewhere)
// this test runs on ANY host with a reference build (refLua; skips
// honestly when absent). It is the differential gate for the non-capture
// platforms (ADR-0009, docs/compatibility/platform.md); on the capture
// host its golua54 output is necessarily the golden bytes. The supp M
// 1000005-item stack-limit probe also exercises UnpackNative's MaxStack
// budget branch on both sides live.
//
// Script provenance: /tmp/std002/t03.lua — the official capture script,
// adapted at lines 141-142 to use (1/0) for math.huge because the
// harness env has no math library (STD-004 pending); the adaptation is
// proven output-identical by an official re-capture diff (recorded in
// the /tmp/std002 GOLDENS.txt adaptation note). The const below is
// extracted byte-exact from tests/integration/std002_string_test.go's
// s03PackSrc (the sibling copy, itself transcribed by gen3 under
// md5/length/backtick/CR/non-ASCII guards) and re-verified here against
// the canonical md5 at test time — any later edit of THIS copy fails
// loudly instead of diverging silently from the sibling.
//
// Official side mirrors vm_prog_diff_test.go: the script runs as a file
// named "t03.lua" inside the program's directory with the interpreter
// invoked on the BARE file name, so the official chunk name ("t03.lua")
// matches golua54's "@t03.lua" decorations (the golden's baked-in
// "t03.lua:NN:" error decorations depend on it).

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

// t03ScriptMD5 pins the canonical adapted capture script: the md5 gen3
// verifies for /tmp/std002/t03.lua at transcription time, and which both
// in-repo copies (this const and the integration sibling) carry.
const t03ScriptMD5 = "cd0618b98af975521d0d4ceb8272bbf8"

// t03Script is the t03.lua corpus source (231 lines; the hex-helper
// pack/packsize/unpack battery, supp sections A-M). The bytes are
// canonical — never retype them; the md5 guard in the test enforces it.
const t03Script = `-- STD-002 t03: string.pack/packsize/unpack — binary roundtrips via a hex
-- helper (no table library yet), sizes, endianness, alignment, and errors. (141-142 use (1/0) for math.huge — harness env has no math lib; see GOLDENS.txt.)
local function hex(s)
  local r = ""
  for i = 1, #s do r = r .. string.format("%02x", s:byte(i)) end
  return r
end
print(hex(string.pack("i1", -1)))
print(hex(string.pack("I1", 255)))
print(hex(string.pack("i2", -2)))
print(hex(string.pack("i4", -1000)))
print(hex(string.pack("<i4", -1000)))
print(hex(string.pack(">i4", -1000)))
print(hex(string.pack("=i4", 1)))
print(hex(string.pack("i8", -1)))
print(hex(string.pack("i16", -1)))
print(hex(string.pack("i12", -1)))
print(hex(string.pack("i8i1", 1, 2)))
print(hex(string.pack("f", 1.5)))
print(hex(string.pack("d", 1.5)))
print(hex(string.pack("n", 1.5)))
print(hex(string.pack("c4", "ab")))
print(hex(string.pack("s2", "hi")))
print(hex(string.pack("s", "hi")))
print(hex(string.pack("z", "hi")))
print(hex(string.pack("x")))
print(hex(string.pack("!2i1", 1, 2)))
print(hex(string.pack("!4i1i4", 1, 2)))
print(hex(string.pack("!8i1Xi4", 1, 2)))
print(hex(string.pack(" j", 5)))
print(hex(string.pack("s2", 42)))
print(hex(string.pack("<d", 1)) .. hex(string.pack(">d", 1)))
print(string.packsize("i4i4"), string.packsize("<d"), string.packsize("!4i1i4"))
print(string.packsize("i8"), string.packsize("c4"), string.packsize("!8i1"))
print(string.unpack("c2i1", string.pack("c2i1", "ab", 7)))
print(string.unpack("i1i1", string.pack("i1i1", 1, 2), 1))
local s = string.pack(">i2", -5)
print(string.unpack("i2", s, 1))
print(string.unpack("i16", string.pack("i16", -12345)))
print(string.unpack("i12", string.pack("i12", -7)))
print(string.unpack("i2", string.pack("<i4", -1000), 2))
print(pcall(function() return string.pack("i0", 1) end))
print(pcall(function() return string.pack("i17", 1) end))
print(pcall(function() return string.pack("b", 300) end))
print(pcall(function() return string.pack("B", -1) end))
print(pcall(function() return string.pack("c2", "abc") end))
print(pcall(function() return string.pack("z", "a\0b") end))
print(pcall(function() return string.pack("c", "x") end))
print(pcall(function() return string.pack("x3", 1) end))
print(pcall(function() return string.pack("i1X", 1) end))
print(pcall(function() return string.pack("i1Xc", 1, "y") end))
print(pcall(function() return string.pack("!3i4", 1) end))
print(pcall(function() return string.pack("i1..", 1) end))
print(pcall(string.packsize, "c3s2"))
print(pcall(string.packsize, "z"))
print(pcall(function() return string.unpack("i1", "ab", 99) end))
print(pcall(function() return string.unpack("i4", "ab") end))
print(pcall(function() return string.unpack("zz", string.pack("z", "a")) end))
local s12 = string.pack("i12", -1)
print(pcall(function() return string.unpack("i12", s12:sub(1, 8) .. "\0" .. s12:sub(10)) end))
-- === STD-002 commit D supplementary battery (appended 2026-12-16;
-- === original lines untouched; no table library — STD-003 pending) ===
print("-- supp A: option sizes ==")
print(string.packsize("b"), string.packsize("B"), string.packsize("h"), string.packsize("H"))
print(string.packsize("l"), string.packsize("L"), string.packsize("j"), string.packsize("J"), string.packsize("T"))
print(string.packsize("i"), string.packsize("i4"), string.packsize("I"), string.packsize("f"), string.packsize("n"), string.packsize("d"))
print(string.packsize("c4"), string.packsize("x"), string.packsize("bBx"), pcall(string.packsize, "s2"), pcall(string.packsize, "z"))
print("-- supp B: endianness ==")
print(hex(string.pack("<i2", -2)), hex(string.pack(">i2", -2)), hex(string.pack("i4", -2)))
print(hex(string.pack("<i8", -2)), hex(string.pack(">i8", -2)))
print(tostring(string.pack("=i4", 7) == string.pack("<i4", 7)))
print(hex(string.pack("><=> i2", 5)))
print("-- supp C: integer edges ==")
print(hex(string.pack("i1", 127)), hex(string.pack("i1", -128)))
print(hex(string.pack("<i8", -9223372036854775807 - 1)), hex(string.pack(">i8", 9223372036854775807)))
print(hex(string.pack("<i16", -1)), hex(string.pack("<i9", -1)))
print(hex(string.pack("<J", -1)), hex(string.pack("<I16", -1)))
print(hex(string.pack("<h", -2)), hex(string.pack("<l", -2)), hex(string.pack("<j", -2)), hex(string.pack("<T", -1)))
print(hex(string.pack("B", 255)))
print(string.unpack("i16", string.pack("<i16", -300)))
print(string.unpack("i9", string.pack("<i9", -1)))
print(string.unpack("<J", string.pack("<J", -1)))
print("-- supp D: overflow/coercion ==")
print(pcall(function() return string.pack("i1", 128) end))
print(pcall(function() return string.pack("i1", -129) end))
print(pcall(function() return string.pack("i4", 2147483648) end))
print(pcall(function() return string.pack("i4", -2147483649) end))
print(pcall(function() return string.pack("B", 256) end))
print(pcall(function() return string.pack("h", 32768) end))
print(pcall(function() return string.pack("i2i2", 1, 40000) end))
print(pcall(function() return string.pack("i1", 1.5) end))
print(hex(string.pack("i1", 1.0)), hex(string.pack("i1", "2")), hex(string.pack("i1", "2.0")))
print(pcall(function() return string.pack("i1", "abc") end))
print(pcall(function() return string.pack("i1") end))
print(pcall(function() return string.pack("n", "abc") end))
print(string.pack("c2", 65))
print(hex(string.pack("n", 3)))
print(hex(string.pack("f", "2.5")))
print(pcall(function() return string.pack(123) end))
print(pcall(function() return string.pack(nil) end))
print(pcall(function() return string.pack() end))
print(pcall(string.packsize, nil))
print("-- supp E: strings ==")
print(hex(string.pack("c4", "ab")), hex(string.pack("c0", "")), hex(string.pack("c3", "a\0b")))
print(pcall(function() return string.pack("c0", "x") end))
print(pcall(function() return string.pack("c3", "abcdef") end))
print(hex(string.pack("s2", "abc")), hex(string.pack("s8", "hi")))
print(#string.pack("s1", string.rep("x", 255)))
print(pcall(function() return string.pack("s1", string.rep("x", 256)) end))
print(#string.pack("s2", string.rep("x", 65535)))
print(pcall(function() return string.pack("s2", string.rep("x", 65536)) end))
print(hex(string.pack("z", "")), hex(string.pack("z", "ab")))
print(pcall(function() return string.pack("z", "a\0b") end))
print(hex(string.pack("s2", 65)))
print("-- supp F: alignment ==")
print(#string.pack("i1i4", 1, 2))
print(hex(string.pack("i1Xi2", 1, 2)))
print(string.packsize("!bXi4"))
print(hex(string.pack("!b!8i8", 1, 2)))
print(hex(string.pack("!4b!4i8", 1, 2)))
print(#string.pack("!1i4", 1), #string.pack("!5i2", 1), #string.pack("!16i8", 1))
print(pcall(function() return string.pack("!3i4", 1) end))
print(pcall(function() return string.pack("!6i8", 1) end))
print(pcall(function() return string.pack("!0i2", 1) end))
print(pcall(function() return string.pack("!17i2", 1) end))
print(hex(string.pack("i1Xi4i2", 1, 2, 3)))
print(hex(string.pack("!bXi4i2", 1, 2, 3)))
print(hex(string.pack("Xx")), hex(string.pack("Xi")))
print(pcall(function() return string.pack("i4X") end))
print(pcall(function() return string.pack("X i4", 1, 1) end))
print(pcall(function() return string.pack("X<i4", 1) end))
print(pcall(function() return string.pack("Xc4", "ab") end))
print(pcall(function() return string.pack("Xz", "ab") end))
print(pcall(string.packsize, "i4X"))
print(pcall(function() return string.unpack("i4X") end))
print(hex(string.pack("bxc2", 1, "y")), hex(string.pack("x")))
print(string.packsize("b!4i8"))
print(pcall(function() return string.pack("!bX!4i4", 1, 2) end))
print("-- supp G: floats ==")
print(hex(string.pack("f", 1.0)), hex(string.pack("f", 0.1)), hex(string.pack("f", -0.0)))
print(hex(string.pack("f", (1/0))), hex(string.pack("f", (-1/0))), hex(string.pack("f", 0/0)))
print(hex(string.pack("n", (1/0))), hex(string.pack("n", (-1/0))), hex(string.pack("n", 0/0)), hex(string.pack("n", -0.0)))
print(hex(string.pack("n", 0.1)), hex(string.pack("d", 2.5)))
print(string.format("%.17g", string.unpack("f", string.pack("f", 0.1))))
do local v = string.unpack("f", string.pack("f", 0/0)) print(tostring(v ~= v)) end
do local v = string.unpack("n", string.pack("n", 0/0)) print(tostring(v ~= v)) end
print(hex(string.pack("n", 9007199254740993)))
print(string.format("%.0f", string.unpack("n", string.pack("n", 9007199254740993))))
print(hex(string.pack(">f", 2.5)), string.format("%.17g", string.unpack("f", string.pack(">f", 2.5))))
print("-- supp H: packsize errors ==")
print(pcall(string.packsize, "s"))
print(pcall(string.packsize, "c99999999"))
print(pcall(string.packsize, "c999999999"))
print(pcall(string.packsize, "c999999999c999999999c999999999"))
print(pcall(string.packsize, "i17"))
print(pcall(string.packsize, "i0"))
print(pcall(string.packsize, "s0"))
print(pcall(string.packsize, "c"))
print(pcall(string.packsize, "c99999999999"))
print(pcall(string.packsize, "i2147483638"))
print(pcall(string.packsize, "i9999999999"))
print("-- supp I: unpack positions ==")
print(string.unpack("i1i1", "\1\2"))
print(select("#", string.unpack("i1i1", "\1\2")))
print(string.unpack("i2", "\1\0\2\0", -3))
print(string.unpack("i2", "\1\0", 0))
print(string.unpack("i1", "ab", 2))
print(pcall(function() return string.unpack("i1", "ab", 4) end))
print(pcall(function() return string.unpack("i1", "ab", -4) end))
print(string.unpack("i1", "\9", 1.0))
print(pcall(function() return string.unpack("i1", "\9", 1.5) end))
print(string.unpack("", "ab", 3))
print(string.unpack("i1", "ab", "1"))
print("-- supp J: unpack data ==")
print(pcall(function() return string.unpack("i4", "\1\2") end))
print(pcall(function() return string.unpack("!b!4i8", "\1") end))
print(pcall(function() return string.unpack("s2", "\5\0ab") end))
print(string.unpack("z", "ab\0cd\0"))
print(string.unpack("z", "ab\0"))
print(pcall(function() return string.unpack("z", "ab") end))
print(string.unpack("z", "\0xy"))
print(hex(string.unpack("c3", "abcdef")))
print(hex(string.unpack("c3", "a\0bXX")))
print(string.unpack(">s2", "\0\3abc"))
print(string.unpack("<s2", "\3\0abc"))
print(string.unpack("s2", "\3\0abcXYZ"))
print(pcall(function() return string.unpack("i16", string.pack("i8", 1) .. "\0\0\0\0\0\0\0\1") end))
print(string.unpack("i16", string.pack("<i16", -1)))
print(pcall(function() return string.unpack("i9", "\1" .. string.rep("\0", 7) .. "\255") end))
print(pcall(function() return string.unpack("I9", "\1" .. string.rep("\0", 7) .. "\255") end))
print(pcall(function() return string.unpack("i16", string.pack("<i16", -1):sub(1, 8) .. "\1\0\0\0\0\0\0\0") end))
print(string.unpack("i1Xi1", "\1\0\2"))
print(string.unpack("i1Xi1i1", "\1\0\2\3"))
print(string.unpack("i1 i1", "\1\2"))
print(string.unpack("i1\0i1", "\1\2"))
print("-- supp K: alignment roundtrips ==")
print(hex(string.pack("!b!4i8", 1, 2)))
print(string.unpack("!b!4i8", string.pack("!b!4i8", 1, 2)))
print(pcall(function() return string.unpack("!b!4i8", string.pack("!b!4i8", 1, 2), 2) end))
print(hex(string.pack("!b!8i8", 5, 6)))
print(string.unpack("!b!8i8", string.pack("!b!8i8", 5, 6)))
print("-- supp L: misc roundtrips ==")
print(string.unpack("b", string.pack("b", -100)))
print(string.unpack("B", string.pack("B", 200)))
print(string.unpack("<h", string.pack("<h", -30000)))
print(string.unpack(">H", string.pack(">H", 60000)))
print(string.unpack("i", string.pack("i", -123456)))
print(string.unpack(">i4", string.pack(">i4", -2147483648)))
print(string.unpack("<i8", string.pack("<i8", -9223372036854775807 - 1)))
print(string.unpack("<T", string.pack("<T", 12345)))
print(string.unpack("<l", string.pack("<l", -99)))
print(string.format("%.9g", string.unpack("f", string.pack("f", 0.5))))
print(string.format("%.17g", string.unpack("n", string.pack("n", 0.1))))
print(string.format("%.17g", string.unpack("d", string.pack("d", 1/3))))
print(string.unpack("c3", string.pack("c3", "lua")))
print(string.unpack("s2", string.pack("s2", "hello")))
print(string.unpack("z", string.pack("z", "term")))
do
  local d = string.pack("<i1i2i4", 1, 2, 3)
  local a, b, c, p = string.unpack("<i1i2i4", d)
  print(a, b, c, p)
end
do
  local d = string.pack(">s2z", 3, "abc")
  local n, s, p = string.unpack(">s2z", d)
  print(n, s, p)
end
print(string.unpack("z", string.pack("z", "a") .. "tail\0"))
print("-- supp M: stack limit ==")
print(pcall(function() return string.unpack(string.rep("i1", 1000005), string.rep("\1", 1000005)) end))
print("-- supp done ==")
`

func TestStringPackDifferential(t *testing.T) {
	// Provenance guard: this copy must be the canonical capture bytes.
	if sum := fmt.Sprintf("%x", md5.Sum([]byte(t03Script))); sum != t03ScriptMD5 {
		t.Fatalf("t03Script md5 = %s, want %s — this copy diverged from the "+
			"canonical t03.lua capture (and from tests/integration's s03PackSrc "+
			"twin); re-derive from the md5-verified source before continuing",
			sum, t03ScriptMD5)
	}
	lua := refLua(t)

	// Official side: run the same source as a script file, bare name in
	// the program's directory (vm_prog_diff_test.go pattern).
	dir := t.TempDir()
	script := filepath.Join(dir, "t03.lua")
	if err := os.WriteFile(script, []byte(t03Script), 0o644); err != nil {
		t.Fatalf("write official script: %v", err)
	}
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(lua, "t03.lua")
	cmd.Dir = dir
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	exitCode := 0
	switch e := runErr.(type) {
	case nil:
	case *exec.ExitError:
		exitCode = e.ExitCode()
	default:
		t.Fatalf("official run: %v\n%s", runErr, stderr.String())
	}

	// golua54 side: same source through the real compiler+VM+harness,
	// chunk named "t03.lua" so the decorations match.
	var out bytes.Buffer
	gotErr := harness.Run("t03.lua", t03Script, &out)
	if gotErr != nil && !harness.IsLuaError(gotErr) {
		t.Fatalf("harness/compile error: %v", gotErr)
	}

	if exitCode == 0 {
		if gotErr != nil {
			t.Fatalf("golua54 errored, official did not: %v", gotErr)
		}
		got, want := out.String(), normalizeEOL(stdout.String()) // CRT text-mode stdio
		if got != want {
			t.Errorf("stdout differs from the official output (%d vs %d bytes)",
				len(got), len(want))
			// First differing line, for diagnosis — never dump the full
			// 6.7 KB corpus into the failure.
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
	// Uncaught error (backstop branch — t03 pcall-wraps every probe):
	// compare the decorated first stderr line and the exit class, as
	// vm_prog_diff_test.go does.
	if gotErr == nil {
		t.Fatalf("official exited %d, golua54 did not error", exitCode)
	}
	wantMsg := firstLine(stderr.String())
	wantMsg = strings.TrimPrefix(wantMsg, lua+": ")
	if got := harness.LuaError(gotErr).Error(); got != wantMsg {
		t.Errorf("error = %q, want %q", got, wantMsg)
	}
}
