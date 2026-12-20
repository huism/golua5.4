package vm

import (
	"errors"
	"testing"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// CLI-001 interrupt decoration caliber (the official laction/lstop pair,
// lua.c:63-80 + lauxlib.c:235-243): laction installs lstop with
// LUA_MASKCALL|LUA_MASKRET|LUA_MASKLINE|LUA_MASKCOUNT=1; lstop resets the
// hook (one-shot) and raises via luaL_error — luaL_where(L, 1), the
// PARENT of the frame the hook fires at. The official hook fires at the
// interrupted frame's next instruction, so a nested loop decorates with
// the CALL SITE — the parent (main chunk) frame's savedpc line, not the
// loop's own line (the nest golden: "p/nest.lua:6: interrupted!" with
// f() on line 6 and the loop on line 2); a top-level loop has the base
// sentinel as parent and stays bare (the top golden).
//
// The port's gates map that caliber (raiseInterrupt's sentinel branch):
// the VM instruction boundary (ci = the interrupted Lua frame) decorates
// via Where(1) — the parent frame; the native-call return (ci = the
// native's C frame, call.go:414) via Where(2) — one level further, landing
// on the same Lua frame the official hook would fire at (the native's
// caller). The CLI SIGINT battery (tests/differential/cli_sigint_test.go)
// pins all official goldens end to end; these unit tests pin the gate
// mechanics deterministically on real compiled frames (the exec_error_test
// harness: real parser -> compiler -> PrecallLua + Execute).

// TestInterruptTopLevelBare pins the official top golden's shape: the
// interrupted frame IS the main chunk, its parent is the base sentinel, so
// the lstop message stands bare (loop.lua probe: "lua: interrupted!").
func TestInterruptTopLevelBare(t *testing.T) {
	L, idx, _ := compileChunk(t, "@loop.lua", "while true do end\n", nil)
	L.SetInterrupt(func() error { return runtime.InterruptedError{} })

	err := runChunk(L, idx)
	if err == nil {
		t.Fatal("top-level infinite loop survived the sentinel")
	}
	var lerr *runtime.Error
	if !errors.As(err, &lerr) {
		t.Fatalf("got %T, want *Error", err)
	}
	if got := lerr.Value.Str(); got != "interrupted!" {
		t.Errorf("message = %q, want the bare lstop message (base-sentinel parent)", got)
	}
	if !errors.Is(err, runtime.InterruptedError{}) {
		t.Errorf("errors.Is(InterruptedError) = false for %v", err)
	}
}

// TestInterruptNestedCallSite pins the official nest golden's shape: the
// loop lives in a function called at line 5; the interrupted frame is
// that function and the decoration is the CALL SITE — the parent (main
// chunk) frame's savedpc line (5), not the loop's own line 2 (nest.lua
// probe: "p/nest.lua:6: interrupted!"). The install-time filter makes the
// fire deterministic: the main chunk's own boundaries see the base
// sentinel (Where(1) == ""), the function's see the call site.
func TestInterruptNestedCallSite(t *testing.T) {
	const src = "local function f()\n" + // 1
		"  while true do\n" + // 2
		"  end\n" + // 3
		"end\n" + // 4
		"f()\n" // 5
	L, idx, _ := compileChunk(t, "@nest.lua", src, nil)
	L.SetInterrupt(func() error {
		if L.Ci().IsLua() && L.Where(1) != "" {
			return runtime.InterruptedError{}
		}
		return nil // the main chunk's own boundaries: base-sentinel parent
	})

	err := runChunk(L, idx)
	if err == nil {
		t.Fatal("nested infinite loop survived the sentinel")
	}
	var lerr *runtime.Error
	if !errors.As(err, &lerr) {
		t.Fatalf("got %T, want *Error", err)
	}
	if want := "nest.lua:5: interrupted!"; lerr.Value.Str() != want {
		t.Errorf("message = %q, want %q (call-site decoration)", lerr.Value.Str(), want)
	}
	if !errors.Is(err, runtime.InterruptedError{}) {
		t.Errorf("errors.Is(InterruptedError) = false for %v", err)
	}
}

// TestInterruptNativeGateCallSite pins the native-call-return gate's
// caliber (call.go:414): the native installs the sentinel inside its body
// and the gate fires at its return — ci is the native's C frame, so the
// sentinel branch steps one level further (Where(2)) and lands on the
// Lua frame the official hook would fire at: the native's caller. The
// decoration is then that caller's parent's savedpc line — here the main
// chunk's h() call site (line 4), not h's own f() line (2). The official
// counterpart: a signal landing inside a C function surfaces at the
// caller Lua frame's next instruction, decorated from its parent.
func TestInterruptNativeGateCallSite(t *testing.T) {
	const src = "local function h()\n" + // 1
		"  f()\n" + // 2
		"end\n" + // 3
		"h()\n" // 4
	env := table.New()
	arm := runtime.WrapFunction(&runtime.Function{
		Native: func(L *runtime.State) (int, error) {
			// The install happens inside the native body: no gate poll
			// precedes it, so the fire is deterministic at the return.
			L.SetInterrupt(func() error { return runtime.InterruptedError{} })
			return 0, nil
		},
	})
	if err := env.Set(value.Str("f"), arm); err != nil {
		t.Fatalf("env.Set: %v", err)
	}
	L, idx, _ := compileChunk(t, "@nat.lua", src, env)

	err := runChunk(L, idx)
	if err == nil {
		t.Fatal("native-gated interrupt did not surface")
	}
	var lerr *runtime.Error
	if !errors.As(err, &lerr) {
		t.Fatalf("got %T, want *Error", err)
	}
	if want := "nat.lua:4: interrupted!"; lerr.Value.Str() != want {
		t.Errorf("message = %q, want %q (caller's parent line)", lerr.Value.Str(), want)
	}
	if !errors.Is(err, runtime.InterruptedError{}) {
		t.Errorf("errors.Is(InterruptedError) = false for %v", err)
	}
}
