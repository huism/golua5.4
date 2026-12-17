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

	"golua54/internal/runtime"
	"golua54/internal/table"
	"golua54/internal/value"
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
