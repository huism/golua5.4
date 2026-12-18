package lua

import "golua54/internal/runtime"

// State is an embedded Lua state — the official lua_State mirror (ADR-0006).
// It is owned by a single goroutine; multiple independent States may run
// in parallel (doc.go). Build one with NewState — the zero State is not
// usable.
type State struct {
	L      *runtime.State
	closed bool
}

// NewState builds a state. Host I/O channels default to the process's
// os.Stdin/os.Stdout/os.Stderr; Options override individual channels.
// Resource limits (ADR-0010) attach here in a later Phase 10 task
// (SEC-001/SEC-002).
func NewState(opts ...Option) *State {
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
	return &State{L: L}
}

// Close tears the state down — the official lua_close mirror
// (runtime.State.CloseState: the CallInfo list unwinds to the base
// sentinel, the protected <close> pass runs, the stack empties, every
// object is freed). It is idempotent: a second Close is a no-op, so
// defer s.Close() is safe alongside explicit closes. Post-close behavior
// is defined (doc.go): mutating operations return ErrStateClosed; queries
// answer with the empty-state values.
func (s *State) Close() {
	if s.closed {
		return
	}
	s.closed = true
	s.L.CloseState()
}
