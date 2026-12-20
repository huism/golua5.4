package runtime

import (
	"strconv"
	"sync/atomic"

	"github.com/huism/golua54/internal/gc"
)

// Limits is the runtime mirror of the public lua.Limits (SEC-001/SEC-002,
// ADR-0010's restricted-mode budget table): every field is a ceiling;
// zero (the default) leaves the budget off — the dimension falls back to
// the official constant (MaxStack, MaxCCalls, parse depth) or to no limit
// at all. Negative values are programmer errors: ApplyLimits panics on
// them.
//
// The budget is a GROUP property, not a per-thread one: the instruction
// budget counts dispatches across every thread of the group (a coroutine
// resume spends the same pool as its creator — the budget bounds total
// work, and ADR-0010's cancellation caliber runs group-wide through the
// shared interrupt cell), and the live-coroutine count tracks every
// coroutine the group spawns, whenever it was created. The official Lua
// has no counterpart: upstream carries no budget machinery at all
// (luaconf.h's LUAI_MAXSTACK / LUAI_MAXCCALLS are compile-time ceilings
// that golua54 mirrors as the defaults here).
type Limits struct {
	// InstructionBudget caps the total VM instruction dispatches of the
	// group. The count decrements at the instruction-boundary gate before
	// each dispatch; on exhaustion the run aborts with a *BudgetError
	// (a Lua error, catchable — but persistent: it re-fires at the next
	// check, so pcall cannot restore execution capacity). 0 = unlimited.
	InstructionBudget int64
	// MaxStackSlots caps the usable stack slots of every thread — the
	// official LUAI_MAXSTACK (luaconf.h:749). Exhaustion raises the
	// official "stack overflow" (decoration caliber unchanged). 0 = the
	// default (MaxStack); a positive cap below BasicStackSize (the state's
	// birth allocation, 2×MinStack) panics — it would leave the stack
	// beyond the cap from birth.
	MaxStackSlots int
	// MaxCCalls caps the nested non-yieldable C-call chain of every
	// thread — the official LUAI_MAXCCALLS (llimits.h:255). Exhaustion
	// raises the official "C stack overflow". 0 = the default (MaxCCalls).
	MaxCCalls int
	// MaxCoroutines caps the live (created, unfinished) coroutines of the
	// group. Creation at the cap raises "too many active coroutines" (the
	// lcorolib message house style). A slot frees when the coroutine
	// finishes (normal completion, error death, close) or is reclaimed by
	// the Lua GC (the sweep releases the slot — the official reclaims
	// unanchored threads, g03 golden). 0 = unlimited.
	MaxCoroutines int
	// MemoryBudget caps the cumulative Lua-managed allocation bytes of the
	// group (SEC-002, ADR-0004's estimate caliber): every accounted
	// allocation — the Link events (eager creation and the lazy net
	// alike) plus the table-growth deltas — charges its estimated size to
	// the shared counter, and the user-driven allocation chokepoints probe
	// the projection before committing the memory. Exhaustion raises
	// "memory budget exhausted" and is PERSISTENT like the instruction
	// countdown: the counter never decreases, so GC reclamation and pcall
	// alike cannot restore capacity. 0 = unlimited. Negative panics.
	MemoryBudget int64
	// MaxStringLen caps the length in bytes of a single string built at a
	// State-aware construction chokepoint (the VM concat, the string
	// library producers, the lexer's string tokens). Exhaustion raises
	// "string length budget exhausted". Strings built inside Go natives
	// are outside the caliber (ADR-0010's native boundary — the host
	// manages the Go side). 0 = unlimited. Negative panics.
	MaxStringLen int64
	// MaxTableNodes caps the node count of a single table — the logical
	// total len(array) + len(hkeys) (dead hash entries occupy node slots
	// and count). Growth beyond the cap raises "table capacity budget
	// exhausted" at the growth chokepoint, before the memory is
	// committed. The unconditional internal array ceiling (maxArrayCap,
	// the official MAXASIZE caliber) still fires beyond it. 0 =
	// unlimited. Negative panics.
	MaxTableNodes int64
	// MaxChunkSize caps the source/bytecode length in bytes at the load
	// entries (load/loadstring/loadfile/dofile, the reader pump and the
	// CLI's script reads). Overflow raises "chunk size budget exhausted"
	// on the official load error channel (the nil+message shape). 0 =
	// unlimited. Negative panics.
	MaxChunkSize int64
	// MaxParseDepth caps the parser's recursion nesting (expressions,
	// blocks, function bodies — the official enterlevel guard sites).
	// The default mirrors the official LUAI_MAXCCALLS guard (200,
	// "C stack overflow"); a configured cap raises "parse depth budget
	// exhausted" at the configured depth, on the load error channel. 0 =
	// the default. Negative panics.
	MaxParseDepth int
	// PatternBudget caps the matcher steps of one string-library pattern
	// operation (find/match/gsub/gmatch): every Match entry, every
	// per-character singleMatch test and every %b balance scan charges
	// one step. Exhaustion raises "pattern complexity budget exhausted"
	// — distinct from the official recursion guard's "pattern too
	// complex", which the depth budget (maxCCalls) still mirrors. 0 =
	// unlimited. Negative panics.
	PatternBudget int64
}

// budgetCell is the group-shared budget storage (SEC-001, ADR-0010): one
// cell per group, created by ApplyLimits on the main thread and inherited
// by every coroutine through newState — the same group-sharing pattern as
// the interrupt cell and gc.Group. The cell is nil unless a budget is
// configured: CheckBudget is then a single nil check (ADR-0010's
// near-zero-overhead default mode — the branch is perfectly predicted and
// no counter is touched).
type budgetCell struct {
	// instrLimit is the configured InstructionBudget (immutable after
	// ApplyLimits — reported on the BudgetError so the host can read the
	// ceiling through errors.As without tracking the countdown).
	instrLimit int64
	// instrLeft is the remaining dispatch count. It decrements before
	// every instruction-boundary dispatch and fires when it goes negative,
	// so a budget of N lets exactly N dispatches run. It keeps decreasing
	// after firing (the exhausted state re-fires persistently); the
	// monotone drift cannot overflow int64 in any realistic run.
	instrLeft atomic.Int64
	// coroLimit is the configured MaxCoroutines cap (immutable after
	// ApplyLimits; 0 = unlimited).
	coroLimit int64
	// coroLive is the live-coroutine count: incremented at NewThread,
	// released on the first permanent finish of the thread — normal
	// completion, error death, close (ResetThread), or Lua-GC reclamation
	// (sweepOnDead). The per-State threadCounted bool makes the release
	// idempotent: a thread holds at most one slot.
	coroLive atomic.Int64

	// --- SEC-002 per-operation caps (immutable after ApplyLimits; the
	// memory and table-node dimensions live on gc.Group — the table
	// package reads them there) ---

	// stringLen is the configured MaxStringLen (0 = unlimited).
	stringLen int64
	// chunkLimit is the configured MaxChunkSize (0 = unlimited).
	chunkLimit int64
	// parseDepth is the configured MaxParseDepth (0 = the official
	// default, 200).
	parseDepth int
	// patternBudget is the configured PatternBudget (0 = unlimited).
	patternBudget int64
}

// BudgetKind classifies a BudgetError. SEC-001 ships the instruction
// budget; SEC-002 extends the enum with the resource budgets (memory,
// string length, table capacity, chunk size, parse depth, pattern
// complexity). The table-package dimensions (table capacity, the memory
// delta at table growth) travel the table.Error message channel instead
// — the table package cannot import runtime (the cycle) — so their Kind
// is not typed at the raise site; the registered message is the contract
// (docs/compatibility/security.md).
type BudgetKind int

const (
	// BudgetInstruction is the VM instruction-dispatch budget.
	BudgetInstruction BudgetKind = iota + 1
	// BudgetMemory is the cumulative Lua-managed allocation budget.
	BudgetMemory
	// BudgetStringLen is the single-string length ceiling.
	BudgetStringLen
	// BudgetTableNodes is the single-table node ceiling. (Raised through
	// the table.Error channel — see the type doc.)
	BudgetTableNodes
	// BudgetChunkSize is the source/bytecode length ceiling.
	BudgetChunkSize
	// BudgetParseDepth is the parser recursion-nesting ceiling.
	BudgetParseDepth
	// BudgetPattern is the per-operation matcher-step budget. (The
	// pattern engine reports through MatchState.Err — the message channel;
	// the drivers surface it as a Lua error.)
	BudgetPattern
)

// BudgetError is the typed error a budget exhaustion raises (ADR-0008's
// cause channel: the *Error surfacing through the protection boundary
// carries it, so errors.As reaches the kind and the configured ceiling).
// The Lua-visible message is golua54's own — the official has no budget
// machinery to mirror — and is registered in
// docs/compatibility/security.md.
type BudgetError struct {
	Kind  BudgetKind
	Limit int64
}

// BudgetMessage renders the registered Lua-visible message of a kind. The
// raise paths carry a *BudgetError and render it through Error(); the
// value-channel paths (the loader's chunk rejection) cannot carry a typed
// error across their package boundary and quote this instead — one
// wording, one source of truth.
func BudgetMessage(kind BudgetKind) string {
	return (&BudgetError{Kind: kind}).Error()
}

func (e *BudgetError) Error() string {
	switch e.Kind {
	case BudgetInstruction:
		return "instruction budget exhausted"
	case BudgetMemory:
		return "memory budget exhausted"
	case BudgetStringLen:
		return "string length budget exhausted"
	case BudgetTableNodes:
		return "table capacity budget exhausted"
	case BudgetChunkSize:
		return "chunk size budget exhausted"
	case BudgetParseDepth:
		return "parse depth budget exhausted"
	case BudgetPattern:
		return "pattern complexity budget exhausted"
	default:
		return "resource budget exhausted (kind " + strconv.Itoa(int(e.Kind)) + ")"
	}
}

// ApplyLimits installs the restricted-mode budgets on this thread's group
// (the lua.WithLimits entry point calls it on the main thread before any
// user code runs; coroutines created afterwards inherit the cell and the
// per-thread ceilings through newState). A negative field is a programmer
// error and panics — the option surface cannot return errors.
func (L *State) ApplyLimits(limits Limits) {
	if limits.InstructionBudget < 0 {
		panic("golua54: negative InstructionBudget limit")
	}
	if limits.MaxStackSlots < 0 {
		panic("golua54: negative MaxStackSlots limit")
	}
	if limits.MaxStackSlots > 0 && limits.MaxStackSlots < BasicStackSize {
		// The state allocates BasicStackSize slots at birth (2×MinStack —
		// the frame machinery's headroom): a cap below it would leave the
		// stack "beyond the cap" from the start, and every grow would take
		// the already-handling-overflow arm ("error in error handling")
		// instead of the official "stack overflow".
		panic("golua54: MaxStackSlots below the minimum stack size (" +
			strconv.Itoa(BasicStackSize) + ")")
	}
	if limits.MaxCCalls < 0 {
		panic("golua54: negative MaxCCalls limit")
	}
	if limits.MaxCoroutines < 0 {
		panic("golua54: negative MaxCoroutines limit")
	}
	if limits.MemoryBudget < 0 {
		panic("golua54: negative MemoryBudget limit")
	}
	if limits.MaxStringLen < 0 {
		panic("golua54: negative MaxStringLen limit")
	}
	if limits.MaxTableNodes < 0 {
		panic("golua54: negative MaxTableNodes limit")
	}
	if limits.MaxChunkSize < 0 {
		panic("golua54: negative MaxChunkSize limit")
	}
	if limits.MaxParseDepth < 0 {
		panic("golua54: negative MaxParseDepth limit")
	}
	if limits.PatternBudget < 0 {
		panic("golua54: negative PatternBudget limit")
	}
	if limits.MaxStackSlots > 0 {
		L.maxStack = limits.MaxStackSlots
	}
	if limits.MaxCCalls > 0 {
		L.maxCCalls = limits.MaxCCalls
	}
	// SEC-002: the memory and table-node ceilings live on the group (the
	// table package and the Link path read them there — the group is the
	// shared object both can reach without a runtime import).
	if limits.MemoryBudget > 0 {
		L.gc.MemLimit = limits.MemoryBudget
	}
	if limits.MaxTableNodes > 0 {
		L.gc.TableNodeLimit = limits.MaxTableNodes
	}
	if limits.InstructionBudget > 0 || limits.MaxCoroutines > 0 ||
		limits.MemoryBudget > 0 || limits.MaxStringLen > 0 ||
		limits.MaxTableNodes > 0 || limits.MaxChunkSize > 0 ||
		limits.MaxParseDepth > 0 || limits.PatternBudget > 0 {
		cell := &budgetCell{
			instrLimit:    limits.InstructionBudget,
			coroLimit:     int64(limits.MaxCoroutines),
			stringLen:     int64(limits.MaxStringLen),
			chunkLimit:    limits.MaxChunkSize,
			parseDepth:    limits.MaxParseDepth,
			patternBudget: limits.PatternBudget,
		}
		cell.instrLeft.Store(limits.InstructionBudget)
		L.budget = cell
		// instrLeft is only armed when the instruction budget is
		// configured: a coroutine-cap-only cell (InstructionBudget == 0 —
		// unlimited) must not countdown, or every dispatch would fire.
		// CheckBudget gates the countdown on instrLimit > 0.
	}
}

// --- SEC-002 ceiling readers (the consumers outside runtime read the
// configured ceiling through these; 0 = unlimited / the default) ---

// StringLenLimit returns the configured single-string ceiling in bytes.
func (L *State) StringLenLimit() int64 {
	if L.budget == nil {
		return 0
	}
	return L.budget.stringLen
}

// ChunkSizeLimit returns the configured source/bytecode ceiling in bytes.
func (L *State) ChunkSizeLimit() int64 {
	if L.budget == nil {
		return 0
	}
	return L.budget.chunkLimit
}

// ParseDepthLimit returns the configured parser nesting ceiling (0 = the
// official default, 200).
func (L *State) ParseDepthLimit() int {
	if L.budget == nil {
		return 0
	}
	return L.budget.parseDepth
}

// PatternStepLimit returns the configured per-operation matcher-step
// budget.
func (L *State) PatternStepLimit() int64 {
	if L.budget == nil {
		return 0
	}
	return L.budget.patternBudget
}

// MemoryCeiling returns the group's cumulative memory budget in bytes
// (0 = off — the default). The ceiling lives on the group (every thread
// of the group shares one counter and one cap), not on the budget cell.
// The probe sites gate their estimate computation on it (the SEC-001
// HasBudget discipline — default mode pays one branch, no arithmetic).
func (L *State) MemoryCeiling() int64 {
	return L.gc.MemLimit
}

// CheckMemory probes the cumulative memory budget (SEC-002) at a
// user-driven allocation chokepoint: the projection (charged bytes +
// the estimate of the allocation about to happen) against the configured
// ceiling. Exhaustion raises "memory budget exhausted" through the
// budget family's decoration caliber (raiseInterrupt — the frame
// addInfo arm plus the errfunc mechanism) with the typed cause. The
// probe is persistent by construction: the counter never decreases, so
// catching the error does not restore capacity. With no ceiling
// configured (the default mode) it is a single field test.
func (L *State) CheckMemory(estimate int64) error {
	g := L.gc
	if g.MemLimit <= 0 {
		return nil
	}
	if g.MemoryUsed()+estimate > g.MemLimit {
		return L.raiseInterrupt(&BudgetError{Kind: BudgetMemory, Limit: g.MemLimit})
	}
	return nil
}

// CheckStringBuild probes both string dimensions at a State-aware
// string-construction chokepoint (SEC-002): the single-string ceiling
// against n, then the cumulative memory budget against the fresh-object
// estimate — sizeOfObject's string caliber (object base + n bytes). The
// charge itself rides the Link path (the lazy net at first GC sighting);
// the probe keeps the projection honest at construction time.
func (L *State) CheckStringBuild(n int64) error {
	if b := L.budget; b != nil && b.stringLen > 0 && n > b.stringLen {
		return L.raiseInterrupt(&BudgetError{Kind: BudgetStringLen, Limit: b.stringLen})
	}
	return L.CheckMemory(gc.SizeObjectBase + n)
}

// CheckNewThreadMemory probes the memory budget for a fresh coroutine
// (SEC-002) — the creation entries (cocreate, CreateNative, the public
// CreateThread) call it beside CheckCoroutineLimit, before NewThread.
// The estimate is the full birth-thread charge threadGCSize makes at
// Link: object base + State estimate + the birth stack allocation
// (BasicStackSize slots) — the same caliber as the string probe's
// fresh-object estimate.
func (L *State) CheckNewThreadMemory() error {
	return L.CheckMemory(int64(gc.SizeObjectBase + stateBase + BasicStackSize*gcValueSize))
}

// HasBudget reports whether the group's budget cell exists — the
// default-mode gate's inlinable test. CheckBudget itself carries the
// raise path and does not inline, so the VM dispatch loop gates the call
// behind this field test: default mode then pays one perfectly-predicted
// branch per dispatch (ADR-0010's near-zero-overhead promise), and the
// countdown call runs only in restricted mode.
func (L *State) HasBudget() bool { return L.budget != nil }

// CheckBudget is the instruction-boundary budget gate (SEC-001,
// ADR-0010's "VM dispatch counting" mechanism), polled by the VM loop at
// the same point as CheckInterrupt — before each dispatch, after the pc
// bounds check and before the trace gate (behind the HasBudget test —
// the VM skips the call entirely with no cell configured). With no cell
// it is a single nil check; with a cell it decrements the shared
// countdown and raises the exhaustion error when the budget runs out.
//
// The raise reuses raiseInterrupt's decoration and errfunc machinery: a
// BudgetError is not an InterruptedError, so it takes the frame-decoration
// arm (the official chunk:line caliber through addInfo) and keeps its
// typed Go cause (ADR-0008). The error is persistent — the cell is NOT
// cleared on firing (unlike the one-shot InterruptedError sentinel, whose
// reset mirrors lstop, lua.c:123-124): an exhausted budget re-fires at
// the next check point, so catching the error with pcall does not restore
// execution capacity. That is the enforcement semantics — the budget
// bounds total work, and a host that needs more mints a fresh State.
func (L *State) CheckBudget() error {
	b := L.budget
	if b == nil {
		return nil
	}
	if b.instrLimit <= 0 {
		// Unlimited instruction budget — the cell exists for the
		// coroutine cap; no countdown runs.
		return nil
	}
	if b.instrLeft.Add(-1) >= 0 {
		return nil
	}
	return L.raiseInterrupt(&BudgetError{Kind: BudgetInstruction, Limit: b.instrLimit})
}

// StackLimit reports the usable stack-slot cap of this thread — the
// configured MaxStackSlots or the official default (MaxStack). Consumers
// that pre-check against the ceiling (stdlib/string's pack) read the
// thread's own limit instead of the constant.
func (L *State) StackLimit() int { return L.maxStack }

// CheckCoroutineLimit enforces the live-coroutine cap at the creation
// entry points (the stdlib cocreate body and the public CreateThread):
// at the cap it raises "too many active coroutines" through the official
// decoration caliber (raiseRunError — chunk:line of the creating frame),
// catchable like every Lua error. The caller creates the thread only
// after this returns nil; NewThread takes the slot.
func (L *State) CheckCoroutineLimit() error {
	b := L.budget
	if b == nil || b.coroLimit == 0 {
		return nil
	}
	if b.coroLive.Load() >= b.coroLimit {
		return L.raiseRunError("too many active coroutines")
	}
	return nil
}

// takeCoroutineSlot records the new thread in the group's live count
// (NewThread calls it; the per-State bool makes the matching release
// idempotent — a thread holds at most one slot until it finishes or is
// reclaimed).
func (L *State) takeCoroutineSlot() {
	if L.budget == nil {
		return
	}
	L.budget.coroLive.Add(1)
	L.threadCounted = true
}

// releaseThreadCount frees the thread's live-coroutine slot — called on
// every permanent finish transition (resume's completion and error-death
// branches, ResetThread's close, and the GC sweep's luaE_freethread
// mirror). The bool guard makes repeat calls no-ops: a completed-then-
// closed thread releases once, at its first finish.
func (L *State) releaseThreadCount() {
	if !L.threadCounted {
		return
	}
	L.threadCounted = false
	if L.budget != nil {
		L.budget.coroLive.Add(-1)
	}
}
