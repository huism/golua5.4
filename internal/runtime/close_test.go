package runtime

// COR-005 — coroutine.close runtime machinery: the lua_closethread entry
// (CloseThread), the luaE_resetthread error branch (the dead-from-error
// status carrying into the close pass — probe p4b), the yy=0 yield ban on
// the protected close path (closepaux, ldo.c:946 — probes c06/c07), and
// lua_xmove (XMove, lapi.c:128-139). The end-to-end library goldens are
// pinned in tests/integration/coroutine_close_test.go.

import (
	"errors"
	"testing"

	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// yieldingClose builds a closable table whose __close attempts a yield —
// the c06/c07 shape. The yield is rejected when the close runs yy=0 (the
// protected path) because CallNoYield raises the noyield mark (ldo.c:677-679).
func yieldingClose(log *[]string) value.Value {
	tbl := table.New()
	mt := table.New()
	fn := WrapFunction(&Function{Native: func(L *State) (int, error) {
		*log = append(*log, "close-ran")
		return 0, L.Yield(1) // the yield attempt under test
	}})
	if err := mt.Set(value.Str("__close"), fn); err != nil {
		panic(err)
	}
	tbl.SetMetatable(mt)
	return tbl.Wrap()
}

func TestXMove(t *testing.T) {
	// lua_xmove (lapi.c:128-139): move the top n values from -> to.
	from := NewState()
	to := NewState()
	for _, v := range []value.Value{value.Int(1), value.Int(2), value.Int(3)} {
		if err := from.Push(v); err != nil {
			t.Fatal(err)
		}
	}
	if err := to.XMove(from, 2); err != nil {
		t.Fatalf("XMove: %v", err)
	}
	// from drops the two moved values (top 4 -> 2, gettop 3 -> 1).
	if got := from.GetTop(); got != 1 {
		t.Errorf("from gettop = %d, want 1", got)
	}
	if got, want := from.Get(1), value.Int(1); got != want {
		t.Errorf("from[1] = %v, want %v", got, want)
	}
	// to gains them (top 1 -> 3), in order.
	if got := to.GetTop(); got != 2 {
		t.Fatalf("to gettop = %d, want 2", got)
	}
	if got, want := to.Get(to.Top()-2), value.Int(2); got != want {
		t.Errorf("to[-2] = %v, want %v", got, want)
	}
	if got, want := to.Get(to.Top()-1), value.Int(3); got != want {
		t.Errorf("to[-1] = %v, want %v", got, want)
	}
	// from == to is a no-op (lapi.c:131).
	if err := from.XMove(from, 1); err != nil {
		t.Fatalf("XMove self: %v", err)
	}
	if got := from.GetTop(); got != 1 {
		t.Errorf("self-XMove changed gettop = %d, want 1", got)
	}
	// api_checknelems violation (lapi.h:32-34): n > gettop is a Go-level
	// diagnostic (the official is a debug assert).
	if err := to.XMove(from, 99); err == nil {
		t.Error("XMove n>gettop: nil error, want the not-enough-elements diagnostic")
	}
}

func TestResetThreadSuspended(t *testing.T) {
	// A suspended coroutine (status YIELD) with a pending tbc: CloseThread
	// normalizes YIELD -> OK, the close runs yy=0 with errobj=nil (the
	// OK-status arm of prepcallclosemth), and the thread ends top=1/dead.
	// Probe c01 (the LIFO order + errobj=nil are pinned end-to-end there).
	co := NewThread(NewState())
	co.status = StatusYield
	var log []closeCall
	a := closableFixture("a", &log)
	idx := pushVal(t, co, a)
	if err := co.NewTbcUpvalue(idx); err != nil {
		t.Fatalf("register: %v", err)
	}
	st, err := co.CloseThread(nil)
	if err != nil {
		t.Fatalf("CloseThread: %v", err)
	}
	if st != StatusOK {
		t.Errorf("status = %d, want StatusOK", st)
	}
	if len(log) != 1 || log[0].tag != "a" {
		t.Errorf("log = %v, want one 'a' close", log)
	}
	// errobj=nil: the OK-status arm forces a nil error object (lfunc.c:149-150).
	if !log[0].err.IsNil() {
		t.Errorf("__close err = %v, want nil (the OK-status arm)", log[0].err)
	}
	// The success branch: top = stack+1, the frame top reset.
	if co.Top() != 1 {
		t.Errorf("top = %d, want 1 (the success branch, lstate.c:344)", co.Top())
	}
	if co.status != StatusOK {
		t.Errorf("post-close status = %d, want StatusOK", co.status)
	}
}

func TestResetThreadErrorBranch(t *testing.T) {
	// Probe p4b: a dead-from-error coroutine (status ERRRUN, the error object
	// at top from COR-004's dead marking) with a pending tbc. The close pass
	// receives the ORIGINAL status, so the __close method sees the original
	// error as its err argument, and close returns false + the ORIGINAL
	// message (ResetThread re-places the object at stack[1], top=2).
	co := NewThread(NewState())
	var log []closeCall
	a := closableFixture("a", &log)
	idx := pushVal(t, co, a) // stack[1]
	if err := co.NewTbcUpvalue(idx); err != nil {
		t.Fatalf("register: %v", err)
	}
	// The dead marking pushes the error object at top (COR-004).
	obj := value.Str("orig-error")
	if err := co.Push(obj); err != nil {
		t.Fatal(err)
	}
	co.status = StatusErrRun

	st, err := co.CloseThread(nil)
	if st != StatusErrRun {
		t.Errorf("status = %d, want StatusErrRun (the input status, no replacement)", st)
	}
	var luaErr *Error
	if !errors.As(err, &luaErr) {
		t.Fatalf("err = %v (%T), want the original *Error", err, err)
	}
	if got, want := luaErr.Value.Str(), "orig-error"; got != want {
		t.Errorf("error object = %q, want %q", got, want)
	}
	// The __close method saw the original error as its err argument.
	if len(log) != 1 {
		t.Fatalf("log = %d calls, want 1", len(log))
	}
	if got, want := log[0].err.Str(), "orig-error"; got != want {
		t.Errorf("__close err = %q, want %q (the original error, p4b)", got, want)
	}
	// The error branch: the object is re-placed at stack[1], top=2.
	if co.Top() != 2 {
		t.Errorf("top = %d, want 2 (the error branch, lstate.c:342-343)", co.Top())
	}
	if got := co.Get(1); got != obj {
		t.Errorf("stack[1] = %v, want the error object", got)
	}
}

func TestCloseThreadNCCallsInheritance(t *testing.T) {
	// lua_closethread (lstate.c:353): L->nCcalls = getCcalls(from) — the
	// MASKED depth only (lstate.h:107), so the noyield half is NOT inherited.
	co := NewThread(NewState())
	co.status = StatusYield
	// A caller carrying a noyield mark + a C depth.
	caller := NewState()
	caller.nCCalls = 0x20005 // noyield half (2) + depth 5
	if _, err := co.CloseThread(caller); err != nil {
		t.Fatalf("CloseThread: %v", err)
	}
	// The inherited count is the masked depth (5); the close pass runs and
	// the count is restored by the machinery, but the inheritance is what
	// CloseThread sets before the reset. Observe via a fresh close that the
	// noyield half was cleared: co is yieldable-neutral after the reset.
	if co.nCCalls&0xffff0000 != 0 {
		t.Errorf("post-close nCcalls high half = %x, want 0 (masked inheritance)", co.nCCalls&0xffff0000)
	}
}

func TestCloseProtectedYy0YieldBannedMain(t *testing.T) {
	// Probe c07 (main-thread shape): a __close that yields during the
	// protected (yy=0) close is rejected — the main thread is never
	// yieldable (incnny), so the message is "from outside a coroutine"
	// (ldo.c:908-913). The yield error REPLACES the in-flight error via
	// CloseProtected's retry (the protected close is the replacement source).
	L := NewState()
	var log []string
	fix := yieldingClose(&log)
	idx := pushVal(t, L, fix)
	if err := L.NewTbcUpvalue(idx); err != nil {
		t.Fatalf("register: %v", err)
	}
	err := L.CloseProtected(1, nil)
	var luaErr *Error
	if !errors.As(err, &luaErr) {
		t.Fatalf("err = %v (%T), want the yield-ban *Error", err, err)
	}
	if got, want := luaErr.Value.Str(), "attempt to yield from outside a coroutine"; got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
	if len(log) != 1 {
		t.Errorf("log = %v, want the __close to have run before yielding", log)
	}
}

func TestCloseThreadYy0YieldBannedCoroutine(t *testing.T) {
	// Probe c06: a __close that yields during the protected (yy=0) close of
	// a SUSPENDED coroutine is rejected — the close runs ON co, and co is not
	// the main thread, so the message is "across a C-call boundary"
	// (ldo.c:908-913). CloseThread returns the error status + the message.
	co := NewThread(NewState())
	co.status = StatusYield
	var log []string
	fix := yieldingClose(&log)
	idx := pushVal(t, co, fix)
	if err := co.NewTbcUpvalue(idx); err != nil {
		t.Fatalf("register: %v", err)
	}
	st, err := co.CloseThread(nil)
	if st != StatusErrRun {
		t.Errorf("status = %d, want StatusErrRun", st)
	}
	var luaErr *Error
	if !errors.As(err, &luaErr) {
		t.Fatalf("err = %v (%T), want the yield-ban *Error", err, err)
	}
	if got, want := luaErr.Value.Str(), "attempt to yield across a C-call boundary"; got != want {
		t.Errorf("message = %q, want %q (co is not main, ldo.c:910)", got, want)
	}
	// The error branch placed the message at stack[1], top=2.
	if co.Top() != 2 {
		t.Errorf("top = %d, want 2", co.Top())
	}
}
