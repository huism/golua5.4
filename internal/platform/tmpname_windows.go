//go:build windows

package platform

import (
	crand "crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
)

// The official Windows os.tmpname shape — the non-POSIX arm of loslib.c
// (120-126: ISO C tmpnam into a buff[L_tmpnam]). Empirically captured
// against the MSVC-built reference (2026-12-21, 13+ runs): the CRT
// tmpnam answers "<TEMP dir>\s<3 random [0-9a-z]>.<n>" —
//
//   - the base is per-process: the leading "s" held across every sample
//     (se1s, s4o8, s9f0, sb9k, sqpc, sfuk, s1i4, sdoc, snik, s9xk, srs4,
//     sbto, sop8), the remaining three characters vary per process;
//   - the counter starts at 0 and increments per call within the process
//     (two calls in one run → "s4o8.0", "s4o8.1" — the base is shared);
//   - the file is NEVER created (os.remove of the generated name fails
//     with ENOENT — the o9 battery pins the removal result);
//   - the character set is empirical (39 sampled characters, all within
//     [0-9a-z], no uppercase observed).
//
// The directory source follows the CRT GetTempPath convention (TMP → TEMP
// → Windows root) that os.TempDir implements. The probe pins only the
// "lua" containment + the removal result, so the shape deviation from the
// POSIX "/tmp/lua_XXXXXX" caliber is registered (KI-058) rather than
// pinned byte-wise.

// tmpAlphabet is the empirical CRT tmpnam character set.
const tmpAlphabet = "0123456789abcdefghijklmnopqrstuvwxyz"

var (
	tmpBaseOnce sync.Once
	tmpBase     string
	tmpBaseErr  error
	tmpSeq      atomic.Int64
)

// TempName mirrors the official Windows os.tmpname (loslib.c:171-179 over
// the tmpnam arm): the generated name, with no file created. The base is
// drawn once per process (the CRT caliber); the counter increments per
// call. A broken randomness source answers the error the stdlib turns into
// the official's "unable to generate a unique filename".
func TempName() (string, error) {
	tmpBaseOnce.Do(func() {
		var buf [3]byte
		if _, err := crand.Read(buf[:]); err != nil {
			tmpBaseErr = err
			return
		}
		b := make([]byte, 3)
		for i := range buf {
			b[i] = tmpAlphabet[int(buf[i])%len(tmpAlphabet)]
		}
		tmpBase = "s" + string(b)
	})
	if tmpBaseErr != nil {
		return "", tmpBaseErr
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("%s.%d", tmpBase, tmpSeq.Add(1)-1)), nil
}
