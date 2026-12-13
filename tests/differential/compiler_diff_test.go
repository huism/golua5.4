// Differential tests: internal/compiler main-chunk output vs the official
// Lua 5.4.9 `luac -l -l` listing (CMP-003 core · CMP-005 statements).
//
// Scope: the empty-chunk skeleton (the exact official byte sequence for a
// token-less chunk — VARARGPREP, promoted RETURN, _ENV upvalue — plus the
// disassembly header/summary formats) and the CMP-005 statement corpus:
// every single-line statement form byte-exact, multi-line statements as
// instruction shapes (line attribution is a documented refinement).
// Function statements are the CMP-006 boundary and stay out of the
// corpus; "if x then ; break" is KI-018 (see statementCorpus).
//
// Normalization mirrors tests/differential/disasm_diff_test.go: luac prints
// raw proto addresses ("(%d instruction%s at %p)" and "constants (%d) for
// %p:", luac.c:677/692), which are replaced with the deterministic proto
// identity <source:linedefined,lastlinedefined>. Comparison is then
// byte-exact. The official binary is located via refLuac ($GOLUA54_REF_LUAC
// or ~/code/lua-ref/lua-5.4.9-src/lua-5.4.9/src/luac); when absent the
// test SKIPs honestly — it never fabricates a comparison.
package differential

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"golua54/internal/bytecode"
	"golua54/internal/compiler"
	"golua54/internal/lexer"
	"golua54/internal/parser"
)

// compilerDiffAddrRe matches the header address " at 0x..." (luac.c:677).
var compilerDiffAddrRe = regexp.MustCompile(`at (0x[0-9a-f]+)`)

// normalizeOfficialListing strips the header "at <addr>" and replaces every
// occurrence of the proto address (header + constants/locals/upvalues
// headers) with the deterministic identity "<name>:0,0" for the main chunk.
func normalizeOfficialListing(out, name, addr string) string {
	out = strings.ReplaceAll(out, " at "+addr, "")
	return strings.ReplaceAll(out, addr, "<"+name+":0,0>")
}

// compileOurs compiles src through the golua54 pipeline and disassembles.
func compileOurs(t *testing.T, chunkName, src string) string {
	t.Helper()
	block, err := parser.Parse(lexer.NewString(src))
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	c := compiler.New("@" + chunkName)
	proto, err := c.CompileMain(block)
	if err != nil {
		t.Fatalf("CompileMain failed: %v", err)
	}
	return bytecode.DisassembleString(proto)
}

// TestCompilerMainChunkMatchesOfficial is the byte-exact gate for the
// CMP-003 surface.
func TestCompilerMainChunkMatchesOfficial(t *testing.T) {
	luacPath := refLuac(t)
	scripts := []struct{ name, src string }{
		{"empty.lua", ""},
		{"comments.lua", "-- just a comment\n-- another\n"},
		{"blank.lua", "\n\n  \n"},
	}
	for _, sc := range scripts {
		t.Run(sc.name, func(t *testing.T) {
			// Run inside the temp dir: the official luac dumps to
			// "luac.out" in the CWD even in listing mode (luac.c:35-38) —
			// keeping that artifact out of the package directory. The
			// script is passed by base name so the official source display
			// is the bare name, matching the "@<name>" chunk name.
			dir := t.TempDir()
			path := filepath.Join(dir, sc.name)
			if err := os.WriteFile(path, []byte(sc.src), 0o644); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(luacPath, "-l", "-l", sc.name)
			cmd.Dir = dir
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("official luac -l -l failed: %v", err)
			}
			official := string(out)
			addrs := compilerDiffAddrRe.FindAllStringSubmatch(official, -1)
			if len(addrs) != 1 {
				t.Fatalf("expected 1 proto header address, got %d:\n%s", len(addrs), official)
			}
			normalized := normalizeOfficialListing(official, sc.name, addrs[0][1])

			ours := compileOurs(t, sc.name, sc.src)
			if normalized != ours {
				t.Errorf("listing mismatch for %s:\n--- official ---\n%s\n--- ours ---\n%s",
					sc.name, normalized, ours)
			}
		})
	}
}

// officialListing runs the reference luac -l -l on src inside a temp dir
// (luac dumps to "luac.out" in the CWD even in listing mode — luac.c:35-38)
// and normalizes the proto addresses to the deterministic identity.
func officialListing(t *testing.T, luacPath, name, src string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(luacPath, "-l", "-l", name)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("official luac -l -l failed: %v", err)
	}
	listing := string(out)
	addrs := compilerDiffAddrRe.FindAllStringSubmatch(listing, -1)
	if len(addrs) != 1 {
		t.Fatalf("expected 1 proto header address, got %d:\n%s", len(addrs), listing)
	}
	return normalizeOfficialListing(listing, name, addrs[0][1])
}

// statementCorpus is the CMP-005 statement differential corpus: every
// statement form of the Lua 5.4 grammar on a single line (line
// attribution is then identical under both line models — the official
// 'last consumed token' line and golua54's AST-node line). Function
// statements are excluded (CMP-006 boundary); "if x then ; break" is
// excluded (KI-018: our parser drops the empty statement, so the
// special break path fires where the official takes the regular one —
// semantically identical, instruction shapes differ; covered by
// TestSemibreakSpecialPath in internal/compiler).
var statementCorpus = []struct{ name, src string }{
	{"assign1.lua", "x = 1"},
	{"assign2.lua", "a, b = 1, 2"},
	{"assign3.lua", "a, b = 1"},
	{"assign4.lua", "a, b, c = 1, 2, 3"},
	{"assign5.lua", "t[1] = 2"},
	{"assign6.lua", "t.x = 2"},
	{"conflict.lua", "local t = {}; local p = 1; t[p], p = 10, 20"},
	{"local1.lua", "local x = 1"},
	{"local2.lua", "local x, y = 1, 2"},
	{"local3.lua", "local x"},
	{"local4.lua", "local x <const> = 1"},
	{"local5.lua", "local x <const>"},
	{"local6.lua", "local a, b = 1"},
	{"if1.lua", "if x then y = 1 end"},
	{"if2.lua", "if x then y = 1 else y = 2 end"},
	{"if3.lua", "if x then y = 1 elseif z then y = 2 else y = 3 end"},
	{"ifbreak.lua", "while true do if x then break end end"},
	{"ifbreak2.lua", "while true do if x then break print(1) end end"},
	{"while1.lua", "while x do y = 1 end"},
	{"repeat1.lua", "repeat x = 1 until y"},
	{"fornum1.lua", "for i = 1, 10 do x = i end"},
	{"fornum2.lua", "for i = 1, 10, 2 do x = i end"},
	{"forin1.lua", "for k, v in pairs(t) do x = k end"},
	{"forin2.lua", "for k in pairs(t) do x = k end"},
	{"do1.lua", "do local x = 1 end"},
	{"ret1.lua", "return"},
	{"ret2.lua", "return 1"},
	{"ret3.lua", "return 1, 2"},
	{"ret4.lua", "return f()"},
	{"ret5.lua", "return f(1, 2)"},
	{"expr1.lua", "f()"},
	{"expr2.lua", "f(1)"},
	{"method1.lua", "obj:m()"},
	{"break1.lua", "while true do x = 1 break x = 2 end"},
	{"nested.lua", "while x do for i = 1, 2 do if y then break end end end"},
}

// TestCompilerStatementsMatchOfficial is the CMP-005 byte-exact gate:
// every single-line statement form compiles to the official listing
// (after address normalization). This covers the assignment rotation,
// check_conflict's safe copy, the CTC fold (local4 vanishes into the
// constant), the for-state registers and hidden locals, the special
// "if x then break" path, tail-call promotion and the needclose/vararg
// finish-pass fixes.
func TestCompilerStatementsMatchOfficial(t *testing.T) {
	luacPath := refLuac(t) // SKIP honestly without the reference
	for _, sc := range statementCorpus {
		t.Run(sc.name, func(t *testing.T) {
			normalized := officialListing(t, luacPath, sc.name, sc.src)
			ours := compileOurs(t, sc.name, sc.src)
			if normalized != ours {
				t.Errorf("listing mismatch for %s:\n--- official ---\n%s\n--- ours ---\n%s",
					sc.name, normalized, ours)
			}
		})
	}
}

// multiLineCorpus exercises multi-line statement heads/bodies. Line
// attribution differs from the official by design (documented
// refinement: the official stamps the lexer's last-consumed-token line,
// golua54 the AST node's line — e.g. a while's back jump lands on the
// 'end' line officially, on the statement's last body line here), so
// the comparison strips the [line] tags and checks the instruction
// shapes, operands and pc layout only.
var multiLineCorpus = []struct{ name, src string }{
	{"mlif.lua", "if x then\n\ty = 1\nelse\n\ty = 2\nend\n"},
	{"mlwhile.lua", "while x do\n\ty = 1\nend\n"},
	{"mlfor.lua", "for i = 1, 10 do\n\ty = i\nend\n"},
	{"mlrepeat.lua", "repeat\n\ty = 1\nuntil x\n"},
	{"mlassign.lua", "a, b,\n\tc = 1, 2,\n\t3\n"},
	{"mllocal.lua", "local a =\n\t1\n"},
}

// lineTagRe strips the "[line]" attribution tag from listing lines.
var lineTagRe = regexp.MustCompile(`\t\[\d+\]\t`)

// TestCompilerMultiLineStatementShapes is the CMP-005 shape gate for
// multi-line statements (line tags stripped — see multiLineCorpus).
func TestCompilerMultiLineStatementShapes(t *testing.T) {
	luacPath := refLuac(t) // SKIP honestly without the reference
	for _, sc := range multiLineCorpus {
		t.Run(sc.name, func(t *testing.T) {
			normalized := officialListing(t, luacPath, sc.name, sc.src)
			ours := compileOurs(t, sc.name, sc.src)
			officialShape := lineTagRe.ReplaceAllString(normalized, "\t")
			ourShape := lineTagRe.ReplaceAllString(ours, "\t")
			if officialShape != ourShape {
				t.Errorf("shape mismatch for %s:\n--- official ---\n%s\n--- ours ---\n%s",
					sc.name, officialShape, ourShape)
			}
		})
	}
}
