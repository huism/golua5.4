//go:build !unix && !windows

package platform

// CPUSeconds is the best-effort arm for targets outside the ADR-0009 matrix
// (js/wasm, plan9, ...): the Go standard library exposes no portable
// process-CPU-time channel there, so the value degrades to 0 (the os.clock
// shape stays valid; the number simply never advances). The assumption is
// carried here per the size_other.go / platform.md «矩阵外目标» discipline —
// outside the validated matrix, noted rather than silently wrong. This arm
// closes the latent build gap the two-arm split left (js/wasm failed to
// build internal/stdlib/os with "undefined: cpuSeconds" before the
// consolidation; PRJ-020).
func CPUSeconds() float64 { return 0 }
