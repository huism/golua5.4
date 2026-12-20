//go:build !amd64 && !arm64

package platform

// VMGoStackCeiling is 0 outside the project's supported 64-bit matrix: the
// runtime default ceiling stands (1 GB on 64-bit, 250 MB on 32-bit systems).
// A raised ceiling cannot be mapped in a 32-bit address space, and the other
// 64-bit GOARCHes are outside the support matrix (the cross job covers
// linux/darwin/windows × amd64/arm64 only) — the conservative default is the
// registered position (docs/compatibility/platform.md). See stack_64bit.go
// for the ceiling's derivation on the supported matrix.
const VMGoStackCeiling = 0
