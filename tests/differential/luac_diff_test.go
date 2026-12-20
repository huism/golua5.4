package differential

// CLI-002 differential battery: cmd/luac against the official Lua
// 5.4.9 luac (src/luac.c of the reference tree) over the option/
// listing/dump/error surface. Both binaries run with argv[0]="luac" so
// the progname rendering matches directly.
//
// Three comparison calibers (the fixtures and the runs are official
// captures — 2026-12-19 probe sweep in /tmp/cli002, golden discipline
// per CLAUDE.md §6):
//
//   - Listings compare through normListing — the CMP-002 %p caliber
//     (disasm_diff_test's two-address normalization generalized): every
//     official header address becomes its line's "<src:l1,l2>" identity
//     (the debug-section and CLOSURE references follow the same proto),
//     and the header's " at ADDR" suffix drops (the port's header
//     carries no address — ADR-0007). Everything else is byte-exact:
//     operand fields, mnemonics, line decorations, the combine
//     wrapper's "<(luac):0,0>" header, the child instack reset, the
//     stdin "<stdin:...>" form, the stripped binary's "<?>/[-]" shapes.
//   - Dump artifacts compare as bytes: the default luac.out, -o targets,
//     -s strips, -o - stdout, and the re-dump identity chain (a binary
//     chunk re-dumped by either side reproduces its input bytes — the
//     BC-006 serializer caliber at the CLI level).
//   - Error surfaces compare stderr/exit codes exactly (usage texts,
//     the luac.c:111-115 no-files quirk reading "luac.out" as input,
//     the errfile/cannot forms, the decorated syntax errors).
//
// The differential batteries skip honestly when the official reference
// is absent (refLuac); TestLuacSmoke pins the core paths without it —
// its expectations are official captures verified byte-identical
// against cmd/luac in the same session.

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	stdruntime "runtime"
	"strings"
	"sync"
	"testing"
)

// --- fixtures (the /tmp/cli002 probe set, embedded verbatim) -------------

const (
	luacSLua = "local x = 1 + 2\n" +
		"local function f(a, b)\n" +
		"  return a * b - 1\n" +
		"end\n" +
		"print(f(x, 3))\n"
	luacSynLua   = "print((\n" // the official reports "syn.lua:2: unexpected symbol near <eof>"
	luacALua     = "local a = 10\nprint(a)\n"
	luacBLua     = "local b = 20\nreturn b\n"
	luacEmptyLua = ""
	luacCloLua   = "local function counter()\n" +
		"  local n = 0\n" +
		"  return function() n = n + 1 return n end\n" +
		"end\n" +
		"local c = counter()\n" +
		"print(c())\n"
)

// luacVersionBanner is the port's -v identity line — the registered
// deviation of the official LUA_COPYRIGHT (cmd/lua carries the same
// caliber, KI-044).
const luacVersionBanner = "golua54 0.1.0  pure Go implementation of Lua 5.4.9"

// luacSig is the chunk preamble (ESC "Lua" + version 0x54 + format 0x00)
// every dump starts with — the BC-002 header caliber.
var luacSig = []byte{0x1b, 'L', 'u', 'a', 0x54, 0x00}

// luacBin builds cmd/luac (pure Go, CGO_ENABLED=0) once per test-binary
// run into the shared CLI dir and returns its path.
var (
	luacBuild   sync.Once
	luacBuildEr error
)

func luacBin(t *testing.T) string {
	t.Helper()
	luacBuild.Do(func() {
		repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
		if err != nil {
			luacBuildEr = err
			return
		}
		cmd := exec.Command("go", "build", "-o", filepath.Join(cliBinDir, cliExe("luac")), "./cmd/luac")
		cmd.Dir = repoRoot
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			luacBuildEr = fmt.Errorf("build cmd/luac: %v\n%s", err, out)
		}
	})
	if luacBuildEr != nil {
		t.Fatalf("cmd/luac build: %v", luacBuildEr)
	}
	return filepath.Join(cliBinDir, cliExe("luac"))
}

// luacFixtureDir writes the fixture set into a fresh temp dir and
// returns its path. The extras generate binary fixtures with the
// official luac (the dump bytes are identical on both sides — the
// artifact battery pins that — so the official generates to keep the
// fixture independent of the port under test): "binfix" (s.lua dump),
// "outsfix" (stripped dump), "out1" (s.lua dump under a neutral name).
func luacFixtureDir(t *testing.T, ref string, extras ...string) string {
	t.Helper()
	if len(extras) > 0 && ref == "" {
		t.Fatal("binary fixtures require the official reference")
	}
	dir := t.TempDir()
	writeCLIFixture(t, dir, "s.lua", luacSLua)
	writeCLIFixture(t, dir, "syn.lua", luacSynLua)
	writeCLIFixture(t, dir, "a.lua", luacALua)
	writeCLIFixture(t, dir, "b.lua", luacBLua)
	writeCLIFixture(t, dir, "empty.lua", luacEmptyLua)
	writeCLIFixture(t, dir, "clo.lua", luacCloLua)
	for _, e := range extras {
		var args []string
		switch e {
		case "binfix", "out1":
			args = []string{"-o", e, "s.lua"}
		case "outsfix":
			args = []string{"-s", "-o", e, "s.lua"}
		default:
			t.Fatalf("unknown fixture %q", e)
		}
		if out, errOut, rc := runLuac(t, ref, dir, "", args...); rc != 0 {
			t.Fatalf("generate fixture %s: rc %d\n%s%s", e, rc, out, errOut)
		}
	}
	return dir
}

// --- the runner + the listing normalizer ------------------------------------

// runLuac runs one interpreter binary in dir with argv[0]="luac" (both
// sides render the same progname) and stdin. A nonzero exit is data
// (the error cases), not a harness failure. The captured text folds the
// host's line endings (hostadapt_test.go — the Windows CRT's text-mode
// stdio renders CRLF; the normalization keeps the POSIX-caliber
// goldens and the two-sided comparisons host-independent).
func runLuac(t *testing.T, bin, dir, stdin string, args ...string) (string, string, int) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Args = append([]string{"luac"}, args...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(stdin)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	rc := 0
	if err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			t.Fatalf("run luac %v: %v", args, err)
		}
		rc = ee.ExitCode()
	}
	return normalizeEOL(outBuf.String()), normalizeEOL(errBuf.String()), rc
}

// luacListingHdrRe matches an official listing header line:
// "main <src:l1,l2> (N instructions at ADDR)" — ADDR in either %p
// caliber (glibc "0x…" lowercase; the MSVC CRT bare uppercase hex,
// protoAddrAlt in hostadapt_test.go).
var luacListingHdrRe = regexp.MustCompile(
	`^(main|function) <([^>]*):(\d+),(\d+)> \((\d+ instructions?) at (` + protoAddrAlt + `)\)$`)

// normListing maps the official %p renderings onto the disassembler's
// deterministic proto identity — the CMP-002 caliber (disasm_diff_test's
// normalization generalized): every header address becomes its own
// line's "<src:l1,l2>" identity (the debug-section "for ADDR" and the
// CLOSURE "; ADDR" references follow the same proto), and the header's
// " at ADDR" suffix drops — the port's header carries no address. An
// address token can never be a substring of another (fixed-width per
// host %p caliber — protoAddrAlt), so the replacement order is free.
// The host's line endings fold first (hostadapt_test.go).
func normListing(s string) string {
	s = normalizeEOL(s)
	type pair struct{ addr, ident string }
	pairs := []pair{}
	lines := strings.Split(s, "\n")
	for i, ln := range lines {
		m := luacListingHdrRe.FindStringSubmatch(ln)
		if m == nil {
			continue
		}
		ident := "<" + m[2] + ":" + m[3] + "," + m[4] + ">"
		pairs = append(pairs, pair{m[6], ident})
		lines[i] = m[1] + " " + ident + " (" + m[5] + ")"
	}
	out := strings.Join(lines, "\n")
	for _, p := range pairs {
		out = strings.ReplaceAll(out, p.addr, p.ident)
	}
	return out
}

// --- the listing battery ------------------------------------------------------

// TestLuacListingDifferential sweeps the listing surface: the plain -l
// (header+code) and -l -l (full) forms, single/multi/combined inputs,
// stdin, closures with captured upvalues, the empty chunk, the same
// file twice, the strip/parse-only interactions, and listings of
// binary chunks (source and stripped).
func TestLuacListingDifferential(t *testing.T) {
	ref := refLuac(t)
	bin := luacBin(t)

	cases := []struct {
		name   string
		args   []string
		stdin  string
		extras []string // binary fixtures to generate with the official luac
	}{
		{name: "short-single", args: []string{"-l", "s.lua"}},
		{name: "full-single", args: []string{"-l", "-l", "s.lua"}},
		{name: "short-combine", args: []string{"-l", "a.lua", "b.lua"}},
		// The combine forces each child's upvalue 0 instack to 0
		// (luac.c:156) — the full listing's child upvalue lines
		// carry "0 _ENV 0 0" where a single file shows "0 _ENV 1 0".
		{name: "full-combine-child-instack", args: []string{"-l", "-l", "a.lua", "b.lua"}},
		{name: "full-closures", args: []string{"-l", "-l", "clo.lua"}},
		{name: "full-empty", args: []string{"-l", "-l", "empty.lua"}},
		{name: "stdin-short", args: []string{"-l", "-"}, stdin: luacSLua},
		{name: "stdin-full", args: []string{"-l", "-l", "-"}, stdin: luacSLua},
		// The same file twice: two children share the identity
		// "<a.lua:0,0>" — the normalizer maps each address per its
		// own header line, so the collision is benign.
		{name: "same-file-twice", args: []string{"-l", "a.lua", "a.lua"}},
		// -p and -s do not touch the listing (the strip applies at
		// dump time only).
		{name: "parse-only-list", args: []string{"-p", "-l", "s.lua"}},
		{name: "strip-keeps-listing", args: []string{"-s", "-l", "s.lua"}},
		{name: "mixed-combine", args: []string{"-l", "s.lua", "a.lua"}},
		// Binary chunks: the fixture bytes are identical on both
		// sides, so both list the same proto — the source field
		// round-trips through the dump (BC-006 caliber).
		{name: "binary-listing", args: []string{"-l", "-l", "binfix"}, extras: []string{"binfix"}},
		// The stripped listing: source NULL renders "<?", the line
		// info drops to "[-]", the upvalue name to "-".
		{name: "stripped-binary-listing", args: []string{"-l", "-l", "outsfix"}, extras: []string{"outsfix"}},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dirO := luacFixtureDir(t, ref, c.extras...)
			dirM := luacFixtureDir(t, ref, c.extras...)
			oOut, oErr, oRC := runLuac(t, ref, dirO, c.stdin, c.args...)
			mOut, mErr, mRC := runLuac(t, bin, dirM, c.stdin, c.args...)
			if n := normListing(oOut); n != mOut {
				t.Errorf("listing mismatch\n--- official (normalized) ---\n%s\n--- golua54 ---\n%s", n, mOut)
			}
			if oErr != mErr {
				t.Errorf("stderr mismatch\nofficial: %q\ngolua54:  %q", oErr, mErr)
			}
			if oRC != mRC {
				t.Errorf("exit code: official %d, golua54 %d", oRC, mRC)
			}
		})
	}
}

// --- the dump-artifact battery ------------------------------------------------

// dirSnapshot maps the dir's regular files to their bytes.
func dirSnapshot(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	snap := map[string][]byte{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatalf("read %s: %v", e.Name(), err)
		}
		snap[e.Name()] = data
	}
	return snap
}

// TestLuacDumpArtifacts compares the produced bytes: the default
// luac.out, named -o targets, strips, stdout dumps, parse-only (no
// artifact), the combined dump, and the re-dump identity chain (a
// binary chunk re-dumped reproduces its input — each side on its own,
// then crosswise).
func TestLuacDumpArtifacts(t *testing.T) {
	ref := refLuac(t)
	bin := luacBin(t)

	cases := []struct {
		name  string
		args  []string
		stdin string
	}{
		{name: "default-output", args: []string{"s.lua"}},
		{name: "o-named", args: []string{"-o", "out1", "s.lua"}},
		{name: "stripped", args: []string{"-s", "-o", "outs", "s.lua"}},
		{name: "o-stdout", args: []string{"-o", "-", "s.lua"}},
		{name: "parse-only", args: []string{"-p", "s.lua"}},
		{name: "combine-dump", args: []string{"a.lua", "b.lua"}},
		{name: "dashdash-dump", args: []string{"--", "s.lua"}},
		{name: "stdin-dump", args: []string{"-o", "-", "-"}, stdin: luacSLua},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dirO := luacFixtureDir(t, "")
			dirM := luacFixtureDir(t, "")
			beforeO, beforeM := dirSnapshot(t, dirO), dirSnapshot(t, dirM)
			oOut, oErr, oRC := runLuac(t, ref, dirO, c.stdin, c.args...)
			mOut, mErr, mRC := runLuac(t, bin, dirM, c.stdin, c.args...)
			if oErr != mErr {
				t.Errorf("stderr mismatch\nofficial: %q\ngolua54:  %q", oErr, mErr)
			}
			if oRC != mRC {
				t.Errorf("exit code: official %d, golua54 %d", oRC, mRC)
			}
			if oOut != mOut {
				t.Errorf("stdout mismatch\nofficial: %d bytes\ngolua54:  %d bytes", len(oOut), len(mOut))
			}
			afterO, afterM := dirSnapshot(t, dirO), dirSnapshot(t, dirM)
			createdO := diffSnapshots(beforeO, afterO)
			createdM := diffSnapshots(beforeM, afterM)
			if len(createdO) != len(createdM) {
				t.Fatalf("created files: official %v, golua54 %v", keysOf(createdO), keysOf(createdM))
			}
			for name, data := range createdO {
				mine, ok := createdM[name]
				if !ok {
					t.Errorf("official created %s, golua54 did not", name)
					continue
				}
				if !bytes.Equal(data, mine) {
					t.Errorf("artifact %s differs: official %d bytes, golua54 %d bytes", name, len(data), len(mine))
				}
				// Every artifact carries the chunk preamble — the
				// strip applies inside the proto records, never to
				// the header (BC-002 caliber).
				if len(data) >= len(luacSig) && !bytes.HasPrefix(data, luacSig) {
					t.Errorf("artifact %s misses the chunk signature", name)
				}
			}
		})
	}

	// The re-dump identity chain: out1 (an official dump) re-dumped by
	// either side reproduces its input bytes; each side's own dump
	// re-dumps identically; and the sides agree crosswise (ours fed to
	// the official, the official's fed to ours).
	t.Run("redump-identity", func(t *testing.T) {
		dirO := luacFixtureDir(t, ref, "out1")
		dirM := luacFixtureDir(t, ref, "out1")
		origO := readFileOrDie(t, filepath.Join(dirO, "out1"))
		origM := readFileOrDie(t, filepath.Join(dirM, "out1"))
		if !bytes.Equal(origO, origM) {
			t.Fatal("fixture dumps differ between sides")
		}
		if _, _, rc := runLuac(t, ref, dirO, "", "-o", "b2", "out1"); rc != 0 {
			t.Fatalf("official re-dump rc %d", rc)
		}
		if _, _, rc := runLuac(t, bin, dirM, "", "-o", "b2", "out1"); rc != 0 {
			t.Fatalf("golua54 re-dump rc %d", rc)
		}
		b2O := readFileOrDie(t, filepath.Join(dirO, "b2"))
		b2M := readFileOrDie(t, filepath.Join(dirM, "b2"))
		if !bytes.Equal(b2O, origO) {
			t.Error("official re-dump of the official chunk changed bytes")
		}
		if !bytes.Equal(b2M, origM) {
			t.Error("golua54 re-dump of the official chunk changed bytes")
		}
		// Cross legs: the official re-dumps our dump, we re-dump the
		// official's — all four byte strings agree.
		ourDump := luacFixtureDir(t, "")
		if _, _, rc := runLuac(t, bin, ourDump, "", "-o", "mine", "s.lua"); rc != 0 {
			t.Fatalf("golua54 dump rc %d", rc)
		}
		mine := readFileOrDie(t, filepath.Join(ourDump, "mine"))
		runLuac(t, ref, ourDump, "", "-o", "cross-official", "mine")
		runLuac(t, bin, dirM, "", "-o", "cross-mine", "out1")
		crossO := readFileOrDie(t, filepath.Join(ourDump, "cross-official"))
		crossM := readFileOrDie(t, filepath.Join(dirM, "cross-mine"))
		if !bytes.Equal(mine, crossO) || !bytes.Equal(mine, crossM) {
			t.Error("cross-side re-dump diverges")
		}
		// The stripped chunk re-strips idempotently — strip-to-strip is
		// the byte-identical normal path (KI-043's registered
		// NULL/""-conflation only surfaces on a FULL re-dump).
		stripped := luacFixtureDir(t, ref, "outsfix")
		outsFix := readFileOrDie(t, filepath.Join(stripped, "outsfix"))
		runLuac(t, ref, stripped, "", "-s", "-o", "outs2", "outsfix")
		runLuac(t, bin, stripped, "", "-s", "-o", "outs3", "outsfix")
		s2 := readFileOrDie(t, filepath.Join(stripped, "outs2"))
		s3 := readFileOrDie(t, filepath.Join(stripped, "outs3"))
		if !bytes.Equal(s2, s3) {
			t.Error("stripped re-strip diverges between sides")
		}
		if !bytes.Equal(s2, outsFix) || !bytes.Equal(s3, outsFix) {
			t.Error("re-strip of a stripped chunk is not idempotent")
		}
		// The full re-dump of the stripped bytes still hits the
		// REMAINING KI-043 deviation: identical lengths, exactly one
		// byte value differs — the final byte (dumpDebug's last field,
		// the upvalue name, ldump.c:176-179 — stripped chunks load
		// NULL upvalue names, lundump.c:218) — the official writes the
		// NULL form 0x80, golua54 the '' form 0x81 (Go strings cannot
		// carry NULL; Upvaldesc.Name="" stands in for both official
		// shapes). The source field (offset 32) now MATCHES: the
		// top-level NULL source travels through the re-dump via
		// Proto.sourceNil (KI-043's source arm is fixed). Pin the
		// shape so the CLI leg cannot drift from the registered
		// deviation (the serializer-level pin is
		// TestInteropStrippedChunkDeviations).
		runLuac(t, ref, stripped, "", "-o", "full-off", "outsfix")
		runLuac(t, bin, stripped, "", "-o", "full-mine", "outsfix")
		fo := readFileOrDie(t, filepath.Join(stripped, "full-off"))
		fm := readFileOrDie(t, filepath.Join(stripped, "full-mine"))
		if len(fo) != len(fm) {
			t.Fatalf("KI-043 redump lengths differ: official %d, golua54 %d (want equal — the deviation is byte VALUES, not length)",
				len(fo), len(fm))
		}
		var diffs []int
		for i := range fo {
			if fo[i] != fm[i] {
				diffs = append(diffs, i)
			}
		}
		if len(diffs) != 1 || diffs[0] != len(fo)-1 {
			t.Errorf("KI-043 redump diff positions = %v, want exactly {%d}", diffs, len(fo)-1)
		} else if fo[len(fo)-1] != 0x80 || fm[len(fo)-1] != 0x81 {
			t.Errorf("KI-043 redump bytes: official %02x, golua54 %02x, want 80 (NULL form) official vs 81 ('' form) golua54 at the upvalue-name position",
				fo[len(fo)-1], fm[len(fo)-1])
		}
	})
}

func diffSnapshots(before, after map[string][]byte) map[string][]byte {
	out := map[string][]byte{}
	for name, data := range after {
		if old, ok := before[name]; ok && bytes.Equal(old, data) {
			continue
		}
		out[name] = data
	}
	return out
}

func keysOf(m map[string][]byte) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

func readFileOrDie(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return data
}

// --- the error-surface battery -------------------------------------------------

// TestLuacErrorSurface compares the stderr/exit-code surface exactly:
// the usage texts, the option-argument rejections, the no-files quirk
// (luac.c:111-115 substitutes "luac.out" as the input), the errfile
// open/read forms, the cannot() dump-target forms, and the decorated
// syntax errors.
func TestLuacErrorSurface(t *testing.T) {
	ref := refLuac(t)
	bin := luacBin(t)

	// usageText is the official usage block (luac.c:60-70) with the
	// probe's argv[0] rendering — captured byte-exact (cat -A,
	// 2026-12-19).
	usageText := "luac: no input files given\n" +
		"usage: luac [options] [filenames]\n" +
		"Available options are:\n" +
		"  -l       list (use -l -l for full listing)\n" +
		"  -o name  output to file 'name' (default is \"luac.out\")\n" +
		"  -p       parse only\n" +
		"  -s       strip debug information\n" +
		"  -v       show version information\n" +
		"  --       stop handling options\n" +
		"  -        stop handling options and process stdin\n"

	cases := []struct {
		name    string
		args    []string
		stdin   string
		skip    func(t *testing.T) // per-case guard (host-state dependent)
		want    string             // expected stderr on POSIX ("" = compare officially)
		wantWin string             // expected stderr on Windows ("" = same as want)
	}{
		{name: "no-input-files", args: nil, want: usageText},
		{name: "unrecognized-option", args: []string{"-x"},
			want: "luac: unrecognized option '-x'\n" + usageText[len("luac: no input files given\n"):]},
		{name: "o-needs-argument", args: []string{"-o"},
			want: "luac: '-o' needs argument\n" + usageText[len("luac: no input files given\n"):]},
		{name: "o-empty-argument", args: []string{"-o", "", "s.lua"},
			want: "luac: '-o' needs argument\n" + usageText[len("luac: no input files given\n"):]},
		{name: "o-dash-tail", args: []string{"-o", "-x", "s.lua"},
			want: "luac: '-o' needs argument\n" + usageText[len("luac: no input files given\n"):]},
		{name: "missing-file", args: []string{"missing.lua"},
			want: "luac: cannot open missing.lua: No such file or directory\n"},
		// The empty-name and directory-target pins are host-conditional:
		// the official's CRT fails them at open with its own caliber
		// (empirical captures, the MSVC-built reference 2026-12-21 —
		// Windows EINVAL 22 "Invalid argument" / EACCES 13 "Permission
		// denied"; POSIX ENOENT "No such file or directory" / EISDIR "Is
		// a directory"). golua54 mirrors both through the platform
		// open-target arms (opentarget_*.go).
		{name: "empty-name", args: []string{""},
			want:    "luac: cannot open : No such file or directory\n",
			wantWin: "luac: cannot open : Invalid argument\n"},
		{name: "o-missing-dir", args: []string{"-o", "nodir/x", "s.lua"},
			want: "luac: cannot open nodir/x: No such file or directory\n"},
		{name: "o-directory", args: []string{"-o", ".", "s.lua"},
			want:    "luac: cannot open .: Is a directory\n",
			wantWin: "luac: cannot open .: Permission denied\n"},
		{name: "syntax-error", args: []string{"syn.lua"},
			want: "luac: syn.lua:2: unexpected symbol near <eof>\n"},
		{name: "syntax-error-with-listing", args: []string{"-l", "syn.lua"},
			want: "luac: syn.lua:2: unexpected symbol near <eof>\n"},
		{name: "option-after-script", args: []string{"s.lua", "-l"},
			want: "luac: cannot open -l: No such file or directory\n"},
		// The no-files quirk: listing/parse-only with no filenames
		// substitutes the default output name as the input (the
		// fixture dirs never contain luac.out).
		{name: "quirk-list-no-files", args: []string{"-l"},
			want: "luac: cannot open luac.out: No such file or directory\n"},
		{name: "quirk-parse-no-files", args: []string{"-p"},
			want: "luac: cannot open luac.out: No such file or directory\n"},
		{name: "dashdash-only", args: []string{"--"}, want: usageText},
		// The load phase precedes the listing: a later file's failure
		// leaves stdout empty.
		{name: "list-then-missing", args: []string{"-l", "a.lua", "missing.lua"},
			want: "luac: cannot open missing.lua: No such file or directory\n"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.skip != nil {
				c.skip(t)
			}
			want := c.want
			if stdruntime.GOOS == "windows" && c.wantWin != "" {
				want = c.wantWin
			}
			dirO := luacFixtureDir(t, "")
			dirM := luacFixtureDir(t, "")
			oOut, oErr, oRC := runLuac(t, ref, dirO, c.stdin, c.args...)
			mOut, mErr, mRC := runLuac(t, bin, dirM, c.stdin, c.args...)
			if want != "" {
				if mErr != want {
					t.Errorf("stderr = %q, want %q", mErr, want)
				}
			}
			if oErr != mErr {
				t.Errorf("stderr mismatch\nofficial: %q\ngolua54:  %q", oErr, mErr)
			}
			if oOut != mOut {
				t.Errorf("stdout mismatch\nofficial: %q\ngolua54:  %q", oOut, mOut)
			}
			if oRC != mRC {
				t.Errorf("exit code: official %d, golua54 %d", oRC, mRC)
			}
			if want != "" && mRC == 0 {
				t.Errorf("exit code = 0, want failure")
			}
		})
	}

	// The read-only target: the cannot("open") arm with EACCES. The two
	// hosts enforce different attribute calibers (empirical captures, the
	// MSVC-built reference 2026-12-21): POSIX blocks the create through
	// the directory's permission bits (root ignores them — the case
	// skips there); Windows ignores the unix bits and enforces the
	// read-only ATTRIBUTE instead, so the scenario pins a read-only
	// file target there (os.Chmod's 0444 sets the attribute on Windows).
	t.Run("o-permission-denied", func(t *testing.T) {
		if stdruntime.GOOS == "windows" {
			dirO := luacFixtureDir(t, "")
			dirM := luacFixtureDir(t, "")
			roO := filepath.Join(dirO, "ro")
			roM := filepath.Join(dirM, "ro")
			for _, ro := range []string{roO, roM} {
				if err := os.WriteFile(ro, []byte("x"), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(ro, 0o444); err != nil {
					t.Fatal(err)
				}
			}
			t.Cleanup(func() {
				os.Chmod(roO, 0o666)
				os.Chmod(roM, 0o666)
			})
			_, oErr, oRC := runLuac(t, ref, dirO, "", "-o", "ro", "s.lua")
			_, mErr, mRC := runLuac(t, bin, dirM, "", "-o", "ro", "s.lua")
			want := "luac: cannot open ro: Permission denied\n"
			if oErr != want || mErr != want {
				t.Errorf("stderr: official %q, golua54 %q, want %q", oErr, mErr, want)
			}
			if oRC != 1 || mRC != 1 {
				t.Errorf("exit codes: official %d, golua54 %d, want 1/1", oRC, mRC)
			}
			return
		}
		if os.Geteuid() == 0 {
			t.Skip("root ignores permission bits")
		}
		dirO := luacFixtureDir(t, "")
		dirM := luacFixtureDir(t, "")
		roO := filepath.Join(dirO, "ro")
		roM := filepath.Join(dirM, "ro")
		for _, ro := range []string{roO, roM} {
			if err := os.Mkdir(ro, 0o555); err != nil {
				t.Fatal(err)
			}
		}
		t.Cleanup(func() {
			os.Chmod(roO, 0o755)
			os.Chmod(roM, 0o755)
		})
		_, oErr, oRC := runLuac(t, ref, dirO, "", "-o", "ro/x", "s.lua")
		_, mErr, mRC := runLuac(t, bin, dirM, "", "-o", "ro/x", "s.lua")
		want := "luac: cannot open ro/x: Permission denied\n"
		if oErr != want || mErr != want {
			t.Errorf("stderr: official %q, golua54 %q, want %q", oErr, mErr, want)
		}
		if oRC != 1 || mRC != 1 {
			t.Errorf("exit codes: official %d, golua54 %d, want 1/1", oRC, mRC)
		}
	})

	// The directory-as-input arm. POSIX: fopen succeeds on a directory
	// for reading, the first getc fails — the errfile("read") form.
	// Windows: the official fails at OPEN with the CRT EACCES 13
	// (empirical 2026-12-21); golua54 mirrors it through the platform
	// directory arm (opentarget_windows.go) — the errfile("open") form.
	t.Run("dir-as-input", func(t *testing.T) {
		dirO := luacFixtureDir(t, "")
		dirM := luacFixtureDir(t, "")
		subO := filepath.Join(dirO, "sub")
		subM := filepath.Join(dirM, "sub")
		os.Mkdir(subO, 0o755)
		os.Mkdir(subM, 0o755)
		_, oErr, oRC := runLuac(t, ref, dirO, "", "sub")
		_, mErr, mRC := runLuac(t, bin, dirM, "", "sub")
		if oErr != mErr {
			t.Errorf("stderr mismatch\nofficial: %q\ngolua54:  %q", oErr, mErr)
		}
		if oRC != 1 || mRC != 1 {
			t.Errorf("exit codes: official %d, golua54 %d", oRC, mRC)
		}
		if stdruntime.GOOS == "windows" {
			if !strings.Contains(mErr, "cannot open sub: Permission denied") {
				t.Errorf("stderr = %q, want the open-point EACCES form", mErr)
			}
		} else if !strings.Contains(mErr, "cannot read sub: Is a directory") {
			t.Errorf("stderr = %q, want the errfile read form", mErr)
		}
	})
}

// --- the version battery --------------------------------------------------------

// TestLuacVersionDifferential pins the -v surface: the banner line
// (each interpreter's own text — normCLI normalizes both to BANNER,
// the registered deviation), the argc-1 exit shortcut, and the banner
// ahead of the quirk error.
func TestLuacVersionDifferential(t *testing.T) {
	ref := refLuac(t)
	bin := luacBin(t)

	cases := []struct {
		name string
		args []string
	}{
		{name: "v-alone", args: []string{"-v"}},
		{name: "v-dashdash", args: []string{"-v", "--"}},
		{name: "v-with-script", args: []string{"-v", "s.lua"}},
		{name: "v-list-no-files", args: []string{"-v", "-l"}},
		{name: "v-after-l", args: []string{"-l", "-v"}},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dirO := luacFixtureDir(t, "")
			dirM := luacFixtureDir(t, "")
			oOut, oErr, oRC := runLuac(t, ref, dirO, "", c.args...)
			mOut, mErr, mRC := runLuac(t, bin, dirM, "", c.args...)
			if normCLI(oOut) != normCLI(mOut) {
				t.Errorf("stdout mismatch\nofficial: %q\ngolua54:  %q", normCLI(oOut), normCLI(mOut))
			}
			if oErr != mErr {
				t.Errorf("stderr mismatch\nofficial: %q\ngolua54:  %q", oErr, mErr)
			}
			if oRC != mRC {
				t.Errorf("exit code: official %d, golua54 %d", oRC, mRC)
			}
		})
	}
}

// --- the reference-free smoke battery ---------------------------------------------

// TestLuacSmoke exercises cmd/luac's core paths without the official
// reference (the differential batteries skip when it is absent). Every
// expectation is an official 5.4.9 capture (2026-12-19, /tmp/cli002)
// verified byte-identical against cmd/luac with argv[0]="luac".
func TestLuacSmoke(t *testing.T) {
	bin := luacBin(t)

	// usageBlock is the official option list (luac.c:61-69), the
	// message-independent tail of every usage exit.
	const usageBlock = "usage: luac [options] [filenames]\n" +
		"Available options are:\n" +
		"  -l       list (use -l -l for full listing)\n" +
		"  -o name  output to file 'name' (default is \"luac.out\")\n" +
		"  -p       parse only\n" +
		"  -s       strip debug information\n" +
		"  -v       show version information\n" +
		"  --       stop handling options\n" +
		"  -        stop handling options and process stdin\n"

	t.Run("no-input-files", func(t *testing.T) {
		out, errOut, rc := runLuac(t, bin, t.TempDir(), "")
		want := "luac: no input files given\n" + usageBlock
		if errOut != want || out != "" || rc != 1 {
			t.Errorf("out=%q err=%q rc=%d", out, errOut, rc)
		}
	})

	t.Run("bad-option", func(t *testing.T) {
		_, errOut, rc := runLuac(t, bin, t.TempDir(), "", "-x")
		want := "luac: unrecognized option '-x'\n" + usageBlock
		if errOut != want || rc != 1 {
			t.Errorf("err=%q rc=%d", errOut, rc)
		}
	})

	t.Run("o-needs-argument", func(t *testing.T) {
		for _, args := range [][]string{{"-o"}, {"-o", ""}, {"-o", "-x"}} {
			_, errOut, rc := runLuac(t, bin, t.TempDir(), "", args...)
			want := "luac: '-o' needs argument\n" + usageBlock
			if errOut != want || rc != 1 {
				t.Errorf("args %v: err=%q rc=%d", args, errOut, rc)
			}
		}
	})

	t.Run("quirk-no-files", func(t *testing.T) {
		for _, args := range [][]string{{"-l"}, {"-p"}, {"-v", "-l"}} {
			out, errOut, rc := runLuac(t, bin, t.TempDir(), "", args...)
			want := "luac: cannot open luac.out: No such file or directory\n"
			if errOut != want || rc != 1 {
				t.Errorf("args %v: err=%q rc=%d", args, errOut, rc)
			}
			if strings.HasPrefix(args[0], "-v") && out != luacVersionBanner+"\n" {
				t.Errorf("args %v: banner out=%q", args, out)
			}
		}
	})

	t.Run("missing-file", func(t *testing.T) {
		_, errOut, rc := runLuac(t, bin, t.TempDir(), "", "missing.lua")
		want := "luac: cannot open missing.lua: No such file or directory\n"
		if errOut != want || rc != 1 {
			t.Errorf("err=%q rc=%d", errOut, rc)
		}
	})

	t.Run("syntax-error", func(t *testing.T) {
		dir := t.TempDir()
		writeCLIFixture(t, dir, "syn.lua", luacSynLua)
		out, errOut, rc := runLuac(t, bin, dir, "", "syn.lua")
		want := "luac: syn.lua:2: unexpected symbol near <eof>\n"
		if errOut != want || out != "" || rc != 1 {
			t.Errorf("out=%q err=%q rc=%d", out, errOut, rc)
		}
	})

	t.Run("version", func(t *testing.T) {
		for _, args := range [][]string{{"-v"}, {"-v", "--"}} {
			out, errOut, rc := runLuac(t, bin, t.TempDir(), "", args...)
			if out != luacVersionBanner+"\n" || errOut != "" || rc != 0 {
				t.Errorf("args %v: out=%q err=%q rc=%d", args, out, errOut, rc)
			}
		}
	})

	t.Run("default-dump", func(t *testing.T) {
		dir := luacSmokeDir(t)
		out, errOut, rc := runLuac(t, bin, dir, "", "s.lua")
		if out != "" || errOut != "" || rc != 0 {
			t.Fatalf("out=%q err=%q rc=%d", out, errOut, rc)
		}
		data := readFileOrDie(t, filepath.Join(dir, "luac.out"))
		if len(data) < len(luacSig) || !bytes.HasPrefix(data, luacSig) {
			t.Errorf("luac.out (%d bytes) misses the chunk signature", len(data))
		}
	})

	t.Run("parse-only-no-artifact", func(t *testing.T) {
		dir := luacSmokeDir(t)
		out, errOut, rc := runLuac(t, bin, dir, "", "-p", "s.lua")
		if out != "" || errOut != "" || rc != 0 {
			t.Fatalf("out=%q err=%q rc=%d", out, errOut, rc)
		}
		if _, err := os.Stat(filepath.Join(dir, "luac.out")); !os.IsNotExist(err) {
			t.Errorf("-p created an artifact (%v)", err)
		}
	})

	t.Run("stripped-smaller", func(t *testing.T) {
		dir := luacSmokeDir(t)
		runLuac(t, bin, dir, "", "-o", "full.out", "s.lua")
		runLuac(t, bin, dir, "", "-s", "-o", "strip.out", "s.lua")
		full := readFileOrDie(t, filepath.Join(dir, "full.out"))
		strip := readFileOrDie(t, filepath.Join(dir, "strip.out"))
		if len(strip) >= len(full) {
			t.Errorf("stripped %d bytes >= full %d bytes", len(strip), len(full))
		}
		if !bytes.HasPrefix(strip, luacSig) || !bytes.HasPrefix(full, luacSig) {
			t.Error("dump misses the chunk signature")
		}
	})

	t.Run("redump-identity", func(t *testing.T) {
		dir := luacSmokeDir(t)
		runLuac(t, bin, dir, "", "-o", "b1", "s.lua")
		runLuac(t, bin, dir, "", "-o", "b2", "b1")
		b1 := readFileOrDie(t, filepath.Join(dir, "b1"))
		b2 := readFileOrDie(t, filepath.Join(dir, "b2"))
		if !bytes.Equal(b1, b2) {
			t.Error("re-dump of a chunk changed bytes")
		}
	})

	t.Run("stdout-dump", func(t *testing.T) {
		dir := luacSmokeDir(t)
		out, _, rc := runLuac(t, bin, dir, "", "-o", "-", "s.lua")
		if rc != 0 {
			t.Fatalf("rc %d", rc)
		}
		if len(out) < len(luacSig) || !bytes.HasPrefix([]byte(out), luacSig) {
			t.Errorf("stdout dump (%d bytes) misses the chunk signature", len(out))
		}
		if _, err := os.Stat(filepath.Join(dir, "luac.out")); !os.IsNotExist(err) {
			t.Errorf("-o - wrote the default artifact (%v)", err)
		}
	})
}

// luacSmokeDir writes the smoke fixture (s.lua) into a fresh temp dir.
func luacSmokeDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeCLIFixture(t, dir, "s.lua", luacSLua)
	return dir
}
