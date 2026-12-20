package iolib

// The open family: io_open/io_tmpfile (liolib.c:269-308), the mode grammars
// (l_checkmode liolib.c:40-44, l_checkmodep liolib.c:89), opencheck
// (liolib.c:261-266), the lines family (aux_lines/f_lines/io_lines, liolib.c:
// 366-413) and io_popen (liolib.c:291-300 — the POSIX popen spawn, Stream.lPopen).

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/huism/golua54/internal/platform"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// ioOpenNative mirrors io_open (liolib.c:269-278): checkstring(1) +
// optstring(2, "r") + the mode argcheck + fopen. Failure fileresults with the
// filename ("fname: msg"). The official checks the mode AFTER newfile
// (liolib.c:272-274) — the handle exists (closed) before the check; golua54
// checks first (the error path discards the handle either way — unobservable).
func ioOpenNative(L *runtime.State) (int, error) {
	const fb = "io.open"
	fname, err := checkString(L, 1, fb)
	if err != nil {
		return 0, err
	}
	mode, err := optString(L, 2, "r", fb)
	if err != nil {
		return 0, err
	}
	if !checkMode(mode) {
		return 0, argError(L, 2, fb, "invalid mode")
	}
	// SEC-003 path jail: the filename argument must sit inside a root
	// (the gate raises the registered fixed message; the argument trim
	// the surface trims cannot see).
	if err := L.CheckPath(fname); err != nil {
		return 0, err
	}
	f, en := openFile(fname, mode)
	if f == nil {
		// The official's arm always passes the filename (liolib.c:277) —
		// an empty one still takes the "%s: " prefix (probe 2026-12-21).
		return fileResultNamed(L, false, fname, en)
	}
	rd, wr, textRead := fileChannels(f, mode)
	return 1, L.Push(newFileHandle(L, &Stream{file: f, closeKind: closeFile, ro: !modeWritable(mode), wo: !modeReadable(mode), rd: rd, wr: wr, textRead: textRead}))
}

// ioTmpfileNative mirrors io_tmpfile (liolib.c:303-308): tmpfile(); failure
// fileresults WITHOUT a filename (the official's fileresult(L, 0, NULL)).
func ioTmpfileNative(L *runtime.State) (int, error) {
	const fb = "io.tmpfile"
	f, path, en := tmpFile()
	if f == nil {
		return fileResult(L, false, "", en)
	}
	return 1, L.Push(newFileHandle(L, &Stream{file: f, tmpPath: path, closeKind: closeFile}))
}

// checkMode mirrors l_checkmode (liolib.c:40-44): the mode grammar
// [rwa] + optional '+' + [b]* (L_MODEEXT "b"). 'b' is inert on Linux (the
// official's fopen treats it as a no-op).
func checkMode(mode string) bool {
	if mode == "" {
		return false
	}
	switch mode[0] {
	case 'r', 'w', 'a':
	default:
		return false
	}
	rest := mode[1:]
	if len(rest) > 0 && rest[0] == '+' {
		rest = rest[1:]
	}
	for i := 0; i < len(rest); i++ {
		if rest[i] != 'b' {
			return false
		}
	}
	return true
}

// The popen mode grammar (l_checkmodep) lives in the platform shell
// channel — platform.PopenModeValid: the Windows arm admits "[rw][bt]?"
// (liolib.c:67-71, the CRT _popen grammar), the POSIX arm exactly "r"/"w"
// (liolib.c:87-89).

// modeWritable reports whether the fopen mode grammar grants a write
// direction — everything but the bare "r" arm (openFile's flag switch is the
// reference: "r" -> O_RDONLY, every other mode O_RDWR/O_WRONLY). The 'b'
// suffixes are inert (l_checkmode grammar), so they are trimmed before the
// test. glibc fails every write on a read-only stream immediately with
// EBADF (probe popenbuf2) — the ro flag carries that rule into Stream.write.
func modeWritable(mode string) bool {
	return strings.TrimRight(mode, "b") != "r"
}

// modeReadable reports whether the fopen mode grammar grants a read
// direction — everything but the bare "w"/"a" arms ("r", "r+", "w+", "a+"
// read; l_checkmode's [rwa][+]?[b]* grammar, checkMode gates first). The
// official fails every read on a write-only stream with the host caliber
// (platform.WoReadErrno: the Windows CRT leaves errno 0 — empirical
// 2026-12-21; glibc sets EBADF — i11_modes golden) — the wo flag carries
// that rule into Stream.getc/read.
func modeReadable(mode string) bool {
	base := strings.TrimRight(mode, "b")
	return base[0] == 'r' || strings.Contains(base, "+")
}

// fileChannels resolves the handle's channel ends through the host
// text-mode caliber (the platform channels — the Windows CRT text mode
// folds "\r\n" -> "\n" on input and renders "\n" -> "\r\n" on output;
// empirical captures ps7/ps8/tw1/tw2 2026-12-21). The 'b' in the mode
// grammar (l_checkmode's L_MODEEXT) selects the binary arm — raw both
// directions; the read-direction modes take the folding reader and the
// write directions the converting writer (a blocked direction never
// reaches the channel — ro/wo guard first). POSIX: the channels are the
// identity. nil ends fall back to the raw file in channels(); textRead
// reports the read-side conversion (the seek ftell adjustment and buffer
// discard ride it).
func fileChannels(f *os.File, mode string) (rd io.Reader, wr io.Writer, textRead bool) {
	if strings.Contains(mode, "b") {
		return nil, nil, false
	}
	readable := modeReadable(mode)
	if readable {
		rd = platform.TextReader(f)
	}
	if modeWritable(mode) {
		wr = platform.TextWriter(f)
	}
	return rd, wr, readable
}

// opencheck mirrors opencheck (liolib.c:261-266): open the file (RAISES
// "cannot open file '%s' (%s)" on failure — note this is a bare raise, NOT
// fileresult). Used by g_iofile (io.input/io.output names) and io.lines.
func opencheck(L *runtime.State, fname, mode string) (value.Value, error) {
	// SEC-003 path jail: the shared open chokepoint gates the name
	// (io.input/io.output/io.lines all funnel through here).
	if err := L.CheckPath(fname); err != nil {
		return value.Nil(), err
	}
	f, en := openFile(fname, mode)
	if f == nil {
		return value.Nil(), raiseIoError(L, fmt.Sprintf("cannot open file '%s' (%s)", fname, strerror(en)))
	}
	rd, wr, textRead := fileChannels(f, mode)
	return newFileHandle(L, &Stream{file: f, closeKind: closeFile, ro: !modeWritable(mode), wo: !modeReadable(mode), rd: rd, wr: wr, textRead: textRead}), nil
}

// fLinesNative mirrors f_lines (liolib.c:377-381): tofile validates, then
// aux_lines with toclose=false (1 result — the iterator).
func fLinesNative(L *runtime.State) (int, error) {
	const fb = "?"
	if _, err := tofile(L, 1, fb); err != nil {
		return 0, err
	}
	if _, err := auxLines(L, false, fb); err != nil {
		return 0, err
	}
	return 1, nil
}

// ioLinesNative mirrors io_lines (liolib.c:389-413): the generic-for entry.
// A missing/nil argument uses the default input (getfield + replace, toclose=
// false); a name opens a new file (opencheck, toclose=true). The toclose arm
// returns the to-be-closed protocol: (iterator, nil state, nil control, file)
// — 4 results, the file as the 4th (the to-be-closed variable; the VM's
// TFORPREP registers it).
func ioLinesNative(L *runtime.State) (int, error) {
	const fb = "io.lines"
	if _, ok := stackArg(L, 1); !ok {
		// lua_isnone: guarantee the index-1 slot (the official's pushnil).
		if err := L.Push(value.Nil()); err != nil {
			return 0, err
		}
	}
	v := L.Get(L.Ci().Func + 1)
	var toclose bool
	if v.IsNil() {
		// Default input: getfield + replace (the official's IO_INPUT arm).
		cur := L.Registry().Get(L.NewString(ioInput))
		L.Set(L.Ci().Func+1, cur)
		if _, err := tofile(L, 1, fb); err != nil {
			return 0, err
		}
		toclose = false
	} else {
		fname, err := checkString(L, 1, fb)
		if err != nil {
			return 0, err
		}
		h, err := opencheck(L, fname, "r")
		if err != nil {
			return 0, err
		}
		L.Set(L.Ci().Func+1, h)
		toclose = true
	}
	if _, err := auxLines(L, toclose, fb); err != nil {
		return 0, err
	}
	if toclose {
		if err := L.Push(value.Nil()); err != nil { // state
			return 0, err
		}
		if err := L.Push(value.Nil()); err != nil { // control
			return 0, err
		}
		if err := L.Push(L.Get(L.Ci().Func + 1)); err != nil { // file (to-be-closed)
			return 0, err
		}
		return 4, nil
	}
	return 1, nil
}

// auxLines mirrors aux_lines (liolib.c:366-374): build the io_readline
// closure with upvalues [file, n, toclose, formats...]. The official pushes
// the three fixed upvalues then lua_rotate; golua54 builds the upvalue slice
// directly (no rotate needed). n = gettop - 1 (index 1 = file, the rest are
// formats). MAXARGLINE caps the format count.
func auxLines(L *runtime.State, toclose bool, fb string) (int, error) {
	n := L.GetTop() - 1
	if n > maxArgLine {
		return 0, argError(L, maxArgLine+2, fb, "too many arguments")
	}
	uvs := make([]*runtime.Upvalue, 0, 3+n)
	uvs = append(uvs,
		runtime.NewClosedUpvalue(L.Get(L.Ci().Func+1)), // file
		runtime.NewClosedUpvalue(value.Int(int64(n))),  // number of arguments to read
		runtime.NewClosedUpvalue(value.Bool(toclose)),  // close/not close when finished
	)
	for i := 2; i <= n+1; i++ {
		uvs = append(uvs, runtime.NewClosedUpvalue(L.Get(L.Ci().Func+i)))
	}
	iter := runtime.WrapFunction(&runtime.Function{
		Native:  ioReadline,
		Closure: &runtime.Closure{Upvalues: uvs},
	})
	return 1, L.Push(iter)
}

// ioPopenNative mirrors io_popen (liolib.c:291-300): checkstring(1) +
// optstring(2, "r") + the modep argcheck (platform.PopenModeValid — the
// host l_checkmodep grammar), then the platform shell channel's Popen (the
// official's popen/_popen macro: the host shell spawn + one pipe end). A
// spawn failure fileresults with the filename (the official's
// fileresult(0, filename) arm — popen returning NULL). The official checks
// the mode AFTER newprefile (liolib.c:294-296) — the handle exists (closed)
// before the check; golua54 checks first (the error path discards the
// handle either way — unobservable, same note as io_open).
//
// The official's leading fflush(NULL) (the POSIX l_popen macro) flushes
// EVERY open output stream before the spawn; golua54 tracks no global
// open-stream list, so other handles' pending buffers stay pending across
// the spawn (registered deviation — observable only when the child or a
// later read touches a file another handle wrote before that handle's own
// flush point; the official suite does not test it: files.lua's popen
// section closes its handles before the child reads).
func ioPopenNative(L *runtime.State) (int, error) {
	const fb = "io.popen"
	filename, err := checkString(L, 1, fb)
	if err != nil {
		return 0, err
	}
	mode, err := optString(L, 2, "r", fb)
	if err != nil {
		return 0, err
	}
	if !platform.PopenModeValid(mode) {
		return 0, argError(L, 2, fb, "invalid mode")
	}
	f, proc, perr := platform.Popen(filename, mode)
	if perr != nil {
		// The official's arm always passes the filename (liolib.c:299) —
		// an empty one still takes the "%s: " prefix (fileResult's note).
		return fileResultNamed(L, false, filename, errnoOf(perr))
	}
	s := &Stream{file: f, proc: proc, closeKind: closePopen, ro: mode[0] == 'r', wo: mode[0] == 'w'}
	// The popen text caliber (the CRT _popen grammar "[rw][bt]?" —
	// platform.PopenModeValid): the 'b' suffix selects the binary arm;
	// the text arm folds/converts through the platform channels (POSIX
	// identity). Empirical: the official's "r" end answers "hi\n" (3
	// bytes) where the raw pipe carries "hi\r\n" (probe ps6 2026-12-21).
	if !strings.Contains(mode, "b") {
		if mode[0] == 'r' {
			s.rd = platform.TextReader(f)
			s.textRead = true
		} else {
			s.wr = platform.TextWriter(f)
		}
	}
	return 1, L.Push(newFileHandle(L, s))
}
