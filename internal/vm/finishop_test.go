package vm

// COR-003 — the luaV_finishOp metamethod-yield arms (lvm.c:822-885), driven
// through REAL compiled Lua frames and the registered finishOp seam. Each test
// is a metamethod (a Lua function) that yields on its first invocation and
// returns on resume#2, so resume#2 re-enters the interrupted body-frame
// instruction through finishOp and completes it with the metamethod's result.
//
// Goldens (official 5.4.9, probes /tmp/cor003 t01/t03-t09, captured 2026-12-14
// with the reference build; each also hand-derived from the cited lvm.c arm):
//
//	t01 __add      -> MMBIN arm        (result placement into RA(pi))
//	t03 __lt (<=)  -> comparison arm + CIST_LEQ negate (LE via LT fallback)
//	t04 __eq       -> comparison arm   (EQ, two distinct tables)
//	t05 __concat   -> CONCAT arm       (reposition + re-concat the remainder)
//	t06 __newindex -> SETTABLE default arm (the TM's rawset completes the store)
//	t07 <close>    -> CLOSE arm        (repeat; LIFO, popped entries not re-run)
//	t08 <close>    -> RETURN arm       (Nres accounting, repeat)
//	t09 __index    -> GETTABLE arm     (GET family, result into RA(inst))
//
// The metamethods are Lua closures (not natives) on purpose: a Lua metamethod
// frame RESUMES on resume#2 and computes its own return value, which is the
// shape the finishOp arms complete. (The native-metamethod shape — where the
// frame is popped and the resume arguments become the result — is pinned by
// resume_vm_test.go's TestVMYieldInMetamethodResume.)

import (
	"strconv"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// finishopEnv builds an _ENV with the natives the metamethod-yield programs
// need: yield (the luaB_yield mirror, lcorolib.c:110-112), setmetatable
// (luaB_setmetatable, lbaselib.c:137-146), rawset (luaB_rawset, lbaselib.c:
// 131-135 — the raw store, no metamethod), and print (a collector that records
// each printed line so the close-ordering probes t07/t08 can be asserted).
// This is a TEST FIXTURE (the real base library is Phase 8).
func finishopEnv(t *testing.T) (*table.Table, *[]string) {
	t.Helper()
	env := table.New()
	var printed []string

	set := func(name string, fn runtime.NativeFunc) {
		t.Helper()
		if err := env.Set(value.Str(name), runtime.WrapFunction(&runtime.Function{Native: fn})); err != nil {
			t.Fatalf("env set %s: %v", name, err)
		}
	}
	set("yield", func(L *runtime.State) (int, error) {
		return 0, L.Yield(L.GetTop())
	})
	set("setmetatable", func(L *runtime.State) (int, error) {
		tbl, ok := table.AsTable(L.Get(L.Ci().Func + 1))
		if !ok {
			return 0, L.RaiseRunError("setmetatable: first argument must be a table")
		}
		mtv := L.Get(L.Ci().Func + 2)
		mt, ok := table.AsTable(mtv)
		if !ok {
			if mtv.IsNil() {
				tbl.SetMetatable(nil)
			} else {
				return 0, L.RaiseRunError("setmetatable: second argument must be a table or nil")
			}
		} else {
			tbl.SetMetatable(mt)
		}
		if err := L.Push(tbl.Wrap()); err != nil {
			return 0, err
		}
		return 1, nil
	})
	set("rawset", func(L *runtime.State) (int, error) {
		tbl, ok := table.AsTable(L.Get(L.Ci().Func + 1))
		if !ok {
			return 0, L.RaiseRunError("rawset: first argument must be a table")
		}
		if err := tbl.Set(L.Get(L.Ci().Func+2), L.Get(L.Ci().Func+3)); err != nil {
			return 0, err
		}
		return 0, nil
	})
	set("print", func(L *runtime.State) (int, error) {
		parts := make([]string, 0, len(L.Args()))
		for _, a := range L.Args() {
			parts = append(parts, fmtVal(a))
		}
		printed = append(printed, strings.Join(parts, "\t"))
		return 0, nil
	})
	return env, &printed
}

// fmtVal stringifies a value the way Lua's print would for the probe shapes
// (strings verbatim, integers decimal, floats shortest-round-trip).
func fmtVal(v value.Value) string {
	switch {
	case v.IsString():
		return v.Str()
	case v.Kind() == value.KindInt:
		return strconv.FormatInt(v.Int(), 10)
	case v.IsNumber():
		return strconv.FormatFloat(v.Float(), 'g', -1, 64)
	default:
		return v.TypeName()
	}
}

// resumeTwo runs the two-step suspension sequence and checks resume#1's
// yielded value, returning the coroutine for the caller to drive resume#2.
func resumeTwo(t *testing.T, chunk, src string, env *table.Table, wantYield string) *runtime.State {
	t.Helper()
	co, _ := compileBody(t, chunk, src, env)
	st, n := resumeWith(t, co)
	if st != runtime.StatusYield || n != 1 {
		t.Fatalf("resume#1 = (%d, %d), want (StatusYield, 1)", st, n)
	}
	if got := co.Get(co.Top() - 1); got.Str() != wantYield {
		t.Fatalf("yielded value = %q, want %q", got.Str(), wantYield)
	}
	return co
}

func TestVMFinishOpMmBinYield(t *testing.T) {
	// Probe t01 — the MMBIN arm (lvm.c:828-831): a yield inside __add
	// interrupts the paired MMBIN; resume#2's finishOp moves the metamethod
	// result (top-1) into base+A(Code[pc-1]), the paired arithmetic's
	// destination register. Golden: __add returns 7, `a + 5` yields 7.
	env, _ := finishopEnv(t)
	co := resumeTwo(t, "t01.lua", `
local n = 0
local mt = {__add = function(a, b)
  n = n + 1
  if n == 1 then yield("sus") end
  return 7
end}
local a = setmetatable({}, mt)
return a + 5
`, env, "sus")
	st, n := resumeWith(t, co, value.Int(100))
	if st != runtime.StatusOK || n != 1 {
		t.Fatalf("resume#2 = (%d, %d), want (StatusOK, 1)", st, n)
	}
	if got := co.Get(co.Top() - 1); got.Int() != 7 {
		t.Errorf("result = %v, want 7 (the __add result placed by the MMBIN arm)", got)
	}
}

func TestVMFinishOpLeFallbackYield(t *testing.T) {
	// Probe t03 — the comparison arm with CIST_LEQ negate (lvm.c:842-857):
	// `t <= t` has no __le, so it falls back to `!(t < t)` via __lt; the
	// CIST_LEQ mark (ltm.c:210-213) makes resume#2's finishOp negate the
	// yielded __lt result. Golden: __lt returns true, !(true) = false.
	env, _ := finishopEnv(t)
	co := resumeTwo(t, "t03.lua", `
local n = 0
local mt = {__lt = function(a, b)
  n = n + 1
  if n == 1 then yield("sus") end
  return true
end}
local t = setmetatable({}, mt)
return (t <= t)
`, env, "sus")
	st, n := resumeWith(t, co, value.Bool(true))
	if st != runtime.StatusOK || n != 1 {
		t.Fatalf("resume#2 = (%d, %d), want (StatusOK, 1)", st, n)
	}
	if got := co.Get(co.Top() - 1); got.IsFalse() {
		// want false: the CIST_LEQ negate turned the __lt 'true' into 'false'
	} else {
		t.Errorf("result = %v, want false (CIST_LEQ negate of the __lt result)", got)
	}
}

func TestVMFinishOpEqYield(t *testing.T) {
	// Probe t04 — the comparison arm for EQ (lvm.c:842-857): two DISTINCT
	// tables (same-ref identity short-circuits __eq, so the operands must be
	// different objects) with a yielding __eq. Golden: __eq returns true.
	env, _ := finishopEnv(t)
	co := resumeTwo(t, "t04.lua", `
local n = 0
local mt = {__eq = function(a, b)
  n = n + 1
  if n == 1 then yield("sus") end
  return true
end}
local t1 = setmetatable({}, mt)
local t2 = setmetatable({}, mt)
return (t1 == t2)
`, env, "sus")
	st, n := resumeWith(t, co, value.Bool(false))
	if st != runtime.StatusOK || n != 1 {
		t.Fatalf("resume#2 = (%d, %d), want (StatusOK, 1)", st, n)
	}
	if got := co.Get(co.Top() - 1); got.IsFalse() {
		t.Errorf("result = %v, want true (the __eq result)", got)
	}
}

func TestVMFinishOpConcatYield(t *testing.T) {
	// Probe t05 — the CONCAT arm (lvm.c:859-867): "x" .. t .. "y" with a
	// yielding __concat on t. resume#2 repositions the __concat result into
	// the first operand slot and re-runs luaV_concat over the remainder.
	// Golden: __concat returns "C", "x" .. "C" = "xC" (the raw second concat
	// needs no further metamethod).
	env, _ := finishopEnv(t)
	co := resumeTwo(t, "t05.lua", `
local n = 0
local mt = {__concat = function(a, b)
  n = n + 1
  if n == 1 then yield("sus") end
  return "C"
end}
local t = setmetatable({}, mt)
return ("x" .. t .. "y")
`, env, "sus")
	st, n := resumeWith(t, co, value.Str("Z"))
	if st != runtime.StatusOK || n != 1 {
		t.Fatalf("resume#2 = (%d, %d), want (StatusOK, 1)", st, n)
	}
	if got := co.Get(co.Top() - 1); !got.IsString() || got.Str() != "xC" {
		t.Errorf("result = %v, want string \"xC\" (the re-concatenated remainder)", got)
	}
}

func TestVMFinishOpNewindexYield(t *testing.T) {
	// Probe t06 — the SETTABLE default arm (lvm.c:877-883): a yield inside
	// __newindex. The metamethod's rawset performs the store, so resume#2's
	// finishOp takes NO stack action (default arm: continue at pc+1) and the
	// body observes the stored value. Golden: rawset(t,"foo","v".."!") = "v!".
	env, _ := finishopEnv(t)
	co := resumeTwo(t, "t06.lua", `
local mt = {__newindex = function(t, k, v)
  yield("sus")
  rawset(t, k, v .. "!")
end}
local t = setmetatable({}, mt)
t.foo = "v"
return t.foo
`, env, "sus")
	st, n := resumeWith(t, co, value.Str("W"))
	if st != runtime.StatusOK || n != 1 {
		t.Fatalf("resume#2 = (%d, %d), want (StatusOK, 1)", st, n)
	}
	if got := co.Get(co.Top() - 1); !got.IsString() || got.Str() != "v!" {
		t.Errorf("result = %v, want string \"v!\" (the __newindex rawset store)", got)
	}
}

func TestVMFinishOpCloseYield(t *testing.T) {
	// Probe t07 — the CLOSE arm (lvm.c:869-871): two <close> variables in a
	// block, closed LIFO; close2 (no yield) runs first, then close1 yields.
	// resume#2 re-runs OP_CLOSE (SavedPc unchanged) — the yielded __close
	// already popped its tbc entry (VM-008 pop-before-call), so the re-run
	// closes nothing and falls through. Golden print order: close2, close1,
	// (yield) close1-resumed, after-do; result "done".
	env, printed := finishopEnv(t)
	co := resumeTwo(t, "t07.lua", `
do
  local x <close> = setmetatable({}, {__close = function()
    print("close1")
    yield("sus")
    print("close1-resumed")
  end})
  local y <close> = setmetatable({}, {__close = function() print("close2") end})
  print("body")
end
print("after-do")
return "done"
`, env, "sus")
	// Before the yield: "body" (inside the block), then LIFO close — close2
	// (y, no yield), then close1 (x) prints "close1" and yields.
	wantBefore := []string{"body", "close2", "close1"}
	if strings.Join(*printed, ",") != strings.Join(wantBefore, ",") {
		t.Fatalf("prints before yield = %v, want %v", *printed, wantBefore)
	}
	st, n := resumeWith(t, co, value.Str("arg"))
	if st != runtime.StatusOK || n != 1 {
		t.Fatalf("resume#2 = (%d, %d), want (StatusOK, 1)", st, n)
	}
	if got := co.Get(co.Top() - 1); !got.IsString() || got.Str() != "done" {
		t.Errorf("result = %v, want string \"done\"", got)
	}
	// The full close sequence: resume#2 re-runs OP_CLOSE (nothing left to
	// close — close1's entry was popped before the call), close1 resumes and
	// prints "close1-resumed", then "after-do".
	wantSeq := []string{"body", "close2", "close1", "close1-resumed", "after-do"}
	if strings.Join(*printed, ",") != strings.Join(wantSeq, ",") {
		t.Errorf("print sequence = %v, want %v", *printed, wantSeq)
	}
}

func TestVMFinishOpReturnCloseYield(t *testing.T) {
	// Probe t08 — the RETURN arm (lvm.c:873-879): a <close> variable yields
	// during a RETURN k=1's close chain. resume#2's finishOp restores
	// top = ra + Nres (the count OP_RETURN k=1 saved, lvm.c:1731) and re-runs
	// the RETURN (SavedPc unchanged) — the close entry was already popped, so
	// the chain is empty and the return completes. Golden: g(5) returns 5, 6.
	env, printed := finishopEnv(t)
	co := resumeTwo(t, "t08.lua", `
local function g(n)
  local x <close> = setmetatable({}, {__close = function()
    print("rt-close")
    yield("sus")
    return n * 2
  end})
  return n, n + 1
end
return g(5)
`, env, "sus")
	if len(*printed) != 1 || (*printed)[0] != "rt-close" {
		t.Errorf("prints before yield = %v, want [rt-close]", *printed)
	}
	st, n := resumeWith(t, co, value.Str("q"))
	if st != runtime.StatusOK || n != 2 {
		t.Fatalf("resume#2 = (%d, %d), want (StatusOK, 2)", st, n)
	}
	top := co.Top()
	if got := co.Get(top - 2); got.Int() != 5 {
		t.Errorf("result[0] = %v, want 5", got)
	}
	if got := co.Get(top - 1); got.Int() != 6 {
		t.Errorf("result[1] = %v, want 6", got)
	}
}

func TestVMFinishOpGetFieldYield(t *testing.T) {
	// Probe t09 — the GETTABLE arm (lvm.c:833-840): a yield inside __index.
	// The Lua __index frame RESUMES on resume#2 and computes its own result
	// (k .. "-val"); finishOp moves it into base+A(inst). Golden: __index(t,
	// "hello") returns "hello-val", so v = "hello-val". (The resume argument
	// "RET" is discarded — the yield is a statement inside __index.)
	env, _ := finishopEnv(t)
	co := resumeTwo(t, "t09.lua", `
local mt = {__index = function(t, k)
  yield("sus")
  return k .. "-val"
end}
local t = setmetatable({}, mt)
return t.hello
`, env, "sus")
	st, n := resumeWith(t, co, value.Str("RET"))
	if st != runtime.StatusOK || n != 1 {
		t.Fatalf("resume#2 = (%d, %d), want (StatusOK, 1)", st, n)
	}
	if got := co.Get(co.Top() - 1); !got.IsString() || got.Str() != "hello-val" {
		t.Errorf("result = %v, want string \"hello-val\" (the __index result)", got)
	}
}
