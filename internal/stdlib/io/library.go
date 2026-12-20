// Package iolib is the io library — a pure-Go mirror of the official liolib.c
// (Lua 5.4.9, STD-007): the io table (close/flush/input/lines/open/output/
// popen/read/tmpfile/type/write in the iolib[] order), the FILE* metatable
// family (the meth[] method table as __index, __gc/__close = f_gc, __tostring
// = f_tostring) and the three standard handles (stdin/stdout/stderr).
//
// Channel architecture (the STD-007 A2 design): the official's FILE* is
// process-global C stdio; golua54's channels are host-owned. The standard
// handles wrap the owning State's stdin/stdout/stderr slots (resolved at
// access time through the Stream.host closure — a coroutine inherits the
// creator's channels at creation, newState's copy arm; the harness swaps
// buffers per test through State.SetStreams). Regular/tmpfile handles wrap an
// *os.File; popen handles wrap one end of a pipe to a spawned host-shell
// child (the platform shell channel; the other end belongs to the child;
// io_pclose closes the parent's end and waits — Stream.proc). The official's FILE buffering is mirrored on
// the file handles: writes accumulate in Stream.wbuf per the C-stdio model
// ("no" goes direct, "full" flushes at the st_blksize width, "line" flushes
// up to '\n'; seek/close/flush/setvbuf("no") flush the pending bytes —
// glibc's _IO_file_doallocate/_IO_setvbuf shape, pinned by probes on the
// reference host 2026-12-19), and the setvbuf size argument is recorded but
// never applied (glibc ignores it when buf == NULL — the shape liolib.c:731
// always uses). The standard host channels stay write-through (registered
// simplification, conformance-observably equivalent: capture-at-exit
// ordering and popen ordering are identical; the official's standard FILE*s
// are host-owned streams golua54 cannot buffer on the host side).
//
// The name channel for argument errors rides the STD-007 A1 seam
// (runtime.State.ArgName): the "method" kind drives the official luaL_argerror
// arg-- / "on bad self" arm; the NULL arm takes the io topology fallback (the
// official's pushglobalfuncname scans package.loaded — table functions resolve
// to "io.<name>", the file methods are unreachable -> "?"). See check.go.
//
// Registered deviations (docs/KNOWN_ISSUES.md family):
//
//   - io.read with a size beyond available memory: the official's
//     luaL_prepbuffsize OOMs ("not enough memory", probe zz5 — machine-
//     dependent); golua54 streams in lualBufferSize chunks and reads to EOF.
//   - f_setvbuf: the official's setvbuf can fail on allocation; golua54's
//     Go-managed buffers cannot, so the call never fails on allocation.
//     Everything else is mirrored: mode routing, the switch-to-"no" flush,
//     and the size argument recorded-but-ignored (glibc's NULL-buf quirk).
//   - read_number's decimal point: the official reads it from the locale
//     (lua_getlocaledecpoint); golua54 accepts '.' only (no locale layer).
//   - io.popen spawns "sh -c cmd" (the official's POSIX popen(3) arm). A
//     host without sh fails the spawn through the fileresult channel; the
//     official's ISO C arm instead raises "'popen' not supported" (liolib.c:
//     76-79) — golua54 fails loudly rather than mimicking a platform that
//     does not apply. The Windows mode grammar ([rw][bt]?, liolib.c:68-70)
//     is not mirrored (the POSIX l_checkmodep gates everywhere). The
//     official's leading fflush(NULL) (liolib.c:59) flushes every open
//     output stream before the spawn; golua54 tracks no global open-stream
//     list, so other handles' pending buffers stay pending across it
//     (observable only on a cross-handle file visibility the official suite
//     does not test).
package iolib

import (
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// Official constants (lauxlib.h:242 / liolib.c:149-152).
const (
	fileHandle = "FILE*"             // LUA_FILEHANDLE (lauxlib.h:242)
	ioPrefix   = "_IO_"              // IO_PREFIX (liolib.c:149)
	ioInput    = ioPrefix + "input"  // IO_INPUT (liolib.c:151)
	ioOutput   = ioPrefix + "output" // IO_OUTPUT (liolib.c:152)

	maxArgLine = 250 // MAXARGLINE (liolib.c:355)
)

// regEntry is a luaL_Reg slot: the registration name + the native.
type regEntry struct {
	name string
	fn   runtime.NativeFunc
}

// iolibReg mirrors iolib[] (liolib.c:754-767) — registration order matters
// (pairs() iteration over the io table walks it in insertion order).
var iolibReg = []regEntry{
	{"close", ioCloseNative},
	{"flush", ioFlushNative},
	{"input", ioInputNative},
	{"lines", ioLinesNative},
	{"open", ioOpenNative},
	{"output", ioOutputNative},
	{"popen", ioPopenNative},
	{"read", ioReadNative},
	{"tmpfile", ioTmpfileNative},
	{"type", ioTypeNative},
	{"write", ioWriteNative},
}

// methReg mirrors meth[] (liolib.c:773-782) — the FILE* metatable's __index
// method table.
var methReg = []regEntry{
	{"read", fReadNative},
	{"write", fWriteNative},
	{"lines", fLinesNative},
	{"flush", fFlushNative},
	{"seek", fSeekNative},
	{"close", fCloseNative},
	{"setvbuf", fSetvbufNative},
}

// NewLib is luaopen_io (liolib.c:832-840): the io table (iolib[] order), the
// FILE* metatable family (createmeta) and the three standard handles
// (createstdfile). The host registers the table on the global table (the
// official luaL_openlibs / the harness NewEnv).
func NewLib(L *runtime.State) (value.Value, error) {
	mt, err := createmeta(L)
	if err != nil {
		return value.Nil(), err
	}
	_ = mt // the metatable lives in the registry (fileMetatable reads it back)

	tbl := table.New()
	set := func(name string, v value.Value) error {
		return tbl.Set(L.NewString(name), v)
	}
	for _, r := range iolibReg {
		// SEC-003 surface trim: a trimmed function stays visible in the
		// table shape but raises the registered message on every call.
		// (Scope: the library-level table only — the file-method table
		// and the stdio fields are governed by the whole-library trim;
		// registered in security.md.)
		v := runtime.WrapFunction(&runtime.Function{Native: r.fn})
		if L.TrimFunc("io", r.name) {
			v = runtime.TrimmedFuncValue("io", r.name)
		}
		if err := set(r.name, v); err != nil {
			return value.Nil(), err
		}
	}

	// createstdfile (liolib.c:819-829, 836-838): stdin/stdout/stderr wrap the
	// owning State's host channels (resolved at access time). stdin/stdout
	// also take the registry slots (IO_INPUT/IO_OUTPUT — the default-handle
	// channel); stderr is io.stderr only (the official passes k == NULL).
	std := []struct {
		fname  string
		regKey string
		input  bool
		which  int
	}{
		{"stdin", ioInput, true, stdIn},
		{"stdout", ioOutput, false, stdOut},
		{"stderr", "", false, stdErr},
	}
	for _, d := range std {
		ud := newFileHandle(L, newStdStream(L, d.input, d.which))
		if d.regKey != "" {
			if err := L.Registry().Set(L.NewString(d.regKey), ud); err != nil {
				return value.Nil(), err
			}
		}
		if err := set(d.fname, ud); err != nil {
			return value.Nil(), err
		}
	}
	return tbl.Wrap(), nil
}

// createmeta mirrors createmeta (liolib.c:797-804): the FILE* metatable
// (luaL_newmetatable — lauxlib.c:314-324: __name + the registry slot) carrying
// the metameth[] entries, then the meth[] method table installed as __index.
// The registry slot is the identity anchor checkFile's rawequal compares
// against (testudata, lauxlib.c:333).
func createmeta(L *runtime.State) (*table.Table, error) {
	// luaL_newmetatable's already-in-use arm (lauxlib.c:315-316): a second
	// luaopen_io reuses the registered slot rather than building a second
	// metatable (the identity checkFile relies on would break).
	if existing := fileMetatable(L); existing != nil {
		return existing, nil
	}
	mt := table.New()
	// Field insertion mirrors the official order: __name first (newmetatable),
	// then the metameth[] array (__index placeholder, __gc, __close,
	// __tostring — liolib.c:788-794), then the __index overwrite. The pairs()
	// iteration order over a hash table is implementation-specific (the
	// official's own order is a hash-layout artifact — probe zz5), so only the
	// final field set is fidelity-relevant; the placeholder __index is folded
	// into its overwrite.
	mustSet(mt, L.NewString("__name"), L.NewString(fileHandle))
	mustSet(mt, L.NewString("__gc"), runtime.WrapFunction(&runtime.Function{Native: fGcNative}))
	mustSet(mt, L.NewString("__close"), runtime.WrapFunction(&runtime.Function{Native: fGcNative}))
	mustSet(mt, L.NewString("__tostring"), runtime.WrapFunction(&runtime.Function{Native: fToStringNative}))

	methTbl := table.New()
	for _, r := range methReg {
		mustSet(methTbl, L.NewString(r.name), runtime.WrapFunction(&runtime.Function{Native: r.fn}))
	}
	mustSet(mt, L.NewString("__index"), methTbl.Wrap())

	if err := L.Registry().Set(L.NewString(fileHandle), mt.Wrap()); err != nil {
		return nil, err
	}
	return mt, nil
}

// mustSet is the registration-time table.Set (errors are programming errors —
// the field names are literals).
func mustSet(t *table.Table, k, v value.Value) {
	if err := t.Set(k, v); err != nil {
		panic(err)
	}
}

// newFileHandle builds the userdata for a stream — the official newfile/
// newprefile family (liolib.c:201-206, 253-258): a userdata carrying the
// *Stream payload with the FILE* metatable (luaL_setmetatable — the same seam
// A1's SetUserdataMetatable mirrors: objbarrier + checkfinalizer, so the __gc
// finalization registration rides here).
func newFileHandle(L *runtime.State, s *Stream) value.Value {
	ud := L.NewUserdata(s)
	L.SetUserdataMetatable(ud, fileMetatable(L).Wrap())
	return ud
}

// fileMetatable reads the registry's FILE* slot (luaL_newmetatable's
// registration, lauxlib.c:322) — nil when the io library is not open.
func fileMetatable(L *runtime.State) *table.Table {
	mt, _ := table.AsTable(L.Registry().Get(L.NewString(fileHandle)))
	return mt
}
