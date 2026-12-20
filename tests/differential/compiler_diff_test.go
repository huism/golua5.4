// Differential tests: internal/compiler main-chunk output vs the official
// Lua 5.4.9 `luac -l -l` listing (CMP-003 core · CMP-005 statements ·
// CMP-006 function bodies).
//
// Scope: the empty-chunk skeleton (the exact official byte sequence for a
// token-less chunk — VARARGPREP, promoted RETURN, _ENV upvalue — plus the
// disassembly header/summary formats), the CMP-005 statement corpus (every
// single-line statement form byte-exact, multi-line statements as
// instruction shapes — line attribution is a documented refinement) and
// the CMP-006 function corpus (single-line function forms byte-exact,
// including multi-proto listings: funcstat/localfunc/function expressions,
// methods, upvalue capture chains, vararg bodies, const-local inlining).
// "if x then ; break" is KI-018 (see statementCorpus).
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

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/compiler"
	"github.com/huism/golua54/internal/lexer"
	"github.com/huism/golua54/internal/parser"
)

// protoHeaderRe matches an official proto header line (luac.c:677-680):
// "\nmain <t.lua:0,0> (4 instructions at 0x55c23498fcc0)" or the
// "function <name:l1,l2>" form for nested protos. The identity capture
// includes the angle brackets — the section headers and CLOSURE comments
// print the bare %p, and the deterministic identity replaces it exactly
// in the <name:l1,l2> form (matching the header and our disassembler).
var protoHeaderRe = regexp.MustCompile(`\n(main|function) (<[^>]+:\d+,\d+>) \(\d+ instructions? at (` + protoAddrAlt + `)\)`)

// normalizeProtoListings makes an official multi-proto listing comparable
// with golua54's deterministic output: every proto header carries a raw
// address (" at %p") and the section headers (constants/locals/upvalues)
// print it as the proto identity. The header line itself carries the
// deterministic identity <source:l1,l2> — so each header's address is
// mapped to that identity, the " at <addr>" suffix stripped, and every
// remaining occurrence of the address (the section headers) replaced.
// Single-proto listings are the same machinery with one entry.
func normalizeProtoListings(out string) string {
	out = normalizeEOL(out) // host line endings fold first (hostadapt_test.go)
	for _, m := range protoHeaderRe.FindAllStringSubmatch(out, -1) {
		out = strings.ReplaceAll(out, " at "+m[3], "")
		out = strings.ReplaceAll(out, m[3], m[2])
	}
	return out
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
			normalized := normalizeProtoListings(string(out))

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
// and normalizes the proto addresses to the deterministic identities
// (multi-proto aware — normalizeProtoListings).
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
	return normalizeProtoListings(string(out))
}

// statementCorpus is the CMP-005 statement differential corpus: every
// statement form of the Lua 5.4 grammar on a single line (line
// attribution is then identical under both line models — the official
// 'last consumed token' line and golua54's AST-node line). Function
// statements live in funcCorpus (CMP-006); "if x then ; break" is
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
	// CMP-007 goto/label single-line forms. All KI-008-safe: no ';'/label
	// between the last label and its block terminator (the official greedy
	// skip of those no-ops is omitted — KI-008). goto1/2 forward jumps,
	// goto3/4 backward loops (goto4 leaves a local's scope -> CLOSE before
	// the back jump), goto5 last label over a local (block_follow sees
	// 'end'), goto6 label at a while-body end, goto7 label at a for-body
	// end, goto8 label before 'until' (block_follow(Until,0) = 0).
	{"goto1.lua", "goto L; ::L::"},
	{"goto2.lua", "goto L; print(1); ::L::"},
	{"goto3.lua", "local i = 0; ::t::; i = i + 1; if i < 4 then goto t end"},
	{"goto4.lua", "local n = 0; ::L::; local x = 1; n = n + 1; if n < 3 then goto L end"},
	{"goto5.lua", "do goto L; local x = 1; ::L:: end"},
	{"goto6.lua", "while true do if x then goto out end ::out:: end"},
	{"goto7.lua", "for i = 1, 3 do if i == 2 then goto skip end print(i) ::skip:: end"},
	{"goto8.lua", "repeat x = 1; ::L:: until y"},
	// CMP-008 <close> codegen single-line forms (checktoclose + reglevel,
	// lparser.c:1719-1767). close1/2: TBC at the variable's own register +
	// k=1 return (needclose, luaK_finish). close3/4/5: toclose = nactvar +
	// nvars bookkeeping — TBC 1 for a mid-list <close>; <const> folds only
	// as a LAST variable (close4: a <const> before b <close> keeps its
	// register; close5: trailing c <const> still folds and inlines). close6:
	// do-block exit CLOSE (leaveblock upval path). close7/8: goto over a
	// <close> declaration with the label as the block's last no-op
	// (block_follow TK_EOS/TK_END → createlabel nactvar reset, lparser.c:
	// 613-616) — the jump lands on the k=1 RETURN (close7) / the block
	// CLOSE (close8); KI-008-safe (no ';'/'::' no-ops after the label).
	// The generic-for tbc slot (R[base+3], marktobeclosed lparser.c:1615)
	// needs no new form: codegen is independent of the iterator expression's
	// value count (forin1/forin2 pin the shape); the 4th value's closing is
	// runtime (VM-008; probes r04/r05: closeable 4th value closes at scope
	// end, non-closeable errors at loop entry). For-control variables take
	// NO attribute in the official grammar (str_checkname): "for i <close> =
	// 1,3 do" is "'=' or 'in' expected near '<'", "for k, v <close> in ..."
	// is "'in' expected near '<'" (probes p01/p02; parser gates).
	{"close1.lua", "local x <close> = 1"},
	{"close2.lua", "local x <close>"},
	{"close3.lua", "local a, b <close> = 1, 2"},
	{"close4.lua", "local a <const>, b <close> = 1, 2"},
	{"close5.lua", "local a, b <close>, c <const> = 1, 2, 3; print(a, b, c)"},
	{"close6.lua", "do local x <close> = 1 end"},
	{"close7.lua", "goto L; local x <close> = 1; ::L::"},
	{"close8.lua", "do goto L; local x <close> = 1; print(x); ::L:: end"},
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
	// CMP-007 goto/label multi-line shapes: the probe programs g01-g17
	// (official 5.4.9, verified by execution + `luac -l -l` listings).
	// Error programs g04/g05/g06 (semantic: into-scope / nested
	// visibility / undefined label) live in testdata/scripts/parser_diff;
	// the KI-008 family (g07 duplicate-label line numbers, g15 consecutive
	// labels) is excluded. mlgoto7/8/9/11/12 carry function protos — the
	// multi-proto normalization keeps the identity headers comparable.
	{"mlgoto1.lua", "local i = 0\n::top::\ni = i + 1\nif i < 4 then goto top end\nprint(i)\n"},
	{"mlgoto2.lua", "goto skip\nprint(\"a\")\n::skip::\nprint(\"b\")\n"},
	{"mlgoto3.lua", "goto L\nprint(1)\ngoto L\nprint(2)\n::L::\nprint(\"done\")\n"},
	{"mlgoto4.lua", "do\nlocal x = 1\ngoto L\n::L::\nend\nprint(\"ok\")\n"},
	{"mlgoto5.lua", "for i=1,3 do\nif i == 2 then goto skip end\nprint(i)\n::skip::\nend\nprint(\"fin\")\n"},
	{"mlgoto6.lua", "for i=1,5 do\nif i == 3 then break end\nprint(i)\n::cont::\nend\nprint(\"fin\")\n"},
	{"mlgoto7.lua", "local function f()\ndo\nlocal x = 1\ngoto L\n::L::\nend\nreturn 0\nend\nprint(f())\n"},
	{"mlgoto8.lua", "local function m()\nlocal cap = 0\ndo\nlocal y = 1\nlocal function gety() return y end\ngoto L\nend\n::L::\nreturn cap\nend\nprint(m())\n"},
	{"mlgoto9.lua", "local function f(n)\nlocal s = 0\n::loop::\ns = s + n\nif s < 10 then goto loop end\nreturn s\nend\nprint(f(3))\n"},
	{"mlgoto10.lua", "local i = 0\n::top::\ni = i + 1\nif i < 3 then goto top end\nwhile true do\nif i == 3 then goto out end\ni = i + 1\nend\n::out::\nprint(i)\n"},
	{"mlgoto11.lua", "local function f()\nlocal n = 0\n::L::\nlocal x = 1\nn = n + 1\nif n < 3 then goto L end\nreturn n + x\nend\nprint(f())\n"},
	{"mlgoto12.lua", "local function g()\nlocal n = 0\n::L::\nlocal y = 1\nlocal function gy() return y end\nn = n + gy()\nif n < 6 then goto L end\nreturn n\nend\nprint(g())\n"},
	// CMP-008 <close> multi-line shapes (probes c02/c03/c04/c09/c14/c19,
	// 2026-12-14): block-exit CLOSE with following code, two <close> vars
	// in one block, k=1 returns inside functions, tail-call suppression
	// (retstat !insidetbc, lparser.c:1826), closure capture across CLOSE,
	// <close> inside a for body, nested blocks (one CLOSE at the outer
	// block), and the c16 goto-over-<close> form. mlclose3/4/5 carry
	// function protos — multi-proto normalization keeps them comparable.
	{"mlclose1.lua", "do\nlocal x <close> = 1\nend\nprint(\"after\")\n"},
	{"mlclose2.lua", "do\nlocal x <close> = 1\nlocal y <close> = 2\nend\n"},
	{"mlclose3.lua", "local function f()\nlocal x <close> = 1\nreturn x\nend\nprint(f())\n"},
	{"mlclose4.lua", "local function f(g)\nlocal x <close> = 1\nreturn g()\nend\nprint(f(print))\n"},
	{"mlclose5.lua", "do\nlocal x <close> = 1\nlocal y = function() return x end\nprint(y())\nend\n"},
	{"mlclose6.lua", "for i = 1, 3 do\nlocal x <close> = 1\nend\n"},
	{"mlclose7.lua", "do\nlocal x <close> = 1\ndo local y = 2 end\nend\n"},
	{"mlclose8.lua", "do\ngoto L\nlocal x <close> = 1\nprint(x)\n::L::\nend\nprint(\"ok\")\n"},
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

// funcCorpus is the CMP-006 function differential corpus: every single-line
// function form of the grammar, byte-exact against the official listing
// (multi-proto aware normalization). It covers funcstat (global/indexed/
// method targets), localfunc (including the recursion idiom and the
// startpc fixup), function expressions (anonymous, assigned to locals and
// globals), upvalue capture (direct locals, upvalue-of-upvalue chains,
// const-local inlining without capture), vararg bodies (return ...,
// tail-call over varargs, {...} construction), methods with explicit self
// and vararg methods, and the needclose/vararg finish-pass fixes on the
// main chunk. Excluded: '...' outside a vararg and 'return ...' in a
// non-vararg function — both are parser-level errors that never reach
// codegen (internal/parser gates).
var funcCorpus = []struct{ name, src string }{
	{"fn-localfunc-empty.lua", "local function f() end"},
	{"fn-funcstat-global.lua", "function f() end"},
	{"fn-funcstat-indexed.lua", "function t.a() end"},
	{"fn-method.lua", "function t:a() end"},
	{"fn-recursion.lua", "local function fact(n) if n == 0 then return 1 else return n * fact(n - 1) end end"},
	{"fn-params.lua", "local function add(a, b) return a + b end"},
	{"fn-vararg-return.lua", "local function va(...) return ... end"},
	{"fn-vararg-tailcall.lua", "local function va2(...) return select(2, ...) end"},
	{"fn-capture.lua", "local x = 1; local function f() return x end; print(f())"},
	{"fn-nested.lua", "local function outer() local y = 2 return function() return y end end"},
	{"fn-closure-counter.lua", "local function mk() local c = 0 return function() c = c + 1 return c end end; local f = mk(); print(f() .. f())"},
	{"fn-anon-local.lua", "local f = function(a) return a end; print(f(3))"},
	{"fn-anon-global.lua", "f = function() end"},
	{"fn-method-self.lua", "function t.m(self, x) return self .. x end"},
	{"fn-three-level.lua", "local function deep() local a = 1 local function mid() return function() return a end end return mid() end"},
	{"fn-vararg-table.lua", "local function v(...) return {...} end; print(v(1, 2))"},
	{"fn-two-results.lua", "local function f() return 1, 2 end; print(f())"},
	{"fn-const-inline.lua", "local a <const> = 1; local function f() return a end; print(f())"},
	{"fn-two-localfuncs.lua", "local function f() return 1 end; local function g() return 2 end; print(f(), g())"},
	{"fn-method-vararg.lua", "function t:n(...) return ... end"},
	{"fn-global-recursion.lua", "function fib(n) if n < 2 then return n end return fib(n - 1) + fib(n - 2) end"},
	{"fn-closure-state.lua", "local function ctr() local n = 0 return function() n = n + 1 return n end end; local c = ctr(); c(); c(); print(c())"},
	{"fn-self-reference.lua", "local function f() return f end"},
	// CMP-008 <close> inside function bodies, single-line byte-exact:
	// fn-close1 pins the k=1 RETURN pair in the function proto (both the
	// mid "return x" — promoted RETURN1 — and the final return; luaK_finish
	// lcode.c). fn-close2 pins the tail-call suppression: "return g()"
	// keeps CALL (no TAILCALL promotion inside a <close> scope, retstat's
	// !insidetbc guard, lparser.c:1826) with the call target moved to the
	// first return register.
	{"fn-close1.lua", "local function f() local x <close> = 1 return x end"},
	{"fn-close2.lua", "local function f(g) local x <close> = 1 return g() end"},
}

// TestCompilerFuncsMatchOfficial is the CMP-006 byte-exact gate: every
// single-line function form compiles to the official listing (after the
// multi-proto address normalization). The golden-level derivation of these
// shapes lives in internal/compiler/funcbody_test.go; this gate compares
// against the live reference binary.
func TestCompilerFuncsMatchOfficial(t *testing.T) {
	luacPath := refLuac(t) // SKIP honestly without the reference
	for _, sc := range funcCorpus {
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

// funcMultiLineCorpus exercises multi-line function heads/bodies. Same
// line-attribution refinement as multiLineCorpus: the official stamps the
// lexer's last-consumed-token line, golua54 the AST node's line — the
// comparison strips the [line] tags and checks instruction shapes,
// operands and pc layout only.
var funcMultiLineCorpus = []struct{ name, src string }{
	{"fnml-params.lua", "local function f(\n  a,\n  b\n)\n  return a + b\nend\nprint(f(1, 2))\n"},
	{"fnml-body.lua", "local function f()\n  if x then\n    return 1\n  end\n  return 2\nend\n"},
	{"fnml-nested.lua", "local function outer()\n  local y = 2\n  return function()\n    return y\n  end\nend\n"},
}

// TestCompilerFuncMultiLineShapes is the CMP-006 shape gate for
// multi-line functions (line tags stripped — see funcMultiLineCorpus).
func TestCompilerFuncMultiLineShapes(t *testing.T) {
	luacPath := refLuac(t) // SKIP honestly without the reference
	for _, sc := range funcMultiLineCorpus {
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
