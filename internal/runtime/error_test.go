package runtime

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/value"
)

// fakeProto is a test ProtoInfo: a fixed source name and line for every pc.
type fakeProto struct {
	src    string
	line   int
	nilSrc bool // SourceNil() arm — the official p->source == NULL
}

func (p *fakeProto) Source() string    { return p.src }
func (p *fakeProto) SourceNil() bool   { return p.nilSrc }
func (p *fakeProto) LineAt(pc int) int { return p.line }

// STD-009 ProtoInfo extensions: the error-decoration fixtures never arm
// hooks, so the introspection answers are inert defaults.
func (p *fakeProto) SizeCode() int            { return 1 }
func (p *fakeProto) ParamCount() int          { return 0 }
func (p *fakeProto) HasVararg() bool          { return false }
func (p *fakeProto) NumUpvalues() int         { return 0 }
func (p *fakeProto) UpvalueName(n int) string { return "" }
func (p *fakeProto) FirstLineDefined() int    { return 0 }
func (p *fakeProto) LastLineDefined() int     { return 0 }
func (p *fakeProto) LocalVars() []LocVarInfo  { return nil }

// pushLuaFrame pushes a synthetic Lua frame (closure + fake proto) and makes
// it current. Phase 3 has no VM, so error-decoration tests build the frames
// the Phase 4 VM will produce.
func pushLuaFrame(L *State, src string, line, savedPc int) int {
	fn := WrapFunction(&Function{Closure: &Closure{Proto: &fakeProto{src: src, line: line}}})
	if err := L.Push(fn); err != nil {
		panic(err)
	}
	funcIdx := L.Top() - 1
	L.PushFrame(&CallInfo{Func: funcIdx, Top: L.Top() + MinStack, Nresults: 0, SavedPc: savedPc})
	return funcIdx
}

// pushLuaFrameNilSrc pushes a synthetic Lua frame whose proto carries no
// source at all (the official p->source == NULL — a stripped dump's
// chunk; its decoration is the bare "?:line: " form, ldebug.c:827-828).
func pushLuaFrameNilSrc(L *State, line, savedPc int) int {
	fn := WrapFunction(&Function{Closure: &Closure{Proto: &fakeProto{line: line, nilSrc: true}}})
	if err := L.Push(fn); err != nil {
		panic(err)
	}
	funcIdx := L.Top() - 1
	L.PushFrame(&CallInfo{Func: funcIdx, Top: L.Top() + MinStack, Nresults: 0, SavedPc: savedPc})
	return funcIdx
}

// --- Error rendering ------------------------------------------------------------

func TestErrorRendering(t *testing.T) {
	tests := []struct {
		name string
		val  value.Value
		want string
	}{
		{"string passes through", value.Str("boom"), "boom"},
		{"empty string", value.Str(""), ""},
		{"table", value.Ref(value.NewRefObject(value.KindTable, nil)), "error object of type table"},
		{"number", value.Int(42), "error object of type number"},
		{"nil", value.Nil(), "error object of type nil"},
		{"function", WrapFunction(&Function{}), "error object of type function"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := &Error{Value: tt.val}
			if got := e.Error(); got != tt.want {
				t.Errorf("Error() = %q, want %q", got, tt.want)
			}
		})
	}
}

// --- Raise: object passes through unchanged (p38 E-H) -------------------------------

func TestRaiseObjectIdentity(t *testing.T) {
	// Probe p38 E: a table error object passes through pcall unchanged,
	// identity kept. The same must hold for Raise at the runtime layer.
	L := NewState()
	tbl := value.Ref(value.NewRefObject(value.KindTable, nil))
	err := L.Pcall(func() error { return L.Raise(tbl) })
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v, want *Error", err)
	}
	if e.Value.Object() != tbl.Object() {
		t.Error("error object identity not kept")
	}
	// Probe p38 F/G/H: numbers and nil pass through as-is.
	for _, v := range []value.Value{value.Int(42), value.Nil()} {
		err := L.Pcall(func() error { return L.Raise(v) })
		var e *Error
		if !errors.As(err, &e) || !value.Equal(e.Value, v) {
			t.Errorf("Raise(%v) = %v, want the same value", v, err)
		}
	}
}

func TestRaiseNoDecoration(t *testing.T) {
	// error() string decoration is luaB_error's job (Phase 8): Raise itself
	// never prepends a position, even from a Lua frame (p38 A/B are bare).
	L := NewState()
	pushLuaFrame(L, "=chunk.lua", 9, 0)
	err := L.Pcall(func() error { return L.Raise(value.Str("x")) })
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v, want *Error", err)
	}
	if got := e.Error(); got != "x" {
		t.Errorf("message = %q, want bare %q", got, "x")
	}
}

// --- raiseRunError: isLua decoration rule (luaG_runerror, ldebug.c:848) ---------------

func TestRaiseRunErrorDecoration(t *testing.T) {
	tests := []struct {
		name   string
		lua    bool
		src    string
		nilSrc bool
		line   int
		want   string
	}{
		{"Lua frame decorates", true, "=chunk.lua", false, 5, "chunk.lua:5: boom"},
		// The official luaG_runerror (ldebug.c:848-860) has NO line gate:
		// getcurrentline renders the resolved line verbatim (-1 when the
		// proto carries no lineinfo — luaG_getfuncline, ldebug.c:86-88), and
		// luaG_addinfo renders a NULL source as "?" (ldebug.c:827-828).
		// Probe 2026-12-18 (BC-006): a stripped chunk's runtime error
		// decorates "?:-1: " on both sides. The former arms pinned
		// golua54's line>0 gate — a registered deviation, fixed with BC-006.
		{"Lua frame with negative line decorates -1", true, "=chunk.lua", false, -1, "chunk.lua:-1: boom"},
		{"Lua frame with line 0 decorates 0", true, "=chunk.lua", false, 0, "chunk.lua:0: boom"},
		{"stripped chunk (NULL source, no lineinfo) decorates ?: -1", true, "", true, -1, "?:-1: boom"},
		// A genuine empty-string source is NOT NULL — it goes through
		// chunkid like any other string (probe dbprobe2 case 1, official
		// golden "[string \"\"]:1: boom"; db.lua:73).
		{`empty-string source (not NULL) decorates [string ""]`, true, "", false, 1, `[string ""]:1: boom`},
		{"C frame stays bare", false, "=chunk.lua", false, 5, "boom"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			L := NewState()
			if tt.lua {
				if tt.nilSrc {
					pushLuaFrameNilSrc(L, tt.line, 3)
				} else {
					pushLuaFrame(L, tt.src, tt.line, 3)
				}
			} else {
				// A C frame: push a native function value and a CistC frame.
				idx := pushNative(L, func(L *State) (int, error) { return 0, nil })
				L.PushFrame(&CallInfo{Func: idx, Top: L.Top() + MinStack, Status: CistC})
			}
			err := L.Pcall(func() error { return L.raiseRunError("boom") })
			var e *Error
			if !errors.As(err, &e) {
				t.Fatalf("err = %v, want *Error", err)
			}
			if got := e.Error(); got != tt.want {
				t.Errorf("message = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRaiseRunErrorBaseFrameBare(t *testing.T) {
	// The base sentinel is a C frame: errors raised at startup level are
	// bare (p41b inner value "C stack overflow" is bare).
	L := NewState()
	err := L.Pcall(func() error { return L.raiseRunError("boom") })
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v, want *Error", err)
	}
	if got := e.Error(); got != "boom" {
		t.Errorf("message = %q, want %q", got, "boom")
	}
}

// TestRaiseRunErrorWrapper pins the exported channel the VM uses for its
// Lua-level errors (VM-002): RaiseRunError must behave exactly like the
// internal raiseRunError — same decoration rule, same *Error result.
func TestRaiseRunErrorWrapper(t *testing.T) {
	L := NewState()
	pushLuaFrame(L, "=chunk.lua", 3, 0)
	err := L.Pcall(func() error { return L.RaiseRunError("boom") })
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v, want *Error", err)
	}
	if got := e.Error(); got != "chunk.lua:3: boom" {
		t.Errorf("message = %q, want %q", got, "chunk.lua:3: boom")
	}
}

// --- checkCStack thresholds (lstate.c:170-175) ------------------------------------------

func TestCheckCStackThresholds(t *testing.T) {
	tests := []struct {
		nccalls int
		want    string // "" = no error
	}{
		{0, ""},
		{199, ""},
		{MaxCCalls, "C stack overflow"},
		{MaxCCalls + 1, ""},  // overflow handling window: no error (official)
		{MaxCCalls + 19, ""}, // 201..219
		{MaxCCalls / 10 * 11, "error in error handling"}, // 220
		{MaxCCalls/10*11 + 30, "error in error handling"},
	}
	for _, tt := range tests {
		t.Run("n"+strconv.Itoa(tt.nccalls), func(t *testing.T) {
			L := NewState()
			L.nCCalls = tt.nccalls
			err := L.checkCStack()
			if tt.want == "" {
				if err != nil {
					t.Errorf("checkCStack(%d) = %v, want nil", tt.nccalls, err)
				}
				return
			}
			var e *Error
			if !errors.As(err, &e) {
				t.Fatalf("checkCStack(%d) = %v, want *Error", tt.nccalls, err)
			}
			if got := e.Error(); got != tt.want {
				t.Errorf("checkCStack(%d) = %q, want %q", tt.nccalls, got, tt.want)
			}
		})
	}
}

// --- errfunc mechanism (luaG_errormsg, ldebug.c:836; p43) ------------------------------

func TestErrfuncReplacesError(t *testing.T) {
	// Probe p43 B: the handler's single result replaces the error value.
	L := NewState()
	var seen value.Value
	handler := pushNative(L, func(L *State) (int, error) {
		seen = L.Get(L.Ci().Func + 1) // the error object passed to the handler
		if err := L.Push(value.Str("handled")); err != nil {
			return 0, err
		}
		return 1, nil
	})
	L.SetErrfunc(handler)
	err := L.Pcall(func() error { return L.Raise(value.Str("orig")) })
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v, want *Error", err)
	}
	if got := e.Error(); got != "handled" {
		t.Errorf("error after handler = %q, want %q", got, "handled")
	}
	if !value.Equal(seen, value.Str("orig")) {
		t.Errorf("handler saw %v, want the original error object", seen)
	}
	// Boundary and accounting restored.
	if got := L.NCCalls(); got != 0 {
		t.Errorf("nCcalls = %d, want 0", got)
	}
	if got := L.ErrfuncSlot(); got != handler {
		t.Errorf("errfunc slot = %d, want %d (Pcall does not touch it)", got, handler)
	}
}

func TestErrfuncHandlerNoResultsYieldsNil(t *testing.T) {
	// A handler returning nothing: moveresults wanted=1 nres=0 → nil, so the
	// error value becomes nil (official behavior).
	L := NewState()
	handler := pushNative(L, func(L *State) (int, error) { return 0, nil })
	L.SetErrfunc(handler)
	err := L.Pcall(func() error { return L.Raise(value.Str("orig")) })
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v, want *Error", err)
	}
	if !e.Value.IsNil() {
		t.Errorf("error value = %v, want nil", e.Value)
	}
}

func TestErrfuncRecursionBounded(t *testing.T) {
	// Probe p43 C full trace: a handler that always errors recurses through
	// applyErrfunc -> CallNoYield (each level leaking its C-call count,
	// faithful to the official longjmp) until MaxCCalls raises "C stack
	// overflow", the overflow handling then leaks past MaxCCalls/10*11 and
	// the official raises "error in error handling" directly (no further
	// errfunc).
	L := NewState()
	handler := pushNative(L, func(L *State) (int, error) {
		return 0, L.Raise(value.Str("handler-failed"))
	})
	L.SetErrfunc(handler)
	topBefore := L.Top()
	err := L.Pcall(func() error { return L.Raise(value.Str("orig")) })
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v, want *Error", err)
	}
	if got := e.Error(); got != "error in error handling" {
		t.Errorf("error = %q, want %q", got, "error in error handling")
	}
	// The boundary unwound every leaked frame and count.
	if got := L.NCCalls(); got != 0 {
		t.Errorf("nCcalls = %d, want 0", got)
	}
	if got := L.Top(); got != topBefore {
		t.Errorf("top = %d, want %d", got, topBefore)
	}
	if got := L.FrameCount(); got != 1 {
		t.Errorf("frames = %d, want 1", got)
	}
}

func TestErrfuncHandlerYieldBlocked(t *testing.T) {
	// Official luaG_errormsg calls the handler with luaD_callnoyield
	// (ldebug.c:843: `luaD_callnoyield(L, L->top.p - 2, 1)`) — the handler
	// call is NEVER yieldable, on any thread. A coroutine handler that
	// yields therefore hits the C-call boundary error (ldo.c:905-913), and
	// the recursion runs to the ceiling exactly as the main-thread shape
	// does. The divergent shape this pins: pre-fix golua54 called the
	// handler with L.Call, so inside a coroutine (PcallK path 2, the
	// yieldable xpcall shape) the handler's yield SUSPENDED and the
	// *YieldError leaked out of the protected call as if it were a Go
	// failure. Post-fix the blocked yield raises, the handler-recursion
	// chain runs to "error in error handling", and the boundary sees
	// ErrErrHandling — never a suspension.
	L := NewThread(NewState())
	body := pushNative(L, func(L *State) (int, error) {
		return 0, L.Raise(value.Str("orig"))
	})
	handler := pushNative(L, func(L *State) (int, error) {
		return 0, L.Yield(0) // yields: blocked by the callnoyield caliber
	})
	// k != nil on a yieldable thread -> path 2 (the coroutine xpcall shape).
	k := func(L *State, status ThreadStatus, ctx KContext) (int, error) { return 0, nil }
	_, err := L.PcallK(body, MultRet, handler, 0, k)
	var eeh *ErrErrHandling
	if !errors.As(err, &eeh) {
		t.Fatalf("err = %v (%T), want *ErrErrHandling (the ceiling, not a suspension)", err, err)
	}
	if got := eeh.Error(); got != "error in error handling" {
		t.Errorf("message = %q, want %q", got, "error in error handling")
	}
}

func TestErrfuncClearedByCaller(t *testing.T) {
	// With no handler, errors pass through untouched (slotNone path).
	L := NewState()
	if err := L.Push(WrapFunction(&Function{Native: func(L *State) (int, error) {
		return 0, nil
	}})); err != nil {
		t.Fatal(err)
	}
	// errfunc left unset (slotNone from NewState).
	err := L.Pcall(func() error { return L.Raise(value.Str("plain")) })
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v, want *Error", err)
	}
	if got := e.Error(); got != "plain" {
		t.Errorf("error = %q, want %q", got, "plain")
	}
}

// --- chunkID (luaO_chunkid, lobject.c:567; p45 goldens) -------------------------------

func TestChunkID(t *testing.T) {
	longL := strings.Repeat("L", 70)            // p45 B
	longS := strings.Repeat("S", 80) + "\nmore" // p45 E
	longPath := "@" + strings.Repeat("p", 70)
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{"short literal", "=short", "short"},
		{"literal at LUA_IDSIZE", "=" + strings.Repeat("a", 59), strings.Repeat("a", 59)},
		{"literal over LUA_IDSIZE truncates to 59", "=" + longL, strings.Repeat("L", 59)},
		{"file name short", "@/some/path.lua", "/some/path.lua"},
		{"file name over LUA_IDSIZE keeps tail", longPath, "..." + strings.Repeat("p", 56)},
		{"plain string source", "error('boom')", `[string "error('boom')"]`},
		{"plain source cut at newline", "abc\ndef", `[string "abc..."]`},
		{"plain long source cut at 45", longS, `[string "` + strings.Repeat("S", 45) + `..."]`},
		{"plain exactly 45 chars gets ellipsis", strings.Repeat("x", 45), `[string "` + strings.Repeat("x", 45) + `..."]`},
		{"empty source kept as-is", "", `[string ""]`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ChunkID(tt.source); got != tt.want {
				t.Errorf("chunkID(%q) = %q, want %q", tt.source, got, tt.want)
			}
		})
	}
}

// TestChunkIDAgainstOfficial verifies the truncation boundaries against the
// reference implementation's own output (p45 A-E goldens): every rendered
// chunkid must be at most LUA_IDSIZE characters.
func TestChunkIDAgainstOfficial(t *testing.T) {
	sources := []string{
		"=short", "=" + strings.Repeat("L", 70), "error('boom')",
		"@/some/path.lua", "@" + strings.Repeat("p", 70),
		strings.Repeat("S", 80) + "\nmore", "", "a\nb\n" + strings.Repeat("z", 100),
	}
	for _, src := range sources {
		got := ChunkID(src)
		if len(got) > luaIDSize {
			t.Errorf("chunkID(%q) length %d exceeds LUA_IDSIZE %d: %q", src, len(got), luaIDSize, got)
		}
	}
}

func TestAddInfo(t *testing.T) {
	if got := addInfo("boom", "=chunk.lua", false, 5); got != "chunk.lua:5: boom" {
		t.Errorf("addInfo = %q", got)
	}
	// A NULL source renders as a bare "?" — not chunkid-processed
	// (luaG_addinfo, ldebug.c:827-828).
	if got := addInfo("boom", "", true, 5); got != "?:5: boom" {
		t.Errorf("addInfo nil src = %q, want %q", got, "?:5: boom")
	}
	// A genuine empty-string source is NOT NULL — it goes through
	// chunkid (probe dbprobe2 case 1, official golden "[string \"\"]:1: boom").
	if got := addInfo("boom", "", false, 1); got != `[string ""]:1: boom` {
		t.Errorf("addInfo empty src = %q", got)
	}
}

// --- raiseErrErr ----------------------------------------------------------------------

func TestRaiseErrErrBypassesErrfunc(t *testing.T) {
	// "error in error handling" is thrown directly, without the errfunc
	// mechanism (luaD_errerr, ldo.c:200) — that is what stops the
	// handler recursion.
	L := NewState()
	called := false
	handler := pushNative(L, func(L *State) (int, error) {
		called = true
		return 0, nil
	})
	L.SetErrfunc(handler)
	err := L.raiseErrErr()
	if called {
		t.Error("raiseErrErr must not invoke the errfunc")
	}
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v, want *Error", err)
	}
	if got := e.Error(); got != "error in error handling" {
		t.Errorf("message = %q", got)
	}
}
