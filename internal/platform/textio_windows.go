//go:build windows

package platform

// The CRT text-mode stdio conversion (empirical captures, the MSVC-built
// official reference, 2026-12-21 — probes ps7/ps8/tw1/tw2/cr3/cr4/cr5):
// the official's fopen/_popen text modes (the default without 'b') fold
// "\r\n" -> "\n" on input and render "\n" -> "\r\n" on output; a 'b' in
// the mode grammar selects the binary arm (raw both directions). The
// 't' suffix exists only in the popen grammar (l_checkmodep "[rw][bt]?") —
// io_open's l_checkmode admits 'b' only — so the file-side arms key off
// the absence of 'b'.

import (
	"io"
	"os"
)

// textChunk is the TextReader's raw read-buffer width. The official's C
// stdio buffer width is unobservable through the conversion (only the
// served bytes and the ftell adjustment matter), so any bounded width
// serves.
const textChunk = 512

// TextWriter wraps w so that every '\n' byte written through it reaches
// the underlying writer as the host's text-mode line ending — on
// Windows the MSVC CRT's text-mode stdio renders '\n' as "\r\n"
// (empirical capture 2026-12-21: io.write/print/stderr all answer CRLF
// through a redirected stdout, and even luac's BINARY stdout dump rides
// the text-mode stream — the official quirk, mirrored verbatim per the
// project's porting discipline). The CLI's direct-write surface
// (cmd/luac's listing/banner/messages/dump), the io stream's file-backed
// channels and the State's standard channels consume this channel; the
// translation is the identity on POSIX hosts (textio_other.go).
//
// The writer is stateless per Write call and converts EVERY '\n' byte —
// including one preceded by '\r': the input "a\r\nb" answers "a\r\r\nb"
// (probes tw1/tw2 2026-12-21 — the CRT injects '\r' before every '\n'
// unconditionally; the same injection is what adds '\r' bytes to luac's
// binary dump). A trailing lone '\r' passes through.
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
// lone '\n' (a file/pipe opened in text mode folds CRLF to LF on input;
// a lone '\r' passes through — probes cr3/cr4/cr5 2026-12-21: pairs
// fold, lone '\r's survive, including one before EOF). The fold state
// rides the wrapper: a '\r' ending the raw data is held undecided until
// the next chunk resolves it (a leading '\n' completes the fold;
// anything else — or the terminal — answers the lone '\r').
//
// The buffer keeps RAW bytes and folds at serve time, so BufferedBytes
// stays an exact raw depth for the ftell adjustment (Stream.seek's
// "cur" caliber — the official's ftell reports the logical position:
// probe ps8 — read(2) on "a\r\nb\r\nc\r\n" consumed 3 raw bytes and
// ftell answered 3 = fdPos(9) − buf(6)). Consumed by the State's
// standard-input channel and the io stream's file/popen read channels.
func TextReader(r io.Reader) io.Reader {
	if r == nil {
		return nil
	}
	return &textReader{r: r}
}

type textReader struct {
	r     io.Reader
	buf   []byte // raw, unserved bytes (the fold happens at serve time)
	chunk []byte // reusable read buffer
}

// Read serves folded bytes. The underlying terminal state is NOT latched:
// EOF reports fresh per call — a stream that hit EOF and grew afterwards
// reads on (the glibc/files.lua shape the golden section 4 pins: a reader
// that saw EOF answers "xa\n" after an append-mode writer extends the
// file under it). The terminal only resolves a held '\r' within the call.
func (t *textReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if t.chunk == nil {
		t.chunk = make([]byte, textChunk)
	}
	for {
		terminal := false
		var lastErr error
		for len(t.buf) == 0 {
			n, err := t.r.Read(t.chunk)
			if n > 0 {
				t.buf = append(t.buf, t.chunk[:n]...)
			}
			if err != nil {
				lastErr, terminal = err, true
				break
			}
			if n > 0 {
				break // buf carries data
			}
			return 0, io.ErrNoProgress // the (0, nil) contract violation — bail rather than spin
		}
		if len(t.buf) == 0 {
			return 0, lastErr // terminal with nothing buffered (EOF or the read error)
		}
		served, consumed := serveFolded(t.buf, p, terminal)
		if served > 0 {
			t.buf = t.buf[consumed:]
			return served, nil
		}
		if terminal {
			// Unreachable: serveFolded with terminal=true serves a held '\r'
			// as lone from a non-empty buf.
			return 0, lastErr
		}
		// served==0 without a terminal: the buf holds only the undecided
		// held '\r' — read on for the resolving byte.
		n, err := t.r.Read(t.chunk)
		if n > 0 {
			t.buf = append(t.buf, t.chunk[:n]...)
			continue // re-serve with the resolving byte
		}
		if err != nil {
			// The terminal resolves the held '\r' as lone: serve it; the
			// terminal reports fresh on the next call.
			served, consumed := serveFolded(t.buf, p, true)
			t.buf = t.buf[consumed:]
			return served, nil // served >= 1 (buf non-empty, terminal serves)
		}
		return 0, io.ErrNoProgress
	}
}

// serveFolded copies up to len(p) folded bytes from buf. A "\r\n" pair
// answers '\n'; a lone '\r' answers '\r'. A buf-final '\r' is held
// (undecided) unless terminal resolves it as lone — consumed stops
// before the held byte so the next chunk completes the fold.
func serveFolded(buf, p []byte, terminal bool) (served, consumed int) {
	w, i := 0, 0
	for i < len(buf) && w < len(p) {
		c := buf[i]
		if c == '\r' {
			if i+1 < len(buf) {
				if buf[i+1] == '\n' {
					p[w] = '\n'
					w++
					i += 2
					continue
				}
				p[w] = '\r'
				w++
				i++
				continue
			}
			if !terminal {
				break // held — undecided until more raw data arrives
			}
			p[w] = '\r'
			w++
			i++
			continue
		}
		p[w] = c
		w++
		i++
	}
	return w, i
}

// BufferedBytes reports the raw unserved depth of a TextReader wrapper —
// the ftell adjustment (the official's ftell subtracts the C-stdio read
// buffer's raw depth from the fd position; probe ps8 2026-12-21). Other
// readers report 0.
func BufferedBytes(r io.Reader) int {
	if t, ok := r.(*textReader); ok {
		return len(t.buf)
	}
	return 0
}

// TextioAsFile unwraps a textio wrapper chain to the underlying *os.File
// — the seek path's raw fd (the official's stdin/stdout FILE* seeks ride
// the process fds; the conversion wrapper must not hide them). Non-file
// values report false.
func TextioAsFile(v any) (*os.File, bool) {
	switch x := v.(type) {
	case *textReader:
		return TextioAsFile(x.r)
	case *textWriter:
		return TextioAsFile(x.w)
	case *os.File:
		return x, true
	}
	return nil, false
}
