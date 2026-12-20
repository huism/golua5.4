package lua

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/huism/golua54/internal/runtime"
)

// State is an embedded Lua state — the official lua_State mirror (ADR-0006).
// It is owned by a single goroutine; multiple independent States may run
// in parallel (doc.go). Build one with NewState — the zero State is not
// usable.
type State struct {
	L      *runtime.State
	closed bool

	// ctx is the cancellation context bound by WithContext (nil when
	// unbound). Coroutine views share the creator's context: the interrupt
	// hook polls it, so a cancellation surfaces in coroutines exactly as in
	// the owner (ADR-0010's "context cancellation runs through the
	// native-call contract").
	ctx context.Context
}

// NewState builds a state. Host I/O channels default to the process's
// os.Stdin/os.Stdout/os.Stderr; Options override individual channels.
// Resource limits attach here via WithLimits (SEC-001, ADR-0010's
// restricted-mode entry); SEC-002 extends the Limits family with the
// resource budgets (memory, string, table, parse depth, pattern, chunk).
func NewState(opts ...Option) *State {
	// The recursive VM's guard-first invariant needs the raised goroutine
	// stack ceiling before any user code runs (stack.go; ADR-0008's
	// "而非 Go 栈真实溢出" rule).
	raiseVMGoStackCeiling()
	c := config{}
	for _, o := range opts {
		o(&c)
	}
	L := runtime.NewState()
	if c.stdin != nil || c.stdout != nil || c.stderr != nil {
		in, out, errOut := L.Stdin(), L.Stdout(), L.Stderr()
		if c.stdin != nil {
			in = c.stdin
		}
		if c.stdout != nil {
			out = c.stdout
		}
		if c.stderr != nil {
			errOut = c.stderr
		}
		L.SetStreams(in, out, errOut)
	}
	if c.limits != nil {
		// SEC-001 (ADR-0010's restricted-mode entry): validate at the
		// option surface — a negative field is a programmer error and the
		// option cannot return one. The ceilings then install on the main
		// thread before any user code runs; coroutines inherit them
		// through the group (newState).
		if c.limits.InstructionBudget < 0 {
			panic("golua54: WithLimits: InstructionBudget must not be negative")
		}
		if c.limits.MaxStackSlots < 0 {
			panic("golua54: WithLimits: MaxStackSlots must not be negative")
		}
		if c.limits.MaxCCalls < 0 {
			panic("golua54: WithLimits: MaxCCalls must not be negative")
		}
		if c.limits.MaxCoroutines < 0 {
			panic("golua54: WithLimits: MaxCoroutines must not be negative")
		}
		// SEC-002: the resource-budget family (ADR-0010's budget table
		// second row) — the same programmer-error contract.
		if c.limits.MemoryBudget < 0 {
			panic("golua54: WithLimits: MemoryBudget must not be negative")
		}
		if c.limits.MaxStringLen < 0 {
			panic("golua54: WithLimits: MaxStringLen must not be negative")
		}
		if c.limits.MaxTableNodes < 0 {
			panic("golua54: WithLimits: MaxTableNodes must not be negative")
		}
		if c.limits.MaxChunkSize < 0 {
			panic("golua54: WithLimits: MaxChunkSize must not be negative")
		}
		if c.limits.MaxParseDepth < 0 {
			panic("golua54: WithLimits: MaxParseDepth must not be negative")
		}
		if c.limits.PatternBudget < 0 {
			panic("golua54: WithLimits: PatternBudget must not be negative")
		}
		L.ApplyLimits(runtime.Limits{
			InstructionBudget: c.limits.InstructionBudget,
			MaxStackSlots:     c.limits.MaxStackSlots,
			MaxCCalls:         c.limits.MaxCCalls,
			MaxCoroutines:     c.limits.MaxCoroutines,
			MemoryBudget:      c.limits.MemoryBudget,
			MaxStringLen:      c.limits.MaxStringLen,
			MaxTableNodes:     c.limits.MaxTableNodes,
			MaxChunkSize:      c.limits.MaxChunkSize,
			MaxParseDepth:     c.limits.MaxParseDepth,
			PatternBudget:     c.limits.PatternBudget,
		})
	}
	if c.caps != nil {
		// SEC-003 (ADR-0010's capability surface): the same
		// programmer-error contract as the limits — a format-invalid
		// entry panics at the option surface, which cannot return one.
		for _, lib := range c.caps.DisabledLibs {
			switch lib {
			case "io", "os", "debug", "package":
			default:
				panic("golua54: WithCapabilities: DisabledLibs: " + strconv.Quote(lib) +
					" is not wholesale-trimmable (the set is io/os/debug/package)")
			}
		}
		for _, fn := range c.caps.DisabledFuncs {
			lib, name, ok := strings.Cut(fn, ".")
			if !ok || name == "" || strings.Contains(name, ".") || !trimmableLibName(lib) {
				panic("golua54: WithCapabilities: DisabledFuncs: " + strconv.Quote(fn) +
					" is not a qualified <lib>.<fn> name over the trimmable set (io/os/debug/package/_G)")
			}
		}
		roots := make([]string, 0, len(c.caps.FileRoots))
		for _, root := range c.caps.FileRoots {
			if root == "" {
				panic("golua54: WithCapabilities: FileRoots: empty entry")
			}
			abs, err := filepath.Abs(root)
			if err != nil {
				panic("golua54: WithCapabilities: FileRoots: " + strconv.Quote(root) + ": " + err.Error())
			}
			roots = append(roots, abs)
		}
		// The policy installs before any user code (the option's presence
		// activates the surface — the zero value is the ADR's default
		// posture: process spawning off, env reads on, no jail, no
		// trims). Coroutines inherit through the group (newState).
		L.ApplyCapabilities(runtime.Capabilities{
			DisabledLibs:      c.caps.DisabledLibs,
			DisabledFuncs:     c.caps.DisabledFuncs,
			AllowProcessSpawn: c.caps.AllowProcessSpawn,
			DisableEnvRead:    c.caps.DisableEnvRead,
			FileRoots:         roots,
		})
	}
	s := &State{L: L, ctx: c.ctx}
	if c.ctx != nil {
		// ADR-0006/ADR-0010: ctx cancellation maps to a VM error — the
		// interrupt hook polls the context at the instruction boundary and
		// the native-call return (a non-blocking select: the hook runs
		// inside the VM loop with no protection boundary around it). The
		// cancelled run surfaces as a *lua.Error carrying the context's
		// error as its Go-level cause, so errors.Is(err, context.Canceled)
		// reaches through the boundary. No goroutine is killed (the
		// official has no such machinery to mirror).
		L.SetInterrupt(func() error {
			select {
			case <-c.ctx.Done():
				return c.ctx.Err()
			default:
				return nil
			}
		})
	}
	return s
}

// Context returns the cancellation context bound to this state with
// WithContext — context.Background() when the state is unbound. Coroutine
// views share the creator's context.
func (s *State) Context() context.Context {
	if s.ctx == nil {
		return context.Background()
	}
	return s.ctx
}

// viewOf returns the State view of a runtime thread reached through s's
// group: the owner itself when L == s.L (identity preserved), otherwise a
// fresh handle sharing s's cancellation context. Native functions
// registered on s receive the view of the thread they run on, so a GoFunc
// invoked inside a coroutine body acts on the coroutine's own stack
// (Yield/Resume/IsYieldable).
func (s *State) viewOf(L *runtime.State) *State {
	if L == s.L {
		return s
	}
	return &State{L: L, ctx: s.ctx}
}

// Close tears the state down — the official lua_close mirror
// (runtime.State.CloseState: the CallInfo list unwinds to the base
// sentinel, the protected <close> pass runs, the stack empties, every
// object is freed). It is idempotent: a second Close is a no-op, so
// defer s.Close() is safe alongside explicit closes. Post-close behavior
// is defined (doc.go): mutating operations return ErrStateClosed; queries
// answer with the empty-state values.
//
// On the MAIN handle Close tears the whole group down — the official
// lua_close caliber (lstate.c:424-428: every object of the state rides
// one group, so closing the main thread frees every coroutine too). The
// coroutine handles of a torn-down group are then dead: the host must not
// use them (the official leaves use-after-lua_close undefined; golua54's
// runtime drops the dead references, so nothing is physically corrupted,
// but running freed objects is not defined behavior — doc.go's lifecycle
// section).
//
// On a COROUTINE handle Close marks only that handle (registered
// deviation, doc.go / ADR-0006 R3): the official redirects to the main
// thread and frees the whole group from any handle — but golua54's
// per-handle defined-behavior promise (post-close operations answer with
// the empty-state values, never a panic) cannot propagate the closed
// flag to sibling handles (there is no handle registry), and tearing the
// group down from a coroutine handle would leave the main handle and
// every sibling operating on an inert runtime. The coroutine's lifetime
// is otherwise managed: unanchored it is reclaimed like any object (the
// official reclaims every unanchored thread), anchored it lives as long
// as its anchor, and CloseThread is the explicit release that runs a
// suspended coroutine's <close> variables.
func (s *State) Close() {
	if s.closed {
		return
	}
	s.closed = true
	if !s.L.IsMain() {
		return // coroutine handle: mark only (registered deviation above)
	}
	s.L.CloseState()
}
