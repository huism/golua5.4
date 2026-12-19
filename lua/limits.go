package lua

// Limits configures the restricted-mode budgets of a State (SEC-001,
// ADR-0010's budget table). golua54 runs in two modes: the DEFAULT
// COMPATIBILITY mode — every field zero, the official Lua 5.4.9 behavior
// with no budget machinery in the hot path (each gate is one nil check,
// ADR-0010's near-zero-overhead promise) — and the RESTRICTED mode, which
// WithLimits installs on the main thread before any user code runs.
//
// A budget is a GROUP property: the instruction countdown, the live-
// coroutine count and the cumulative memory counter are shared by every
// coroutine the group spawns (the cancellation caliber — a resume spends
// its creator's budget), while the stack and C-call ceilings apply to
// every thread. The remaining ceilings are stateless — they apply per
// construction, per operation, per object (string length, table nodes,
// chunk size, parse depth, pattern steps), never cumulatively. The
// official Lua has no counterpart machinery: upstream carries no budgets
// at all, and its compile-time ceilings (LUAI_MAXSTACK, LUAI_MAXCCALLS)
// are mirrored here as the defaults the fields replace.
//
// Boundary (ADR-0010, registered in docs/compatibility/security.md):
// these are in-process budgets, not OS isolation. Lua-managed memory
// budgets (SEC-002) bound the Lua layer, not the Go runtime's own
// consumption; Go native functions are not bound by the instruction
// budget (the host manages the Go side; WithContext's cancellation runs
// through the native-call contract). Strict isolation means a separate
// process plus OS-level protection — golua54 provides no isolation
// primitives, and disabling libraries is not a complete sandbox.
type Limits struct {
	// InstructionBudget caps the total VM instruction dispatches of the
	// group. Each dispatch passes the instruction-boundary gate, which
	// decrements the shared countdown; when the budget runs out the run
	// aborts with a Lua error ("instruction budget exhausted", decorated
	// with the official chunk:line caliber, typed cause
	// *runtime.BudgetError — errors.As reaches the kind and the ceiling).
	//
	// The exhaustion is PERSISTENT: the error is catchable with pcall, but
	// it re-fires at the next check point, so catching it does not restore
	// execution capacity — a script that swallows the error still dies at
	// its next instruction. A host that needs more work mints a fresh
	// State. Combined with WithContext, the countdown also serves as the
	// cooperative-cancellation channel for the execution-time budget (the
	// ADR-0010 pair: context deadline + instruction counting).
	//
	// 0 (the default) leaves the budget off. Negative panics.
	InstructionBudget int64

	// MaxStackSlots caps the usable stack slots of every thread — the
	// official LUAI_MAXSTACK (luaconf.h:749) that the default (1,000,000)
	// mirrors. Exhaustion raises the official "stack overflow" with the
	// official decoration; the error-stack margin (cap+200) keeps message
	// construction alive exactly as upstream. A small cap makes the
	// stack-exhaustion defenses reachable for testing (COR-008's
	// exhaustion fixtures). 0 = the default. Negative panics.
	MaxStackSlots int

	// MaxCCalls caps the nested non-yieldable C-call chain of every thread
	// — the official LUAI_MAXCCALLS (llimits.h:255) that the default (200)
	// mirrors. The cap is also the guard against Go-stack overflow in the
	// native→Lua→native recursion: exhaustion raises the official
	// "C stack overflow" (and "error in error handling" past the ceiling,
	// the official leak caliber). 0 = the default. Negative panics.
	MaxCCalls int

	// MaxCoroutines caps the live coroutines of the group — created and
	// not yet finished. Creation at the cap raises "too many active
	// coroutines" (the lcorolib message house style), decorated and
	// catchable. A slot frees when the coroutine finishes: normal
	// completion, error death, close (coroutine.close / CloseThread), or
	// reclamation by the Lua GC (the official reclaims unanchored threads —
	// the g03/f13 goldens — and the sweep releases the slot).
	//
	// Note the enforcement shape: the cap gates CREATION, not the loop
	// around it — a script that pcall-wraps coroutine.create in a tight
	// loop catches the error and retries forever unless an instruction
	// budget bounds the spinning (ADR-0010's combination story).
	// 0 = unlimited (the default). Negative panics.
	MaxCoroutines int

	// MemoryBudget caps the group's cumulative Lua-managed allocation in
	// bytes. The counter charges at every object Link event (eager: table
	// join/wrap, upvalue birth, userdata, thread; lazy-net: objects the
	// collector first sights) and at the table-growth deltas; it never
	// decreases, so reclamation cannot restore capacity. Enforcement
	// projects the estimate at the user-driven chokepoints (the VM's table
	// and closure birth, the string constructions — concat, rep, format,
	// gsub — and the thread birth) against the ceiling; past it the run
	// aborts with "memory budget exhausted" (decorated with the official
	// chunk:line caliber, typed cause *runtime.BudgetError — errors.As
	// reaches the kind and the ceiling; the table-growth channel carries
	// the message without the typed cause, registered).
	//
	// The exhaustion is PERSISTENT like the instruction budget: the
	// counter never decreases, so catching the error does not restore
	// capacity — a script that swallows it still dies at its next probe.
	// A host that needs more work mints a fresh State.
	//
	// Boundary (ADR-0010): the budget bounds the Lua layer's accounting
	// caliber (the estimated object sizes), not the Go runtime's own
	// consumption (the collector's nets, Go-side buffers, host memory);
	// the calibers are registered in docs/compatibility/security.md.
	// 0 = off (the default). Negative panics.
	MemoryBudget int64

	// MaxStringLen caps the length of a single string in bytes — source
	// string tokens (the lexer checks at token completion; the scan itself
	// is bounded by the source size) and constructed results (the VM
	// concat, string.rep, string.format, string.gsub — the gate runs
	// before the allocation). Past it the run aborts with "string length
	// budget exhausted".
	//
	// The ceiling is stateless (per construction, never cumulative).
	// Registered exemptions: results derived from an already-bounded
	// subject (string.sub slices) and number coercions (bounded renderings)
	// cannot outgrow the ceiling that bounded their source; Go natives and
	// the host API sit outside the budget (the native boundary).
	// 0 = off (the default). Negative panics.
	MaxStringLen int64

	// MaxTableNodes caps the nodes of a single table — the logical total
	// len(array) + len(hash part). Enforcement runs BEFORE the allocation
	// at the growth chokepoints (the array growth projects the post-growth
	// length plus the surviving hash entries; a hash append counts before
	// the mutation); past it the run aborts with "table capacity budget
	// exhausted" and the table stays exactly as it was (catchable).
	//
	// The ceiling is per-table stateless. Host-owned tables (never joined
	// to the group) are exempt — the native boundary (ADR-0010). The
	// internal array ceiling (the official MAXASIZE caliber, 2^24) fires
	// unconditionally first past it (a registered ordering edge).
	// 0 = off (the default). Negative panics.
	MaxTableNodes int64

	// MaxChunkSize caps the source/bytecode size in bytes at every load
	// entry — load/loadfile/dofile and the CLI: the collected source of
	// the load call, the capped file/stdin reads (the caliber measures the
	// file as read, before the shebang/BOM strip), and the cumulative
	// pumped bytes of the reader protocol whatever the result kind. Past
	// it the load returns the official shape (nil + "chunk size budget
	// exhausted" message), never a Go error. The ceiling is stateless
	// (per load). 0 = off (the default). Negative panics.
	MaxChunkSize int64

	// MaxParseDepth caps the parser recursion depth. 0 selects the
	// official default (the LUAI_MAXCCALLS caliber, 200) whose exhaustion
	// raises the official bare "C stack overflow"; a configured limit
	// other than the default reports the registered bare "parse depth
	// budget exhausted" when it fires (the official depth is a compile-
	// time constant — a configured ceiling is a golua54 extension).
	// Negative panics.
	MaxParseDepth int

	// PatternBudget caps the matcher steps per library operation —
	// string.find, string.match, string.gsub, string.gmatch (and the
	// iterator sequences they drive). Steps charge at the work primitives
	// (a match attempt, a single-character comparison, a balanced-scan
	// byte); the ceiling covers the WHOLE operation: every retry attempt
	// of a find/gsub sweep and the whole iteration sequence of a gmatch
	// generator share one budget (wired at the driver/generator
	// construction, never reset per attempt). Past it the operation
	// reports "pattern complexity budget exhausted" through the library's
	// error channel (decorated and catchable). A literal search (the
	// plain-find fast path) runs no matcher and is exempt.
	// 0 = off (the default). Negative panics.
	PatternBudget int64
}

// WithLimits installs the restricted-mode budgets on the state created by
// NewState (the ADR-0010 restricted-mode entry point:
// lua.NewState(lua.WithLimits(...))). A negative field is a programmer
// error and panics at NewState — the option surface cannot return errors.
// WithContext and the I/O options compose: the cancellation hook and the
// budget cell are separate seams polled at the same gates.
func WithLimits(l Limits) Option {
	return func(c *config) { c.limits = &l }
}
