package lua

import (
	"bytes"
	"errors"
	"os"
	"testing"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// --- lifecycle ----------------------------------------------------------------

func TestNewStateDefaults(t *testing.T) {
	s := NewState()
	defer s.Close()
	if got := s.Top(); got != 0 {
		t.Errorf("Top() on a fresh state = %d, want 0 (the official lua_gettop caliber)", got)
	}
	if !s.Get(1).IsNil() {
		t.Error("Get(1) on a fresh state must answer Nil")
	}
	if got := s.Type(1); got != TypeNone {
		t.Errorf("Type(1) on a fresh state = %v, want TypeNone", got)
	}
}

func TestNewStateStreams(t *testing.T) {
	var out bytes.Buffer
	var errb bytes.Buffer
	s := NewState(WithStdout(&out), WithStderr(&errb))
	defer s.Close()
	if w, ok := s.L.Stdout().(*bytes.Buffer); !ok || w != &out {
		t.Errorf("Stdout = %v, want the injected buffer", s.L.Stdout())
	}
	if w, ok := s.L.Stderr().(*bytes.Buffer); !ok || w != &errb {
		t.Errorf("Stderr = %v, want the injected buffer", s.L.Stderr())
	}
	// The unset channel keeps the process default (the official stdio caliber).
	if s.L.Stdin() != os.Stdin {
		t.Errorf("Stdin = %v, want os.Stdin", s.L.Stdin())
	}
	d := NewState()
	defer d.Close()
	if d.L.Stdout() != os.Stdout {
		t.Errorf("default Stdout = %v, want os.Stdout", d.L.Stdout())
	}
}

// TestClosedBehavior pins the post-close contract (doc.go, ADR-0006):
// every mutating operation returns ErrStateClosed; every query answers
// with the empty-state value — never a panic, never a stale read.
func TestClosedBehavior(t *testing.T) {
	s := NewState()
	if err := s.Push(Int(1)); err != nil {
		t.Fatal(err)
	}
	s.Close()

	mutations := []struct {
		name string
		call func() error
	}{
		{"Push", func() error { return s.Push(Int(2)) }},
		{"Pop", func() error { return s.Pop(1) }},
		{"Set", func() error { return s.Set(1, Int(3)) }},
		{"SetTop", func() error { return s.SetTop(0) }},
		{"Insert", func() error { return s.Insert(1) }},
		{"Remove", func() error { return s.Remove(1) }},
	}
	for _, m := range mutations {
		if err := m.call(); !errors.Is(err, ErrStateClosed) {
			t.Errorf("%s after Close = %v, want ErrStateClosed", m.name, err)
		}
	}
	checks := []struct {
		name string
		call func() error
	}{
		{"CheckInteger", func() error { _, err := s.CheckInteger(1); return err }},
		{"CheckNumber", func() error { _, err := s.CheckNumber(1); return err }},
		{"CheckString", func() error { _, err := s.CheckString(1); return err }},
	}
	for _, c := range checks {
		if err := c.call(); !errors.Is(err, ErrStateClosed) {
			t.Errorf("%s after Close = %v, want ErrStateClosed", c.name, err)
		}
	}

	// Queries: the empty-state answers.
	if got := s.Top(); got != 0 {
		t.Errorf("Top after Close = %d, want 0", got)
	}
	for _, i := range []int{1, -1, 0, 7, -7} {
		if !s.Get(i).IsNil() {
			t.Errorf("Get(%d) after Close must answer Nil", i)
		}
		if got := s.Type(i); got != TypeNone {
			t.Errorf("Type(%d) after Close = %v, want TypeNone", i, got)
		}
	}
	if !s.IsNone(1) {
		t.Error("IsNone after Close must be true (TypeNone)")
	}
	if s.IsNil(1) {
		t.Error("IsNil after Close must be false (the official lua_isnil compares LUA_TNIL, not NONE)")
	}
	queries := []struct {
		name string
		call func() bool
	}{
		{"IsNumber", func() bool { return s.IsNumber(1) }},
		{"IsString", func() bool { return s.IsString(1) }},
		{"IsInteger", func() bool { return s.IsInteger(1) }},
		{"IsBoolean", func() bool { return s.IsBoolean(1) }},
		{"IsTable", func() bool { return s.IsTable(1) }},
		{"IsFunction", func() bool { return s.IsFunction(1) }},
		{"IsUserData", func() bool { return s.IsUserData(1) }},
		{"IsThread", func() bool { return s.IsThread(1) }},
	}
	for _, q := range queries {
		if q.call() {
			t.Errorf("%s after Close must be false", q.name)
		}
	}

	// Close is idempotent: repeated closes are no-ops (defer-safe).
	s.Close()
	s.Close()
}

// --- stack operations ---------------------------------------------------------

func TestStackPushGetSetTop(t *testing.T) {
	t.Run("push and read at the official caliber", func(t *testing.T) {
		s := NewState()
		defer s.Close()
		for _, v := range []int64{1, 2, 3} {
			if err := s.Push(Int(v)); err != nil {
				t.Fatal(err)
			}
		}
		if got := s.Top(); got != 3 {
			t.Fatalf("Top = %d, want 3", got)
		}
		// Index 1 is the first pushed value at base level (probe 2026-12-18:
		// the official index2stack addresses ci->func + idx; the base frame's
		// function slot is the nil placeholder, lstate.c:185-205).
		for i, want := range []int64{1, 2, 3} {
			if got := s.Get(i + 1).Int(); got != want {
				t.Errorf("Get(%d) = %d, want %d", i+1, got, want)
			}
		}
		// Negative indices count from the top.
		if got := s.Get(-1).Int(); got != 3 {
			t.Errorf("Get(-1) = %d, want 3", got)
		}
		if got := s.Get(-3).Int(); got != 1 {
			t.Errorf("Get(-3) = %d, want 1", got)
		}
	})

	t.Run("invalid indices answer nil and OpError", func(t *testing.T) {
		s := NewState()
		defer s.Close()
		if err := s.Push(Int(1)); err != nil {
			t.Fatal(err)
		}
		for _, i := range []int{0, 2, -2} {
			if !s.Get(i).IsNil() {
				t.Errorf("Get(%d) must answer Nil for an invalid index", i)
			}
			if got := s.Type(i); got != TypeNone {
				t.Errorf("Type(%d) = %v, want TypeNone", i, got)
			}
			var opErr *OpError
			if err := s.Set(i, Int(9)); !errors.As(err, &opErr) {
				t.Errorf("Set(%d) = %v, want *OpError", i, err)
			}
			if err := s.Insert(i); !errors.As(err, &opErr) {
				t.Errorf("Insert(%d) = %v, want *OpError", i, err)
			}
			if err := s.Remove(i); !errors.As(err, &opErr) {
				t.Errorf("Remove(%d) = %v, want *OpError", i, err)
			}
		}
	})

	t.Run("Set writes in place", func(t *testing.T) {
		s := NewState()
		defer s.Close()
		if err := s.Push(Int(1)); err != nil {
			t.Fatal(err)
		}
		if err := s.Push(Int(2)); err != nil {
			t.Fatal(err)
		}
		if err := s.Set(2, Int(20)); err != nil {
			t.Fatal(err)
		}
		if got := s.Get(2).Int(); got != 20 {
			t.Errorf("Get(2) = %d, want 20", got)
		}
		if err := s.Set(-1, Int(30)); err != nil {
			t.Fatal(err)
		}
		if got := s.Get(2).Int(); got != 30 {
			t.Errorf("after Set(-1): Get(2) = %d, want 30", got)
		}
		if got := s.Top(); got != 2 {
			t.Errorf("Top = %d, want 2 (Set never changes the size)", got)
		}
	})

	t.Run("Pop truncates and validates", func(t *testing.T) {
		s := NewState()
		defer s.Close()
		if err := s.Push(Int(1)); err != nil {
			t.Fatal(err)
		}
		if err := s.Push(Int(2)); err != nil {
			t.Fatal(err)
		}
		if err := s.Pop(2); err != nil {
			t.Fatal(err)
		}
		if got := s.Top(); got != 0 {
			t.Errorf("Top after Pop(2) = %d, want 0", got)
		}
		var opErr *OpError
		if err := s.Pop(-1); !errors.As(err, &opErr) {
			t.Errorf("Pop(-1) = %v, want *OpError", err)
		}
		if err := s.Push(Int(1)); err != nil {
			t.Fatal(err)
		}
		if err := s.Pop(2); !errors.As(err, &opErr) {
			t.Errorf("Pop(2) over a size-1 stack = %v, want *OpError", err)
		}
	})

	t.Run("SetTop truncates and extends with nil", func(t *testing.T) {
		s := NewState()
		defer s.Close()
		if err := s.Push(Int(1)); err != nil {
			t.Fatal(err)
		}
		if err := s.Push(Int(2)); err != nil {
			t.Fatal(err)
		}
		if err := s.SetTop(1); err != nil {
			t.Fatal(err)
		}
		if got := s.Top(); got != 1 {
			t.Errorf("Top after SetTop(1) = %d, want 1", got)
		}
		if err := s.SetTop(3); err != nil {
			t.Fatal(err)
		}
		if got := s.Top(); got != 3 {
			t.Errorf("Top after SetTop(3) = %d, want 3", got)
		}
		if !s.Get(2).IsNil() || !s.Get(3).IsNil() {
			t.Error("SetTop extension must fill with nil (the official lua_settop caliber)")
		}
		if err := s.SetTop(0); err != nil {
			t.Fatal(err)
		}
		if got := s.Top(); got != 0 {
			t.Errorf("Top after SetTop(0) = %d, want 0", got)
		}
	})

	t.Run("negative indices follow the official caliber", func(t *testing.T) {
		// probe 2026-12-18 (/tmp/apiconf/settop.c against the 5.4.9
		// reference): settop(-1) is a no-op; settop(-2) pops one element;
		// settop(-(gettop+1)) clears exactly — the boundary of the official
		// "invalid new top" api_check arm (lapi.c:195).
		s := NewState()
		defer s.Close()
		mustPush(s, Int(1))
		mustPush(s, Int(2))
		mustPush(s, Int(3))
		if err := s.SetTop(-1); err != nil {
			t.Fatal(err)
		}
		if got := s.Top(); got != 3 {
			t.Errorf("Top after SetTop(-1) = %d, want 3 (no-op)", got)
		}
		if err := s.SetTop(-2); err != nil {
			t.Fatal(err)
		}
		if got := s.Top(); got != 2 {
			t.Errorf("Top after SetTop(-2) = %d, want 2", got)
		}
		if err := s.SetTop(-3); err != nil {
			t.Fatalf("SetTop(-3) at the boundary: %v", err)
		}
		if got := s.Top(); got != 0 {
			t.Errorf("Top after SetTop(-3) = %d, want 0 (the boundary clears)", got)
		}
		if err := s.SetTop(-1); err != nil {
			t.Fatalf("SetTop(-1) on an empty stack: %v", err)
		}
		if got := s.Top(); got != 0 {
			t.Errorf("Top after SetTop(-1) on empty = %d, want 0", got)
		}
		// One past the boundary: officially "invalid new top"; golua54
		// validates instead of the release build's undefined behavior.
		var opErr *OpError
		if err := s.SetTop(-2); !errors.As(err, &opErr) {
			t.Errorf("SetTop(-2) on an empty stack = %v, want *OpError", err)
		}
	})

	t.Run("SetTop beyond the budget overflows", func(t *testing.T) {
		s := NewState()
		defer s.Close()
		if err := s.SetTop(1 << 40); err == nil {
			t.Error("SetTop beyond the stack budget must fail explicitly")
		}
	})
}

// TestStackIndexCaliberChains pins the official insert/remove/rotate
// outcomes through the public API (probe 2026-12-18 against the Lua
// 5.4.9 reference build — the same chains as runtime's
// TestStackIndexCaliber, through the lua package's caliber).
func TestStackIndexCaliberChains(t *testing.T) {
	t.Run("base insert and remove", func(t *testing.T) {
		s := NewState()
		defer s.Close()
		for _, v := range []int64{1, 2, 3} {
			if err := s.Push(Int(v)); err != nil {
				t.Fatal(err)
			}
		}
		// Official lua_insert(L, 1) on [1,2,3] -> [3,1,2].
		if err := s.Insert(1); err != nil {
			t.Fatal(err)
		}
		for i, want := range []int64{3, 1, 2} {
			if got := s.Get(i + 1).Int(); got != want {
				t.Errorf("after insert(1): index %d = %d, want %d", i+1, got, want)
			}
		}
		// Official lua_remove(L, 2) on [3,1,2] -> [3,2].
		if err := s.Remove(2); err != nil {
			t.Fatal(err)
		}
		if got := s.Top(); got != 2 {
			t.Errorf("after remove(2): Top = %d, want 2", got)
		}
		if got := s.Get(1).Int(); got != 3 {
			t.Errorf("after remove(2): index 1 = %d, want 3", got)
		}
		if got := s.Get(2).Int(); got != 2 {
			t.Errorf("after remove(2): index 2 = %d, want 2", got)
		}
	})

	t.Run("negative indices address from the top", func(t *testing.T) {
		s := NewState()
		defer s.Close()
		for _, v := range []int64{1, 2, 3} {
			if err := s.Push(Int(v)); err != nil {
				t.Fatal(err)
			}
		}
		// Official lua_insert(L, -2): the top element moves to the -2 slot
		// ([1,2,3] -> [1,3,2] — the -2 segment [2,3] rotates by one).
		if err := s.Insert(-2); err != nil {
			t.Fatal(err)
		}
		for i, want := range []int64{1, 3, 2} {
			if got := s.Get(i + 1).Int(); got != want {
				t.Errorf("after insert(-2): index %d = %d, want %d", i+1, got, want)
			}
		}
		// Official lua_remove(L, -1) drops the top element.
		if err := s.Remove(-1); err != nil {
			t.Fatal(err)
		}
		if got := s.Top(); got != 2 {
			t.Errorf("after remove(-1): Top = %d, want 2", got)
		}
		if got := s.Get(-1).Int(); got != 3 {
			t.Errorf("after remove(-1): Get(-1) = %d, want 3", got)
		}
	})
}

// --- to-be-closed truncation routing -----------------------------------------

// closableValue builds a table carrying __close = a native function. The
// registration seam (runtime.NewTbcUpvalue, official luaF_newtbcupval,
// lfunc.c:168-179) is compiler-owned in normal operation; driving it from
// the host is how this layer tests its own truncation routing.
func closableValue(run func(*runtime.State) (int, error)) Value {
	mt := table.New()
	fn := runtime.WrapFunction(&runtime.Function{Native: run})
	if err := mt.Set(value.Str("__close"), fn); err != nil {
		panic(err)
	}
	tbl := table.New()
	tbl.SetMetatable(mt)
	return Value{v: value.Ref(value.NewRefObject(value.KindTable, tbl))}
}

// TestTruncationClosesToBeClosed pins the official lua_settop close path
// (lapi.c:200-203): truncation runs __close on the popped region's entries
// BEFORE discarding them, guarded by the tbc list reaching the new top
// (the official tbclist.p >= newtop arm). Pop routes the same path —
// lua_pop IS lua_settop(-(n)-1) (lua.h:376).
func TestTruncationClosesToBeClosed(t *testing.T) {
	t.Run("SetTop", func(t *testing.T) {
		s := NewState()
		defer s.Close()
		closed := 0
		mustPush(s, Int(1))
		mustPush(s, closableValue(func(*runtime.State) (int, error) {
			closed++
			return 0, nil
		}))
		if err := s.L.NewTbcUpvalue(s.L.Index2Stack(2)); err != nil {
			t.Fatal(err)
		}
		if err := s.SetTop(1); err != nil {
			t.Fatalf("SetTop with a live __close: %v", err)
		}
		if closed != 1 {
			t.Errorf("__close ran %d times, want 1 (close-on-truncation)", closed)
		}
		if got := s.Top(); got != 1 {
			t.Errorf("Top after SetTop(1) = %d, want 1", got)
		}
		if got := s.Get(1).Int(); got != 1 {
			t.Errorf("survivor Get(1) = %d, want 1", got)
		}
	})

	t.Run("Pop", func(t *testing.T) {
		s := NewState()
		defer s.Close()
		closed := 0
		mustPush(s, closableValue(func(*runtime.State) (int, error) {
			closed++
			return 0, nil
		}))
		if err := s.L.NewTbcUpvalue(s.L.Index2Stack(1)); err != nil {
			t.Fatal(err)
		}
		if err := s.Pop(1); err != nil {
			t.Fatalf("Pop with a live __close: %v", err)
		}
		if closed != 1 {
			t.Errorf("__close ran %d times, want 1", closed)
		}
		if got := s.Top(); got != 0 {
			t.Errorf("Top after Pop(1) = %d, want 0", got)
		}
	})

	t.Run("entries below the new top survive", func(t *testing.T) {
		// The official guard (tbclist.p >= newtop): an entry at index 1 is
		// NOT reached when truncating to 1 element — the close must not run.
		s := NewState()
		defer s.Close()
		closed := 0
		mustPush(s, closableValue(func(*runtime.State) (int, error) {
			closed++
			return 0, nil
		}))
		mustPush(s, Int(2))
		if err := s.L.NewTbcUpvalue(s.L.Index2Stack(1)); err != nil {
			t.Fatal(err)
		}
		if err := s.SetTop(1); err != nil {
			t.Fatal(err)
		}
		if closed != 0 {
			t.Errorf("__close ran %d times for an entry below the new top, want 0", closed)
		}
		if got := s.Top(); got != 1 {
			t.Errorf("Top = %d, want 1", got)
		}
		if !s.IsTable(1) {
			t.Error("the entry's slot must survive truncation")
		}
	})

	t.Run("__close error propagates with clean state", func(t *testing.T) {
		// The official longjmps out of lua_settop with L->top.p untouched
		// (the assignment at lapi.c:204 comes after the close pass) and the
		// leaked call state restored by the enclosing protection boundary
		// (ldo.c:984-990). The public layer has no boundary above it, so
		// runtime.CloseRaw restores frames/ci/nCCalls/top before returning
		// the error: the host never observes dirty frame state.
		s := NewState()
		defer s.Close()
		mustPush(s, Int(1))
		mustPush(s, closableValue(func(*runtime.State) (int, error) {
			return 0, &runtime.Error{Value: value.Str("boom")}
		}))
		if err := s.L.NewTbcUpvalue(s.L.Index2Stack(2)); err != nil {
			t.Fatal(err)
		}
		err := s.SetTop(1)
		if err == nil {
			t.Fatal("SetTop must propagate the __close error")
		}
		var luaErr *runtime.Error
		if !errors.As(err, &luaErr) {
			t.Fatalf("error type = %T, want *runtime.Error", err)
		}
		if got := s.Top(); got != 2 {
			t.Errorf("Top after failed close = %d, want 2 (untruncated, state restored)", got)
		}
		// The state stays usable: the entry is still registered (the
		// official keeps the remaining entries for the next close pass) and
		// the stack answers normally afterwards.
		if got := s.Get(1).Int(); got != 1 {
			t.Errorf("Get(1) after failed close = %d, want 1", got)
		}
	})
}
