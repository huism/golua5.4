//go:build windows

package platform

import "io"

// TextWriter wraps w so that every '\n' byte written through it reaches
// the underlying writer as the host's text-mode line ending — on
// Windows the MSVC CRT's text-mode stdio renders '\n' as "\r\n"
// (empirical capture 2026-12-21, the MSVC-built official reference:
// io.write/print/stderr all answer CRLF through a redirected stdout,
// and even luac's BINARY stdout dump rides the text-mode stream — the
// official quirk adds '\r' bytes to the dump, mirrored verbatim per
// the project's 逐字移植 discipline). The CLI's direct-write surface
// (cmd/luac's listing/banner/messages/dump) and the io stream's
// file-backed host channels consume this channel; the translation is
// the identity on POSIX hosts (textio_other.go).
//
// The writer is stateless per Write call: a '\r\n' pair already in p
// passes through as-is (the CRT converts only lone '\n' — a caller
// feeding pre-formed CRLF gets CRLF, matching the official's fwrite
// path byte-for-byte).
func TextWriter(w io.Writer) io.Writer {
	if w == nil {
		return nil
	}
	return &textWriter{w: w}
}

type textWriter struct{ w io.Writer }

func (t *textWriter) Write(p []byte) (int, error) {
	// Worst case: every byte is a '\n' -> 2x. One allocation per call,
	// no growth — the CLI write surface is small and call-shaped.
	buf := make([]byte, 0, 2*len(p))
	for i := 0; i < len(p); i++ {
		if p[i] == '\n' {
			buf = append(buf, '\r')
		}
		buf = append(buf, p[i])
	}
	if _, err := t.w.Write(buf); err != nil {
		return 0, err
	}
	return len(p), nil // io.Writer semantics: bytes consumed from p
}

// TextReader wraps r so that a "\r\n" pair read through it answers the
// lone '\n' — the CRT text-mode stdin rendering (a file/pipe opened in
// text mode folds CRLF to LF on input; a lone '\r' passes through).
// The pair may straddle Read calls: the '\r' ending a chunk arms the
// drop of a leading '\n' in the next. Consumed by the REPL/LoadStdin
// host-channel wiring; the io stream layer carries its own conversion
// state (the Stream read path).
func TextReader(r io.Reader) io.Reader {
	if r == nil {
		return nil
	}
	return &textReader{r: r}
}

type textReader struct {
	r         io.Reader
	pendingCR bool // the previous chunk ended with '\r'
}

func (t *textReader) Read(p []byte) (int, error) {
	for {
		n, err := t.r.Read(p)
		if n == 0 {
			return 0, err
		}
		// A pair straddling chunks: drop the leading '\n'.
		if t.pendingCR {
			t.pendingCR = false
			if p[0] == '\n' {
				copy(p[:n-1], p[1:n])
				n--
				if n == 0 {
					continue // the chunk was exactly the pair's tail — read on
				}
			}
		}
		t.pendingCR = p[n-1] == '\r'
		return n, err
	}
}
