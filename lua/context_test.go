package lua

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// The context battery pins WithContext's cancellation channel (API-003,
// ADR-0010): the interrupt hook polls the context at the VM instruction
// boundary and the native-call return, the cancelled run surfaces as an
// *Error carrying the context's error as its Go-level cause (errors.Is
// reaches through the boundary), coroutines share the creator's context,
// and independent States run in parallel under -race (doc.go's ownership
// contract).

func TestContextUnbound(t *testing.T) {
	s := NewState()
	t.Cleanup(s.Close)
	if s.Context() != context.Background() {
		t.Error("unbound state: Context() is not context.Background()")
	}
	// WithContext(nil) leaves the state unbound (documented caliber).
	s2 := NewState(WithContext(nil))
	t.Cleanup(s2.Close)
	if s2.Context() != context.Background() {
		t.Error("WithContext(nil): Context() is not context.Background()")
	}
	if err := s2.DoString("x = 1"); err != nil {
		t.Errorf("WithContext(nil) state cannot run: %v", err)
	}
}

func TestContextCancelDuringRun(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	s := NewState(WithContext(ctx))
	t.Cleanup(func() { s.Close(); cancel() })
	// Cancel first: the very first instruction gate sees the done context.
	cancel()
	err := s.DoString("local sum = 0 for i = 1, 1000000 do sum = sum + i end return sum")
	if err == nil {
		t.Fatal("cancelled state ran to completion")
	}
	// The Go-level cause reaches through the boundary (the interrupt
	// mechanism's decoration: the current frame's raise-point caliber).
	if !errors.Is(err, context.Canceled) {
		t.Errorf("errors.Is(err, context.Canceled) = false for %v", err)
	}
	var lerr *Error
	if !errors.As(err, &lerr) {
		t.Fatalf("cancelled run: got %T, want *lua.Error", err)
	}
	if !strings.Contains(lerr.Value.Str(), "context canceled") {
		t.Errorf("error object: got %q, want the context message", lerr.Value.Str())
	}
}

func TestContextCancelConcurrent(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	s := NewState(WithContext(ctx))
	t.Cleanup(func() { s.Close(); cancel() })
	// The cancel lands from another goroutine while the VM loop polls —
	// the race battery's cancellation arm (the interrupt field is atomic;
	// -race pins the handoff).
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()
	err := s.DoString("while true do end")
	if err == nil {
		t.Fatal("the infinite loop survived cancellation")
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("errors.Is(err, context.Canceled) = false for %v", err)
	}
}

// TestContextCancelWithErrfuncHandler is the CLI-001 regression at the
// public caliber: the cancellation fires while xpcall's errfunc handler is
// armed — the handler's own call must not re-poll the still-installed
// persistent hook (interruptRaising's suppression window, interrupt.go).
// Without it the nested fire recurses to the handler ceiling and the host
// sees "error in error handling" instead of the cancellation (the CLI
// SIGINT bug's public-API shape; the unit twin is
// internal/runtime.TestCheckInterruptErrfuncSuppression). The arm()
// native cancels synchronously from inside the protected function, so the
// fire lands at arm's native return (precallC gate) with the handler
// armed — deterministic, no sleep race.
func TestContextCancelWithErrfuncHandler(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	s := NewState(WithContext(ctx))
	t.Cleanup(func() { s.Close(); cancel() })
	if err := s.OpenLibs(); err != nil {
		t.Fatalf("OpenLibs: %v", err)
	}
	if err := s.Register("arm", func(_ *State, _ ...Value) ([]Value, error) {
		cancel()
		return nil, nil
	}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	err := s.DoString(`
captured = nil
local ok, msg = xpcall(function()
  arm()
  while true do end
end, function(e)
  captured = e
  return "handled"
end)
`)
	if err == nil {
		t.Fatal("cancelled xpcall script ran to completion")
	}
	msg := err.Error()
	if strings.Contains(msg, "error in error handling") ||
		strings.Contains(msg, "C stack overflow") {
		t.Fatalf("handler nesting bounded out: %v", msg)
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("errors.Is(err, context.Canceled) = false for %v", msg)
	}
	// The handler observed the decorated cancellation object — captured
	// proves the handler ran (the replacement channel stayed open) instead
	// of recursing into the fire. The persistent hook then fires again at
	// the next check (the documented caliber above), which is what
	// surfaces as the host error.
	seen, gerr := s.Gets("captured")
	if gerr != nil {
		t.Fatalf("Gets: %v", gerr)
	}
	if seen.TypeName() != "string" || !strings.Contains(seen.Str(), "context canceled") {
		t.Errorf("handler saw %v (%s), want the decorated cancellation",
			seen.Str(), seen.TypeName())
	}
}

func TestContextCancelInsideCoroutine(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	s := NewState(WithContext(ctx))
	t.Cleanup(func() { s.Close(); cancel() })
	if err := s.DoString("loop = function() while true do end end"); err != nil {
		t.Fatalf("DoString: %v", err)
	}
	body, err := s.Gets("loop")
	if err != nil {
		t.Fatalf("Gets: %v", err)
	}
	co, err := s.CreateThread(body)
	if err != nil {
		t.Fatalf("CreateThread: %v", err)
	}
	// The coroutine view shares the creator's context: the cancellation
	// surfaces inside the coroutine exactly as in the owner.
	cancel()
	_, st, err := s.Resume(co)
	if st != StatusErrRun {
		t.Errorf("cancelled coroutine resume: status=%d, want %d", st, StatusErrRun)
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("errors.Is(err, context.Canceled) = false for %v", err)
	}
}

func TestContextCancelYieldedResume(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	s := NewState(WithContext(ctx))
	t.Cleanup(func() { s.Close(); cancel() })
	if err := s.OpenLibs(); err != nil {
		t.Fatalf("OpenLibs: %v", err)
	}
	if err := s.DoString("body = function() coroutine.yield() coroutine.yield() end"); err != nil {
		t.Fatalf("DoString: %v", err)
	}
	body, err := s.Gets("body")
	if err != nil {
		t.Fatalf("Gets: %v", err)
	}
	co, err := s.CreateThread(body)
	if err != nil {
		t.Fatalf("CreateThread: %v", err)
	}
	if _, st, err := s.Resume(co); st != StatusYield || err != nil {
		t.Fatalf("first resume: status=%d err=%v", st, err)
	}
	// The cancellation lands while the coroutine is suspended; the second
	// resume hits the interrupt at its first instruction gate.
	cancel()
	_, st, err := s.Resume(co)
	if st != StatusErrRun {
		t.Errorf("resumed-then-cancelled: status=%d, want %d", st, StatusErrRun)
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("errors.Is(err, context.Canceled) = false for %v", err)
	}
}

func TestMultiStateParallel(t *testing.T) {
	// The ownership contract (doc.go): a State is single-goroutine, but
	// independent States run in parallel. Each worker owns its own state
	// and exercises the full API-003 surface; -race pins that nothing
	// crosses the state boundary (the interrupt, the registry, the GC
	// groups are per-state).
	const workers = 8
	var wg sync.WaitGroup
	errCh := make(chan error, workers)
	for i := range workers {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			s := NewState()
			defer s.Close()
			if err := s.OpenLibs(); err != nil {
				errCh <- errors.New("OpenLibs: " + err.Error())
				return
			}
			// A computation script (the VM loop under concurrency).
			if err := s.DoString(`
				local sum = 0
				for i = 1, 20000 do sum = sum + i end
				result = sum`); err != nil {
				errCh <- errors.New("DoString: " + err.Error())
				return
			}
			// A coroutine round trip (yield + resume).
			if err := s.DoString("body = function(x) coroutine.yield(x + 1); return x + 2 end"); err != nil {
				errCh <- errors.New("DoString body: " + err.Error())
				return
			}
			body, err := s.Gets("body")
			if err != nil {
				errCh <- errors.New("Gets: " + err.Error())
				return
			}
			co, err := s.CreateThread(body)
			if err != nil {
				errCh <- errors.New("CreateThread: " + err.Error())
				return
			}
			vals, st, err := s.Resume(co, Int(int64(id)))
			if st != StatusYield || err != nil || len(vals) != 1 || vals[0].Int() != int64(id)+1 {
				errCh <- errStatus("resume", st, err)
				return
			}
			vals, st, err = s.Resume(co, Int(int64(id)))
			if st != StatusOK || err != nil || len(vals) != 1 || vals[0].Int() != int64(id)+2 {
				errCh <- errStatus("resume2", st, err)
				return
			}
			// The reference surface (registry per state).
			r, err := s.Ref(Str("worker"))
			if err != nil || r < 0 {
				errCh <- errors.New("Ref: " + errorText(err))
				return
			}
			if v := s.GetRef(r); v.Str() != "worker" {
				errCh <- errors.New("GetRef: got " + v.TypeName())
				return
			}
			if err := s.Unref(r); err != nil {
				errCh <- errors.New("Unref: " + err.Error())
				return
			}
			// Userdata + metatable.
			ud, err := s.NewUserdata(id)
			if err != nil {
				errCh <- errors.New("NewUserdata: " + err.Error())
				return
			}
			if p, ok := ud.Userdata(); !ok || p != id {
				errCh <- errors.New("Userdata payload round trip")
				return
			}
			// The hook surface (fires and detaches within the state).
			n := 0
			if err := s.SetHook(func(st *State, ar *Debug) error {
				n++
				return nil
			}, MaskCount, 100); err != nil {
				errCh <- errors.New("SetHook: " + err.Error())
				return
			}
			if err := s.DoString("for i = 1, 500 do end"); err != nil {
				errCh <- errors.New("hooked DoString: " + err.Error())
				return
			}
			if n == 0 {
				errCh <- errors.New("hook never fired")
				return
			}
			if err := s.SetHook(nil, 0, 0); err != nil {
				errCh <- errors.New("SetHook off: " + err.Error())
				return
			}
			// The result read back (per-state globals stay separate).
			res, err := s.Gets("result")
			if err != nil {
				errCh <- errors.New("Gets result: " + err.Error())
				return
			}
			if res.Int() != 20000*20001/2 {
				errCh <- errors.New("result mismatch: " + res.Str())
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Error(err)
	}
}

func errStatus(stage string, st ThreadStatus, err error) error {
	if err != nil {
		return errors.New(stage + ": " + err.Error())
	}
	return errors.New(stage + ": status " + itoa(int(st)))
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b [8]byte
	pos := len(b)
	for i > 0 {
		pos--
		b[pos] = byte('0' + i%10)
		i /= 10
	}
	return string(b[pos:])
}

func errorText(err error) string {
	if err == nil {
		return "<nil>"
	}
	return err.Error()
}
