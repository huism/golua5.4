//go:build !windows

package platform

import (
	"io"
	"os"
)

// TextWriter is the identity on POSIX hosts: the glibc/BSD text-mode
// stdio performs no line-ending translation (a '\n' written through a
// text-mode stream reaches the fd as '\n'), so the CLI direct-write
// surface, the io stream's file channels and the State's standard
// channels pass through unchanged. (The Windows arm carries the CRT's
// '\n' -> "\r\n" rendering — textio_windows.go, empirical capture
// 2026-12-21.)
func TextWriter(w io.Writer) io.Writer { return w }

// TextReader is the identity on POSIX hosts (no CRLF folding on input);
// see TextWriter.
func TextReader(r io.Reader) io.Reader { return r }

// BufferedBytes is 0 on POSIX hosts: the identity reader carries no
// conversion buffer (the ftell adjustment is Windows-only).
func BufferedBytes(_ io.Reader) int { return 0 }

// TextioAsFile is the direct assertion on POSIX hosts: the identity
// TextReader/TextWriter leave the underlying value untouched, so the
// seek path's unwrap sees the *os.File itself.
func TextioAsFile(v any) (*os.File, bool) {
	f, ok := v.(*os.File)
	return f, ok
}
