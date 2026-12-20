package main

// The curated restricted-mode posture behind the CLI's --sandbox option
// (SEC-003, ADR-0010's "restricted mode" entry for the command line).
//
// These are golua54's curated constants — registered in
// docs/compatibility/security.md and SECURITY.md, tunable in the Phase
// 12 performance pass. Embedders configure WithLimits/WithCapabilities
// field-by-field instead; the CLI's single flag exists for the "run this
// script under a sane bound" use case, and its posture is deliberately
// strict:
//
//   - capabilities: io/os/debug/package stay closed (the ADR's trimmable
//     set), the base FS entries (dofile/loadfile) are trimmed, process
//     spawning is off (the ADR's default posture), env reads are off,
//     no path jail is configured (the closed libraries and trimmed FS
//     entries make the jail moot for the CLI posture — an embedder that
//     keeps io open sets FileRoots itself);
//   - budgets: the execution bounds below; the stack/C-call/parse-depth
//     ceilings stay at their official mirrors (0 = default).
//
// The usage block stays verbatim official (printUsage's contract): the
// option is documented in SECURITY.md, not in the help text.

import "github.com/huism/golua54/internal/runtime"

// The curated budget constants (SEC-003 registration).
const (
	// sandboxInstructionBudget bounds the dispatch countdown — roughly a
	// second-to-few-seconds of execution at the measured dispatch rate.
	sandboxInstructionBudget = 100_000_000
	// sandboxMemoryBudget caps the cumulative Lua-managed allocation
	// (the estimated-object caliber, ADR-0004).
	sandboxMemoryBudget = 256 << 20 // 256 MiB
	// sandboxStringLen caps a single constructed string.
	sandboxStringLen = 16 << 20 // 16 MiB
	// sandboxTableNodes caps a single table's logical node total.
	sandboxTableNodes = 1 << 22 // 4M nodes
	// sandboxChunkSize caps the source/bytecode size at every load entry.
	sandboxChunkSize = 4 << 20 // 4 MiB
	// sandboxPatternBudget caps the matcher steps per library operation.
	sandboxPatternBudget = 10_000_000
	// sandboxCoroutines caps the group's live coroutines.
	sandboxCoroutines = 64
)

// applySandbox installs the curated posture on the state (the CLI's
// --sandbox): budgets first, then capabilities — both before the
// libraries open and before any user code (the pmainNative call site).
func applySandbox(L *runtime.State) {
	L.ApplyLimits(runtime.Limits{
		InstructionBudget: sandboxInstructionBudget,
		MemoryBudget:      sandboxMemoryBudget,
		MaxStringLen:      sandboxStringLen,
		MaxTableNodes:     sandboxTableNodes,
		MaxChunkSize:      sandboxChunkSize,
		PatternBudget:     sandboxPatternBudget,
		MaxCoroutines:     sandboxCoroutines,
		// MaxStackSlots/MaxCCalls/MaxParseDepth: 0 = the official
		// mirrors (LUAI_MAXSTACK / LUAI_MAXCCALLS / default depth).
	})
	L.ApplyCapabilities(runtime.Capabilities{
		DisabledLibs: []string{"io", "os", "debug", "package"},
		DisabledFuncs: []string{
			"_G.dofile", "_G.loadfile",
		},
		DisableEnvRead: true,
		// AllowProcessSpawn false = the ADR's default-off posture
		// (moot with the os/io libraries closed, defense in depth).
	})
}
