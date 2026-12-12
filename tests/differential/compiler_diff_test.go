// Differential tests: internal/compiler main-chunk output vs the official
// Lua 5.4.9 `luac -l -l` listing (CMP-003).
//
// Scope: until CMP-004/CMP-005 land, CompileMain accepts only an empty
// statement list, so this gate covers the empty-chunk skeleton — the exact
// official byte sequence for a token-less chunk (VARARGPREP, promoted
// RETURN, _ENV upvalue) plus the disassembly header/summary formats.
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

// TestCompilerStatementBoundary documents the CMP-004/CMP-005 boundary:
// golua54 refuses statements with a clear error while the official
// compiles them — recorded, not faked.
func TestCompilerStatementBoundary(t *testing.T) {
	refLuac(t) // SKIP honestly without the reference
	block, err := parser.Parse(lexer.NewString("x = 1"))
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	c := compiler.New("@t.lua")
	_, err = c.CompileMain(block)
	ce, ok := err.(*compiler.Error)
	if !ok {
		t.Fatalf("error type %T; want *compiler.Error", err)
	}
	want := "statement code generation not implemented (CMP-004/CMP-005)"
	if ce.Msg != want {
		t.Errorf("Msg = %q; want %q", ce.Msg, want)
	}
	t.Logf("boundary: official compiles 'x = 1'; golua54 reports %v until CMP-004/CMP-005", ce)
}
