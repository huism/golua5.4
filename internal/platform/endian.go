//go:build !(s390x || ppc64 || mips || mips64)

package platform

// NativeLittleEndian mirrors the official's nativeendian union probe
// (lstrlib.c:1408-1411: an int initialized to 1, read as its first char).
// True for every GOARCH except the big-endian four in endian_big.go —
// including the whole ADR-0009 matrix (linux/darwin/windows × amd64/arm64),
// the little-endian 64-bit outsiders (riscv64, loong64, mips64le, ppc64le),
// wasm and the 32-bit LE targets.
const NativeLittleEndian = true
