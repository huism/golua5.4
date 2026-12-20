//go:build !linux && !darwin && !windows

package platform

import "os"

// FileBlksize reports the st_blksize of f — false on this best-effort arm:
// the caller's BUFSIZ fallback applies. PRJ-023 re-scoped the former
// `unix` arm onto the canonical linux/darwin/windows naming: bsd hosts
// used to inherit the real st_blksize probe there and now degrade to the
// BUFSIZ fallback — registered in platform.md «矩阵外目标». The windows
// arm (same false answer, Windows-specific rationale) was carved out of
// this file. golua54's io file handles keep one width per platform,
// registered in the iolib package doc.
func FileBlksize(f *os.File) (int64, bool) { return 0, false }
