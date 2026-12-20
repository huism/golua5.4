package lua

// VM wiring: the public embedding API drives Lua closures through the
// runtime's registration seams (internal/vm/wire.go — the frame
// preparation, the executor, the call-error and close-variable namers,
// the yield re-entry completion, and the table-access seams). The blank
// import registers them at package init (the database/sql driver-
// registry pattern), so every lua.State built by this package can run
// compiled chunks; without it, Lua-closure calls would fail with the
// runtime's explicit ErrUnimplemented boundary (CLAUDE.md §6).
//
// The standard-library packages imported by library.go register nothing
// global — they are wired per-State through their NewLib/OpenBase seams —
// but internal/vm's init is the one link edge the public surface must
// own, because the host cannot reach for it (the runtime's contract:
// "an embedder that links internal/runtime without internal/vm keeps
// the explicit ErrUnimplemented boundary").
import _ "github.com/huism/golua54/internal/vm"
