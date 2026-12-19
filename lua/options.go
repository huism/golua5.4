package lua

import (
	"context"
	"io"
)

// Option configures NewState. Options bind the host I/O channels behind
// the official stdio stand-ins: unset channels keep the process defaults
// (runtime's os.Stdin/os.Stdout/os.Stderr — the official's
// process-global FILE* caliber, STD-007).
type Option func(*config)

type config struct {
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
	ctx    context.Context
	limits *Limits       // WithLimits (SEC-001, ADR-0010): nil = default mode
	caps   *Capabilities // WithCapabilities (SEC-003, ADR-0010): nil = surface inactive
}

// WithContext binds a cancellation context to the state (API-003,
// ADR-0010): when the context is cancelled, the running evaluation aborts
// with an error carrying the context's error as its Go-level cause —
// errors.Is(err, context.Canceled) reaches through the boundary. The
// cancellation is polled at the VM instruction boundary and at native-call
// returns (a non-blocking check: no goroutine is spawned, no goroutine is
// killed — the official has no counterpart machinery to mirror). A nil
// context leaves the state unbound (Context() then reports
// context.Background()).
func WithContext(ctx context.Context) Option {
	return func(c *config) { c.ctx = ctx }
}

// WithStdin redirects the state's standard input.
func WithStdin(r io.Reader) Option {
	return func(c *config) { c.stdin = r }
}

// WithStdout redirects the state's standard output.
func WithStdout(w io.Writer) Option {
	return func(c *config) { c.stdout = w }
}

// WithStderr redirects the state's standard error.
func WithStderr(w io.Writer) Option {
	return func(c *config) { c.stderr = w }
}
