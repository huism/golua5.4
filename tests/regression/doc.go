// Package regression holds crash-class regression cases (docs/development/
// workflow.md §5: fuzz crashes upgrade into pinned regressions here; the
// defect-fix regressions of the existing batteries live in tests/integration
// and tests/differential per the README). The package doc file exists so the
// package builds under every build-configuration combination — the deep
// recursion case carries a !race tag (resource profile), and a package whose
// only files were excluded would break `go test -race ./...`.
package regression
