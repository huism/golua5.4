// Command lua is the golua54 command-line interpreter.
//
// Status: Phase 0 stub (docs/TASKS.md CLI tasks, docs/ROADMAP.md Phase 10).
// The interpreter is not implemented yet. This entry point fails loudly
// with a clear message instead of pretending to work (project rule:
// unimplemented features must error explicitly and never fake success).
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "golua54: the lua CLI is not implemented yet.")
	fmt.Fprintln(os.Stderr, "See docs/ROADMAP.md (Phase 10) and docs/TASKS.md (CLI-*).")
	os.Exit(1)
}
