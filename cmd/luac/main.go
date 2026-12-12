// Command luac is the golua54 compiler front-end (source -> bytecode).
//
// Status: Phase 0 stub (docs/TASKS.md CLI tasks, docs/ROADMAP.md
// Phases 4/9/10). The compiler is not implemented yet. This entry point
// fails loudly with a clear message instead of pretending to work.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "golua54: the luac CLI is not implemented yet.")
	fmt.Fprintln(os.Stderr, "See docs/ROADMAP.md (Phases 4/9/10) and docs/TASKS.md (CLI-*/BC-*).")
	os.Exit(1)
}
