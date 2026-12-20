//go:build amd64 || arm64

package platform

// VMGoStackCeiling is the goroutine stack ceiling the VM requires on the
// project's supported 64-bit matrix (GOOS-agnostic; the consumption fact is
// the Go toolchain's frame layout, not the OS). 0 means "leave the runtime
// default" (see stack_other.go).
//
// Why the default 1 GB ceiling is insufficient (ADR-0008's stack-overflow
// rule: exhaustion must surface as the official catchable "stack overflow",
// 而非 Go 栈真实溢出):
//
//   - The recursive VM consumes Go stack per Lua call level (the
//     dispatch -> execCall -> Execute chain; ADR-0001's register-VM design,
//     goroutine-per-frame rejected). The slot-budget guard (LUAI_MAXSTACK =
//     runtime.MaxStack = 1,000,000 slots) is the semantic overflow point —
//     it must fire BEFORE the Go runtime's stack ceiling, or the exhaustion
//     becomes an uncatchable process fatal.
//   - Worst case level count: a zero-argument Lua frame costs 1 slot per
//     level (the callee's R[0] rides the caller's register window), so the
//     guard fires at ~1M levels.
//   - Measured per-level Go stack consumption (probe 2026-12-20,
//     darwin/arm64, go1.27.4): parameterless recursion survived an 800K
//     bail and hit "goroutine stack exceeds 1000000000-byte limit" at the
//     1M bail => 1.0–1.25 KB per level => worst case ~1.25 GB, over the
//     default 1 GB ceiling. (linux/amd64 inference: the official suite's
//     errors.lua parameterless recursion completes under the default
//     ceiling => <1 KB per level there.)
//   - 3 GB ≈ 2.4× the measured worst case: headroom for Go toolchain
//     frame-size drift (the failure direction of an underestimate is the
//     fatal crash this ceiling exists to prevent; an overestimate only
//     raises the backstop, the slot guard still decides overflow).
//     Verified: SetMaxStack(3 GB) lets a goroutine grow past 1 GB on
//     go1.27.4 darwin/arm64 (2M-level recursion survives).
//
// The ceiling is a backstop, not a semantic: normal goroutines never
// approach it (stacks grow on demand, nothing is preallocated), and the VM's
// budget guard fires long before it on every supported platform. Applied by
// the lua package at State creation (raiseVMGoStackCeiling); the official
// Lua has no counterpart because its Lua frames do not recurse the C stack
// (callloop) — the recursive-VM resource profile is golua54's own design
// consequence (KI-026/KI-017 family).
const VMGoStackCeiling = 3 << 30
