// Command loading walks the chunk-loading and protected-call surface:
// LoadString/LoadFile/LoadReader (the chunkname conventions, mode
// strings, BOM + first-line-comment stripping, the official errfile
// wording), DoString/DoFile, the PCall MULTRET caliber (all results
// collected, the stack restored on error), Call's missing-global error,
// the non-string error-object pass-through (*Error.Value), and the
// string.dump/load binary round-trip.
//
// Run it with:
//
//	go run ./examples/loading
//
// Self-verifying: every probe must produce its registered outcome; the
// process exits non-zero on any mismatch.
package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/huism/golua54/lua"
)

var failures int

// check reports one probe's outcome (the examples' shared harness shape).
func check(probe string, ok bool, detail string) {
	if ok {
		fmt.Printf("  [ok]   %s\n", probe)
		return
	}
	failures++
	fmt.Printf("  [FAIL] %s (%s)\n", probe, detail)
}

// failingReader fails its first read — the loader drains the reader in one
// call (the io.ReadAll caliber), so the read failure surfaces as a Go-level
// error rather than a truncated-chunk syntax error (registered deviation).
type failingReader struct{}

func (failingReader) Read([]byte) (int, error) {
	return 0, errors.New("read failure")
}

func main() {
	if demo() != 0 {
		os.Exit(1)
	}
}

func demo() int {
	fmt.Println("golua54 loading demo — chunk loading, protected calls, error objects")
	fmt.Println()

	dir, derr := os.MkdirTemp("", "golua54-loading-")
	if derr != nil {
		check("MkdirTemp", false, derr.Error())
		return 1
	}
	defer os.RemoveAll(dir)

	// --- LoadString: compiles without executing -----------------------------
	// The official luaL_loadstring caliber: the chunk comes back unexecuted
	// and is composed with PCall (or DoString for run-and-discard).
	s := lua.NewState()
	chunk, err := s.LoadString("y = 9")
	if err != nil {
		check("LoadString(y = 9)", false, err.Error())
		return failures + 1
	}
	v, _ := s.Gets("y")
	check("LoadString compiles without executing",
		chunk.IsFunction() && v.IsNil(),
		fmt.Sprintf("chunk=%v y-before=%v", chunk.Type(), v))
	out, perr := s.PCall(chunk)
	v, _ = s.Gets("y")
	check("PCall runs the compiled chunk (y == 9 afterwards)",
		perr == nil && len(out) == 0 && v.IsInteger() && v.Int() == 9,
		fmt.Sprintf("out=%v err=%v y=%v", out, perr, v))

	// --- LoadString syntax error: *Error, "[string" chunkname, empty
	// Traceback (the parse phase has no execution frames).
	syntaxChunk, serr := s.LoadString("local x = = 3")
	var lerr *lua.Error
	check("LoadString syntax error: *lua.Error + chunkname rendering + empty Traceback",
		serr != nil && syntaxChunk.IsNil() && errors.As(serr, &lerr) &&
			strings.Contains(lerr.Error(), "[string") && lerr.Traceback == "",
		fmt.Sprintf("chunk=%v err=%v", syntaxChunk.Type(), serr))
	s.Close()

	// --- LoadFile: compiles + executes ---------------------------------------
	f1 := filepath.Join(dir, "loadme.lua")
	if werr := os.WriteFile(f1, []byte(`file_var = "loaded"`), 0o644); werr != nil {
		check("write loadme.lua", false, werr.Error())
		return failures + 1
	}
	s = lua.NewState()
	chunk, err = s.LoadFile(f1)
	if err != nil {
		check("LoadFile(loadme.lua)", false, err.Error())
	}
	out, perr = s.PCall(chunk)
	got, _ := s.Gets("file_var")
	check("LoadFile compiles; PCall sets the global",
		perr == nil && len(out) == 0 && got.IsString() && got.Str() == "loaded",
		fmt.Sprintf("err=%v perr=%v got=%v", err, perr, got))

	// --- LoadFile: BOM + first-line-comment stripping (registered) -----------
	f2 := filepath.Join(dir, "bom.lua")
	bomSrc := append([]byte{0xEF, 0xBB, 0xBF}, []byte("-- first line comment\nfile_var2 = 2\n")...)
	if werr := os.WriteFile(f2, bomSrc, 0o644); werr != nil {
		check("write bom.lua", false, werr.Error())
		return failures + 1
	}
	s = lua.NewState()
	chunk, err = s.LoadFile(f2)
	if err != nil {
		check("LoadFile(bom.lua)", false, err.Error())
	}
	_, perr = s.PCall(chunk)
	got2, _ := s.Gets("file_var2")
	check("LoadFile strips the BOM + first-line comment",
		perr == nil && got2.IsInteger() && got2.Int() == 2,
		fmt.Sprintf("perr=%v got2=%v", perr, got2))

	// --- LoadFile open failure: the official errfile wording ------------------
	s = lua.NewState()
	_, err = s.LoadFile(filepath.Join(dir, "no-such-file.lua"))
	var openErr *lua.Error
	check("LoadFile open failure carries the official 'cannot open' wording",
		err != nil && errors.As(err, &openErr) && strings.Contains(openErr.Error(), "cannot open"),
		fmt.Sprintf("err=%v", err))
	s.Close()

	// --- DoFile: compile + execute in one step ---------------------------------
	f3 := filepath.Join(dir, "runme.lua")
	if werr := os.WriteFile(f3, []byte("file_var3 = 3"), 0o644); werr != nil {
		check("write runme.lua", false, werr.Error())
		return failures + 1
	}
	s = lua.NewState()
	err = s.DoFile(f3)
	got3, _ := s.Gets("file_var3")
	check("DoFile compiles and executes",
		err == nil && got3.IsInteger() && got3.Int() == 3,
		fmt.Sprintf("err=%v got3=%v", err, got3))
	s.Close()

	// --- LoadReader: the "=custom" chunkname renders in error decoration -----
	s = lua.NewState()
	chunk, err = s.LoadReader(strings.NewReader(`error("boom")`), "=custom", "t")
	if err != nil {
		check(`LoadReader("=custom", "t")`, false, err.Error())
	}
	_, perr = s.PCall(chunk)
	check(`LoadReader "=custom" chunkname renders in the error decoration`,
		perr != nil && strings.Contains(perr.Error(), "custom"),
		fmt.Sprintf("perr=%v", perr))

	// --- LoadReader modes: "t"/ModeDefault accept text; "b" rejects it -------
	chunk, err = s.LoadReader(strings.NewReader("x = 1"), "=t", "t")
	check(`mode "t" accepts a text chunk`,
		err == nil && chunk.IsFunction(), fmt.Sprintf("err=%v", err))
	chunk, err = s.LoadReader(strings.NewReader("x = 1"), "=t", lua.ModeDefault)
	check("ModeDefault accepts a text chunk (official 'bt' default)",
		err == nil && chunk.IsFunction(), fmt.Sprintf("err=%v", err))
	_, err = s.LoadReader(strings.NewReader("x = 1"), "=t", "b")
	check(`mode "b" rejects a text chunk ("attempt to load" family)`,
		err != nil && strings.Contains(err.Error(), "attempt to load"),
		fmt.Sprintf("err=%v", err))
	s.Close()

	// --- The string.dump / load binary round-trip ------------------------------
	s = lua.NewState()
	if err := s.OpenLibs("string"); err != nil {
		check(`OpenLibs("string")`, false, err.Error())
	}
	err = s.DoString(`dumped = string.dump(function() return 7 end)`)
	dumpedV, _ := s.Gets("dumped")
	check("string.dump produces a binary chunk string",
		err == nil && dumpedV.IsString(), fmt.Sprintf("err=%v v=%v", err, dumpedV.Type()))
	bin := dumpedV.Str()
	// LoadString passes the official mode NULL: binary is accepted.
	chunk, err = s.LoadString(bin)
	if err != nil {
		check("LoadString(dumped)", false, err.Error())
	}
	out, perr = s.PCall(chunk)
	check("LoadString accepts the dumped binary (mode NULL round-trip)",
		perr == nil && len(out) == 1 && out[0].Int() == 7,
		fmt.Sprintf("perr=%v out=%v", perr, out))
	// LoadReader with an explicit "b" accepts the same bytes.
	chunk, err = s.LoadReader(strings.NewReader(bin), "=dump", "b")
	if err != nil {
		check(`LoadReader(dumped, "b")`, false, err.Error())
	}
	out, perr = s.PCall(chunk)
	check(`LoadReader mode "b" accepts the binary chunk`,
		perr == nil && len(out) == 1 && out[0].Int() == 7,
		fmt.Sprintf("perr=%v out=%v", perr, out))
	// Mode "t" rejects it — the official "attempt to load" family.
	_, err = s.LoadReader(strings.NewReader(bin), "=dump", "t")
	check(`mode "t" rejects the binary chunk`,
		err != nil && strings.Contains(err.Error(), "attempt to load"),
		fmt.Sprintf("err=%v", err))
	s.Close()

	// --- PCall: the MULTRET caliber (all results, zero results) ---------------
	s = lua.NewState()
	if err := s.OpenBaseLibs(); err != nil {
		check("OpenBaseLibs", false, err.Error())
	}
	chunk, err = s.LoadString("return 1, 'a', true")
	if err != nil {
		check("LoadString(multi-return)", false, err.Error())
	}
	out, perr = s.PCall(chunk)
	check("PCall collects all results (MULTRET caliber)",
		perr == nil && len(out) == 3 &&
			out[0].IsInteger() && out[0].Int() == 1 &&
			out[1].IsString() && out[1].Str() == "a" &&
			out[2].IsTrue(),
		fmt.Sprintf("perr=%v out=%v", perr, out))
	chunk, err = s.LoadString("local x = 1")
	if err != nil {
		check("LoadString(no results)", false, err.Error())
	}
	out, perr = s.PCall(chunk)
	check("PCall with zero results: an empty slice",
		perr == nil && len(out) == 0, fmt.Sprintf("perr=%v out=%v", perr, out))

	// --- PCall error: the stack is restored; non-string objects pass through ---
	topBefore := s.Top()
	chunk, err = s.LoadString(`error({code = 7})`)
	if err != nil {
		check("LoadString(table error)", false, err.Error())
	}
	_, perr = s.PCall(chunk)
	var objErr *lua.Error
	check("PCall error restores the stack",
		perr != nil && s.Top() == topBefore,
		fmt.Sprintf("perr=%v top-before=%d top-after=%d", perr, topBefore, s.Top()))
	check("non-string error object passes through (*Error.Value)",
		errors.As(perr, &objErr) && objErr.Value.IsTable() &&
			objErr.Error() == "error object of type table",
		fmt.Sprintf("perr=%v", perr))

	// --- Call on a missing global: the official nil-value error ----------------
	_, err = s.Call("no_such_global")
	check("Call on a missing global reports the official nil-value error",
		err != nil && strings.Contains(err.Error(), "attempt to call a nil value"),
		fmt.Sprintf("err=%v", err))
	s.Close()

	// --- DoString runtime error: the "[string" chunkname decoration ------------
	s = lua.NewState()
	if err := s.OpenBaseLibs(); err != nil {
		check("OpenBaseLibs", false, err.Error())
	}
	err = s.DoString(`error("x")`)
	check("DoString runtime error carries the '[string' chunkname decoration",
		err != nil && strings.Contains(err.Error(), "[string") && strings.Contains(err.Error(), "x"),
		fmt.Sprintf("err=%v", err))
	s.Close()

	// --- LoadReader mid-stream failure: a Go-level error (registered) ----------
	s = lua.NewState()
	chunk, err = s.LoadReader(failingReader{}, "=bad", "t")
	var notLuaErr *lua.Error
	check("LoadReader mid-stream read failure passes through as a Go-level error",
		err != nil && chunk.IsNil() && !errors.As(err, &notLuaErr),
		fmt.Sprintf("chunk=%v err=%v", chunk.Type(), err))
	s.Close()

	fmt.Println()
	if failures == 0 {
		fmt.Println("All probes matched their registered outcomes.")
		return 0
	}
	fmt.Printf("%d probe(s) FAILED.\n", failures)
	return 1
}
