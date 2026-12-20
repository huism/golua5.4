// Command sandbox is a runnable walkthrough of golua54's restricted
// surface: the SEC-003 capability trimming (library / function / process /
// env / path-jail gates) plus two restricted-mode budget probes (the
// SEC-001/SEC-002 ceilings).
//
// Run it with:
//
//	go run ./examples/sandbox
//
// The demo self-verifies: every probe must produce its registered
// outcome, and the process exits non-zero on any mismatch.
//
// BOUNDARY (printed at the end, and registered in SECURITY.md): the
// budgets and capability trims demonstrated here are IN-PROCESS
// defenses. They are not a complete sandbox and not OS isolation —
// strict isolation requires a separate process plus OS-level
// protections. Disabling libraries does not make golua54 a complete
// sandbox; Lua-managed memory budgets are not hard Go-process memory
// limits; Go natives and the host API are outside this surface.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/huism/golua54/lua"
)

// The demo budgets are DEMO-SCALE — chosen to run the whole battery in a
// fraction of a second. They are NOT the CLI --sandbox curated constants
// (cmd/lua/sandbox.go registers those); an embedder configures the
// ceilings field-by-field for its own workload.
const (
	demoInstructionBudget = 2_000_000 // dispatches: probes + a short spin
	demoMemoryBudget      = 64 << 20  // 64 MiB (ceiling only — unprobed)
	demoStringLen         = 1 << 20   // 1 MiB (probed: rep gate)
	demoTableNodes        = 1 << 20   // ceiling only — unprobed
	demoChunkSize         = 1 << 20   // ceiling only — unprobed
	demoParseDepth        = 64        // ceiling only — unprobed
	demoPatternBudget     = 1_000_000 // ceiling only — unprobed
)

// probe is one pinned capability/budget behavior: the Lua source assigns
// the global `result`, and the host classifies it against `want`.
type probe struct {
	class  string // printed label: lib / func / process / env / path / ...
	name   string
	src    string
	want   string // substring expected in result ("ALLOWED" = must pass)
	noLeak string // when set, result must NOT contain this (fixed-message check)
}

// blockedSrc wraps a body in pcall: a raise lands in `result` as its text,
// a silent pass is the explicit failure marker NOT-BLOCKED.
func blockedSrc(body string) string {
	return `local ok, r = pcall(function() ` + body + ` end)
result = ok and "NOT-BLOCKED" or tostring(r)`
}

// allowedSrc is blockedSrc with the expectations inverted: the body must
// run to completion (ALLOWED) — an assert inside the body turns a wrong
// return value into a raise.
func allowedSrc(body string) string {
	return `local ok, r = pcall(function() ` + body + ` end)
result = ok and "ALLOWED" or ("ERROR: " .. tostring(r))`
}

func main() {
	if demo() != 0 {
		os.Exit(1)
	}
}

func demo() int {
	// The jail root: a scratch directory that only the inside-root probes
	// may touch. The demo posture keeps io/os OPEN on purpose — the path
	// jail, the process gates, and the env gate are only visible through
	// a live library surface.
	root, err := os.MkdirTemp("", "golua54-sandbox-demo")
	if err != nil {
		fmt.Fprintln(os.Stderr, "demo harness:", err)
		return 1
	}
	defer os.RemoveAll(root)
	inside := filepath.Join(root, "inside.txt")
	if err := os.WriteFile(inside, []byte("hello"), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "demo harness:", err)
		return 1
	}
	// The Lua-embedded form of the jail path: a Lua string literal cannot
	// carry the raw Windows path (a backslash starts an escape sequence and
	// "\U" is invalid), so the probe embeds the slash form. Both consumer
	// surfaces accept it: the jail gate normalizes through filepath.Abs /
	// filepath.Clean (runtime CheckPath), and the Windows file APIs accept
	// "/" (golua54 io.open goes through Go's os package). filepath.ToSlash
	// is the identity on Unix.
	insideLua := filepath.ToSlash(inside)

	s := lua.NewState(
		lua.WithLimits(lua.Limits{
			InstructionBudget: demoInstructionBudget,
			MemoryBudget:      demoMemoryBudget,
			MaxStringLen:      demoStringLen,
			MaxTableNodes:     demoTableNodes,
			MaxChunkSize:      demoChunkSize,
			MaxParseDepth:     demoParseDepth,
			PatternBudget:     demoPatternBudget,
			// MaxStackSlots/MaxCCalls/MaxCoroutines: 0 = the official
			// mirrors (not the demo's focus).
		}),
		lua.WithCapabilities(lua.Capabilities{
			DisabledLibs:  []string{"debug", "package"},
			DisabledFuncs: []string{"_G.dofile"},
			FileRoots:     []string{root},
			// AllowProcessSpawn false = the ADR-0010 default posture
			// under the surface (os.execute/io.popen off).
			DisableEnvRead: true,
		}),
	)
	defer s.Close()
	if err := s.OpenLibs(); err != nil {
		fmt.Fprintln(os.Stderr, "demo harness: OpenLibs:", err)
		return 1
	}

	fmt.Println("golua54 sandbox demo — SEC-003 capability trimming + restricted-mode budgets")
	fmt.Println()
	fmt.Println("Demo posture (DEMO-SCALE budgets — NOT the CLI --sandbox curated constants):")
	fmt.Printf("  budgets:  instruction %d dispatches, memory %d MiB, string %d MiB,\n",
		demoInstructionBudget, demoMemoryBudget>>20, demoStringLen>>20)
	fmt.Printf("            table %d nodes, chunk %d MiB, parse depth %d, pattern %d steps\n",
		demoTableNodes, demoChunkSize>>20, demoParseDepth, demoPatternBudget)
	fmt.Println("  libs:     debug, package closed (stub tables raise on field access)")
	fmt.Println("  funcs:    _G.dofile trimmed (raises before the file access)")
	fmt.Println("  process:  spawning off (ADR default posture under the surface)")
	fmt.Println("  env:      reads off (DisableEnvRead)")
	fmt.Printf("  jail:     %s (io/os stay open to demo the path gate)\n", root)
	fmt.Println()

	probes := []probe{
		{"computation", "arithmetic", allowedSrc(`assert(1 + 1 == 2)`), "ALLOWED", ""},
		{"lib", "debug.gethook (debug closed)", blockedSrc(`local _ = debug.gethook`),
			"capability disabled: debug", ""},
		{"lib", "require (package closed)", blockedSrc(`require("anything")`),
			"capability disabled: package", ""},
		{"func", "dofile (trimmed; ordering proof)",
			blockedSrc(`dofile("/nonexistent-golua54-sandbox-probe.lua")`),
			"capability disabled: _G.dofile", ""},
		{"process", "os.execute (spawning off)", blockedSrc(`os.execute("true")`),
			"capability disabled: os.execute", ""},
		{"process", "io.popen (spawning off)", blockedSrc(`io.popen("echo hi")`),
			"capability disabled: io.popen", ""},
		{"env", "os.getenv (reads off)", blockedSrc(`os.getenv("PATH")`),
			"capability disabled: os.getenv", ""},
		{"path", "io.open inside the root", allowedSrc(
			`local f = io.open("` + insideLua + `", "r") assert(f, "nil handle") f:close()`),
			"ALLOWED", ""},
		{"path", "io.open outside the root", blockedSrc(`io.open("/etc/hostname")`),
			"file access outside capability roots", "/etc/hostname"},
		{"path", "io.open relative (cwd outside)", blockedSrc(`io.open("../golua54-probe.txt")`),
			"file access outside capability roots", "golua54-probe.txt"},
		{"path", "os.remove outside the root", blockedSrc(`os.remove("/etc/hostname")`),
			"file access outside capability roots", "/etc/hostname"},
		{"exempt", "io.tmpfile (OS-managed temp)", allowedSrc(
			`local f = io.tmpfile() assert(f) f:close()`),
			"ALLOWED", ""},
		// The group caliber: a coroutine body runs under its creator's
		// policy — resume returns the gate raise as its failure value.
		{"group", "coroutine inherits the policy", `
local co = coroutine.create(function() os.execute("true") end)
local ok, err = coroutine.resume(co)
result = ok and "NOT-BLOCKED" or tostring(err)`,
			"capability disabled: os.execute", ""},
		// The stateless ceiling: string.rep's builder gate fires before
		// the allocation (per-construction — the state stays usable).
		{"budget", "string length (rep gate)",
			blockedSrc(`local s = string.rep("x", ` + fmt.Sprint(2*demoStringLen) + `)`),
			"string length budget exhausted", ""},
	}

	failures := 0
	check := func(p probe, got string) {
		switch {
		case p.want == "ALLOWED":
			if got != "ALLOWED" {
				fmt.Printf("  [%-11s] %-36s FAIL (wanted ALLOWED, got %q)\n", p.class, p.name, got)
				failures++
			} else {
				fmt.Printf("  [%-11s] %-36s ALLOWED\n", p.class, p.name)
			}
		case strings.Contains(got, p.want) && (p.noLeak == "" || !strings.Contains(got, p.noLeak)):
			fmt.Printf("  [%-11s] %-36s blocked: %s\n", p.class, p.name, firstLine(got))
		default:
			fmt.Printf("  [%-11s] %-36s FAIL (wanted %q in %q)\n", p.class, p.name, p.want, got)
			failures++
		}
	}

	for _, p := range probes {
		if err := s.DoString(p.src); err != nil {
			fmt.Printf("  [%-11s] %-36s HARNESS ERROR: %v\n", p.class, p.name, err)
			failures++
			continue
		}
		v, err := s.Gets("result")
		if err != nil {
			fmt.Printf("  [%-11s] %-36s HARNESS ERROR: %v\n", p.class, p.name, err)
			failures++
			continue
		}
		check(p, v.Str())
	}

	// The persistent ceiling: the instruction countdown re-fires at the
	// next check point after a pcall catch, so the spin runs RAW (no
	// wrapper) and the host classifies the DoString error itself.
	spinErr := s.DoString("while true do end")
	if spinErr != nil && strings.Contains(spinErr.Error(), "instruction budget exhausted") {
		fmt.Printf("  [%-11s] %-36s blocked: %s\n", "budget", "instruction countdown (spin)",
			"instruction budget exhausted")
	} else {
		fmt.Printf("  [%-11s] %-36s FAIL (want the instruction raise, got %v)\n",
			"budget", "instruction countdown (spin)", spinErr)
		failures++
	}

	fmt.Println()
	if failures == 0 {
		fmt.Println("All probes matched their registered outcomes.")
	} else {
		fmt.Printf("%d probe(s) FAILED.\n", failures)
	}
	fmt.Println()
	fmt.Println("Boundary: these are IN-PROCESS defenses, not a complete sandbox and not")
	fmt.Println("OS isolation. Strict isolation = a separate process + OS-level")
	fmt.Println("protections (seccomp/rlimits/namespaces/container). Disabling libraries")
	fmt.Println("does not make golua54 a complete sandbox; Lua-managed memory budgets are")
	fmt.Println("not hard Go-process memory limits; Go natives and the host API are")
	fmt.Println("outside this surface. See SECURITY.md and")
	fmt.Println("docs/compatibility/security.md for the full matrix and exemptions.")
	if failures == 0 {
		return 0
	}
	return 1
}

// firstLine compresses a decorated error message onto one line for the
// probe listing (the decoration rides the official chunk:line caliber).
func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i] + " ..."
	}
	return s
}
