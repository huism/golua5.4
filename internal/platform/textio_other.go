//go:build !windows

package platform

import "io"

// TextWriter is the identity on POSIX hosts: the glibc/BSD text-mode
// stdio performs no line-ending translation (a '\n' written through a
// text-mode stream reaches the fd as '\n'), so the CLI direct-write
// surface and the io stream's host channels pass through unchanged.
// (The Windows arm carries the CRT's '\n' -> "\r\n" rendering —
// textio_windows.go, empirical capture 2026-12-21.)
func TextWriter(w io.Writer) io.Writer { return w }

// TextReader is the identity on POSIX hosts (no CRLF folding on input);
// see TextWriter.
func TextReader(r io.Reader) io.Reader { return r }
