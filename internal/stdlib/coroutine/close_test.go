package coroutine

// COR-005 unit tests for the coroutine.close library entry points that do not
// require running Lua code: getco's argument check (lcorolib.c:20-24) and
// CloseNative's running-thread rejection (lcorolib.c:187-188). The full close
// machinery — CloseThread/ResetThread, the yy matrix, the finishpcallk
// re-entry — is pinned in internal/runtime/close_test.go and
// tests/integration/coroutine_close_test.go; these tests exercise the library
// wrapper's own argument handling in isolation.

import (
	"errors"
	"testing"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

func TestGetcoRejectsNonThread(t *testing.T) {
	// A non-thread argument reports its type (luaL_typeerror chain,
	// lauxlib.c:194-205). The raise is bare (C frame — no chunk:line).
	caller := runtime.NewState()
	if err := caller.Push(value.Int(42)); err != nil {
		t.Fatal(err)
	}
	_, err := getco(caller, "coroutine.close")
	var luaErr *runtime.Error
	if !errors.As(err, &luaErr) {
		t.Fatalf("err = %v (%T), want the type-error *Error", err, err)
	}
	want := "bad argument #1 to 'coroutine.close' (thread expected, got number)"
	if got := luaErr.Value.Str(); got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
}

func TestGetcoRejectsMissing(t *testing.T) {
	// A MISSING argument reads as LUA_TNONE ("no value"): index2value returns
	// nilvalue for a slot at/above top and lua_type maps it to LUA_TNONE
	// (probe c10).
	caller := runtime.NewState() // no arguments: gettop == 0
	_, err := getco(caller, "coroutine.close")
	var luaErr *runtime.Error
	if !errors.As(err, &luaErr) {
		t.Fatalf("err = %v (%T), want the type-error *Error", err, err)
	}
	want := "bad argument #1 to 'coroutine.close' (thread expected, got no value)"
	if got := luaErr.Value.Str(); got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
}

func TestGetcoAcceptsThread(t *testing.T) {
	// A thread argument is extracted and returned (lua_tothread, lapi.c:462-465).
	co := runtime.NewThread(runtime.NewState())
	caller := runtime.NewState()
	if err := caller.Push(runtime.NewThreadValue(co)); err != nil {
		t.Fatal(err)
	}
	got, err := getco(caller, "coroutine.close")
	if err != nil {
		t.Fatalf("getco: %v", err)
	}
	if got != co {
		t.Errorf("getco returned a different thread state")
	}
}

func TestCloseNativeRunning(t *testing.T) {
	// Closing the RUNNING thread (self) is an error: auxstatus's self branch
	// returns COS_RUN (lcorolib.c:128), and luaB_close's default arm raises
	// "cannot close a running coroutine" (lcorolib.c:187-188). The message is
	// bare (C frame).
	caller := runtime.NewState()
	if err := caller.Push(runtime.NewThreadValue(caller)); err != nil {
		t.Fatal(err)
	}
	_, err := CloseNative(caller)
	var luaErr *runtime.Error
	if !errors.As(err, &luaErr) {
		t.Fatalf("err = %v (%T), want the running-coroutine *Error", err, err)
	}
	want := "cannot close a running coroutine"
	if got := luaErr.Value.Str(); got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
}
