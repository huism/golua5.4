package differential

// CLI-003 programs corpus differential: the real Lua programs
// (testdata/scripts/programs, p01..p12) run through BOTH the official
// 5.4.9 binaries and golua54's cmd/lua + cmd/luac over the full
// command-effect surface:
//
//   - execution:   lua pNN.lua      — stdout/stderr/exit code byte-equal
//   - stdin:       lua - < pNN.lua  — the same caliber through the stdin arm
//   - listing:     luac -l / -l -l  — normListing (address-normalized) equal
//   - artifacts:   luac -o          — dump bytes equal per program;
//                  luac -s -o       — stripped bytes equal;
//                  re-dump identity — luac of the artifact reproduces it;
//                  execution round-trip — each side's lua on its own
//                  artifact reproduces that side's source run, and the two
//                  artifact runs agree cross-side
//   - parse-only:  luac -p          — rc 0, no output, no artifact written
//   - combine:     luac -o          — the twelve-file combined dump bytes
//                  equal + the multi-file listing equal
//
// Corpus determinism rules (also in each program's header): no
// pairs-order-dependent output (sorted unique keys or array order only),
// no os time/env, no math.random (the one simulation program uses a
// self-implemented LCG in pure integer arithmetic — identical sequences
// by construction), no transcendental math and no float ^ (libm
// divergence), no # on tables with holes, sorts are total orders, ASCII
// only, no chunkname-dependent output (no traceback or decorated-message
// printing — the decoration carries the file name, which differs between
// source and artifact runs), all programs exit 0.
//
// Numerals note (probe 2026-12-20): official 5.4.9 read_numeral
// (llex.c:227) accepts only the 0x/0X prefix — the 0b/0o/underscore
// forms are rejected identically by both implementations ("malformed
// number near ..."), and leading zeros are plain decimal (007 == 7).
//
// The reference is skipped when absent (refLua/refLuac discipline) —
// same convention as the rest of the differential package.

import (
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// programsDiffDir is the canonical corpus location.
var programsDiffDir = filepath.Join("..", "..", "testdata", "scripts", "programs")

// programsList returns the corpus file names (p*.lua), sorted.
func programsList(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(programsDiffDir)
	if err != nil {
		t.Fatalf("read corpus dir: %v", err)
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), "p") || !strings.HasSuffix(e.Name(), ".lua") {
			continue
		}
		names = append(names, e.Name())
	}
	sort.Strings(names)
	if len(names) == 0 {
		t.Fatalf("no programs found in %s", programsDiffDir)
	}
	return names
}

// programsFixtureDir copies the corpus into a fresh temp dir — both
// sides run with cwd = the fixture dir, so the chunkname is the bare
// file name on both sides (the decoration caliber).
func programsFixtureDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range programsList(t) {
		raw, err := os.ReadFile(filepath.Join(programsDiffDir, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0o644); err != nil {
			t.Fatalf("write fixture %s: %v", name, err)
		}
	}
	return dir
}

// --- execution (file mode) ---------------------------------------------------

func TestProgramsExecutionDifferential(t *testing.T) {
	ref := refLua(t)
	lua := cliLuaBin(t)
	dir := programsFixtureDir(t)
	for _, name := range programsList(t) {
		t.Run(strings.TrimSuffix(name, ".lua"), func(t *testing.T) {
			rOut, rErr, rRc := runCLI(t, ref, dir, "", "", name)
			gOut, gErr, gRc := runCLI(t, lua, dir, "", "", name)
			if rOut != gOut || rErr != gErr || rRc != gRc {
				t.Errorf("execution differential for %s (rc ref=%d gol=%d):\n"+
					"--- official stdout ---\n%s--- official stderr ---\n%s"+
					"--- golua54 stdout ---\n%s--- golua54 stderr ---\n%s",
					name, rRc, gRc, rOut, rErr, gOut, gErr)
			}
		})
	}
}

// --- execution (stdin arm: lua -) ---------------------------------------------

func TestProgramsStdinDifferential(t *testing.T) {
	ref := refLua(t)
	lua := cliLuaBin(t)
	dir := programsFixtureDir(t)
	for _, name := range programsList(t) {
		t.Run(strings.TrimSuffix(name, ".lua"), func(t *testing.T) {
			src, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatalf("read fixture %s: %v", name, err)
			}
			rOut, rErr, rRc := runCLI(t, ref, dir, "", string(src), "-")
			gOut, gErr, gRc := runCLI(t, lua, dir, "", string(src), "-")
			if rOut != gOut || rErr != gErr || rRc != gRc {
				t.Errorf("stdin differential for %s (rc ref=%d gol=%d):\n"+
					"--- official stdout ---\n%s--- official stderr ---\n%s"+
					"--- golua54 stdout ---\n%s--- golua54 stderr ---\n%s",
					name, rRc, gRc, rOut, rErr, gOut, gErr)
			}
		})
	}
}

// --- luac listing (plain -l and full -l -l) -----------------------------------

func TestProgramsLuacListingDifferential(t *testing.T) {
	ref := refLuac(t)
	luac := luacBin(t)
	dir := programsFixtureDir(t)
	forms := []struct {
		label string
		args  []string
	}{
		{"plain", []string{"-l"}},
		{"full", []string{"-l", "-l"}},
	}
	for _, name := range programsList(t) {
		for _, form := range forms {
			t.Run(strings.TrimSuffix(name, ".lua")+"/"+form.label, func(t *testing.T) {
				args := append(append([]string{}, form.args...), name)
				rOut, rErr, rRc := runLuac(t, ref, dir, "", args...)
				gOut, gErr, gRc := runLuac(t, luac, dir, "", args...)
				if normListing(rOut) != normListing(gOut) || rErr != gErr || rRc != gRc {
					t.Errorf("listing differential for %s %s (rc ref=%d gol=%d):\n"+
						"--- official (normalized) ---\n%s--- official stderr ---\n%s"+
						"--- golua54 (normalized) ---\n%s--- golua54 stderr ---\n%s",
						name, form.label, rRc, gRc, normListing(rOut), rErr, normListing(gOut), gErr)
				}
			})
		}
	}
}

// --- luac artifacts: dump bytes, stripped bytes, re-dump, execution round trip --

func TestProgramsLuacArtifacts(t *testing.T) {
	ref := refLuac(t)
	luac := luacBin(t)
	refLuaBin := refLua(t)
	luaBin := cliLuaBin(t)
	dir := programsFixtureDir(t)
	for _, name := range programsList(t) {
		t.Run(strings.TrimSuffix(name, ".lua"), func(t *testing.T) {
			refDump := "ref-" + name
			golDump := "gol-" + name
			refStrip := "refstrip-" + name
			golStrip := "golstrip-" + name
			refRedump := "refredump-" + name
			golRedump := "golredump-" + name

			// dump per side
			if _, rErr, rRc := runLuac(t, ref, dir, "", "-o", refDump, name); rRc != 0 {
				t.Fatalf("official luac -o: rc %d: %s", rRc, rErr)
			}
			if _, gErr, gRc := runLuac(t, luac, dir, "", "-o", golDump, name); gRc != 0 {
				t.Fatalf("golua54 luac -o: rc %d: %s", gRc, gErr)
			}
			refBytes := readFileOrDie(t, filepath.Join(dir, refDump))
			golBytes := readFileOrDie(t, filepath.Join(dir, golDump))
			if !bytes.Equal(refBytes, golBytes) {
				t.Errorf("dump bytes differ for %s (official %d bytes, golua54 %d bytes)",
					name, len(refBytes), len(golBytes))
			}

			// stripped variant: equal per side
			if _, rErr, rRc := runLuac(t, ref, dir, "", "-s", "-o", refStrip, name); rRc != 0 {
				t.Fatalf("official luac -s -o: rc %d: %s", rRc, rErr)
			}
			if _, gErr, gRc := runLuac(t, luac, dir, "", "-s", "-o", golStrip, name); gRc != 0 {
				t.Fatalf("golua54 luac -s -o: rc %d: %s", gRc, gErr)
			}
			refStripBytes := readFileOrDie(t, filepath.Join(dir, refStrip))
			golStripBytes := readFileOrDie(t, filepath.Join(dir, golStrip))
			if !bytes.Equal(refStripBytes, golStripBytes) {
				t.Errorf("stripped dump bytes differ for %s (official %d, golua54 %d)",
					name, len(refStripBytes), len(golStripBytes))
			}

			// re-dump identity: luac of each side's binary artifact reproduces it
			if _, rErr, rRc := runLuac(t, ref, dir, "", "-o", refRedump, refDump); rRc != 0 {
				t.Fatalf("official re-dump: rc %d: %s", rRc, rErr)
			}
			if _, gErr, gRc := runLuac(t, luac, dir, "", "-o", golRedump, golDump); gRc != 0 {
				t.Fatalf("golua54 re-dump: rc %d: %s", gRc, gErr)
			}
			if r := readFileOrDie(t, filepath.Join(dir, refRedump)); !bytes.Equal(r, refBytes) {
				t.Errorf("official re-dump differs from its dump for %s", name)
			}
			if r := readFileOrDie(t, filepath.Join(dir, golRedump)); !bytes.Equal(r, golBytes) {
				t.Errorf("golua54 re-dump differs from its dump for %s", name)
			}

			// execution round-trip: each side's lua on its own artifact reproduces
			// that side's source run; the two artifact runs agree cross-side
			// (the corpus prints nothing chunkname-dependent).
			sOut, sErr, sRc := runCLI(t, refLuaBin, dir, "", "", name)
			raOut, raErr, raRc := runCLI(t, refLuaBin, dir, "", "", refDump)
			if sOut != raOut || sErr != raErr || sRc != raRc {
				t.Errorf("official artifact run differs from source run for %s:\nsource:\n%s%s\nartifact:\n%s%s",
					name, sOut, sErr, raOut, raErr)
			}
			gaOut, gaErr, gaRc := runCLI(t, luaBin, dir, "", "", golDump)
			if raOut != gaOut || raErr != gaErr || raRc != gaRc {
				t.Errorf("cross-side artifact runs differ for %s:\nofficial artifact:\n%s%s\ngolua54 artifact:\n%s%s",
					name, raOut, raErr, gaOut, gaErr)
			}
		})
	}
}

// --- parse-only: rc 0, no output, no artifact ---------------------------------

func TestProgramsParseOnly(t *testing.T) {
	ref := refLuac(t)
	luac := luacBin(t)
	dir := programsFixtureDir(t)
	for _, name := range programsList(t) {
		t.Run(strings.TrimSuffix(name, ".lua"), func(t *testing.T) {
			rOut, rErr, rRc := runLuac(t, ref, dir, "", "-p", name)
			gOut, gErr, gRc := runLuac(t, luac, dir, "", "-p", name)
			if rRc != 0 || gRc != 0 {
				t.Errorf("parse-only rc ref=%d gol=%d for %s (ref stderr: %s, gol stderr: %s)",
					rRc, gRc, name, rErr, gErr)
			}
			if rOut != gOut || rErr != gErr {
				t.Errorf("parse-only output differs for %s:\nofficial: %q/%q\ngolua54: %q/%q",
					name, rOut, rErr, gOut, gErr)
			}
			// -p writes no artifact (the default dump name must not appear)
			if _, err := os.Stat(filepath.Join(dir, "luac.out")); !os.IsNotExist(err) {
				t.Errorf("-p produced luac.out for %s (stat err: %v)", name, err)
			}
		})
	}
}

// --- combine: the twelve-file combined dump + multi-file listing ---------------

func TestProgramsCombine(t *testing.T) {
	ref := refLuac(t)
	luac := luacBin(t)
	dir := programsFixtureDir(t)
	progs := programsList(t)
	t.Run("listing", func(t *testing.T) {
		args := append([]string{"-l"}, progs...)
		rOut, rErr, rRc := runLuac(t, ref, dir, "", args...)
		gOut, gErr, gRc := runLuac(t, luac, dir, "", args...)
		if normListing(rOut) != normListing(gOut) || rErr != gErr || rRc != gRc {
			t.Errorf("combined listing differential (rc ref=%d gol=%d)", rRc, gRc)
		}
	})
	t.Run("artifact", func(t *testing.T) {
		refArgs := append([]string{"-o", "combined-ref"}, progs...)
		if _, rErr, rRc := runLuac(t, ref, dir, "", refArgs...); rRc != 0 {
			t.Fatalf("official combine: rc %d: %s", rRc, rErr)
		}
		golArgs := append([]string{"-o", "combined-gol"}, progs...)
		if _, gErr, gRc := runLuac(t, luac, dir, "", golArgs...); gRc != 0 {
			t.Fatalf("golua54 combine: rc %d: %s", gRc, gErr)
		}
		refBytes := readFileOrDie(t, filepath.Join(dir, "combined-ref"))
		golBytes := readFileOrDie(t, filepath.Join(dir, "combined-gol"))
		if !bytes.Equal(refBytes, golBytes) {
			t.Errorf("combined dump bytes differ (official %d, golua54 %d)",
				len(refBytes), len(golBytes))
		}
	})
}
