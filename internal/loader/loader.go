// Package loader implements golua54's chunk-loading mechanism: the official
// lua_load (lapi.c:1087-1108), luaL_loadbufferx (lauxlib.c:856-862),
// luaL_loadfilex (lauxlib.c:797-837), the protected parser (checkmode /
// f_parser / luaD_protectedparser, ldo.c:1009-1052) and the generic reader
// protocol (lbaselib.c:370-384). It is the single chunk-compilation path
// consumed by base's load/loadfile/dofile (STD-006) and package's
// searcher_Lua.
//
// Architecture — streamed reader (ZIO mirror): the official lexer pulls
// chunks from the reader on demand through the ZIO buffer (luaZ_fill,
// lio.c/lzio.c), the parser drives the lexer, and a parse error stops the
// reader at once. golua54 mirrors that geometry (the KI-031 closure,
// 2026-12-18): LoadReader pumps the reader into the lexer chunk by chunk
// (lexer.NewPumped), one generic_reader call per fill, nil-or-empty = EOZ
// (lzio.c:30-31), a raise unwinding through the parse to the protected
// boundary. A string source (Load/LoadFile/LoadStdin) is a one-shot slice
// over the same lexer — no pump, identical scanning. Probes p22/p36 pin
// the official's interleaving: the reader-call counts around a parse error,
// the empty-string EOF arm, tokens split across chunks, and the raise
// decoration; a well-behaved reader sees the same count on both sides
// (chunks plus the one nil call — the main chunk needs EOF).
//
// Architecture — binary chunks (BC-004): a source whose first byte is
// LUA_SIGNATURE[0] (0x1b) goes through bytecode.Undump (the luaU_undump /
// lundump.c mirror) instead of the lexer — the collected-source path feeds a
// strings.Reader, LoadReader feeds a pumpReader over the same pump (one
// generic_reader call per fill, EOZ = io.EOF, a reader raise panicking
// through Undump's frame to the protection boundary — the official longjmp
// mirror; ldo.c:1021-1029). The undumped main proto is bound exactly as the
// official binds a freshly parsed main closure: luaF_initupvals closed-nil
// slots, then lua_load's slot-0 environment binding (lapi.c:1098-1104).
//
// Error contract: every entry point returns (fn, errObj, err) where
//
//	fn     the loaded callable (a wrapped closure) on success, nil on failure;
//	errObj the Lua error object on failure (the official's error value: usually
//	       a string, but error() accepts any value — the object passes through
//	       unchanged); nil value on success;
//	err    a Go-level failure (nil unless something other than a Lua error
//	       occurred — internal-invariant violations only).
//
// The load family (load_aux, lbaselib.c:323-337) turns a failure into the
// two results (nil, errObj); the caller owns that rendering.
package loader

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"syscall"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/compiler"
	"github.com/huism/golua54/internal/lexer"
	"github.com/huism/golua54/internal/parser"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// ModeNil is the sentinel for the official's NULL mode argument (the
// luaL_optstring(L, n, NULL) default of loadfile/dofile/searcher_Lua):
// checkmode is skipped entirely (ldo.c:1010 "if (mode && ...)"). It is a
// distinct value from the empty string, which the official REJECTS:
// strchr("", 't') == NULL, so checkmode throws its ldo.c:1012 message
// "attempt to load a %s chunk (mode is '%s')" rendered with the empty
// mode. A Lua program passing "\x00" as the mode is indistinguishable
// from NULL here — a pathological, documented edge.
const ModeNil = "\x00"

// ModeDefault is luaB_load's default mode (lbaselib.c:391
// luaL_optstring(L, 3, "bt")): both binary and text accepted.
const ModeDefault = "bt"

// binarySignature is LUA_SIGNATURE[0] (ldo.c:1022): the first byte of a
// precompiled chunk. A chunk with this signature that passes the binary mode
// check goes through bytecode.Undump (BC-004 — the luaU_undump/lundump.c
// mirror), never a fake success (CLAUDE.md §6).
const binarySignature = 0x1b

// Load compiles src (already-collected source text) — or undumps it when it
// carries the binary signature (BC-004) — as a chunk named chunkname and
// returns the wrapped closure with its _ENV upvalue bound to env. This is
// the core of the official lua_load (lapi.c:1087) minus the streaming
// reader (the source is collected by the caller).
//
// chunkname follows the official convention ('@file', '=name', or a plain
// string); it is the proto source and the parse-error decoration prefix
// (runtime.ChunkID). mode is the official mode string (ModeNil = no check,
// ModeDefault = "bt"). env is the value bound as the chunk's _ENV upvalue —
// the caller passes L.Globals().Wrap() for the default (lua_load binds
// getGtable, lapi.c:1100-1103) or an explicit load(..., env) argument.
func Load(L *runtime.State, src, chunkname, mode string, env value.Value) (value.Value, value.Value, error) {
	// SEC-002 chunk ceiling (Limits.MaxChunkSize): the collected source past
	// the cap is rejected on the load error channel (the official load shape:
	// nil + message) before any dispatch. The official has no chunk-size knob
	// — the ceiling is the restricted-mode extension (registered in
	// docs/compatibility/security.md). LoadFile/LoadStdin cap their reads too
	// (this check then only sees post-initialPortion bytes); LoadReader streams
	// past the collected prefix and counts in its pump instead.
	if lim := L.ChunkSizeLimit(); lim > 0 && int64(len(src)) > lim {
		return value.Nil(), value.Str(runtime.BudgetMessage(runtime.BudgetChunkSize)), nil
	}
	// f_parser first-character dispatch (ldo.c:1021-1029): 0x1b selects the
	// binary path, anything else (including EOF on an empty source) the text
	// path.
	if len(src) > 0 && src[0] == binarySignature {
		if msg, bad := checkmode(mode, 'b', "binary"); bad {
			return value.Nil(), value.Str(msg), nil
		}
		// BC-004: the official luaU_undump (lundump.c:313-334) runs over the
		// bytes after the signature byte. The collected source is an
		// in-memory stream here (LoadFile/LoadStdin funnel through Load; the
		// reader path feeds Undump a pumpReader over the same pump instead).
		proto, uerr := bytecode.Undump(strings.NewReader(src[1:]), chunkname)
		if uerr != nil {
			var luaErr *runtime.Error
			if errors.As(uerr, &luaErr) {
				return value.Nil(), luaErr.Value, nil
			}
			// A raw Go I/O failure has no official counterpart; strings.Reader
			// only answers io.EOF, so this arm is defensive.
			return value.Nil(), value.Nil(), uerr
		}
		return wrapUndumpedMain(proto, env), value.Nil(), nil
	}
	if msg, bad := checkmode(mode, 't', "text"); bad {
		return value.Nil(), value.Str(msg), nil
	}

	// luaY_parser (the official parse+codegen, lparser.c): golua54 splits it
	// into lexer -> parser -> compiler over the collected source. The SEC-002
	// ceilings wire in here: the string-token cap on the lexer, the
	// parse-depth ceiling on the parser (0 = the official default).
	lex := lexer.NewString(src)
	if lim := L.StringLenLimit(); lim > 0 {
		lex.LimitStringLen(int(lim))
	}
	return compileText(lex, chunkname, env, L.ParseDepthLimit())
}

// compileText runs the parse+codegen+wrap tail over a lexed source (the
// codegen half of the official luaY_parser, lparser.c). Shared by Load
// (one-shot source) and LoadReader (pumped source). maxDepth is the SEC-002
// parse-depth ceiling (0 = the official DefaultMaxDepth). A parse or
// semantic error becomes the load error object (formatted with the
// chunkname); the upvalue-set invariant is an internal failure (a Go error,
// never a Lua value).
func compileText(lex *lexer.Lexer, chunkname string, env value.Value, maxDepth int) (value.Value, value.Value, error) {
	block, perr := parser.ParseWithDepth(lex, maxDepth)
	if perr != nil {
		return value.Nil(), value.Str(formatError(chunkname, perr)), nil
	}
	main, cerr := compiler.New(chunkname).CompileMain(block)
	if cerr != nil {
		return value.Nil(), value.Str(formatError(chunkname, cerr)), nil
	}
	// The main chunk captures exactly one upvalue: _ENV as an instack upvalue
	// at index 0 (the compiler's contract, compiler.go CompileMain; the harness
	// Run asserts the same). lua_load binds it to the global table
	// (lapi.c:1098-1104: "if (f->nupvalues >= 1) ... setobj(f->upvals[0]->v.p,
	// getGtable(L))"); golua54 binds the caller-supplied env (the default is
	// L.Globals()).
	if len(main.Upvalues) != 1 || !main.Upvalues[0].InStack || main.Upvalues[0].Idx != 0 {
		return value.Nil(), value.Nil(), fmt.Errorf("loader: main chunk upvalue set = %v, want the single _ENV (instack, idx 0)", main.Upvalues)
	}
	envUp := runtime.NewClosedUpvalue(env)
	fn := runtime.WrapFunction(&runtime.Function{
		Closure: &runtime.Closure{Proto: main, Upvalues: []*runtime.Upvalue{envUp}},
	})
	return fn, value.Nil(), nil
}

// wrapUndumpedMain binds an undumped main proto exactly as the official binds
// a freshly undumped main closure: luaF_initupvals (lfunc.c:48-59) creates
// every upvalue slot as a CLOSED upvalue holding nil ("make it closed":
// uv->v.p points at the slot's own storage), then lua_load binds slot 0 to
// the environment table when nupvalues >= 1 (lapi.c:1098-1104). The
// caller-supplied env is that binding — the default L.Globals(), or load's
// explicit env argument (load_aux's setupvalue override, lbaselib.c:323-337).
//
// The compiled path above asserts its upvalue shape (the compiler's
// main-chunk contract); the undumped path deliberately does not: the
// official's matching assert is debug-only (ldo.c:1030 lua_assert), and a
// hostile chunk may carry any descriptor count. Slots are bound as the
// official binds them — lua_load guards the slot-0 binding with
// nupvalues >= 1 (lapi.c:1098), so a 0-upvalue main chunk is simply left
// unbound. Code referencing an upvalue outside the set then hits the VM's
// bounds-checked diagnostic (upvalueAt -> *ErrIllegalInstruction — a
// Go-level error, never a panic or a Lua value), where a release-build
// official would read upvals[0] out of bounds (undefined behavior). The
// official luac never emits a 0-upvalue main chunk (every main chunk
// carries the _ENV upvalue), so that arm is pathological input only — the
// registered BC-004 deviation is the diagnostic instead of UB.
func wrapUndumpedMain(proto *bytecode.Proto, env value.Value) value.Value {
	ups := make([]*runtime.Upvalue, len(proto.Upvalues))
	for i := range ups {
		ups[i] = runtime.NewClosedUpvalue(value.Nil()) // luaF_initupvals: closed nil slot
	}
	if len(ups) >= 1 {
		ups[0] = runtime.NewClosedUpvalue(env) // lua_load slot-0 binding (lapi.c:1098-1104)
	}
	return runtime.WrapFunction(&runtime.Function{
		Closure: &runtime.Closure{Proto: proto, Upvalues: ups},
	})
}

// pumpReader adapts the reader pump to the io.Reader face bytecode.Undump
// consumes (BC-004): the official luaU_undump pulls the chunk bytes through
// the same ZIO the reader feeds (ldo.c:1024 passes p->z straight through),
// so Read serves bytes from the current pump chunk and refills through pump
// on exhaustion — one generic_reader call per fill, EOZ (pump's nil/empty
// result) as io.EOF. A Lua raise inside a pump call panics *runtime.Error
// through Read and Undump's frame to the protection boundary — the official
// longjmp mirror. pump never answers (chunk, true) with an empty chunk (the
// empty-string result is EOZ at the fill itself, lzio.c:30-31), so the
// refill loop terminates.
type pumpReader struct {
	pump func() ([]byte, bool)
	cur  []byte
}

// Read implements io.Reader.
func (p *pumpReader) Read(dst []byte) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}
	for len(p.cur) == 0 {
		chunk, ok := p.pump()
		if !ok {
			return 0, io.EOF
		}
		p.cur = chunk
	}
	n := copy(dst, p.cur)
	p.cur = p.cur[n:]
	return n, nil
}

// LoadReader loads from a reader function (the generic_reader protocol,
// lbaselib.c:370-384), streaming chunks into the lexer exactly as the
// official streams them through ZIO (lzio.c) — the parser drives the lexer
// and the lexer pulls from the reader on demand (the KI-031 closure,
// 2026-12-18):
//
//   - a fill runs when the scanner needs a byte and the collected source is
//     exhausted (the official zgetc → luaZ_fill at n==0, lzio.h:20);
//   - a nil result is EOF, and so is an empty-string result (the official
//     lzio.c:30-31 maps both to EOZ); EOZ is sticky — the official parser
//     stops pulling at TK_EOS and never calls the reader again (probe p36
//     s1/s2 pin the call counts);
//   - a string result is taken verbatim; a number is coerced exactly as
//     lua_tolstring does (luaO_tostring -> tostringbuff,
//     value.NumberToString); any other kind raises the official "reader
//     function must return a string" (luaL_error: decorated with
//     luaL_where(L, 1) — the frame above load — then thrown through
//     lua_error -> luaG_errormsg, lapi.c:1248; golua54's L.Raise mirrors
//     that, applying the errfunc at the raise site);
//   - a raise from the reader becomes the load error object: the official
//     reader lua_call (generic_reader, lbaselib.c:374) longjmps to the
//     protected parser (ldo.c:1009-1052) wherever the raise happens —
//     mid-token included;
//     golua54 unwinds the same way (a *runtime.Error panic through
//     protectedRun, pcall.go) to the boundary below;
//   - a parse error stops the reader at once (the official parser drives
//     the lexer; probe p36 s3 / p22: the erroring token's peek byte decides
//     whether one more fill runs before the error is reported).
//
// A single protection boundary wraps the whole parse region (mode dispatch +
// first-byte fill + lexer + parser + compiler, or undump) where the official
// luaD_protectedparser sits, so a raise at any depth restores the state
// fields and closes the unwound region exactly as the official does. A
// well-behaved reader (terminating with nil) sees the same call count as
// the old drain did — chunks plus the one nil call — so the p10-family
// batteries are unaffected.
func LoadReader(L *runtime.State, reader value.Value, chunkname, mode string, env value.Value) (value.Value, value.Value, error) {
	var (
		fn     value.Value
		errObj value.Value
		goFail error // an internal-invariant Go failure inside a reader call
		eof    bool  // sticky EOZ (the pump never calls the reader again)
		// SEC-002 chunk accounting: the cumulative pumped source bytes and the
		// overflow flag (the pump crossed Limits.MaxChunkSize mid-stream).
		chunkTotal int64
		overflow   bool
	)
	// pump: one generic_reader call per fill (the official luaZ_fill,
	// lzio.c:23-35). The call runs inside a protection boundary mirroring
	// the official per-call lua_call region: a failed reader frame would
	// otherwise leak four fields (the frame stays on L.frames with L.ci
	// pointing at it, L.top keeps the register window, the nyci-marked
	// nCCalls increment leaks — ccall's longjmp rule, call.go:156-193),
	// and Pcall restores exactly those four (pcall.go:81-99) and runs
	// CloseProtected on the unwound region. Without this the p31 probe
	// (pcall(load, function() error("late",0) end)) returned corrupted
	// extra results: the official returns the two results (nil, "late")
	// with a balanced stack. A Lua raise is then panicked carrying the
	// *runtime.Error so it unwinds through the lexer/parser to the outer
	// boundary (the official's longjmp); a Go-level failure is recorded in
	// goFail and reported as EOZ — the outer check below gives it priority
	// over whatever the truncated parse produced (a Go failure has no
	// official counterpart; internal caliber).
	pump := func() ([]byte, bool) {
		if eof {
			return nil, false
		}
		funcIdx := L.Top()
		if err := L.Push(reader); err != nil {
			eof = true
			goFail = err
			return nil, false
		}
		// The official generic_reader calls the reader with lua_call(L, 0, 1)
		// (lbaselib.c:374) — luaD_callnoyield, so the reader runs non-yieldable
		// (TD-002/ADR-0005: a yield inside a reader raises the boundary error).
		if cerr := L.Pcall(func() error { return L.CallNoYield(funcIdx, 1) }); cerr != nil {
			// Pcall restored top to funcIdx+1 (the pushed reader slot); pop it so
			// the stack is balanced exactly as the success path leaves it below.
			_ = L.SetTop(funcIdx)
			eof = true
			// A Lua error raised by the reader becomes the load error object
			// (the official's luaD_protectedparser catches it). errfunc was
			// already applied at the raise site (applyErrfunc <- luaG_errormsg).
			var luaErr *runtime.Error
			if errors.As(cerr, &luaErr) {
				panic(cerr) // unwind through the parse to the outer boundary
			}
			goFail = cerr // Go-level failure
			return nil, false
		}
		v := L.Get(funcIdx)
		if err := L.SetTop(funcIdx); err != nil { // pop the result (stack balanced)
			eof = true
			goFail = err
			return nil, false
		}
		if v.IsNil() {
			eof = true
			return nil, false // EOF: the reader returned nil (generic_reader: NULL)
		}
		var chunk []byte
		switch {
		case v.IsString():
			s := v.Str()
			if len(s) == 0 {
				// An empty result is EOZ at the fill itself (the official
				// lzio.c:30-31 `buff == NULL || size == 0`) — probe p36 s2
				// pins it: the reader is never called again.
				eof = true
				return nil, false
			}
			chunk = []byte(s)
		case v.IsNumber():
			// lua_isstring is true for numbers; lua_tolstring coerces them
			// (probe p10c pinned the coercion + termination-on-nil).
			chunk = []byte(value.ToString(v))
		default:
			// luaL_error "reader function must return a string" (lbaselib.c:381):
			// luaL_where(L, 1) decorates with the frame above load's C frame
			// (a Lua caller decorates "src:line: "; a pcall/C caller yields the
			// bare message — probe p10d vs p10b), then lua_error throws it
			// through the errfunc mechanism.
			msg := L.Where(1) + "reader function must return a string"
			err := L.Raise(value.Str(msg))
			var luaErr *runtime.Error
			if errors.As(err, &luaErr) {
				panic(err) // the raise unwinds to the outer boundary
			}
			eof = true
			goFail = err
			return nil, false
		}
		// SEC-002 chunk ceiling (Limits.MaxChunkSize): the cumulative pumped
		// bytes past the cap end the stream here (EOZ) and flag the overflow;
		// the check below the parse region reports the budget on the load
		// error channel, taking priority over whatever the truncated source
		// produced (the stream ended by budget decree, not by a syntax fault).
		if lim := L.ChunkSizeLimit(); lim > 0 {
			chunkTotal += int64(len(chunk))
			if chunkTotal > lim {
				overflow = true
				eof = true
				return nil, false
			}
		}
		return chunk, true
	}
	// The single protection boundary: the official luaD_protectedparser
	// (ldo.c:1009-1052) wraps the whole parse region, so a reader raise at
	// any depth — mid-token included — unwinds here with the state fields
	// restored and the region closed.
	perr := L.Pcall(func() error {
		// f_parser's first-byte dispatch (ldo.c:1021-1029): the official peeks
		// via zgetc (lzio.h:20) — the first fill runs here (reader call #1); an
		// empty stream (EOZ on the first fill) is the empty-source text path
		// (probe p36 s2: "" loads the empty program).
		var first []byte
		if chunk, ok := pump(); ok {
			first = chunk
		}
		if len(first) > 0 && first[0] == binarySignature {
			if msg, bad := checkmode(mode, 'b', "binary"); bad {
				fn, errObj = value.Nil(), value.Str(msg)
				return nil
			}
			// BC-004: the official luaU_undump (lundump.c:313-334) reads the
			// rest of the chunk through the same stream (ldo.c:1024 passes
			// p->z straight through) — the pump adapts to io.Reader in
			// pumpReader below. The format error rides the errObj channel (not
			// the panic channel) so the goFail priority below is preserved
			// exactly as the text path's parse-error routing gives it; a
			// pumpReader can only answer io.EOF, so the raw-Go-error arm is
			// defensive.
			proto, uerr := bytecode.Undump(&pumpReader{pump: pump, cur: first[1:]}, chunkname)
			if uerr != nil {
				var luaErr *runtime.Error
				if errors.As(uerr, &luaErr) {
					fn, errObj = value.Nil(), luaErr.Value
					return nil
				}
				return uerr
			}
			fn = wrapUndumpedMain(proto, env)
			return nil
		}
		if msg, bad := checkmode(mode, 't', "text"); bad {
			fn, errObj = value.Nil(), value.Str(msg)
			return nil
		}
		var cerr error
		lex := lexer.NewPumped(first, pump)
		if lim := L.StringLenLimit(); lim > 0 {
			lex.LimitStringLen(int(lim))
		}
		fn, errObj, cerr = compileText(lex, chunkname, env, L.ParseDepthLimit())
		return cerr
	})
	if perr != nil {
		// A Lua error in flight (a reader raise) becomes the load error
		// object; a Go-level failure surfaces as the Go error.
		var luaErr *runtime.Error
		if errors.As(perr, &luaErr) {
			return value.Nil(), luaErr.Value, nil
		}
		return value.Nil(), value.Nil(), perr
	}
	if goFail != nil {
		return value.Nil(), value.Nil(), goFail
	}
	if overflow {
		// The chunk ceiling fired mid-stream: the truncated parse's own
		// diagnostics (errObj, if any) must not mask it — the stream ended by
		// budget decree, and the budget is what the caller needs to see.
		return value.Nil(), value.Str(runtime.BudgetMessage(runtime.BudgetChunkSize)), nil
	}
	return fn, errObj, nil
}

// LoadFile reads filename and loads it as "@filename" (the official
// luaL_loadfilex, lauxlib.c:797-837): the initial portion is resolved exactly
// as the official does (initialPortion, lauxlib.c:813-828 — skipBOM, an
// optional leading '#' comment line, and the binary-signature test on the
// first VALID character). A missing/unreadable file yields the official
// errfile shape "cannot open <name>: <reason>" (lauxlib.c:750-759, the open
// arm :811). mode is the official mode string (ModeNil for loadfile/dofile's
// NULL default).
func LoadFile(L *runtime.State, filename, mode string, env value.Value) (value.Value, value.Value, error) {
	chunkname := "@" + filename
	src, err := os.Open(filename)
	if err != nil {
		// errfile(L, "open", ...) (lauxlib.c:811): the filename in the message
		// is the bare name (the official reads lua_tostring(fnameindex)+1,
		// skipping the '@' the chunkname pushed).
		return value.Nil(), value.Str("cannot open " + filename + ": " + strerror(err)), nil
	}
	defer src.Close()
	// SEC-002 chunk ceiling (Limits.MaxChunkSize): the read is capped at
	// lim+1 bytes — a file past the cap reports the budget on the load error
	// channel instead of committing the full read (the official
	// luaL_loadfilex reads unbounded; the ceiling is the restricted-mode
	// extension). The caliber measures the file as read, BEFORE initialPortion's
	// shebang/BOM strip: a file whose opening line alone exceeds the cap is
	// over budget by the same measure (registered in security.md).
	var (
		data []byte
		rerr error
	)
	if lim := L.ChunkSizeLimit(); lim > 0 {
		data, rerr = io.ReadAll(io.LimitReader(src, lim+1))
		if rerr == nil && int64(len(data)) > lim {
			return value.Nil(), value.Str(runtime.BudgetMessage(runtime.BudgetChunkSize)), nil
		}
	} else {
		data, rerr = io.ReadAll(src)
	}
	if rerr != nil {
		// errfile(L, "read", ...) (lauxlib.c:833).
		return value.Nil(), value.Str("cannot read " + filename + ": " + strerror(rerr)), nil
	}
	return Load(L, string(initialPortion(data)), chunkname, mode, env)
}

// LoadStdin reads the process stdin and loads it as "=stdin" (the official
// luaL_loadfilex NULL-filename path, lauxlib.c:803-806: chunkname "=stdin",
// lf.f = stdin). initialPortion applies exactly as for a file (the official
// runs skipcomment on the stdin stream too, lauxlib.c:814); the binary
// reopen arms (lauxlib.c:818-822) are filename-only — on stdin the stream
// already sits after the comment, so the signature test sees the same byte
// and the source starts at it either way.
// A stdin read failure is a Go-level error: the official's errfile("read")
// path needs a real file to name, and a stdin read error has no Lua file
// behind it (registered deviation — pathological; in practice stdin is /dev/null,
// a pipe, or an interactive terminal, none of which fail ReadAll).
func LoadStdin(L *runtime.State, mode string, env value.Value) (value.Value, value.Value, error) {
	// SEC-002 chunk ceiling: the same capped-read caliber as LoadFile — the
	// read is bounded before the budget check, not after committing it.
	var (
		data []byte
		err  error
	)
	if lim := L.ChunkSizeLimit(); lim > 0 {
		data, err = io.ReadAll(io.LimitReader(os.Stdin, lim+1))
		if err == nil && int64(len(data)) > lim {
			return value.Nil(), value.Str(runtime.BudgetMessage(runtime.BudgetChunkSize)), nil
		}
	} else {
		data, err = io.ReadAll(os.Stdin)
	}
	if err != nil {
		return value.Nil(), value.Nil(), err
	}
	return Load(L, string(initialPortion(data)), "=stdin", mode, env)
}

// checkmode mirrors the official checkmode (ldo.c:1009-1015): when a mode is
// present and does not contain the wanted kind character, the official pushes
// "attempt to load a %s chunk (mode is '%s')" and throws. The NULL mode
// (ModeNil sentinel) skips the check. Returns the message and whether the
// check failed.
func checkmode(mode string, kind byte, kindName string) (string, bool) {
	if mode == ModeNil {
		return "", false // NULL mode: no check (ldo.c:1010 "if (mode && ...)")
	}
	if strings.IndexByte(mode, kind) < 0 {
		return fmt.Sprintf("attempt to load a %s chunk (mode is '%s')", kindName, mode), true
	}
	return "", false
}

// formatError renders a parse/compile error with the official chunk decoration
// "chunkID:LINE: MSG[ near X]" (the chunkID is runtime.ChunkID of the chunk
// name; parser.Error.FormatChunked and the compiler semantic-error family both
// compose it). The decoration is what the official luaX_syntaxerror /
// codegen-error path produces (probe p09: load("x =") ->
// `[string "x ="]:1: unexpected symbol near <eof>`).
func formatError(chunkname string, err error) string {
	cid := runtime.ChunkID(chunkname)
	var perr *parser.Error
	if errors.As(err, &perr) {
		return perr.FormatChunked(cid)
	}
	// A lexical error reaches Parse's err slot raw (parser.go's setErr keeps
	// the *lexer.Error — the official lexerror decorates at the throw,
	// llex.c:111-112, so no parser layer wraps it): the same
	// chunkID:LINE: MSG[ near X] composition applies.
	var lerr *lexer.Error
	if errors.As(err, &lerr) {
		return lerr.FormatChunked(cid)
	}
	var cerr *compiler.Error
	if errors.As(err, &cerr) {
		if cerr.Line > 0 {
			return cid + ":" + strconv.Itoa(cerr.Line) + ": " + cerr.Msg
		}
		return cerr.Msg
	}
	return err.Error()
}

// initialPortion resolves the source luaL_loadfilex feeds lua_load (the
// official's initial-portion logic, lauxlib.c:813-828): skip an optional
// complete UTF-8 BOM (skipBOM, lauxlib.c:768-774), skip a leading '#' comment
// line (skipcomment, lauxlib.c:784-794), then test the first VALID character:
//
//   - '#' comment + binary signature (LUA_SIGNATURE[0] = 0x1B, lauxlib.c:816):
//     the official drops the '\n' placeholder (lauxlib.c:817) and — for a
//     real file — reopens it in binary mode and re-reads the comment
//     (lauxlib.c:818-822), so the stream restarts after the comment and the
//     source is the signature + the rest. The in-memory read makes the reopen
//     byte-identical; its errfile("reopen") arm (lauxlib.c:821) is therefore
//     unreachable here (the file is already fully read) — a documented
//     simplification, not an observable divergence.
//   - '#' comment + text: the source is the '\n' placeholder (the line-number
//     correction, lauxlib.c:814-815) + the first valid character + the rest,
//     so the code stays on its original FILE line.
//   - no comment: the source starts at the first valid character (a complete
//     BOM is consumed; the signature test then sees the raw first byte).
//
// An incomplete BOM (0xEF not followed by 0xBB 0xBF) is left in place so the
// parser rejects it (the official forces the error — no chunk can start with
// 0xEF, lauxlib.c:762-767).
func initialPortion(data []byte) []byte {
	i := 0
	if len(data) >= 3 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF {
		i = 3 // consume the BOM; the first valid character is data[3]
	}
	if i >= len(data) || data[i] != '#' {
		return data[i:] // no comment: keep the first valid character
	}
	// '#' comment line: skip to (and past) the first '\n' (skipcomment scans
	// for '\n' or EOF, lauxlib.c:787-789); c is the byte after it (lauxlib.c:
	// 790) — EOF when the comment ends the stream.
	j := i
	for j < len(data) && data[j] != '\n' {
		j++
	}
	if j+1 < len(data) && data[j+1] == binarySignature {
		// Binary file after a comment line: the placeholder is dropped and the
		// source starts at the signature (lauxlib.c:816-817).
		return data[j+1:]
	}
	if j < len(data) {
		return append([]byte{'\n'}, data[j+1:]...)
	}
	return []byte{'\n'} // comment ran to EOF: just the placeholder
}

// strerror maps a file-open/read failure onto the official strerror(errno)
// rendering used by errfile (lauxlib.c:754): the syscall.Errno rides the Go
// error chain (errors.As — every open/read failure os.ReadFile-style carries
// one, verified for ENOENT/EISDIR/ELOOP/ENOTDIR/ENAMETOOLONG/EACCES), and the
// table renders it through the host glibc's C-locale strings — the same
// strerror(3) the official C build calls (authoritatively captured: a host
// gcc probe over the table range, 2026-12-18). Numbers outside the table take
// glibc's own "Unknown error %d" fallback. A synthetic Go error (no Errno) has
// no official counterpart — the loader's file operations always carry one —
// and keeps its Go text (documented caliber, docs/compatibility/package.md).
// This closes the KI-032 rare-errno deviation: the reachable set (ELOOP,
// ENOTDIR, ENAMETOOLONG, EISDIR, EMFILE, EROFS, ...) now renders the official
// strings, pinned by the loader unit battery and the p35 differential probe.
func strerror(err error) string {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return err.Error() // synthetic Go error — no errno, no official counterpart
	}
	if msg, ok := errnoMessages[int(errno)]; ok {
		return msg
	}
	return fmt.Sprintf("Unknown error %d", int(errno)) // glibc's own fallback
}

// StrError is the exported caliber of strerror: the glibc C-locale
// rendering a file-operation error carries. cmd/luac's cannot() messages
// (luac.c:48-52 — open/write/close failures on the dump target) share
// the loader's open/read table, so the CLI and the load paths render
// the same errno strings from one source.
func StrError(err error) string { return strerror(err) }

// errnoMessages is the glibc C-locale strerror table for the errno range a
// file open/read can raise (errno.h, Linux/glibc — the strings are the host
// glibc's own, captured authoritatively through a C strerror(3) probe over
// the whole range; the io/os libraries carry the same caliber in their own
// tables). The range reaches 40 because open(2) raises ENAMETOOLONG (36)
// and ELOOP (40) beyond the io table's 34.
var errnoMessages = map[int]string{
	1:  "Operation not permitted",           // EPERM
	2:  "No such file or directory",         // ENOENT
	3:  "No such process",                   // ESRCH
	4:  "Interrupted system call",           // EINTR
	5:  "Input/output error",                // EIO
	6:  "No such device or address",         // ENXIO
	7:  "Argument list too long",            // E2BIG
	8:  "Exec format error",                 // ENOEXEC
	9:  "Bad file descriptor",               // EBADF
	10: "No child processes",                // ECHILD
	11: "Resource temporarily unavailable",  // EAGAIN
	12: "Cannot allocate memory",            // ENOMEM
	13: "Permission denied",                 // EACCES
	14: "Bad address",                       // EFAULT
	15: "Block device required",             // ENOTBLK
	16: "Device or resource busy",           // EBUSY
	17: "File exists",                       // EEXIST
	18: "Invalid cross-device link",         // EXDEV
	19: "No such device",                    // ENODEV
	20: "Not a directory",                   // ENOTDIR
	21: "Is a directory",                    // EISDIR
	22: "Invalid argument",                  // EINVAL
	23: "Too many open files in system",     // ENFILE
	24: "Too many open files",               // EMFILE
	25: "Inappropriate ioctl for device",    // ENOTTY
	26: "Text file busy",                    // ETXTBSY
	27: "File too large",                    // EFBIG
	28: "No space left on device",           // ENOSPC
	29: "Illegal seek",                      // ESPIPE
	30: "Read-only file system",             // EROFS
	31: "Too many links",                    // EMLINK
	32: "Broken pipe",                       // EPIPE
	33: "Numerical argument out of domain",  // EDOM
	34: "Numerical result out of range",     // ERANGE
	35: "Resource deadlock avoided",         // EDEADLK
	36: "File name too long",                // ENAMETOOLONG
	37: "No locks available",                // ENOLCK
	38: "Function not implemented",          // ENOSYS
	39: "Directory not empty",               // ENOTEMPTY
	40: "Too many levels of symbolic links", // ELOOP
}
