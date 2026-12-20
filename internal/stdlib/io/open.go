package iolib

// The open family: io_open/io_tmpfile (liolib.c:269-308), the mode grammars
// (l_checkmode liolib.c:40-44, l_checkmodep liolib.c:89), opencheck
// (liolib.c:261-266), the lines family (aux_lines/f_lines/io_lines, liolib.c:
// 366-413) and io_popen (liolib.c:291-300 — the POSIX popen spawn, Stream.lPopen).

import (
	"fmt"
	"strings"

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
	return 1, L.Push(newFileHandle(L, &Stream{file: f, closeKind: closeFile, ro: !modeWritable(mode)}))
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

// checkModep mirrors l_checkmodep (liolib.c:89): popen accepts only exactly
// "r" or "w" (the default POSIX arm).
func checkModep(mode string) bool {
	return mode == "r" || mode == "w"
}

// modeWritable reports whether the fopen mode grammar grants a write
// direction — everything but the bare "r" arm (openFile's flag switch is the
// reference: "r" -> O_RDONLY, every other mode O_RDWR/O_WRONLY). The 'b'
// suffixes are inert (l_checkmode grammar), so they are trimmed before the
// test. glibc fails every write on a read-only stream immediately with
// EBADF (probe popenbuf2) — the ro flag carries that rule into Stream.write.
func modeWritable(mode string) bool {
	return strings.TrimRight(mode, "b") != "r"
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
	return newFileHandle(L, &Stream{file: f, closeKind: closeFile, ro: !modeWritable(mode)}), nil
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
// optstring(2, "r") + the modep argcheck, then the POSIX popen spawn
// (lPopen: "sh -c cmd" + a pipe end). A spawn failure fileresults with the
// filename (the official's fileresult(0, filename) arm — popen returning
// NULL). The official checks the mode AFTER newprefile (liolib.c:294-296) —
// the handle exists (closed) before the check; golua54 checks first (the
// error path discards the handle either way — unobservable, same note as
// io_open).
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
	if !checkModep(mode) {
		return 0, argError(L, 2, fb, "invalid mode")
	}
	f, proc, en := lPopen(filename, mode)
	if f == nil {
		// The official's arm always passes the filename (liolib.c:299) —
		// an empty one still takes the "%s: " prefix (fileResult's note).
		return fileResultNamed(L, false, filename, en)
	}
	s := &Stream{file: f, proc: proc, closeKind: closePopen, ro: mode == "r"}
	return 1, L.Push(newFileHandle(L, s))
}
