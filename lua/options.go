package lua

import "io"

// Option configures NewState. Options bind the host I/O channels behind
// the official stdio stand-ins: unset channels keep the process defaults
// (runtime's os.Stdin/os.Stdout/os.Stderr — the official's
// process-global FILE* caliber, STD-007).
type Option func(*config)

type config struct {
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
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
