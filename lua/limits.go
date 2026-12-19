package lua

// Limits configures the restricted-mode budgets of a State (SEC-001,
// ADR-0010's budget table). golua54 runs in two modes: the DEFAULT
// COMPATIBILITY mode — every field zero, the official Lua 5.4.9 behavior
// with no budget machinery in the hot path (each gate is one nil check,
// ADR-0010's near-zero-overhead promise) — and the RESTRICTED mode, which
// WithLimits installs on the main thread before any user code runs.
//
// A budget is a GROUP property: the instruction countdown and the live-
// coroutine count are shared by every coroutine the group spawns (the
// cancellation caliber — a resume spends its creator's budget), while the
// stack and C-call ceilings apply to every thread. The official Lua has
// no counterpart machinery: upstream carries no budgets at all, and its
// compile-time ceilings (LUAI_MAXSTACK, LUAI_MAXCCALLS) are mirrored here
// as the defaults the fields replace.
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
