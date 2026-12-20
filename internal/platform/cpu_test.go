package platform

import "testing"

// TestCPUSecondsShape pins the channel's contract on every host: the
// process CPU time in seconds is a non-negative number. The value itself is
// host/timing dependent (the os library's shape pin covers the Lua-visible
// surface; this pin covers the channel). The !(got >= 0) form also rejects
// NaN.
func TestCPUSecondsShape(t *testing.T) {
	got := CPUSeconds()
	if !(got >= 0) {
		t.Errorf("CPUSeconds() = %v, want a non-negative number", got)
	}
}
