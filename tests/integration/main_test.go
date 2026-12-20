package integration

import (
	"os"
	"testing"
	"time"
)

// TestMain pins the package-local zone to UTC for the whole run: the test
// binary behaves as if on a CI host regardless of the developer timezone.
// Regression guard for the 2026-12-20 CI failure — golden batteries whose
// official captures were taken on the development host (std008's goldens
// are CST captures) passed locally but failed on the UTC runners, with the
// wall-clock/zone probes off by exactly the zone offset. Running under UTC
// makes that defect class visible locally before any push; a battery that
// needs its capture zone pins it explicitly (see std008's pinLocalZone).
// The whole package was verified green under UTC (simulation, 2026-12-20).
func TestMain(m *testing.M) {
	time.Local = time.UTC
	os.Exit(m.Run())
}
