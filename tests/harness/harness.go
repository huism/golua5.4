// Package harness is the shared support package for the end-to-end Lua
// program tests (VM-005): a test _ENV whose natives mirror the official
// builtins the corpus needs (print/type/tostring/error/pcall/xpcall/
// setmetatable) plus the real coroutine library (COR-006) and the real
// collectgarbage global (GC-003), and a compile+execute helper that runs a
// program through the REAL compiler and VM end-to-end inside a protection
// boundary.
//
// The natives are test scaffolding, not production code: they exist so the
// corpus programs (which may only use the harness natives — no stdlib
// beyond them, per the corpus constraints) run identically under golua54
// and the official interpreter. Each native cites the official source it
// mirrors. The single source of truth for the program corpus and its
// official-derived goldens is corpus.go in this package; both
// tests/integration/e2e_test.go (fixed goldens, self-contained) and
// tests/differential/vm_prog_diff_test.go (live official comparison)
// iterate over it.
//
// Corpus constraints (documented here so every consumer sees them):
//   - No stdlib beyond the harness natives, the coroutine library and
//     collectgarbage (no pairs/ipairs/next/select, no string.*/math.*/
//     table.* — those are Phase 8 stdlib territory). The coroutine table
//     is the real internal/stdlib/coroutine mirror (COR-006) and
//     collectgarbage the real internal/stdlib/base mirror (GC-003), both
//     registered by NewEnv. Generic-for programs hand-build their
//     iterator closures.
//   - setmetatable is a harness FIXTURE (VM-007): metamethod corpus programs
//     cannot exist without it, and the real base-library setmetatable is
//     Phase 8. The fixture mirrors the official valid-path semantics
//     (luaB_setmetatable, lbaselib.c:137-146); invalid arguments fail loudly
//     as harness errors (test bugs), never silently.
//   - No string arithmetic (the official string-metatable arithmetic path
//     is a Phase 8 boundary — KI-020).
//   - <close> IS supported (CMP-008 codegen + VM-008 execution) and covered
//     by the p39-p63 corpus batch. goto/label IS supported (CMP-007) and
//     covered by the p19-p30 corpus batch.
//   - print only receives scalar values (nil/bool/number/string); reference
//     kinds (table/function) have address-based official rendering that is
//     not comparable, so printNative refuses them loudly instead of faking
//     output.
package harness

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"strings"

	"golua54/internal/compiler"
	"golua54/internal/lexer"
	"golua54/internal/parser"
	"golua54/internal/runtime"
	"golua54/internal/stdlib/base"
	"golua54/internal/stdlib/coroutine"
	"golua54/internal/table"
	"golua54/internal/token"
	"golua54/internal/value"
	"golua54/internal/vm"
)

// Run compiles src as the main chunk named chunkName (official chunk-name
// convention "@<name>", so error decoration renders "<name>:<line>: ") and
// executes it end-to-end — vm.PrecallLua + vm.Execute — inside a protection
// boundary with a fresh harness env. print output is appended to out.
//
// The returned error is the protection-boundary error: a *runtime.Error for
// Lua errors (callers distinguish with errors.As), or nil on success.
// Parse/compile failures are returned as plain errors (not *runtime.Error),
// so callers can tell a malformed corpus program from a Lua-level error.
func Run(chunkName, src string, out *bytes.Buffer) error {
	block, err := parser.Parse(lexer.NewString(src))
	if err != nil {
		return fmt.Errorf("harness: parse %s: %w", chunkName, err)
	}
	main, err := compiler.New("@" + chunkName).CompileMain(block)
	if err != nil {
		return fmt.Errorf("harness: compile %s: %w", chunkName, err)
	}
	// The main chunk captures exactly one upvalue: the _ENV supplied as an
	// instack upvalue at index 0 (the harness pushes the closure with the
	// env as its single stack slot).
	if len(main.Upvalues) != 1 || !main.Upvalues[0].InStack || main.Upvalues[0].Idx != 0 {
		return fmt.Errorf("harness: main chunk upvalue set = %v, want the single _ENV (instack, idx 0)", main.Upvalues)
	}
	env, err := NewEnv(out)
	if err != nil {
		return err
	}
	envUp := runtime.NewClosedUpvalue(env.Wrap())
	fn := runtime.WrapFunction(&runtime.Function{
		Closure: &runtime.Closure{Proto: main, Upvalues: []*runtime.Upvalue{envUp}},
	})
	L := runtime.NewState()
	if err := L.Push(fn); err != nil {
		return fmt.Errorf("harness: push closure: %w", err)
	}
	idx := L.Top() - 1
	return L.Pcall(func() error {
		ci, err := vm.PrecallLua(L, idx, 1)
		if err != nil {
			return err
		}
		return vm.Execute(L, ci)
	})
}

// IsLuaError reports whether err is a Lua-level boundary error (a
// *runtime.Error) rather than a harness/compile/Go-level failure.
func IsLuaError(err error) bool {
	var luaErr *runtime.Error
	return errors.As(err, &luaErr)
}

// LuaError extracts the Lua boundary error from err (nil if err is not a
// Lua error).
func LuaError(err error) *runtime.Error {
	var luaErr *runtime.Error
	if errors.As(err, &luaErr) {
		return luaErr
	}
	return nil
}

// NewEnv builds a fresh _ENV table with the harness natives registered:
// print, type, tostring, error, pcall, xpcall, setmetatable — plus the real
// coroutine library (COR-006) and the real collectgarbage global (GC-003).
func NewEnv(out *bytes.Buffer) (*table.Table, error) {
	env := table.New()
	set := func(name string, f runtime.NativeFunc) error {
		return env.Set(value.Str(name), runtime.WrapFunction(&runtime.Function{Native: f}))
	}
	if err := set("print", PrintNative(out)); err != nil {
		return nil, fmt.Errorf("harness: set print: %w", err)
	}
	if err := set("type", TypeNative); err != nil {
		return nil, fmt.Errorf("harness: set type: %w", err)
	}
	if err := set("tostring", ToStringNative); err != nil {
		return nil, fmt.Errorf("harness: set tostring: %w", err)
	}
	if err := set("error", ErrorNative); err != nil {
		return nil, fmt.Errorf("harness: set error: %w", err)
	}
	if err := set("pcall", PcallNative); err != nil {
		return nil, fmt.Errorf("harness: set pcall: %w", err)
	}
	if err := set("xpcall", XcallNative); err != nil {
		return nil, fmt.Errorf("harness: set xpcall: %w", err)
	}
	if err := set("setmetatable", SetmetatableNative); err != nil {
		return nil, fmt.Errorf("harness: set setmetatable: %w", err)
	}
	// GC-003: collectgarbage — the REAL internal/stdlib/base mirror of
	// luaB_collectgarbage (lbaselib.c:199-256), not a fixture. Phase 8
	// wires it into luaopen_base (base_funcs registration order,
	// lbaselib.c:506+); the harness registers the global directly so
	// corpus/probe programs can use it end-to-end. Context note: the
	// official CLI starts GENERATIONAL (lua.c:645-646 GCRESTART+GCGEN)
	// while golua54 runs incremental — probe programs that assert mode
	// names need an explicit collectgarbage("incremental") prefix (probe
	// cg05 pinned the CLI-side alternation for the Phase 10 registration).
	if err := set("collectgarbage", base.CollectgarbageNative); err != nil {
		return nil, fmt.Errorf("harness: set collectgarbage: %w", err)
	}
	// COR-006: the coroutine library — the REAL internal/stdlib/coroutine
	// mirror of lcorolib.c (NewLib = the luaopen_coroutine surface), not a
	// fixture. Phase 8 wires it into the standard-library loader
	// (require'coroutine'); the harness registers the table directly so
	// corpus/probe programs can use coroutine.* end-to-end.
	lib, err := coroutine.NewLib()
	if err != nil {
		return nil, fmt.Errorf("harness: coroutine library: %w", err)
	}
	if err := env.Set(value.Str("coroutine"), lib); err != nil {
		return nil, fmt.Errorf("harness: set coroutine: %w", err)
	}
	return env, nil
}

// YieldNative is the luaB_yield mirror (lcorolib.c:112-114): nresults is the
// native's argument count (the relative lua_gettop), k = NULL. A TEST FIXTURE
// for the direct-Resume geometry: NewCoroutine exposes it as the bare "yield"
// global (no coroutine library in that env). The library mirror landed with
// COR-006 (stdlib/coroutine.YieldNative, registered as coroutine.yield); this
// fixture stays for the pre-library tests and suspends the running coroutine
// through runtime.Yield.
func YieldNative(L *runtime.State) (int, error) {
	return 0, L.Yield(L.GetTop())
}

// NewCoroutine compiles src as a coroutine body named chunkName over a fresh
// harness env extended with yield, pushes the closure onto a new coroutine
// (the resume geometry: the body function is the single pushed value), and
// returns the coroutine ready for Resume. The caller drives Resume directly to
// exercise a yield crossing a protected call (COR-003) — the create+resume
// shape of the official probes, which is what carries the suspension status
// (coroutine.wrap drops it; see auxwrap).
//
// This mirrors Run's compile step (the same main-chunk over-_ENV contract) but
// targets a coroutine instead of the main thread, so the body's pcall/xpcall
// take lua_pcallk path 2 (yieldable) and a yield inside them travels the
// continuation machinery.
func NewCoroutine(chunkName, src string, out *bytes.Buffer) (*runtime.State, error) {
	block, err := parser.Parse(lexer.NewString(src))
	if err != nil {
		return nil, fmt.Errorf("harness: parse %s: %w", chunkName, err)
	}
	main, err := compiler.New("@" + chunkName).CompileMain(block)
	if err != nil {
		return nil, fmt.Errorf("harness: compile %s: %w", chunkName, err)
	}
	if len(main.Upvalues) != 1 || !main.Upvalues[0].InStack || main.Upvalues[0].Idx != 0 {
		return nil, fmt.Errorf("harness: main chunk upvalue set = %v, want the single _ENV (instack, idx 0)", main.Upvalues)
	}
	env, err := NewEnv(out)
	if err != nil {
		return nil, err
	}
	if err := env.Set(value.Str("yield"), runtime.WrapFunction(&runtime.Function{Native: YieldNative})); err != nil {
		return nil, fmt.Errorf("harness: set yield: %w", err)
	}
	envUp := runtime.NewClosedUpvalue(env.Wrap())
	fn := runtime.WrapFunction(&runtime.Function{
		Closure: &runtime.Closure{Proto: main, Upvalues: []*runtime.Upvalue{envUp}},
	})
	co := runtime.NewThread(runtime.NewState())
	if err := co.Push(fn); err != nil {
		return nil, fmt.Errorf("harness: push body: %w", err)
	}
	return co, nil
}

// SetmetatableNative mirrors luaB_setmetatable (lbaselib.c:137-146): a TEST
// FIXTURE (see the package doc — the real base library is Phase 8). Valid
// path: arg 1 must be a table, arg 2 a table (install) or nil (remove,
// lua_setmetatable with nil), and the table itself is returned. Invalid
// arguments raise harness-level errors (test bugs surface loudly, like
// PrintNative's refusal). The __metatable-protection check (lbaselib.c:
// 141-142, "cannot change a protected metatable") is unreachable for corpus
// programs — no corpus program protects a metatable — and is a documented
// simplification (the same pattern as XcallNative's handler check).
func SetmetatableNative(L *runtime.State) (int, error) {
	funcIdx := L.Ci().Func
	if L.Top() <= funcIdx+2 {
		return 0, fmt.Errorf("harness setmetatable: missing arg 2 (corpus constraint)")
	}
	obj := L.Get(funcIdx + 1)
	mtv := L.Get(funcIdx + 2)
	tbl, ok := table.AsTable(obj)
	if !ok {
		return 0, fmt.Errorf("harness setmetatable: arg 1 is %s, want table (corpus constraint)",
			obj.TypeName())
	}
	if mtv.IsNil() {
		tbl.SetMetatable(nil) // removal (lua_setmetatable(L, 1) with nil)
	} else {
		mt, ok := table.AsTable(mtv)
		if !ok {
			return 0, fmt.Errorf("harness setmetatable: arg 2 is %s, want nil or table (corpus constraint)",
				mtv.TypeName())
		}
		tbl.SetMetatable(mt)
		// GC-005: luaC_objbarrier (lapi.c:944) — the forward barrier protects
		// the new table->metatable reference (a black obj pointing at a white
		// mt must mark the mt). 5.4.9 has NO OP_SETMETATABLE (setmetatable is
		// library-only), so this library site is the only metatable barrier.
		// A freshly created (white) table makes it a no-op, but the seam keeps
		// the harness faithful to lua_setmetatable.
		L.ObjBarrier(obj, mtv)
		// GC-006: luaC_checkfinalizer (lapi.c:947) — register the finalizer
		// when the new metatable carries __gc (the official calls it only for
		// a non-nil mt, exactly this branch).
		L.CheckFinalizer(obj, mt)
	}
	if err := L.Push(obj); err != nil { // return 1: the table itself
		return 0, err
	}
	return 1, nil
}

// PrintNative mirrors print (lbaselib.c luaB_print): each argument rendered
// by tostring (value.ToString), tab-separated, newline-terminated. The
// output is appended to out. Reference kinds are refused loudly (corpus
// constraint — see the package doc).
func PrintNative(out *bytes.Buffer) runtime.NativeFunc {
	return func(L *runtime.State) (int, error) {
		var b strings.Builder
		funcIdx := L.Ci().Func
		for i := funcIdx + 1; i < L.Top(); i++ {
			if i > funcIdx+1 {
				b.WriteByte('\t')
			}
			v := L.Get(i)
			switch v.Kind() {
			case value.KindNil, value.KindBool, value.KindInt, value.KindFloat, value.KindString:
				b.WriteString(value.ToString(v))
			default:
				return 0, fmt.Errorf("harness print: %s value (arg %d) is not comparable (corpus constraint)",
					v.TypeName(), i-funcIdx-1)
			}
		}
		b.WriteByte('\n')
		out.WriteString(b.String())
		return 0, nil
	}
}

// TypeNative mirrors luaB_type (lbaselib.c): the type name of the first
// argument. value.TypeName maps the golua54 kinds onto the official type
// names (number/string/boolean/nil/table/function/thread/userdata).
func TypeNative(L *runtime.State) (int, error) {
	funcIdx := L.Ci().Func
	v := L.Get(funcIdx + 1)
	if err := L.Push(value.Str(v.TypeName())); err != nil {
		return 0, err
	}
	return 1, nil
}

// ToStringNative mirrors luaB_tostring (lbaselib.c:499-503, via
// luaL_tolstring, lauxlib.c) for the scalar kinds: the rendering equals
// print's (value.ToString). The official also accepts reference kinds, but
// their rendering is address-based ("table: 0x...") and not comparable, so
// the fixture refuses them loudly instead of faking output — same policy as
// PrintNative. The corpus only stringifies error objects, which are strings
// (p39-p63).
func ToStringNative(L *runtime.State) (int, error) {
	funcIdx := L.Ci().Func
	if L.Top() <= funcIdx+1 {
		return 0, fmt.Errorf("harness tostring: missing arg 1 (corpus constraint)")
	}
	v := L.Get(funcIdx + 1)
	switch v.Kind() {
	case value.KindNil, value.KindBool, value.KindInt, value.KindFloat, value.KindString:
		if err := L.Push(value.Str(value.ToString(v))); err != nil {
			return 0, err
		}
		return 1, nil
	}
	return 0, fmt.Errorf("harness tostring: %s value (arg 1) is not comparable (corpus constraint)",
		v.TypeName())
}

// ErrorNative mirrors luaB_error (lbaselib.c:114-124) with the complete
// official level semantics (VM-009):
//
//   - level = luaL_optinteger(L, 2, 1) (lauxlib.c:455-458 ->
//     luaL_checkinteger:445-453 -> lua_tointegerx -> luaV_tointeger
//     lvm.c:155-161: string values convert via l_strton -> luaO_str2num,
//     floats need an exact integer representation within int64). Missing
//     or nil -> 1; a number WITHOUT an integer representation (2.7, inf,
//     nan, "2.7", overflow) -> the interror message (lauxlib.c:436-442)
//     "number has no integer representation"; a non-number ("abc", true,
//     table, function) -> tag_error (lauxlib.c:208-211) "number expected,
//     got <type>". Both raise through luaL_argerror (lauxlib.c:176) +
//     luaL_error (lauxlib.c:235) as a LUA error whose object carries the
//     luaL_where(L, 1) decoration of the frame that called error ("" when
//     that frame has no line info — probe e04/e07/e08/e09).
//   - The level is read BEFORE the object (luaB_error order): error({},
//     "abc") raises the bad-argument error, not the raw table.
//   - The funcname in "bad argument #2 to 'error' (...)" is the literal
//     'error': the official derives it from lua_getinfo "n" with a
//     pushglobalfuncname fallback (probe e07 — a local alias still reports
//     'error' because the global binding is found by identity). The corpus
//     calls the registered global; the full name-derivation machinery is
//     funcnamefromcode territory (documented simplification).
//   - lua_settop(L, 1): a MISSING arg 1 is nil-filled — the object is nil,
//     never stale stack content (probe: pcall(error) -> false, nil).
//   - a STRING object with level > 0 is prefixed with luaL_where(level)
//     (lauxlib.c:217-228: "src:line: " of the frame that many levels above
//     the error call; C frames, the base sentinel, out-of-range levels and
//     frames without line info yield ""); level <= 0 or a non-string
//     object throws bare (L.Raise — the official lua_error channel).
func ErrorNative(L *runtime.State) (int, error) {
	funcIdx := L.Ci().Func
	level, badArg := errorLevel(L, funcIdx)
	if badArg != "" {
		// luaL_error (lauxlib.c:235-243): luaL_where(L, 1) prefixes the
		// message — level 1 from error's own frame = the caller of error.
		msg := L.Where(1) + "bad argument #2 to 'error' (" + badArg + ")"
		return 0, L.Raise(value.Str(msg))
	}
	var obj value.Value
	if L.Top() > funcIdx+1 {
		obj = L.Get(funcIdx + 1)
	} else {
		obj = value.Nil() // lua_settop(L, 1) nil-fill
	}
	if obj.IsString() && level > 0 {
		obj = value.Str(L.Where(int(level)) + obj.Str())
	}
	return 0, L.Raise(obj)
}

// errorLevel mirrors the official error-level coercion chain (see
// ErrorNative). It returns the level and a non-empty bad-argument reason
// ("" = accepted). The coercion is tri-state per the official: an integer
// result (accepted), a number without an integer representation (interror
// first branch), or a non-number (tag_error).
func errorLevel(L *runtime.State, funcIdx int) (level int64, reason string) {
	if L.Top() <= funcIdx+2 {
		return 1, "" // luaL_opt: missing arg -> default 1
	}
	v := L.Get(funcIdx + 2)
	if v.IsNil() {
		return 1, "" // lua_isnoneornil -> default
	}
	switch v.Kind() {
	case value.KindInt:
		return v.Int(), ""
	case value.KindFloat:
		// lua_isnumber(float) is true, so interror's first branch always
		// applies: the only question is the integer representation.
		if i, ok := floatToInt(v.Float()); ok {
			return i, ""
		}
		return 0, "number has no integer representation"
	case value.KindString:
		// lua_tointegerx string path: l_strton -> luaO_str2num (integer
		// path first, then float) — golua54's lexer port of the same.
		kind, i, f, ok := lexer.NumberFromString(v.Str())
		if !ok {
			return 0, "number expected, got " + v.TypeName() // not a number
		}
		if kind == token.Int {
			return i, ""
		}
		if j, ok := floatToInt(f); ok {
			return j, ""
		}
		return 0, "number has no integer representation"
	}
	return 0, "number expected, got " + v.TypeName()
}

// floatToInt mirrors luaV_flttointeger's strict conversion (the
// lua_tointegerx path): a float converts only when it has an exact integer
// representation within lua_Integer (int64) range — probes e08/e11 pin
// 2.0/-2.0/-2^63/MaxInt64 accepted and 2.7/2^63/inf/nan rejected.
func floatToInt(f float64) (int64, bool) {
	if math.IsNaN(f) || math.IsInf(f, 0) || f != math.Trunc(f) {
		return 0, false
	}
	if f >= -9223372036854775808.0 && f < 9223372036854775808.0 {
		return int64(f), true
	}
	return 0, false
}

// finishPcall is the official finishpcall continuation (lbaselib.c:462-470),
// registered as the PcallK continuation of both protected calls. Both push
// 'true' before the call, so on a completed call it returns everything on the
// stack minus 'extra' values below the results; on an error status it returns
// false + the error object (pushvalue(-2) — the object PcallK's seterrorobj
// equivalent placed at funcIdx, now two slots below top after pushing false).
// On LUA_YIELD (a yield crossing the boundary) it returns the yielded values
// — finishCcall's k-branch invokes it exactly then (ldo.c:744).
func finishPcall(L *runtime.State, status runtime.ThreadStatus, ctx runtime.KContext) (int, error) {
	if status != runtime.StatusOK && status != runtime.StatusYield {
		if err := L.Push(value.Bool(false)); err != nil {
			return 0, err
		}
		if err := L.Push(L.Get(L.Top() - 2)); err != nil {
			return 0, err
		}
		return 2, nil
	}
	return L.GetTop() - int(ctx), nil
}

// PcallNative mirrors luaB_pcall (lbaselib.c:472-483): checkany(1); push true;
// lua_insert(L, 1) -> <true, f, args...>; lua_pcallk(func, MULTRET, 0, 0,
// finishpcall); return finishpcall(L, status, 0). lua_insert(L, 1) is
// frame-relative — index 1 = ci->func+1 (index2stack, lapi.c:95-108) — so
// 'true' lands directly below f. The yield-crossing protection runs through
// L.PcallK (lapi.c:1043-1082): path 1 (main thread, non-yieldable) protects
// with no continuation; path 2 (coroutine) registers finishPcall as the C
// continuation so a yield crossing pcall unwinds via unroll + precover and
// re-enters finishPcall on resume (COR-003). Go-level errors (never Lua
// values — pcall.go taxonomy) propagate.
func PcallNative(L *runtime.State) (int, error) {
	base0 := L.Ci().Func + 1 // f slot
	if err := L.Push(value.Bool(true)); err != nil {
		return 0, err
	}
	// lua_insert(L, 1): move f (and everything above it) up one slot, 'true'
	// into index 1 (frame-relative). Descending copy avoids clobbering.
	for i := L.Top() - 1; i >= base0; i-- {
		L.Set(i+1, L.Get(i))
	}
	L.Set(base0, value.Bool(true))
	funcIdx := base0 + 1 // f's new position
	st, err := L.PcallK(funcIdx, runtime.MultRet, runtime.SlotNone, 0, finishPcall)
	if err != nil {
		return 0, err // Go failure or path-2 Lua error: propagate (precover above)
	}
	return finishPcall(L, st, 0)
}

// XcallNative mirrors luaB_xpcall (lbaselib.c:487-501): n=gettop;
// checktype(2,FUNCTION); push true; pushvalue(1) (f-copy); lua_rotate(L, 3, 2)
// -> <f, err, true, f-copy, args...>; lua_pcallk(f-copy, MULTRET, 2, 2,
// finishpcall); return finishpcall(L, status, 2). The protected call runs on
// the COPY — the handler stays below the call region, so the callee's frame
// registers can never overwrite it (calling f in place was diagnosed live as
// a runaway: f's R[0] clobbered the handler slot). The official lua_rotate
// moves true/f-copy BELOW the function's arguments so f receives them as
// arguments; the previous layout (<f, err, args, true, f-copy>) gave nargs=0
// and dropped xpcall's arguments (discovered in COR-003). golua54 has no
// Rotate primitive, so the left-rotation by 2 is done manually. The handler
// is installed as the errfunc for the duration of the protected call (the
// official lua_pcallk ef parameter, lapi.c:1055-1073); errors pass through it
// at their raise site (applyErrfunc <- luaG_errormsg) and its single result
// replaces the object. The official luaL_checktype on the handler is Phase 8
// stdlib territory; the corpus always passes a function (documented
// simplification).
func XcallNative(L *runtime.State) (int, error) {
	fIdx := L.Ci().Func + 1 // f
	hIdx := fIdx + 1        // handler (errfunc)
	if err := L.Push(value.Bool(true)); err != nil {
		return 0, err
	}
	if err := L.Push(L.Get(fIdx)); err != nil {
		return 0, err
	}
	// lua_rotate(L, 3, 2) (lapi.c): index 3 = ci->func+3 = the first argument
	// (index2stack, lapi.c:95-108); rotate the segment [args..., true, f-copy]
	// left by 2 -> [true, f-copy, args...]. Manual left-rotation: save the two
	// moved values, shift the args down by 2 (descending so no slot is read
	// after being overwritten), place true/f-copy at the segment head.
	segStart := L.Ci().Func + 3
	k := L.Top() - segStart - 2 // argument count (between segStart and 'true')
	eTrue := L.Get(segStart + k)
	eFcopy := L.Get(segStart + k + 1)
	for i := k - 1; i >= 0; i-- {
		L.Set(segStart+2+i, L.Get(segStart+i))
	}
	L.Set(segStart, eTrue)
	L.Set(segStart+1, eFcopy)
	copyIdx := segStart + 1 // f-copy: the call runs on it
	st, err := L.PcallK(copyIdx, runtime.MultRet, hIdx, 2, finishPcall)
	if err != nil {
		return 0, err // Go failure or path-2 Lua error: propagate (precover above)
	}
	return finishPcall(L, st, 2)
}
