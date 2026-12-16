//go:build s390x || ppc64 || mips || mips64

package platform

// NativeLittleEndian mirrors the official's nativeendian union probe
// (lstrlib.c:1408-1411). False for the big-endian GOARCHes: s390x, ppc64
// (the BE variant; ppc64le lives in endian.go), mips and mips64 (mips64le
// lives in endian.go). None is part of the ADR-0009 matrix; the fact exists
// so string.pack's '=' option and initheader default track the official on
// any Go target that compiles.
const NativeLittleEndian = false
