package lua

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The hook battery pins the public SetHook surface against the official C
// probe golden (/tmp/api003/p4_hook.c + p4_script.lua + p4_count.lua,
// Lua 5.4.9 reference build, captured 2026-12-19): the exact firing
// sequence (event + line) of both sections, the hook error channel, the
// thread-view identity of the State parameter, and the self-off path.

func evName(ev int) string {
	switch ev {
	case EventCall:
		return "call"
	case EventReturn:
		return "return"
	case EventLine:
		return "line"
	case EventCount:
		return "count"
	case EventTailCall:
		return "tail call"
	}
	return "?"
}

func TestHookFiringGolden(t *testing.T) {
	var out strings.Builder
	s := NewState(WithStdout(&out))
	t.Cleanup(s.Close)
	if err := s.OpenLibs(); err != nil {
		t.Fatalf("OpenLibs: %v", err)
	}
	// Section 1 (golden p4.golden): the script
	//   local function f(x)
	//     return x+1
	//   end
	//   print(f(2))
	// fires exactly 9 hook events with the official line attribution —
	// the main chunk's call, the closure construction lines, the function
	// frame's call/line/return, and the print call/return pair.
	var events []string
	if err := s.SetHook(func(st *State, ar *Debug) error {
		events = append(events, "hook: "+evName(ar.Event)+" line="+strconv.Itoa(ar.Currentline))
		return nil
	}, MaskCall|MaskReturn|MaskLine, 0); err != nil {
		t.Fatalf("SetHook: %v", err)
	}
	if err := s.DoString("local function f(x)\n  return x+1\nend\nprint(f(2))"); err != nil {
		t.Fatalf("DoString: %v", err)
	}
	want := []string{
		"hook: call line=-1",
		"hook: line line=3",
		"hook: line line=4",
		"hook: call line=-1",
		"hook: line line=2",
		"hook: return line=-1",
		"hook: call line=-1",
		"hook: return line=-1",
		"hook: return line=-1",
	}
	if !slices.Equal(events, want) {
		t.Errorf("section 1 firing mismatch:\ngot:\n%s\nwant:\n%s",
			strings.Join(events, "\n"), strings.Join(want, "\n"))
	}
	// Golden line 8: the print output interleaves with the events.
	if out.String() != "3\n" {
		t.Errorf("stdout: got %q, want \"3\\n\"", out.String())
	}

	// Section 2 (golden): the count script fires exactly 2 count events —
	// period 8 over the loop's instruction stream (the probe's 25-call cap
	// never engages; the golden sequence is finite).
	events = nil
	out.Reset()
	if err := s.SetHook(func(st *State, ar *Debug) error {
		events = append(events, "hook: "+evName(ar.Event)+" line="+strconv.Itoa(ar.Currentline))
		return nil
	}, MaskCount, 8); err != nil {
		t.Fatalf("SetHook(count): %v", err)
	}
	if err := s.DoString("local t=0\nfor i=1,5 do t=t+i end\n"); err != nil {
		t.Fatalf("DoString: %v", err)
	}
	want2 := []string{"hook: count line=-1", "hook: count line=-1"}
	if !slices.Equal(events, want2) {
		t.Errorf("section 2 firing mismatch:\ngot: %v\nwant: %v", events, want2)
	}
}

func TestHookErrorChannel(t *testing.T) {
	s := NewState()
	t.Cleanup(s.Close)
	// The GoFunc contract's mapping applies to hooks: a plain error becomes
	// the Lua error value Str(err.Error()) — catchable from the script,
	// raised through the runtime channel (L.Raise, the errfunc mechanism).
	if err := s.SetHook(func(st *State, ar *Debug) error {
		return errors.New("hook boom")
	}, MaskLine, 0); err != nil {
		t.Fatalf("SetHook: %v", err)
	}
	err := s.DoString("local x = 1")
	var lerr *Error
	if !errors.As(err, &lerr) || lerr.Value.Str() != "hook boom" {
		t.Errorf("hook error: got %v, want the string error value 'hook boom'", err)
	}
}

func TestHookScriptCatches(t *testing.T) {
	var out strings.Builder
	s := NewState(WithStdout(&out))
	t.Cleanup(s.Close)
	if err := s.OpenLibs(); err != nil {
		t.Fatalf("OpenLibs: %v", err)
	}
	// The hook abort fires inside the traced call — a pcall around it
	// catches the error value exactly like a Lua-level raise. The line-2
	// event is deterministic: the chunk's own instructions sit on lines
	// 1 and 4, the pcall'd function body on lines 2-3, so the hook fires
	// only inside the protected call.
	if err := s.SetHook(func(st *State, ar *Debug) error {
		if ar.Event == EventLine && ar.Currentline == 2 {
			return errors.New("hook boom")
		}
		return nil
	}, MaskLine, 0); err != nil {
		t.Fatalf("SetHook: %v", err)
	}
	if err := s.DoString(`local ok, msg = pcall(function()
	local a = 1
	local b = 2
end)
print(ok, msg)`); err != nil {
		t.Fatalf("DoString: %v", err)
	}
	if got := out.String(); got != "false\thook boom\n" {
		t.Errorf("script catch: got %q, want \"false\\thook boom\\n\"", got)
	}
}

func TestHookThreadView(t *testing.T) {
	s := NewState()
	t.Cleanup(s.Close)
	if err := s.OpenLibs(); err != nil {
		t.Fatalf("OpenLibs: %v", err)
	}
	// The State parameter is the view of the RUNNING thread: a hook
	// installed on the main thread fires inside its coroutines too (the
	// official newthread inheritance, lstate.c:306-309), and each firing
	// names its own thread — IsYieldable separates main (false) from the
	// coroutine (true, born yieldable).
	var sawMain, sawCoroutine bool
	if err := s.SetHook(func(st *State, ar *Debug) error {
		if ar.Event == EventCall {
			if st.IsYieldable() {
				sawCoroutine = true
			} else {
				sawMain = true
			}
		}
		return nil
	}, MaskCall, 0); err != nil {
		t.Fatalf("SetHook: %v", err)
	}
	if err := s.DoString(`
		local co = coroutine.create(function()
			local function inner() end
			inner()
		end)
		coroutine.resume(co)`); err != nil {
		t.Fatalf("DoString: %v", err)
	}
	if !sawMain {
		t.Error("no call event observed on the main thread")
	}
	if !sawCoroutine {
		t.Error("no call event observed inside the coroutine — the hook did not fire on the coroutine thread")
	}
}

func TestHookSelfOff(t *testing.T) {
	s := NewState()
	t.Cleanup(s.Close)
	if err := s.OpenLibs(); err != nil {
		t.Fatalf("OpenLibs: %v", err)
	}
	// The probe's cap caliber: turning the hook off from inside the hook
	// (lua_sethook(L, NULL, 0, 0)) stops all further events.
	n := 0
	if err := s.SetHook(func(st *State, ar *Debug) error {
		n++
		return st.SetHook(nil, 0, 0)
	}, MaskLine, 0); err != nil {
		t.Fatalf("SetHook: %v", err)
	}
	if err := s.DoString("local x = 1\nlocal y = 2\nlocal z = 3"); err != nil {
		t.Fatalf("DoString: %v", err)
	}
	if n != 1 {
		t.Errorf("self-off did not stop the hook: %d events fired", n)
	}
	// Re-arming works (the mask/count pass through).
	n = 0
	if err := s.SetHook(func(st *State, ar *Debug) error {
		n++
		return nil
	}, MaskLine, 0); err != nil {
		t.Fatalf("SetHook re-arm: %v", err)
	}
	if err := s.DoString("local x = 1\nlocal y = 2"); err != nil {
		t.Fatalf("DoString: %v", err)
	}
	if n == 0 {
		t.Error("re-armed hook fired no events")
	}
	// A nil function turns the hook off (the official "turn off hooks?"
	// arm, ldebug.c:135).
	if err := s.SetHook(nil, 0, 0); err != nil {
		t.Fatalf("SetHook(nil): %v", err)
	}
	if m := s.L.GetHookMask(); m != 0 {
		t.Errorf("hook mask after SetHook(nil): got %d, want 0", m)
	}
}

func TestHookClosedState(t *testing.T) {
	s := NewState()
	s.Close()
	if err := s.SetHook(func(st *State, ar *Debug) error { return nil }, MaskCall, 0); !errors.Is(err, ErrStateClosed) {
		t.Errorf("SetHook on closed: got %v, want ErrStateClosed", err)
	}
}
