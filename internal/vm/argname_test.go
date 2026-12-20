package vm

// STD-007 commit A1: the argument-error name resolver (argname.go — the
// tenth wire seam) exercised through REAL compiled call shapes, not stubs.
// The resolver answers the official luaL_argerror's lua_getinfo(L, "n")
// query (lauxlib.c:181) from the C function's own frame: getfuncname ->
// funcnamefromcall -> funcnamefromcode -> getobjname (ldebug.c). The io
// library's argument errors (STD-007 A2) consume the method arm
// (arg-- / "on bad self") through runtime.State.ArgName.
//
// The (kind, name) pairs pinned here are the SAME shapes VM-004's call-error
// namer probes verified against 5.4.9 (exec_error_test.go: p52b-e/q —
// local/upvalue/field/global/for-iterator; p10 — the metamethod family):
// the resolver reuses the one getObjName, so each case below mirrors its
// namer counterpart with a native in the callee slot instead of a dead end.

import (
	"testing"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// argNameCapture receives the (name, kind) a native observed through
// runtime.State.ArgName, plus the call count.
type argNameCapture struct {
	name  string
	kind  string
	calls int
}

// argNameNative builds the capturing native: it records ArgName's answer and
// returns the given results (none by default — the for-iterator and
// metamethod shapes end their loops/reads immediately).
func argNameNative(c *argNameCapture, results ...value.Value) value.Value {
	return runtime.WrapFunction(&runtime.Function{Native: func(L *runtime.State) (int, error) {
		c.name, c.kind = L.ArgName()
		c.calls++
		for _, r := range results {
			if err := L.Push(r); err != nil {
				return 0, err
			}
		}
		return len(results), nil
	}})
}

func TestArgNameResolverCallShapes(t *testing.T) {
	tests := []struct {
		name     string
		src      string
		env      func(rep value.Value) *table.Table
		wantName string
		wantKind string
	}{
		{
			// OP_SELF + OP_CALL: the writer-instruction arm names the method
			// key with kind "method" (ldebug.c:604-607) — the arm that drives
			// the io library's arg-- adjustment (f:read -> #1 not #2).
			name:     "method call",
			src:      "local t = {}\nt.g = rep\nt:g(\"x\")\n",
			wantName: "g",
			wantKind: "method",
		},
		{
			// OP_GETTABUP writer + isEnv: the global arm (ldebug.c:586-591).
			name:     "global call",
			src:      "rep(\"x\")\n",
			wantName: "rep",
			wantKind: "global",
		},
		{
			// basicgetobjname's locvar scan: the local arm.
			name:     "local call",
			src:      "local r = rep\nr(\"x\")\n",
			wantName: "r",
			wantKind: "local",
		},
		{
			// OP_GETFIELD writer, non-env base: the field arm (ldebug.c:592-597).
			name:     "field call",
			src:      "local t = {}\nt.f = rep\nt.f(\"x\")\n",
			wantName: "f",
			wantKind: "field",
		},
		{
			// The closure's captured native: OP_GETUPVAL writer -> the
			// upvalue arm (the same shape VM-004 pinned as "(upvalue 'f')").
			name:     "upvalue call",
			src:      "local g = rep\nlocal function h() return g() end\nh()\n",
			wantName: "g",
			wantKind: "upvalue",
		},
		{
			// OP_TFORCALL: the official hard-codes "for iterator"
			// (ldebug.c:628-631); the native ends the loop at once (no
			// results -> first result nil).
			name:     "for iterator",
			src:      "for k in rep do end\n",
			wantName: "for iterator",
			wantKind: "for iterator",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var c argNameCapture
			rep := argNameNative(&c)
			env := table.New()
			if err := env.Set(value.Str("rep"), rep); err != nil {
				t.Fatalf("env.Set: %v", err)
			}
			if _, _, err := runCompiled(t, "argname.lua", tt.src, env); err != nil {
				t.Fatalf("run: %v", err)
			}
			if c.calls != 1 {
				t.Fatalf("native calls = %d, want 1", c.calls)
			}
			if c.name != tt.wantName || c.kind != tt.wantKind {
				t.Errorf("ArgName() = (%q, %q), want (%q, %q)",
					c.name, c.kind, tt.wantName, tt.wantKind)
			}
		})
	}
}

// TestArgNameResolverMetamethod pins the metamethod arm (ldebug.c:632-636):
// a native reached as __index runs under OP_GETTABLE's SavedPc, so the
// resolver reports the EVENT's short name with kind "metamethod".
func TestArgNameResolverMetamethod(t *testing.T) {
	var c argNameCapture
	idx := argNameNative(&c)

	tbl := table.New()
	mt := table.New()
	if err := mt.Set(value.Str("__index"), idx); err != nil {
		t.Fatalf("mt.Set: %v", err)
	}
	tbl.SetMetatable(mt)

	env := table.New()
	if err := env.Set(value.Str("t"), tbl.Wrap()); err != nil {
		t.Fatalf("env.Set: %v", err)
	}
	// t.m is absent -> OP_GETTABLE finds nil -> callTMres invokes __index.
	if _, _, err := runCompiled(t, "argname.lua", "local x = t.m\n", env); err != nil {
		t.Fatalf("run: %v", err)
	}
	if c.calls != 1 {
		t.Fatalf("native calls = %d, want 1", c.calls)
	}
	if c.name != "index" || c.kind != "metamethod" {
		t.Errorf("ArgName() = (%q, %q), want (\"index\", \"metamethod\")", c.name, c.kind)
	}
}

// TestArgNameResolverNoLuaCaller pins the NULL arm (lauxlib.c:181's ar.name
// == NULL channel): a native called straight from Go has no Lua caller
// frame — funcnamefromcall's non-Lua arm (ldebug.c:676-677) resolves no
// name, and the stdlib falls back to its registered-name channel (the
// "io.open" pushglobalfuncname shape / the "?" file-method shape).
func TestArgNameResolverNoLuaCaller(t *testing.T) {
	L := runtime.NewState()
	var c argNameCapture
	fn := argNameNative(&c)
	if err := L.Push(fn); err != nil {
		t.Fatalf("push: %v", err)
	}
	if err := L.Call(L.Top()-1, 0); err != nil {
		t.Fatalf("call: %v", err)
	}
	if c.calls != 1 {
		t.Fatalf("native calls = %d, want 1", c.calls)
	}
	if c.name != "" || c.kind != "" {
		t.Errorf("ArgName() = (%q, %q), want (\"\", \"\") from a C-frame caller", c.name, c.kind)
	}
}

// tmTable builds a table whose metatable carries __event = fn — the
// metamethod-slot shape every arm below installs its capturing native in.
func tmTable(t *testing.T, fn value.Value, event string) value.Value {
	t.Helper()
	tbl := table.New()
	mt := table.New()
	if err := mt.Set(value.Str(event), fn); err != nil {
		t.Fatalf("mt.Set(%s): %v", event, err)
	}
	tbl.SetMetatable(mt)
	return tbl.Wrap()
}

// --- VM-011: the funcnamefromcode metamethod arms (ldebug.c:637-652) ---------
//
// The arms below closed VM-011's coverage gap (2026-12-20): every
// metamethod-triggering instruction of the official switch, exercised
// through the same real-compiled-call-shape harness as the cases above.
// Each pair is pinned twice over — here at the resolver output (the
// capture channel), and differentially against the official 5.4.9 through
// the luaL_argerror message channel (probe 2026-12-20: string.rep installed
// as the metamethod raises "bad argument #1 to '<arm>' (string expected,
// got table)" identically on both implementations — the resolver's name
// fills the official argerror's "to '%s'" slot, lauxlib.c:189-191).
//
// The opcodes each shape compiles to (luac -l verified, 2026-12-20):
// SETFIELD / MMBINI (the ADDI fall-through pair, event 6 = TM_ADD in C) /
// SHLI (the `1 << t` fall-through pair, event 16 = TM_SHL, k=1 flip) /
// UNM / BNOT / LEN / CONCAT / LTI / LEI / CLOSE; the eq shape uses two
// DISTINCT tables because luaV_equalobj short-circuits pointer-equal
// operands (lvm.c:609-610) and OP_EQI/OP_EQK never consult __eq
// (lvm.c:1627-1647 — the official's own funcnamefromcode comment excludes
// them: "basic types do not use '__eq'").

func TestArgNameResolverMetamethodArms(t *testing.T) {
	tests := []struct {
		name  string
		event string // the metamethod key installed on env table "t"
		src   string
		// withPlain adds env table "u" (a plain table) for the eq shape.
		withPlain bool
		wantName  string
		wantKind  string
	}{
		{
			// OP_SETFIELD (constant key): the __newindex arm (ldebug.c:637-639).
			name: "newindex", event: "__newindex",
			src: "t.x = 1\n", wantName: "newindex", wantKind: "metamethod",
		},
		{
			// OP_MMBINI: the binary family arm (ldebug.c:640-643) — tm =
			// GETARG_C(i) = TM_ADD, the ADDI fast-fail fall-through pair.
			name: "add", event: "__add",
			src: "local a = t + 1\n", wantName: "add", wantKind: "metamethod",
		},
		{
			// OP_SHLI + MMBINI (lopcodes.h:242: R[A] := sC << R[B] — the
			// immediate is the shifted value, the register the shift amount).
			// The `1 << t` shape: luac -l on both compilers, 2026-12-20 —
			// SHLI 0 0 1 + MMBINI 0 1 16 1 (event 16 = TM_SHL, k=1 flip so
			// the constant is the first operand: __shl(1, t)). The SHLI
			// fast-fail fall-through pair — exec_arith's OpShli arm, the
			// densest file's only reachable-from-valid-program remainder.
			// Differential probe: __shl = string.rep raises "bad argument #2
			// to 'shl' (number expected, got table)" identically on both
			// implementations (the flip order hands rep (1, t), so argument
			// #2 — the table — is the blamed one, unlike the argument-#1
			// shapes above).
			name: "shl", event: "__shl",
			src: "local x = 1 << t\n", wantName: "shl", wantKind: "metamethod",
		},
		{
			// OP_UNM (ldebug.c:644).
			name: "unm", event: "__unm",
			src: "local b = -t\n", wantName: "unm", wantKind: "metamethod",
		},
		{
			// OP_BNOT (ldebug.c:645).
			name: "bnot", event: "__bnot",
			src: "local c = ~t\n", wantName: "bnot", wantKind: "metamethod",
		},
		{
			// OP_LEN (ldebug.c:646).
			name: "len", event: "__len",
			src: "local d = #t\n", wantName: "len", wantKind: "metamethod",
		},
		{
			// OP_CONCAT (ldebug.c:647).
			name: "concat", event: "__concat",
			src: "local e = t .. \"s\"\n", wantName: "concat", wantKind: "metamethod",
		},
		{
			// OP_LTI (ldebug.c:650) — the immediate comparison form the
			// compiler emits for `t < 1`.
			name: "lt", event: "__lt",
			src: "if t < 1 then end\n", wantName: "lt", wantKind: "metamethod",
		},
		{
			// OP_LEI (ldebug.c:651).
			name: "le", event: "__le",
			src: "if t <= 1 then end\n", wantName: "le", wantKind: "metamethod",
		},
		{
			// OP_CLOSE (ldebug.c:652) — the block-exit close of a <close>
			// local (the TBC/CLOSE pair).
			name: "close", event: "__close",
			src: "do local u <close> = t end\n", wantName: "close", wantKind: "metamethod",
		},
		{
			// OP_EQ (the general register form): two distinct tables, so
			// luaV_equalobj reaches the __eq lookup (lvm.c:609-616) instead
			// of short-circuiting on pointer equality.
			name: "eq", event: "__eq", withPlain: true,
			src: "local f = (t == u)\n", wantName: "eq", wantKind: "metamethod",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var c argNameCapture
			rep := argNameNative(&c)
			env := table.New()
			if err := env.Set(value.Str("t"), tmTable(t, rep, tt.event)); err != nil {
				t.Fatalf("env.Set(t): %v", err)
			}
			if tt.withPlain {
				plain := table.New()
				if err := env.Set(value.Str("u"), plain.Wrap()); err != nil {
					t.Fatalf("env.Set(u): %v", err)
				}
			}
			if _, _, err := runCompiled(t, "argname.lua", tt.src, env); err != nil {
				t.Fatalf("run: %v", err)
			}
			if c.calls != 1 {
				t.Fatalf("native calls = %d, want 1", c.calls)
			}
			if c.name != tt.wantName || c.kind != tt.wantKind {
				t.Errorf("ArgName() = (%q, %q), want (%q, %q)",
					c.name, c.kind, tt.wantName, tt.wantKind)
			}
		})
	}
}

// TestArgNameResolverHooked pins the CIST_HOOKED arm (funcnamefromcall,
// ldebug.c:666-668): a native running inside a hook dispatch reports
// ("?", "hook"). The official marks the triggering frame for the duration
// of the hook call (ldo.c:377 `ci->callstatus |= mask` before
// `(*hook)(L, &ar)`, cleared after, ldo.c:386); golua54's hook function is
// a Go callback with no frame of its own (HookDispatch, hook.go), so a
// native it calls has the armed triggering frame as its caller — the same
// correspondence as the official C hook function, whose own frame's
// previous is the armed triggering frame.
//
// Shape: a count hook (period 1) installed before the chunk runs; the hook
// function calls the capturing native through Push + Call. Every firing
// sees the same armed frame, so all calls report the same pair.
func TestArgNameResolverHooked(t *testing.T) {
	var c argNameCapture
	rep := argNameNative(&c)
	L, idx, _ := compileChunk(t, "argname.lua", "local x = 1\n", nil)
	hookFn := func(hL *runtime.State, _ *runtime.Debug) error {
		if err := hL.Push(rep); err != nil {
			return err
		}
		return hL.Call(hL.Top()-1, 0)
	}
	L.SetHook(&runtime.Hook{Fn: hookFn}, runtime.MaskCount, 1)
	if err := runChunk(L, idx); err != nil {
		t.Fatalf("run: %v", err)
	}
	if c.calls == 0 {
		t.Fatal("the count hook never fired")
	}
	if c.name != "?" || c.kind != "hook" {
		t.Errorf("ArgName() = (%q, %q), want (\"?\", \"hook\")", c.name, c.kind)
	}
}

// TestArgNameResolverFinalized pins the CIST_FIN arm (funcnamefromcall,
// ldebug.c:669-671): a native running as __gc reports ("__gc",
// "metamethod"). The official arms the current frame around the protected
// finalizer call (lgc.c:926 `L->ci->callstatus |= CIST_FIN`, cleared
// lgc.c:928) — the finalizer's frame previous is that armed frame. Driven
// exactly like the GC-006 engine battery (JoinTable + CheckFinalizer +
// Collect, gc006_finalizer_test.go): GCTM runs host-side with the base
// sentinel as the current frame, so the native's previous is the armed
// sentinel — the same arm reading the official's mutator-side step site
// arms (the bit is read off the caller frame either way; golua54's GCTM
// mirrors lgc.c:913-941 verbatim, gcfin.go).
func TestArgNameResolverFinalized(t *testing.T) {
	var c argNameCapture
	gcNative := argNameNative(&c)
	L := runtime.NewState()
	mt := table.New()
	L.JoinTable(mt)
	if err := mt.Set(value.Str("__gc"), gcNative); err != nil {
		t.Fatalf("mt.Set(__gc): %v", err)
	}
	tbl := table.New()
	L.JoinTable(tbl)
	tv := tbl.Wrap()
	tbl.SetMetatable(mt)
	L.CheckFinalizer(tv, mt) // registered on finobj; the table stays unrooted
	L.Collect()
	if c.calls != 1 {
		t.Fatalf("__gc native calls = %d, want 1", c.calls)
	}
	if c.name != "__gc" || c.kind != "metamethod" {
		t.Errorf("ArgName() = (%q, %q), want (\"__gc\", \"metamethod\")", c.name, c.kind)
	}
}

// TestArgNameResolverCloseDuringUnwinding pins the NULL answer for the
// error-unwinding __close shape: the boundary's close pass runs the close
// methods on its own frame chain (pcall.go's CloseProtected ordering —
// "the frame state the failed run leaked is restored BEFORE the close"),
// so the resolver's caller frame is not a running Lua frame and the answer
// is ("", "") — the stdlib then falls back to its registered-name channel.
//
// Differentially verified 2026-12-20 (probe vm011_unwind): string.rep
// installed as __close with an error raised inside the same do-block
// prints identically on official 5.4.9 and golua54 —
// "bad argument #1 to 'string.rep' (string expected, got table)" — the
// pushglobalfuncname qualified-name fallback (lauxlib.c:150-167) firing
// because ar.name == NULL. The capturing native here confirms the resolver
// side of the same fact (the raise shape is a nil call — the bare vm env
// carries no globals beyond the test's own). No new coverage: the arm
// taken is the non-Lua caller arm (argname.go:92-94), already pinned
// above; this test records the shape equivalence (the normal block-exit
// close is pinned in TestArgNameResolverMetamethodArms/close).
func TestArgNameResolverCloseDuringUnwinding(t *testing.T) {
	var c argNameCapture
	rep := argNameNative(&c)
	env := table.New()
	if err := env.Set(value.Str("t"), tmTable(t, rep, "__close")); err != nil {
		t.Fatalf("env.Set(t): %v", err)
	}
	_, _, err := runCompiled(t, "@argname.lua",
		"do\n  local u <close> = t\n  local f = nil\n  f()\nend\n", env)
	wantLuaErr(t, err, "argname.lua:4: attempt to call a nil value (local 'f')")
	if c.calls != 1 {
		t.Fatalf("__close native calls = %d, want 1", c.calls)
	}
	if c.name != "" || c.kind != "" {
		t.Errorf("ArgName() = (%q, %q), want (\"\", \"\") from the boundary frame chain",
			c.name, c.kind)
	}
}

// --- VM-011 dead-branch registration (COR-008 precedent) ----------------------
//
// The resolver's defensive arms stay uncovered by design — each is
// structurally unreachable from any compiled or hand-built execution:
//
//   - argname.go:81-83 (prevIdx bounds): the frame chain never reaches
//     outside the frame slice; the base sentinel terminates the walk (the
//     code comment says so).
//   - argname.go:96-98 (AsFunction / Closure nil): a Lua frame always
//     holds a closure (the code comment says so).
//   - argname.go:100-102 (Proto type assertion): closures built by the
//     compiler and the test harness always carry *bytecode.Proto.
//   - argname.go:104-106 (pc bounds): SavedPc is 0 at frame creation
//     (frame.go:84, mirroring ldo.c:631 `ci->u.l.savedpc = p->code`) and
//     re-stored with the current instruction index at every dispatch
//     (vm.go:111) — always within [0, len(code)) for a running Lua frame;
//     callerless shapes are answered by the sentinel/non-Lua arms earlier.
//   - argname.go:130 (MMBIN out-of-range event): the VM dispatch
//     validates the event range before any metamethod lookup
//     (exec_arith.go:243/262/284 — "outside [0, numTMEvents]"), so an
//     out-of-range event errors at dispatch and never reaches a native
//     call; the official would index tmname[] out of bounds (UB) here.
//   - argname.go:148 (default "no reasonable name"): every official
//     instruction that can trigger a call is a switch case — the official
//     switch (ldebug.c:619-652) is the authoritative list, and the two
//     candidate escapes are excluded by the official itself: TFORLOOP does
//     not call the iterator (lvm.c:1844-1852 — it only saves the control
//     variable and jumps back; the call happens at TFORCALL, whose arm is
//     covered), and OP_EQI/OP_EQK never consult __eq (lvm.c:1627-1647,
//     the official's funcnamefromcode comment). The error-unwinding
//     __close shape answers through the non-Lua arm, not this one
//     (TestArgNameResolverCloseDuringUnwinding, probe-verified).
