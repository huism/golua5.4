package differential

// BC-006 bidirectional bytecode interop.
//
// The chain under test: golua54 compiles a chunk (loader text path) and
// serializes it with the BC-002/BC-005 dump serializer (string.dump's
// mirror of luaU_dump); the official Lua 5.4.9 reference then loads and
// executes those bytes, and disassembles them with luac -l -l. The
// reverse leg feeds official `luac -o` / `luac -s -o` output back through
// golua54's BC-003/BC-004 undump+loader path and executes it in the
// harness env.
//
// Chunk-name discipline: every golua54 load passes the official convention
// chunkname "@<name>" (harness.Run's convention — the source field
// serializes verbatim, so the dump carries "@<progN.lua>" and the
// official's error decoration strips the '@' exactly as it does for a
// source run). The official side always runs with cwd = the temp dir and
// the BARE file name as the argument, so luaL_loadfile's source is
// "@<progN.lua>" on both legs — stdout, stderr and the disassembly
// listing then compare byte for byte (the listing's proto addresses are
// normalized through listingAddrRe, the documented %p deviation of
// CMP-002 — "at 0x..." in the headers, "for 0x..." in the debug-section
// lines).
//
// Stripped form (luac -s / string.dump(f, true)): the dump bytes are
// byte-identical to the official's (pinned below), and execution stdout
// stays identical for programs whose observable output carries no error
// text. Two inherent strip-semantics divergences are NOT gaps of this
// implementation — stripping collapses the source to NULL and the line
// info away, so the official's own decoration for a stripped run ("?:-1: "
// — luaG_addinfo's NULL arm + luaG_getfuncline's -1) differs from a
// source run's "name:line: "; pcall programs that PRINT the caught error
// text therefore diverge on stdout under strip on both sides equally.
// The golua54-side NULL-rendering deviations that strip exposed are
// pinned in TestInteropStrippedChunkDeviations (KI-043): the SOURCE arm
// (the ""-vs-NULL conflation in the redump bytes and the empty-source
// decoration) is FIXED — Proto carries an explicit sourceNil mirroring
// the official p->source == NULL (lundump.c:259-261/330); the
// upvalue-name arm stays registered (Upvaldesc.Name's Go strings still
// conflate NULL and "").
//
// Golden discipline (CLAUDE.md §6): nothing here is a pinned golden —
// every expectation is captured live from the official reference build
// at test time (refLua/refLuac; SKIP honestly when absent). The probes
// that shaped this file ran first (/tmp/bc006): luac -l -l on source and
// on binary agree modulo addresses; a runtime error's stderr is identical
// between source and binary runs when the source field matches; the dump's
// source field carries the '@' prefix verbatim; a stripped chunk's runtime
// error decorates "?:-1: " on the official.

import (
	"bytes"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	strlib "github.com/huism/golua54/internal/stdlib/string"
	"github.com/huism/golua54/tests/harness"

	"github.com/huism/golua54/internal/loader"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// interopProgram is one corpus chunk: name (the file base, also the
// chunkname stem) and source text. The corpus covers the dump surface:
// arithmetic and numeric for/loop shapes, locals and shadowing, closures
// with upvalues, varargs, tables, string library calls, multiple
// returns, pcall with a nested-function runtime error (nested proto
// source inheritance — lparser.c:749 mirrored by the undumper), and two
// error programs (runtime error, argument error) whose stderr shapes
// carry the chunk source.
type interopProgram struct {
	name string
	src  string
	// errProgram marks a top-level runtime error (exit != 0, decorated
	// stderr); pcallProg marks a program that PRINTS caught error text
	// (its stdout carries the decoration — the two flags gate the
	// stripped-form execution arms, whose stderr/stdout error text is
	// inherently strip-divergent on both sides).
	errProgram bool
	pcallProg  bool
}

var interopCorpus = []interopProgram{
	{"arith.lua", "local a = 1 + 2\nlocal b = a * 3\nprint(b, a - 1, a / 2, -a, a // 2, a % 2)\n", false, false},
	{"locals.lua", "local x, y = 1, 2\nlocal x = x + y\nprint(x, y)\ndo local x = 99 print(x) end\nprint(x)\nlocal _, z = 5, 6\nprint(_, z)\n", false, false},
	{"closure.lua", "local function counter()\n  local n = 0\n  return function()\n    n = n + 1\n    return n\n  end\nend\nlocal c = counter()\nprint(c(), c(), c())\n", false, false},
	{"varargs.lua", "local function f(...)\n  local t = table.pack(...)\n  print(select('#', ...), t.n, t[1], t[2])\n  return ...\nend\nprint(f(10, 20, 30))\nprint(select(2, f(1, 2)))\n", false, false},
	{"tableprog.lua", "local t = {10, 20, 30}\nt.b = 2\nt.c = 3\nfor i, v in ipairs(t) do print(i, v) end\nprint(#t, t.b, t.c)\nt[4] = 40\nprint(table.concat(t, ','))\n", false, false},
	{"stringprog.lua", "local s = 'Hello, World'\nprint(string.upper(s), string.len(s))\nprint(s:gsub('o', '0'))\nprint(string.format('%5.2f|%s|%%', 3.14159, s))\nprint(string.reverse('abc'), string.rep('ab', 3))\n", false, false},
	{"loop.lua", "local sum = 0\nfor i = 1, 10 do\n  if i % 2 == 0 then sum = sum + i end\nend\nprint(sum)\nlocal i = 0\nrepeat i = i + 1 until i >= 5\nprint(i)\nwhile true do break end\nprint('done')\n", false, false},
	{"multi.lua", "local function three()\n  return 1, 2, 3\nend\nlocal a, b, c = three()\nprint(a, b, c)\nprint(select('#', three()))\nprint(('x'):rep(3))\n", false, false},
	{"pcallprog.lua", "local ok, err = pcall(function() local t = nil return t.x end)\nprint(ok)\nprint(err)\nprint(pcall(error, 'plain'))\n", false, true},
	{"errnil.lua", "print('before')\nlocal t = nil\nprint(t.x)\n", true, false},
	{"errarg.lua", "print('start')\nstring.sub(1, 2)\n", true, false},
}

// runRefArgs executes the reference binary inside dir with the bare
// argument list (the cwd + bare-name discipline keeps the official
// chunkname "@<name>" — error decoration and listing headers compare).
// A nonzero exit is data (the error programs), not a harness failure:
// only a start failure is fatal.
func runRefArgs(t *testing.T, bin, dir string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			t.Fatalf("run %s %v: %v", bin, args, err)
		}
		code = ee.ExitCode()
	}
	return out.String(), errb.String(), code
}

// goluaDump compiles src through the real loader (text path) and
// serializes the main chunk with the BC-005 string.dump mirror — the
// global string.dump path is pinned end-to-end by s08; here the native
// is driven directly over a bare state (the dump bytes never depend on
// the env binding: upvalue DESCRIPTORS serialize, not values).
func goluaDump(t *testing.T, src, chunkname string, strip bool) []byte {
	t.Helper()
	L := runtime.NewState()
	fn, errObj, gerr := loader.Load(L, src, chunkname, loader.ModeNil, L.Globals().Wrap())
	if gerr != nil {
		t.Fatalf("Load %s: %v", chunkname, gerr)
	}
	if !errObj.IsNil() {
		t.Fatalf("Load %s: %v", chunkname, errObj)
	}
	if fn.IsNil() {
		t.Fatalf("Load %s: nil function", chunkname)
	}
	base := L.Top()
	if err := L.Push(fn); err != nil {
		t.Fatal(err)
	}
	if strip {
		if err := L.Push(value.Bool(true)); err != nil {
			t.Fatal(err)
		}
	}
	if _, derr := strlib.DumpNative(L); derr != nil {
		t.Fatalf("DumpNative %s: %v", chunkname, derr)
	}
	got := L.Get(L.Top() - 1)
	if err := L.SetTop(base); err != nil {
		t.Fatal(err)
	}
	if !got.IsString() {
		t.Fatalf("dump result kind = %v, want string", got.Kind())
	}
	return []byte(got.Str())
}

// runGoluaChunk loads bin through the real loader and executes it in a
// fresh harness env — the direction-B execution surface. It returns the
// captured stdout plus the outcome of the call: failed with the Lua
// error value, or clean. A load failure or a non-Lua call error is a
// harness failure (fatal).
func runGoluaChunk(t *testing.T, bin []byte, chunkname string) (stdout string, failed bool, errValue string) {
	t.Helper()
	L := runtime.NewState()
	var out bytes.Buffer
	env, err := harness.NewEnv(&out, L)
	if err != nil {
		t.Fatal(err)
	}
	fn, errObj, gerr := loader.Load(L, string(bin), chunkname, loader.ModeNil, env.Wrap())
	if gerr != nil {
		t.Fatalf("Load %s: %v", chunkname, gerr)
	}
	if !errObj.IsNil() {
		t.Fatalf("Load %s: %v", chunkname, errObj)
	}
	if fn.IsNil() {
		t.Fatalf("Load %s: nil function", chunkname)
	}
	funcIdx := L.Top()
	if err := L.Push(fn); err != nil {
		t.Fatal(err)
	}
	callErr := L.Pcall(func() error { return L.Call(funcIdx, 0) })
	if callErr != nil {
		luaErr := harness.LuaError(callErr)
		if luaErr == nil {
			t.Fatalf("call %s: non-Lua error: %v", chunkname, callErr)
		}
		return out.String(), true, luaErr.Value.Str()
	}
	return out.String(), false, ""
}

// listingAddrRe strips the proto addresses from official listings — the
// documented %p deviation family (CMP-002): "at 0x..." in the proto
// headers, "for 0x..." in the debug-section lines, and "; 0x..." in the
// CLOSURE operand comments (the nested proto pointer — probed: the only
// residual diff on the nested-function corpus programs after the first
// two forms normalize). The at-only pattern of disasmAddrRe
// (TestDisasmD1Parity) predates the other two forms; this corpus
// comparison normalizes all three. The address token is protoAddrAlt
// (hostadapt_test.go): glibc's "0x"+lowercase hex or the MSVC CRT's
// bare uppercase hex — the Windows listing carries the latter.
var (
	listingAddrRe = regexp.MustCompile(`(at|for) ` + protoAddrAlt)
	listingClsRe  = regexp.MustCompile(`(?m); ` + protoAddrAlt + `$`)
)

func normalizeListing(s string) string {
	// The official listing rides the host's text-mode stdio (CRLF on
	// Windows): fold first so the end-anchored CLOSURE pattern matches.
	s = normalizeEOL(s)
	s = listingAddrRe.ReplaceAllString(s, "$1 <addr>")
	return listingClsRe.ReplaceAllString(s, "; <addr>")
}

// TestInteropDumpToOfficial is the forward leg: golua54's dumped bytes
// run under the official interpreter with byte-identical stdout, exit
// code and stderr (the error programs prove the source-field-driven
// decoration), and disassemble under luac -l -l to the same listing as
// the official compile of the same source. The stripped-form arm runs
// the clean programs' stdout identity — the stderr and the pcall
// program's stdout are inherently strip-divergent on BOTH sides
// (source+lineinfo collapse to NULL/absent: "?:-1: " decoration), so
// they carry no comparison there.
func TestInteropDumpToOfficial(t *testing.T) {
	lua := refLua(t)
	luac := refLuac(t)
	dir := t.TempDir()
	for _, p := range interopCorpus {
		t.Run(p.name, func(t *testing.T) {
			srcPath := p.name
			if err := os.WriteFile(filepath.Join(dir, p.name), []byte(p.src), 0o644); err != nil {
				t.Fatal(err)
			}
			binName := strings.TrimSuffix(p.name, ".lua") + ".bin"
			dump := goluaDump(t, p.src, "@"+p.name, false)
			if err := os.WriteFile(filepath.Join(dir, binName), dump, 0o644); err != nil {
				t.Fatal(err)
			}

			// Execution identity: official source run vs official run of
			// the golua54 dump — stdout, exit code and stderr byte equal.
			outSrc, errSrc, codeSrc := runRefArgs(t, lua, dir, srcPath)
			outBin, errBin, codeBin := runRefArgs(t, lua, dir, binName)
			if outBin != outSrc {
				t.Errorf("stdout of %s:\n got %q\nwant %q", binName, outBin, outSrc)
			}
			if codeBin != codeSrc {
				t.Errorf("exit code of %s = %d, want %d", binName, codeBin, codeSrc)
			}
			if errBin != errSrc {
				t.Errorf("stderr of %s:\n got %q\nwant %q", binName, errBin, errSrc)
			}

			// Disasm cross-check: luac -l -l over the dump vs over the
			// source (addresses normalized — CMP-002's %p deviation).
			listSrc, _, codeLs := runRefArgs(t, luac, dir, "-l", "-l", srcPath)
			listBin, _, codeLb := runRefArgs(t, luac, dir, "-l", "-l", binName)
			if codeLs != 0 || codeLb != 0 {
				t.Fatalf("luac -l exit: src=%d bin=%d", codeLs, codeLb)
			}
			if n1, n2 := normalizeListing(listSrc), normalizeListing(listBin); n1 != n2 {
				t.Errorf("disasm listing of %s differs from %s:\n%s\n---\n%s", binName, srcPath, n2, n1)
			}

			// Stripped form: the dump bytes execute with identical stdout
			// (error text excluded — inherent strip divergence, see the
			// test doc).
			if !p.errProgram && !p.pcallProg {
				sbinName := strings.TrimSuffix(p.name, ".lua") + ".sbin"
				sdump := goluaDump(t, p.src, "@"+p.name, true)
				if err := os.WriteFile(filepath.Join(dir, sbinName), sdump, 0o644); err != nil {
					t.Fatal(err)
				}
				outS, _, codeS := runRefArgs(t, lua, dir, sbinName)
				if outS != outSrc {
					t.Errorf("stdout of %s:\n got %q\nwant %q", sbinName, outS, outSrc)
				}
				if codeS != 0 {
					t.Errorf("exit code of %s = %d, want 0", sbinName, codeS)
				}
			}
		})
	}
}

// TestInteropDumpByteIdentity pins the stronger acceptance target from
// the Phase 9 register (TASKS «Phase 9»: "dump 字节级相同为可达目标"):
// golua54's dump of each corpus chunk equals the official `luac -o`
// output of the same source with the same chunkname — and the stripped
// form equals `luac -s -o`. Instruction-level identity was already
// proven for the D1 probe (CMP-002); this extends the byte comparison
// across the corpus in both debug forms. Any divergence here is a
// registered deviation (docs/KNOWN_ISSUES.md), never a weakened assert.
func TestInteropDumpByteIdentity(t *testing.T) {
	luac := refLuac(t)
	dir := t.TempDir()
	for _, p := range interopCorpus {
		for _, strip := range []bool{false, true} {
			form := "full"
			args := []string{"-o"}
			if strip {
				form = "stripped"
				args = []string{"-s", "-o"}
			}
			t.Run(form+"-"+p.name, func(t *testing.T) {
				if err := os.WriteFile(filepath.Join(dir, p.name), []byte(p.src), 0o644); err != nil {
					t.Fatal(err)
				}
				refName := strings.TrimSuffix(p.name, ".lua") + ".ref"
				a := append(append([]string{}, args...), refName, p.name)
				if _, _, code := runRefArgs(t, luac, dir, a...); code != 0 {
					t.Fatalf("luac %s %s exit %d", strings.Join(args, " "), p.name, code)
				}
				ref, err := os.ReadFile(filepath.Join(dir, refName))
				if err != nil {
					t.Fatal(err)
				}
				got := goluaDump(t, p.src, "@"+p.name, strip)
				if !bytes.Equal(got, ref) {
					t.Errorf("%s dump of %s differs from official luac:\n golua54 %d bytes, official %d bytes\n first diff at %d",
						form, p.name, len(got), len(ref), firstDiff(got, ref))
				}
			})
		}
	}
}

// TestInteropOfficialToGolua54 is the reverse leg: official `luac -o`
// (and `luac -s -o`) bytes load through golua54's undump path and
// execute in the harness env. The baseline is the official interpreter
// running the SAME bytes (same-input, two-implementations — the source
// run's equivalence is pinned separately by the forward leg): stdout
// byte-identical, and error programs yield the same Lua error value as
// the official's first stderr line (minus the interpreter-path prefix —
// golua54 has no CLI msghandler until Phase 10, so the traceback section
// is out of scope here). The stripped arm is the regression surface for
// the BC-006 decoration fix: a stripped chunk's error decorates
// "?:-1: " on both sides (luaG_runerror has no line gate; the source
// field collapses to NULL → luaG_addinfo's "?" arm), and a pcall
// program's printed error text matches likewise.
func TestInteropOfficialToGolua54(t *testing.T) {
	lua := refLua(t)
	luac := refLuac(t)
	dir := t.TempDir()
	for _, p := range interopCorpus {
		for _, strip := range []bool{false, true} {
			form := "full"
			args := []string{"-o"}
			if strip {
				form = "stripped"
				args = []string{"-s", "-o"}
			}
			t.Run(form+"-"+p.name, func(t *testing.T) {
				if err := os.WriteFile(filepath.Join(dir, p.name), []byte(p.src), 0o644); err != nil {
					t.Fatal(err)
				}
				binName := strings.TrimSuffix(p.name, ".lua") + ".out"
				a := append(append([]string{}, args...), binName, p.name)
				if _, _, code := runRefArgs(t, luac, dir, a...); code != 0 {
					t.Fatalf("luac %s %s exit %d", strings.Join(args, " "), p.name, code)
				}
				bin, err := os.ReadFile(filepath.Join(dir, binName))
				if err != nil {
					t.Fatal(err)
				}
				// The official baseline: the same bytes under the official
				// interpreter (the full form's source-field decoration
				// equals the source run's; the stripped form's "?:-1: "
				// is strip-inherent on both sides).
				outBin, errBin, codeBin := runRefArgs(t, lua, dir, binName)

				gotOut, failed, errVal := runGoluaChunk(t, bin, "@"+p.name)
				// The official CLI's stdout rides the CRT text-mode stream
				// (CRLF on Windows — hostadapt_test.go); fold before the
				// harness-side (LF) comparison.
				wantOut := normalizeEOL(outBin)
				if gotOut != wantOut {
					t.Errorf("stdout of %s:\n got %q\nwant %q", binName, gotOut, wantOut)
				}
				if codeBin == 0 {
					if failed {
						t.Errorf("call of %s failed: %q (official exit 0)", binName, errVal)
					}
					return
				}
				// Error program: both sides must fail, and the Lua error
				// value must equal the official's decorated first line.
				if !failed {
					t.Fatalf("call of %s succeeded, official exit %d stderr %q", binName, codeBin, errBin)
				}
				want := officialFirstErrLine(t, lua, errBin)
				if errVal != want {
					t.Errorf("error value of %s:\n got %q\nwant %q", binName, errVal, want)
				}
			})
		}
	}
}

// officialFirstErrLine strips the interpreter-path prefix ("<luapath>: "
// — argv[0] as invoked, the CLI's own name channel, not part of the Lua
// error value) from the official's first stderr line. The traceback
// section is dropped: golua54's harness returns the error value only
// (the CLI msghandler lands with Phase 10).
func officialFirstErrLine(t *testing.T, lua, stderr string) string {
	t.Helper()
	line := firstLine(stderr)
	prefix := lua + ": "
	if !strings.HasPrefix(line, prefix) {
		t.Fatalf("official stderr first line lacks the interpreter prefix:\n%s", stderr)
	}
	return strings.TrimPrefix(line, prefix)
}

// TestInteropDumpRedumpStable pins the serializer round trip in the
// SAME debug form: a dump loads back (BC-003/BC-004) and re-serializes
// to the SAME bytes — the child-source inheritance (undump fills a NULL
// child source with the parent's) re-collapses through the dump rule
// (`f->source == psource → NULL`, ldump.c:185-188 mirrored by
// dump.go:217), and the strip form's collapsed debug sections re-collapse
// identically. The CROSS-form redump (strip load → full re-dump) is a
// registered deviation, pinned in TestInteropStrippedChunkDeviations.
func TestInteropDumpRedumpStable(t *testing.T) {
	for _, p := range interopCorpus {
		for _, strip := range []bool{false, true} {
			form := "full"
			if strip {
				form = "stripped"
			}
			t.Run(form+"-"+p.name, func(t *testing.T) {
				d1 := goluaDump(t, p.src, "@"+p.name, strip)
				// Re-load the dumped bytes and re-serialize in the SAME
				// form (goluaDump takes source text; the re-load path
				// needs the bytes — inline the dump over a loaded fn).
				L := runtime.NewState()
				fn, errObj, gerr := loader.Load(L, string(d1), "@"+p.name, loader.ModeNil, L.Globals().Wrap())
				if gerr != nil {
					t.Fatalf("re-Load: %v", gerr)
				}
				if !errObj.IsNil() {
					t.Fatalf("re-Load: %v", errObj)
				}
				base := L.Top()
				if err := L.Push(fn); err != nil {
					t.Fatal(err)
				}
				if strip {
					if err := L.Push(value.Bool(true)); err != nil {
						t.Fatal(err)
					}
				}
				if _, derr := strlib.DumpNative(L); derr != nil {
					t.Fatalf("re-DumpNative: %v", derr)
				}
				d2 := []byte(L.Get(L.Top() - 1).Str())
				if err := L.SetTop(base); err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(d2, d1) {
					t.Errorf("redump of %s (%s) differs:\n first %d bytes agree, then %d vs %d bytes",
						p.name, form, commonPrefixLen(string(d1), string(d2)), len(d1), len(d2))
				}
			})
		}
	}
}

// TestInteropStrippedChunkDeviations pins the registered NULL-rendering
// deviations (KI-043) on the surfaces where golua54's undump conflates
// the official's NULL TString source/name with the empty Go string
// (undump.go's documented position — Go strings cannot carry NULL):
//
//  1. CROSS-form redump bytes: loading a stripped chunk and re-dumping
//     it WITHOUT strip. The official writes NULL source (f->source ==
//     psource, both NULL — ldump.c:185-188) and NULL upvalue names
//     (lundump.c:218 initializes, the strip form loads no names);
//     golua54 writes "" for both — dumpString("") = 0x81 vs
//     dumpString(NULL) = 0x80. Same length, exactly two byte-value
//     differences: the source field (offset 32 — the header end) and the
//     final upvalue-name byte.
//  2. Empty-source decoration: a chunk loaded with chunkname "" (a real
//     empty TString source, NOT NULL) decorates "[string \"\"]:1: " on
//     the official (luaO_chunkid's default arm — lobject.c) where
//     golua54's addInfo maps "" to its NULL-rendering "?" arm.
//
// Both pins are golua54's ACTUAL behavior captured against live official
// runs — the registration is the deviation itself (docs/KNOWN_ISSUES.md
// KI-043), never a weakened identity assert. The fix direction (a NULL
// source/name representation through undump/dump/decoration) is recorded
// in the KI entry.
func TestInteropStrippedChunkDeviations(t *testing.T) {
	lua := refLua(t)
	luac := refLuac(t)
	dir := t.TempDir()
	const (
		name = "stripdev.lua"
		src  = "print('x')\nlocal t = nil\nprint(t.y)\n"
	)
	if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	// The official stripped bytes, and golua54's strip-dump identity
	// against them (the stripped-form byte acceptance).
	outName := strings.TrimSuffix(name, ".lua") + ".out"
	if _, _, code := runRefArgs(t, luac, dir, "-s", "-o", outName, name); code != 0 {
		t.Fatalf("luac -s exit %d", code)
	}
	officialStrip, err := os.ReadFile(filepath.Join(dir, outName))
	if err != nil {
		t.Fatal(err)
	}
	if got := goluaDump(t, src, "@"+name, true); !bytes.Equal(got, officialStrip) {
		t.Errorf("golua54 stripped dump differs from luac -s (first diff %d)", firstDiff(got, officialStrip))
	}

	// 1. Cross-form redump: load the official stripped bytes, re-dump
	// full, compare against the official's own redump (loadfile +
	// string.dump through a probe script, hex-encoded).
	goluaFull := goluaRedumpOfBytes(t, officialStrip, "@"+name)
	probe := filepath.Join(dir, "redump.lua")
	probeSrc := "local f = loadfile('" + outName + "')\n" +
		"local s = string.dump(f)\n" +
		"local h = ''\n" +
		"for i = 1, #s do h = h .. string.format('%02x', string.byte(s, i)) end\n" +
		"print(h)\n"
	if err := os.WriteFile(probe, []byte(probeSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	outP, _, codeP := runRefArgs(t, lua, dir, "redump.lua")
	if codeP != 0 {
		t.Fatalf("redump probe exit %d", codeP)
	}
	officialFull, err := hex.DecodeString(firstLine(outP))
	if err != nil {
		t.Fatalf("official redump hex: %v", err)
	}
	if len(goluaFull) != len(officialFull) {
		t.Fatalf("KI-043 redump lengths differ: golua54 %d, official %d (want equal — the deviation is byte VALUES, not length)",
			len(goluaFull), len(officialFull))
	}
	var diffs []int
	for i := range goluaFull {
		if goluaFull[i] != officialFull[i] {
			diffs = append(diffs, i)
		}
	}
	// Exactly one difference remains: the final upvalue-name byte —
	// golua54 0x81 ("") where the official writes 0x80 (NULL). The
	// source field (header end = offset 32) now MATCHES the official
	// (0x80 on both sides): the SourceNil fix threads a stripped
	// chunk's NULL source through the redump, closing KI-043's source
	// arm; the upvalue-name arm stays registered (Go strings conflate
	// NULL and "" there — Upvaldesc.Name).
	if len(diffs) != 1 || diffs[0] != len(goluaFull)-1 {
		t.Fatalf("KI-043 redump deviation shape changed: diffs=%v (len %d) — re-derive the pin (upvalue-name offset len-1, 0x81 vs 0x80)",
			diffs, len(goluaFull))
	}
	if goluaFull[len(goluaFull)-1] != 0x81 || officialFull[len(goluaFull)-1] != 0x80 {
		t.Errorf("KI-043 redump bytes: golua54 [%02x @end], official [%02x @end], want 81/80",
			goluaFull[len(goluaFull)-1], officialFull[len(goluaFull)-1])
	}

	// 2. Empty-source decoration: the official renders a real empty
	// source through luaO_chunkid's default arm; golua54's addInfo maps
	// "" to the NULL-rendering "?" arm (the conflation).
	outO, errO, codeO := runRefArgs(t, lua, dir, "-e", `local f = load("error('boom')", "") f()`)
	_ = outO
	if codeO == 0 {
		t.Fatal("official empty-source error expected to fail")
	}
	wantOfficial := `[string ""]:1: boom`
	if got := officialFirstErrLine(t, lua, errO); got != wantOfficial {
		t.Fatalf("official empty-source decoration = %q, want %q (probe drift?)", got, wantOfficial)
	}
	L := runtime.NewState()
	var out bytes.Buffer
	env, err := harness.NewEnv(&out, L)
	if err != nil {
		t.Fatal(err)
	}
	fn, errObj, gerr := loader.Load(L, "error('boom')", "", loader.ModeNil, env.Wrap())
	if gerr != nil || !errObj.IsNil() {
		t.Fatalf("load empty-source chunk: %v %v", gerr, errObj)
	}
	funcIdx := L.Top()
	if err := L.Push(fn); err != nil {
		t.Fatal(err)
	}
	callErr := L.Pcall(func() error { return L.Call(funcIdx, 0) })
	if callErr == nil {
		t.Fatal("empty-source error() expected to fail")
	}
	luaErr := harness.LuaError(callErr)
	if luaErr == nil {
		t.Fatalf("non-Lua error: %v", callErr)
	}
	// golua54 now matches the official (the SourceNil fix): a genuine
	// empty-string source goes through chunkid's string arm; the bare
	// "?" arm of addInfo belongs to the NULL source (stripped chunks)
	// only (ldebug.c:827-828).
	if got := luaErr.Value.Str(); got != wantOfficial {
		t.Errorf("golua54 empty-source decoration = %q, want %q (the official value)", got, wantOfficial)
	}
}

// goluaRedumpOfBytes loads bin (binary chunk bytes) and re-serializes
// the loaded main chunk with the FULL dump form — the cross-form redump
// surface of the KI-043 pin.
func goluaRedumpOfBytes(t *testing.T, bin []byte, chunkname string) []byte {
	t.Helper()
	L := runtime.NewState()
	fn, errObj, gerr := loader.Load(L, string(bin), chunkname, loader.ModeNil, L.Globals().Wrap())
	if gerr != nil {
		t.Fatalf("Load %s: %v", chunkname, gerr)
	}
	if !errObj.IsNil() {
		t.Fatalf("Load %s: %v", chunkname, errObj)
	}
	base := L.Top()
	if err := L.Push(fn); err != nil {
		t.Fatal(err)
	}
	if _, derr := strlib.DumpNative(L); derr != nil {
		t.Fatalf("DumpNative %s: %v", chunkname, derr)
	}
	got := L.Get(L.Top() - 1)
	if err := L.SetTop(base); err != nil {
		t.Fatal(err)
	}
	if !got.IsString() {
		t.Fatalf("dump result kind = %v, want string", got.Kind())
	}
	return []byte(got.Str())
}

// firstDiff reports the first differing byte offset (or min length when
// one side is a prefix of the other; -1 when equal).
func firstDiff(a, b []byte) int {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		if a[i] != b[i] {
			return i
		}
	}
	if len(a) != len(b) {
		return n
	}
	return -1
}

func commonPrefixLen(a, b string) int {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		if a[i] != b[i] {
			return i
		}
	}
	return n
}
