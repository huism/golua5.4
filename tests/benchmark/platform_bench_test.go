// Platform benchmark (PRJ-014): covers the internal/platform module
// surface (the IsTTY syscall wrapper). Honest note: the number is
// OS-bound (one ioctl per call) and environment-dependent — it measures
// wrapper overhead, not portable performance. The module's other entry
// (FileBlksize) is a direct statfs wrapper with no algorithmic content
// to measure.
package benchmark

import (
	"os"
	"testing"

	"github.com/huism/golua54/internal/platform"
)

// BenchmarkPlatformIsTTY measures the TTY-detection wrapper on two
// standard streams (no assertion — TTY status is environment-dependent:
// CI pipes are not TTYs, an interactive shell may be).
func BenchmarkPlatformIsTTY(b *testing.B) {
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		platform.IsTTY(os.Stdin)
		platform.IsTTY(os.Stdout)
	}
}
