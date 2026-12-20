package iolib

// STD-007 commit A2 unit tests: the pure helpers (mode grammars, number
// formatting, errno/strerror, digit predicates), the Stream channel mechanics
// (getc/ungetc/read/write/seek/close, the ferror latch) and the read_number
// numeral grammar. Every expected value/message below was derived from the
// official Lua 5.4.9 FIRST (golden captures i03/i04/i05/i07 in /tmp/std007p,
// captured from ~/code/lua-ref on 2026-12-17; md5-verified), then encoded
// here; the implementation was matched to them, never the reverse.

import (
	"io"
	"math"
	"os"
	"path/filepath"
	stdruntime "runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/huism/golua54/internal/platform"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// hwNegNaN is the expected rendering sign of a hardware invalid-operation
// NaN on this host: two host factors combine — the architecture's 0/0 NaN
// sign bit (x86/x86-64's QNaN indefinite carries the sign; ARM's default
// NaN does not; IEEE 754 leaves quiet-NaN payloads implementation-defined
// and the Lua manual is silent) AND the host printf's sign convention
// (glibc renders the signbit's "-", macOS strips it at every conversion —
// platform.NaNPrintfHasSign, C probe 2026-12-20). So the token is "-nan"
// on x86-linux, "nan" on arm64-linux, and "nan" on macOS even where the
// hardware sets the sign bit (darwin/amd64 — a GOARCH-only rule
// mispredicts that cell). golua54 mirrors both factors faithfully (an
// official build on the same host does the same); CI evidence 2026-12-20
// (run 50625138111): linux/amd64 "-nan", macos/arm64 "nan".
func hwNegNaN() string {
	z := 0.0
	// The hardware 0/0 NaN (x86: the sign-bit-set indefinite; arm64:
	// sign-clear) rendered through the host printf word channel —
	// platform.PrintfNaN (the glibc "-nan"/"nan" sign convention, macOS
	// stripped, the MSVC CRT "-nan(ind)" for the exact negative-indefinite
	// bits — the channel itself is pinned by the platform battery's
	// official captures, 2026-12-21).
	return platform.PrintfNaN(z / z)
}

// nopWriter is an io.Writer that discards (for host-channel tests).
type nopWriter struct{}

func (nopWriter) Write(p []byte) (int, error) { return len(p), nil }

// hostStream builds a Stream whose channels resolve to the given reader/
// writer (the standard-handle shape — resolved at access time).
func hostStream(r io.Reader, w io.Writer) *Stream {
	return &Stream{host: func() (io.Reader, io.Writer) { return r, w }, closeKind: closeFile}
}

// ---- pure helpers ----

func TestCheckMode(t *testing.T) {
	valid := []string{"r", "w", "a", "r+", "w+", "a+", "rb", "r+b", "ab", "a+b", "rbb", "wb"}
	// l_checkmode allows exactly one '+' (right after r/w/a) and only 'b'
	// extensions after it — a second '+' ("w+b+b", "r++") or a non-'b'
	// extension ("w+b+x") is invalid.
	invalid := []string{"", "x", "r++", "w+b+x", "w+b+b", "+r", "r a", "Ra", "rw", "ar"}
	for _, m := range valid {
		if !checkMode(m) {
			t.Errorf("checkMode(%q) = false, want true", m)
		}
	}
	for _, m := range invalid {
		if checkMode(m) {
			t.Errorf("checkMode(%q) = true, want false", m)
		}
	}
}

func TestCheckModep(t *testing.T) {
	// The popen mode grammar is the host's l_checkmodep (platform.
	// PopenModeValid): POSIX admits exactly "r"/"w" (liolib.c:87-89);
	// Windows admits the CRT _popen grammar "[rw][bt]?" (liolib.c:67-71 —
	// empirical acceptance, official capture 2026-12-21: "rt"/"rb"/"wt"/
	// "wb" all open).
	if !platform.PopenModeValid("r") || !platform.PopenModeValid("w") {
		t.Error("PopenModeValid rejected r/w")
	}
	invalid := []string{"", "a", "r+", "w+", "rw", "x"}
	if stdruntime.GOOS == "windows" {
		for _, m := range []string{"rb", "rt", "wb", "wt"} {
			if !platform.PopenModeValid(m) {
				t.Errorf("PopenModeValid(%q) = false, want true (the CRT grammar)", m)
			}
		}
		invalid = append(invalid, "rb+", "bb", "rr", "t", "rtb")
	} else {
		for _, m := range []string{"rb", "wb", "rt", "wt"} {
			if platform.PopenModeValid(m) {
				t.Errorf("PopenModeValid(%q) = true, want false (the POSIX grammar)", m)
			}
		}
	}
	for _, m := range invalid {
		if platform.PopenModeValid(m) {
			t.Errorf("PopenModeValid(%q) = true, want false", m)
		}
	}
}

func TestFormatFloat(t *testing.T) {
	// Probe zz5 + the official's %.14g channel: the special-value mappings
	// and the integer-looking-float rendering (no ".0" append — that is the
	// tostringbuff contract, value.NumberToString, NOT g_write's path).
	tests := []struct {
		in   float64
		want string
	}{
		{3.0, "3"},
		{100.0 / 3.0, "33.333333333333"},
		{1e14, "1e+14"},
		{1e13, "10000000000000"},
		{math.Inf(1), "inf"},
		{math.Inf(-1), "-inf"},
		{math.NaN(), "nan"},          // positive NaN
		{-math.Copysign(0, 1), "-0"}, // negative zero (Signbit)
		{0.0, "0"},
	}
	for _, tt := range tests {
		if got := formatFloat(tt.in); got != tt.want {
			t.Errorf("formatFloat(%v) = %q, want %q", tt.in, got, tt.want)
		}
	}
	// -nan: glibc's printf renders the signbit's "-"; macOS strips the sign
	// at every conversion (platform.NaNPrintfHasSign — C probe 2026-12-20).
	// Explicit value: the hardware 0/0's sign is architecture-dependent
	// (x86-64: -nan, arm64: +nan), so this arm pins the renderer convention,
	// not the division's hardware sign.
	negNaN := math.Copysign(math.NaN(), -1)
	wantNaN := "-nan"
	if !platform.NaNPrintfHasSign {
		wantNaN = "nan"
	}
	if got := formatFloat(negNaN); got != wantNaN {
		t.Errorf("formatFloat(-nan) = %q, want %q", got, wantNaN)
	}
	// 0/0 renders through the same two-factor oracle (hwNegNaN — hardware
	// sign AND host printf convention; architecture-defined, not
	// language-defined).
	zz := 0.0
	if got := formatFloat(zz / zz); got != hwNegNaN() {
		t.Errorf("formatFloat(0/0) = %q, want %q", got, hwNegNaN())
	}
	// 2^62 as a float takes %.14g (probe zz5: "4.6116860184274e+18").
	if got := formatFloat(math.Pow(2, 62)); got != "4.6116860184274e+18" {
		t.Errorf("formatFloat(2^62) = %q", got)
	}
}

func TestFormatNumberValue(t *testing.T) {
	if got := formatNumberValue(value.Int(-7)); got != "-7" {
		t.Errorf("int -7 = %q", got)
	}
	if got := formatNumberValue(value.Int(9223372036854775807)); got != "9223372036854775807" {
		t.Errorf("maxint = %q", got)
	}
	if got := formatNumberValue(value.Float(3.0)); got != "3" {
		t.Errorf("float 3.0 = %q", got)
	}
}

func TestStrerrorAndErrnoOf(t *testing.T) {
	// The captures pin these glibc C-locale messages.
	if got := strerror(2); got != "No such file or directory" {
		t.Errorf("strerror(2) = %q", got)
	}
	if got := strerror(21); got != "Is a directory" {
		t.Errorf("strerror(21) = %q", got)
	}
	if got := strerror(22); got != "Invalid argument" {
		t.Errorf("strerror(22) = %q", got)
	}
	// ESPIPE renders host-caliber: glibc "Illegal seek" vs the UCRT's
	// "Invalid seek" (the number 29 coincides; C probes 2026-12-18/21 —
	// the UCRT text rides errnoStringOverrides, strerror_windows.go).
	espipeMsg := "Illegal seek"
	if stdruntime.GOOS == "windows" {
		espipeMsg = "Invalid seek"
	}
	if got := strerror(29); got != espipeMsg {
		t.Errorf("strerror(29) = %q, want %q", got, espipeMsg)
	}
	if got := strerror(9); got != "Bad file descriptor" {
		t.Errorf("strerror(9) = %q", got)
	}
	// The unknown-number fallback is the host's own rendering (platform
	// .UnknownErrno: glibc "Unknown error 999", macOS "Unknown error: 999"
	// with the colon, the UCRT a bare "Unknown error" — C probes
	// 2026-12-18/2026-12-20/2026-12-21).
	if want := platform.UnknownErrno(999); strerror(999) != want {
		t.Errorf("strerror(999) = %q, want %q", strerror(999), want)
	}
	if got := errnoOf(nil); got != 0 {
		t.Errorf("errnoOf(nil) = %d", got)
	}
	if got := errnoOf(syscall.ENOENT); got != int(syscall.ENOENT) {
		t.Errorf("errnoOf(ENOENT) = %d, want %d", got, int(syscall.ENOENT))
	}
	// A *fs.PathError wrapping an errno unwraps through errors.As —
	// host-constant expectation through the CRT translation (Windows
	// carries EISDIR as a 0x20000000-family composite that CrtErrno
	// maps to the UCRT numbering the official surfaces — KI-053's
	// mapping, captured 2026-12-21).
	pe := &os.PathError{Op: "open", Path: "x", Err: syscall.EISDIR}
	if got, want := errnoOf(pe), platform.CrtErrno(int(syscall.EISDIR)); got != want {
		t.Errorf("errnoOf(PathError EISDIR) = %d, want %d", got, want)
	}
}

func TestDigitPredicates(t *testing.T) {
	if !isSpaceC(' ') || !isSpaceC('\t') || !isSpaceC('\n') || !isSpaceC('\v') || !isSpaceC('\f') || !isSpaceC('\r') {
		t.Error("isSpaceC missed a C-locale space")
	}
	if isSpaceC('a') || isSpaceC('0') || isSpaceC(eofC) {
		t.Error("isSpaceC over-matched")
	}
	if !isdigitC('0') || !isdigitC('9') || isdigitC('a') || isdigitC(eofC) {
		t.Error("isdigitC wrong")
	}
	if !isxdigitC('a') || !isxdigitC('F') || !isxdigitC('0') || isxdigitC('g') || isxdigitC(eofC) {
		t.Error("isxdigitC wrong")
	}
}

// ---- Stream channel mechanics ----

func TestStreamGetcUngetc(t *testing.T) {
	// Exercise getc/ungetc through a real temp file (the file-backed path).
	p := writeTemp(t, "abc")
	f, en := openFile(p, "r")
	if en != 0 {
		t.Fatal(en)
	}
	s := &Stream{file: f, closeKind: closeFile}
	defer f.Close() // Windows: TempDir cleanup cannot unlink an open file
	if b, ok := s.getc(); !ok || b != 'a' {
		t.Errorf("getc = (%q, %v), want ('a', true)", b, ok)
	}
	s.ungetc('a', true)
	if b, ok := s.getc(); !ok || b != 'a' {
		t.Errorf("getc after ungetc = (%q, %v), want ('a', true)", b, ok)
	}
	// Drain; EOF returns ok=false.
	for range 2 {
		if _, ok := s.getc(); !ok {
			t.Fatal("unexpected EOF")
		}
	}
	if _, ok := s.getc(); ok {
		t.Error("getc past EOF returned ok=true")
	}
}

func TestStreamReadEBADFOnWriteOnly(t *testing.T) {
	// Probe zz7: reading a write-only channel latches EBADF through ferror.
	s := hostStream(nil, nopWriter{})
	if _, ok := s.getc(); ok {
		t.Error("getc on write-only channel returned ok=true")
	}
	if s.readErr == nil {
		t.Error("readErr not latched")
	} else if errnoOf(s.readErr) != platform.CrtErrno(int(syscall.EBADF)) {
		t.Errorf("readErr errno = %d, want the host EBADF caliber", errnoOf(s.readErr))
	}
}

func TestStreamSeekESPIPEOnHost(t *testing.T) {
	// The non-file host-channel arm (probe zz6's caliber, narrowed): a
	// channel with no fd to position (embedder buffer, harness swap) has no
	// official counterpart — ESPIPE is the registered approximation. The
	// file-backed and pipe arms follow fd semantics below (seekHostChannel).
	s := hostStream(strings.NewReader("x"), nopWriter{})
	if _, en := s.seek(0, 0); en != platform.CrtErrno(int(syscall.ESPIPE)) {
		t.Errorf("seek errno = %d, want the host ESPIPE caliber", en)
	}
}

// The host-channel seek caliber is fd-based (the official FILE* rides the
// process fds): a file-backed channel follows lseek semantics — it succeeds,
// even past EOF (the official answered the requested offset on a regular-file
// stdin and on macOS /dev/null, probe 2026-12-20) — while a pipe fails
// ESPIPE. files.lua:83-84 diverged by invocation context under the former
// channel-kind caliber (official fails the not-seekable assert on a seekable
// stdin; golua54 answered ESPIPE and passed it).
func TestStreamSeekHostChannelFileBacked(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "seekfd")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString("0123456789"); err != nil {
		t.Fatal(err)
	}
	s := hostStream(f, nopWriter{})
	if pos, en := s.seek(4, io.SeekStart); en != 0 || pos != 4 {
		t.Errorf("seek(4, set) = (%d, %d), want (4, 0)", pos, en)
	}
	if pos, en := s.seek(1000, io.SeekStart); en != 0 || pos != 1000 {
		t.Errorf("seek(1000, set) = (%d, %d), want (1000, 0)", pos, en)
	}
	if pos, en := s.seek(0, io.SeekCurrent); en != 0 || pos != 1000 {
		t.Errorf("seek(0, cur) = (%d, %d), want (1000, 0)", pos, en)
	}
}

func TestStreamSeekHostChannelPipe(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	s := hostStream(r, nopWriter{})
	if pos, en := s.seek(0, io.SeekStart); en != platform.CrtErrno(int(syscall.ESPIPE)) || pos != 0 {
		t.Errorf("seek on pipe = (%d, %d), want (0, the host ESPIPE caliber)", pos, en)
	}
}

func TestStreamSeekNegativeEINVAL(t *testing.T) {
	// Probe i07/zz5: seeking a regular file to a negative offset -> EINVAL.
	p := writeTemp(t, "0123456789")
	f, en := openFile(p, "r")
	if en != 0 {
		t.Fatal(en)
	}
	s := &Stream{file: f, closeKind: closeFile}
	defer f.Close() // Windows: TempDir cleanup cannot unlink an open file
	if _, en := s.seek(-1, 0); en == 0 {
		t.Error("seek(-1) returned no errno; want a propagated failure")
	} else if en != platform.CrtErrno(int(syscall.EINVAL)) {
		// The host EINVAL caliber: POSIX surfaces the syscall constant
		// directly; Windows surfaces win32 131 from SetFilePointerEx,
		// translated by platform.CrtErrno to the CRT EINVAL the official
		// MSVC build answers (empirical capture 2026-12-21: "Invalid
		// argument" 22 — KI-053's mapping closed). The propagation
		// mechanism and the caliber are both pinned on every host.
		t.Errorf("seek(-1) errno = %d, want the host EINVAL caliber", en)
	}
	// Valid seek + ftell semantics.
	if pos, en := s.seek(6, 0); en != 0 || pos != 6 {
		t.Errorf("seek(6, set) = (%d, %d), want (6, 0)", pos, en)
	}
}

func TestStreamCloseRemovesTmpfile(t *testing.T) {
	f, path, en := tmpFile()
	if en != 0 || f == nil {
		t.Fatalf("tmpFile: %d", en)
	}
	if _, err := f.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	s := &Stream{file: f, tmpPath: path, closeKind: closeFile}
	if en := s.closeFileRaw(); en != 0 {
		t.Errorf("closeFileRaw = %d", en)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("tmpfile path survived close (not removed)")
	}
}

// ---- read_number grammar (capture i04-pinned) ----

func TestReadNumberGrammar(t *testing.T) {
	tests := []struct {
		name   string
		input  string
		want   value.Value
		wantOK bool
	}{
		{"int", "42", value.Int(42), true},
		{"float", "3.14", value.Float(3.14), true},
		{"neg int", "-7", value.Int(-7), true},
		{"hex", "0x1F", value.Int(31), true},
		{"exp float", "1e3", value.Float(1000), true},
		{"hex float", "-0x1p4", value.Float(-16), true},
		{"neg exp", "1E-2", value.Float(0.01), true},
		{"plus int", "+99", value.Int(99), true},
		{"leading zeros", "007", value.Int(7), true},
		{"prefix stop", "12abc", value.Int(12), true},
		{"leading spaces", "   42", value.Int(42), true},
		{"empty invalid", "abc", value.Nil(), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			L := runtime.NewState()
			s := hostStream(strings.NewReader(tt.input), nopWriter{})
			ok, err := readNumber(L, s)
			if err != nil {
				t.Fatal(err)
			}
			if ok != tt.wantOK {
				t.Fatalf("readNumber ok = %v, want %v", ok, tt.wantOK)
			}
			got := L.Get(L.Top() - 1)
			if !value.Equal(got, tt.want) {
				t.Errorf("readNumber = %v (%s), want %v (%s)", got, got.TypeName(), tt.want, tt.want.TypeName())
			}
		})
	}
}

func TestReadNumberOverflow(t *testing.T) {
	// i04: a >200-digit numeral overflows the RN buffer -> invalid -> nil.
	L := runtime.NewState()
	big := strings.Repeat("9", 201)
	s := hostStream(strings.NewReader(big), nopWriter{})
	ok, err := readNumber(L, s)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Error("readNumber on 201-digit numeral succeeded, want nil/invalid")
	}
	if got := L.Get(L.Top() - 1); !got.IsNil() {
		t.Errorf("overflow result = %v, want nil", got)
	}
}

func TestReadNumberSequence(t *testing.T) {
	// i04 nums.txt: "42 3.14 -7 0x1F 1e3\n" read in sequence, then EOF -> nil.
	L := runtime.NewState()
	s := hostStream(strings.NewReader("42 3.14 -7 0x1F 1e3\n"), nopWriter{})
	wants := []value.Value{value.Int(42), value.Float(3.14), value.Int(-7), value.Int(31), value.Float(1000)}
	for i, want := range wants {
		ok, err := readNumber(L, s)
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			t.Fatalf("read %d failed", i)
		}
		got := L.Get(L.Top() - 1)
		if !value.Equal(got, want) {
			t.Errorf("read %d = %v, want %v", i, got, want)
		}
	}
	// The 6th read hits the trailing newline (skipped) then EOF -> nil.
	ok, _ := readNumber(L, s)
	if ok {
		t.Error("6th readNumber succeeded at EOF, want nil")
	}
}

// ---- helpers ----

func writeTemp(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "f.txt")
	if err := os.WriteFile(p, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return p
}
