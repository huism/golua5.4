package vm

// VM-008 tests: to-be-closed execution — OP_TBC dispatch, OP_CLOSE /
// OP_RETURN k=1 / TFORPREP close chains, the TAILCALL pending-tbc guard,
// and the compiled-source end-to-end shape (the compiler side landed in
// CMP-007/CMP-008; these tests drive the real parser -> compiler -> VM
// pipeline through the exec_error_test.go harness).
//
// Goldens: official Lua 5.4.9 probe series /tmp/vm008 (t01-t20, u01-u13)
// and verbatim source reading (lfunc.c:95-240, lvm.c:1596-1605/1710-1744/
// 1818-1826, ldo.c:954-972). Each test cites what it pins.

import (
	"strings"
	"testing"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// --- fixtures ----------------------------------------------------------------

// tbcCall records one __close invocation at the VM level.
type tbcCall struct {
	tag  string
	self value.Value
	err  value.Value
}

// closableVM builds a table carrying a recording __close (official shape:
// probe t01-t20 all use setmetatable({}, {__close = ...})). failErr makes
// the metamethod fail instead (probe t06/u12: replacement semantics).
func closableVM(tag string, log *[]tbcCall, failErr error) value.Value {
	tbl := table.New()
	mt := table.New()
	fn := runtime.WrapFunction(&runtime.Function{Native: func(L *runtime.State) (int, error) {
		funcIdx := L.Ci().Func
		*log = append(*log, tbcCall{
			tag:  tag,
			self: L.Get(funcIdx + 1),
			err:  L.Get(funcIdx + 2),
		})
		if failErr != nil {
			return 0, failErr
		}
		return 0, nil
	}})
	if err := mt.Set(value.Str("__close"), fn); err != nil {
		panic(err)
	}
	tbl.SetMetatable(mt)
	return tbl.Wrap()
}

// tbcEnv builds an _ENV carrying the closable fixtures the compiled-source
// programs reference as globals (ca/cb: recording closables; cbad: failing
// __close; it4/it4bad: generic-for iterator factories whose fourth value is
// closable / non-closable — the r04/r05 shape).
func tbcEnv(t *testing.T, log *[]tbcCall) *table.Table {
	t.Helper()
	env := table.New()
	set := func(name string, v value.Value) {
		t.Helper()
		if err := env.Set(value.Str(name), v); err != nil {
			t.Fatalf("env set %s: %v", name, err)
		}
	}
	ca := closableVM("ca", log, nil)
	cb := closableVM("cb", log, nil)
	cbad := closableVM("cbad", log, &runtime.Error{Value: value.Str("close-fail")})
	set("ca", ca)
	set("cb", cb)
	set("cbad", cbad)
	// it4: gen() -> (iterator, nil, nil, closable) — the r04 shape: the
	// fourth value is closable; the iterator itself returns nothing, so the
	// loop runs zero iterations and the close happens at loop exit.
	it4 := closableVM("c4", log, nil)
	set("it4", fnValue(func(L *runtime.State) (int, error) {
		if err := L.Push(fnValue(func(L *runtime.State) (int, error) { return 0, nil })); err != nil {
			return 0, err
		}
		if err := L.Push(value.Nil()); err != nil { // state
			return 0, err
		}
		if err := L.Push(value.Nil()); err != nil { // control
			return 0, err
		}
		if err := L.Push(it4); err != nil { // tbc fourth value
			return 0, err
		}
		return 4, nil
	}))
	// it4bad: same, fourth value = 42 (non-closable — the r05 shape).
	set("it4bad", fnValue(func(L *runtime.State) (int, error) {
		if err := L.Push(fnValue(func(L *runtime.State) (int, error) { return 0, nil })); err != nil {
			return 0, err
		}
		if err := L.Push(value.Nil()); err != nil {
			return 0, err
		}
		if err := L.Push(value.Nil()); err != nil {
			return 0, err
		}
		if err := L.Push(value.Int(42)); err != nil {
			return 0, err
		}
		return 4, nil
	}))
	return env
}

// runTbcProgram compiles src (chunk "@tbc.lua" — the official CLI file
// source shape, chunkID lobject.c:567-600: the "@" prefix renders the bare
// name in decorations) over the fixture env and runs it to the protection
// boundary; returns the boundary error.
func runTbcProgram(t *testing.T, log *[]tbcCall, src string) error {
	t.Helper()
	env := tbcEnv(t, log)
	_, _, err := runCompiled(t, "@tbc.lua", src, env)
	return err
}

// --- raw bytecode: dispatch ------------------------------------------------------

func TestTbcExecRegisters(t *testing.T) {
	// OP_TBC (lvm.c:1601-1605): halfProtect(luaF_newtbcupval(L, ra)) — the
	// slot registers on the tbc list (the savestate half of halfProtect is
	// unobservable in golua54: no traps/hooks, and top is re-set by the next
	// call-bearing instruction). RETURN0 (k=0) does NOT close, so the entry
	// outlives the frame — observable via TbcHead.
	var log []tbcCall
	c := closableVM("x", &log, nil)
	proto := execProtoK(6, []value.Value{c},
		bytecode.NewABx(bytecode.OpLoadk, 1, 0), // R1 = closable
		bytecode.NewABC(bytecode.OpTbc, 1, 0, 0, 0),
		bytecode.NewABC(bytecode.OpReturn0, 0, 1, 0, 0),
	)
	L := runtime.NewState()
	runExec(t, L, proto, nil, 0)
	if head, ok := L.TbcHead(); !ok || head == 0 {
		t.Errorf("TbcHead = (%d, %v), want the registered slot", head, ok)
	}
	if len(log) != 0 {
		t.Errorf("__close ran %d times, want 0 (registration does not close)", len(log))
	}
}

func TestTbcExecCloseChain(t *testing.T) {
	// OP_CLOSE (lvm.c:1596-1600): Protect(luaF_close(L, ra, LUA_OK, 1)) —
	// the full chain (upvalues + tbc entries >= ra), LIFO (probe t03).
	var log []tbcCall
	ca := closableVM("a", &log, nil)
	cb := closableVM("b", &log, nil)
	proto := execProtoK(6, []value.Value{ca, cb},
		bytecode.NewABx(bytecode.OpLoadk, 1, 0), // R1 = a
		bytecode.NewABx(bytecode.OpLoadk, 2, 1), // R2 = b
		bytecode.NewABC(bytecode.OpTbc, 1, 0, 0, 0),
		bytecode.NewABC(bytecode.OpTbc, 2, 0, 0, 0),
		bytecode.NewABC(bytecode.OpClose, 1, 0, 0, 0), // close >= R1
		bytecode.NewABC(bytecode.OpReturn0, 0, 1, 0, 0),
	)
	L := runtime.NewState()
	runExec(t, L, proto, nil, 0)
	if len(log) != 2 || log[0].tag != "b" || log[1].tag != "a" {
		t.Errorf("log = %+v, want [b a] (LIFO)", log)
	}
	for _, c := range log {
		if !c.err.IsNil() {
			t.Errorf("close %s: err = %v, want nil", c.tag, c.err)
		}
	}
	if _, ok := L.TbcHead(); ok {
		t.Error("list not drained by OP_CLOSE")
	}
}

func TestTbcExecFalseySkip(t *testing.T) {
	// lfunc.c:171-173: nil/false slots register nothing (probe t12).
	proto := execProtoK(6, nil,
		bytecode.NewABC(bytecode.OpLoadnil, 1, 0, 0, 0), // R1 = nil
		bytecode.NewABC(bytecode.OpTbc, 1, 0, 0, 0),
		bytecode.NewABC(bytecode.OpReturn0, 0, 1, 0, 0),
	)
	L := runtime.NewState()
	runExec(t, L, proto, nil, 0)
	if _, ok := L.TbcHead(); ok {
		t.Error("falsey slot registered, want skip")
	}
}

func TestTbcExecNonClosable(t *testing.T) {
	// lfunc.c:124-133: a non-closable value at registration raises
	// "variable '%s' got a non-closable value". The raw proto carries no
	// debug info, so the namer resolves nothing and the official NULL branch
	// ("?") applies. Probe t08 pins the message at chunk level.
	proto := execProtoK(6, []value.Value{value.Int(42)},
		bytecode.NewABx(bytecode.OpLoadk, 1, 0), // R1 = 42
		bytecode.NewABC(bytecode.OpTbc, 1, 0, 0, 0),
		bytecode.NewABC(bytecode.OpReturn0, 0, 1, 0, 0),
	)
	L := runtime.NewState()
	err := runExecErr(t, L, proto, nil, 0)
	if !strings.Contains(err.Error(), "variable '?' got a non-closable value") {
		t.Errorf("error = %q, want the non-closable message", err)
	}
}

func TestTbcExecOrderingPanic(t *testing.T) {
	// lfunc.c:170 lua_assert(level > tbclist.p): a hand-built proto that
	// registers the same slot twice violates the caller contract the
	// compiler upholds (ADR-0008 case (a): panic at the VM, the protection
	// boundary would convert it to a Lua error).
	var log []tbcCall
	c := closableVM("x", &log, nil)
	proto := execProtoK(6, []value.Value{c},
		bytecode.NewABx(bytecode.OpLoadk, 1, 0),
		bytecode.NewABC(bytecode.OpTbc, 1, 0, 0, 0),
		bytecode.NewABC(bytecode.OpTbc, 1, 0, 0, 0), // same slot again: violation
		bytecode.NewABC(bytecode.OpReturn0, 0, 1, 0, 0),
	)
	L := runtime.NewState()
	idx := pushClosureWith(t, L, proto, nil)
	var recovered any
	func() {
		defer func() { recovered = recover() }()
		ci, err := PrecallLua(L, idx, 0)
		if err != nil {
			t.Fatalf("PrecallLua: %v", err)
		}
		_ = Execute(L, ci)
	}()
	if recovered == nil {
		t.Fatal("want panic on duplicate registration, got none")
	}
}

func TestTbcExecReturnK1(t *testing.T) {
	// OP_RETURN k=1 (lvm.c:1724-1744): top lift to ci->top, then
	// luaF_close(base, CLOSEKTOP, 1) — the CLOSEKTOP placement pushes the
	// call area at the (lifted) top and forces errobj = nil (lfunc.c:147-
	// 150; probe t01: "err=nil" on the function-return close path).
	var log []tbcCall
	c := closableVM("x", &log, nil)
	proto := execProtoK(6, []value.Value{c},
		bytecode.NewABx(bytecode.OpLoadk, 1, 0), // R1 = closable
		bytecode.NewABC(bytecode.OpTbc, 1, 0, 0, 0),
		bytecode.NewABC(bytecode.OpReturn, 0, 1, 0, 1), // k=1, n=0
	)
	L := runtime.NewState()
	runExec(t, L, proto, nil, 0)
	if len(log) != 1 || log[0].tag != "x" {
		t.Fatalf("log = %+v, want one 'x' close", log)
	}
	if !log[0].err.IsNil() {
		t.Errorf("err = %v, want nil (CLOSEKTOP)", log[0].err)
	}
}

func TestTbcExecTailcallGuard(t *testing.T) {
	// OP_TAILCALL k=1 (lvm.c:1710-1715): luaF_closeupval(base) +
	// lua_assert(tbclist.p < base) — the compiler suppresses pending tbc
	// entries at tail-call points (retstat close handling, lparser.c:1826),
	// so a hand-built proto with a pending entry at/above base would have
	// its frame rewritten over a live tbc slot (release-build corruption).
	// golua54 reports the violation instead.
	var log []tbcCall
	c := closableVM("x", &log, nil)
	f := fnValue(func(L *runtime.State) (int, error) {
		t.Error("tailcalled function ran, want the guard to fire first")
		return 0, nil
	})
	proto := execProtoK(6, []value.Value{f, c},
		bytecode.NewABx(bytecode.OpLoadk, 0, 0), // R0 = callee
		bytecode.NewABx(bytecode.OpLoadk, 1, 1), // R1 = closable
		bytecode.NewABC(bytecode.OpTbc, 1, 0, 0, 0),
		bytecode.NewABC(bytecode.OpTailcall, 0, 1, 0, 1), // k=1, one value (func), pc=3
	)
	L := runtime.NewState()
	err := runExecErr(t, L, proto, nil, 0)
	wantIllegal(t, err, 3, "to-be-closed")
	if len(log) != 0 {
		t.Errorf("log = %+v, want no close (the guard fires before any close)", log)
	}
}

// --- compiled source: the full pipeline ------------------------------------------

func TestTbcCompiledBlockExit(t *testing.T) {
	// Probe t02 shape: a <close> local in a do-block closes at block exit
	// (leaveblock CLOSE, CMP-008 codegen) with errobj nil.
	var log []tbcCall
	err := runTbcProgram(t, &log, "do local u <close> = ca end\n")
	if err != nil {
		t.Fatalf("program: %v", err)
	}
	if len(log) != 1 || log[0].tag != "ca" {
		t.Fatalf("log = %+v, want one 'ca' close", log)
	}
	if !log[0].err.IsNil() {
		t.Errorf("err = %v, want nil", log[0].err)
	}
}

func TestTbcCompiledFunctionReturn(t *testing.T) {
	// Probe t01 shape: the close fires on the function's RETURN k=1
	// (luaK_finish promotes the chunk/function RETURNs when needclose,
	// lcode.c:1847-1885) — errobj nil (CLOSEKTOP).
	var log []tbcCall
	err := runTbcProgram(t, &log, "local function f() local u <close> = ca end\nf()\n")
	if err != nil {
		t.Fatalf("program: %v", err)
	}
	if len(log) != 1 || log[0].tag != "ca" {
		t.Fatalf("log = %+v, want one 'ca' close", log)
	}
}

func TestTbcCompiledTopLevelReturn(t *testing.T) {
	// Probe t13's shape (minus the removal): a top-level <close> local is
	// closed by the main chunk's promoted RETURN k=1 — no explicit do-block.
	var log []tbcCall
	err := runTbcProgram(t, &log, "local u <close> = ca\n")
	if err != nil {
		t.Fatalf("program: %v", err)
	}
	if len(log) != 1 || log[0].tag != "ca" {
		t.Fatalf("log = %+v, want one 'ca' close", log)
	}
}

func TestTbcCompiledErrorPath(t *testing.T) {
	// Probe t05 shape (caught at the boundary): a runtime error inside the
	// block hands the DECORATED error object to __close (the official
	// luaD_seterrorobj path, lfunc.c:151-156), and the boundary still
	// reports the ORIGINAL error (CloseProtected passthrough, ldo.c:963).
	var log []tbcCall
	err := runTbcProgram(t, &log, "do local u <close> = ca local t = nil local z = t + 1 end\n")
	if err == nil {
		t.Fatal("program: nil error, want the arithmetic failure")
	}
	if !strings.Contains(err.Error(), "attempt to perform arithmetic on a nil value") {
		t.Errorf("boundary error = %q, want the arithmetic failure", err)
	}
	if len(log) != 1 || log[0].tag != "ca" {
		t.Fatalf("log = %+v, want one 'ca' close", log)
	}
	if !log[0].err.IsString() || log[0].err.Str() != err.Error() {
		t.Errorf("__close err = %v, want the boundary error object %q", log[0].err, err.Error())
	}
}

func TestTbcCompiledCloseErrorReplaces(t *testing.T) {
	// Probe t06 shape: a failing __close REPLACES the error in flight at
	// the protection boundary (luaD_closeprotected, ldo.c:954-972).
	var log []tbcCall
	err := runTbcProgram(t, &log, "do local u <close> = cbad local t = nil local z = t + 1 end\n")
	if err == nil {
		t.Fatal("program: nil error, want the replacement")
	}
	if err.Error() != "close-fail" {
		t.Errorf("boundary error = %q, want 'close-fail' (replacement)", err)
	}
}

func TestTbcCompiledLifo(t *testing.T) {
	// Probe t03 shape: two closables in one block close in reverse order.
	var log []tbcCall
	err := runTbcProgram(t, &log, "do local a <close> = ca local b <close> = cb end\n")
	if err != nil {
		t.Fatalf("program: %v", err)
	}
	if len(log) != 2 || log[0].tag != "cb" || log[1].tag != "ca" {
		t.Errorf("log = %+v, want [cb ca] (LIFO)", log)
	}
}

func TestTbcCompiledGotoOut(t *testing.T) {
	// Probe u05 shape: goto OUT of a <close> block — movegotosout marks the
	// goto (lparser.c:625-640) and createlabel emits the CLOSE AT the label
	// pc (lparser.c:608-624), so the jump lands on the close: the entry is
	// still closed exactly once (disassembly golden: TBC / JMP / CLOSE /
	// label-CLOSE).
	var log []tbcCall
	err := runTbcProgram(t, &log, "do\n  local u <close> = ca\n  goto L\nend\n::L::\n")
	if err != nil {
		t.Fatalf("program: %v", err)
	}
	if len(log) != 1 || log[0].tag != "ca" {
		t.Errorf("log = %+v, want exactly one 'ca' close on the jump path", log)
	}
}

func TestTbcCompiledGotoOverDeclaration(t *testing.T) {
	// Probe t19 shape: goto jumping OVER the declaration skips OP_TBC
	// itself — the label CLOSE finds an empty list and nothing runs.
	var log []tbcCall
	err := runTbcProgram(t, &log, "do\n  goto L\n  local u <close> = ca\n  ::L::\nend\n")
	if err != nil {
		t.Fatalf("program: %v", err)
	}
	if len(log) != 0 {
		t.Errorf("log = %+v, want no close (TBC skipped by the jump)", log)
	}
}

func TestTbcCompiledBreakInLoop(t *testing.T) {
	// Probe u09 shape: per-iteration registration + block-exit close, and
	// the break path closes too (break label CLOSE, CMP-007/008). The loop
	// variable reaches __close through a CLOSED upvalue (closeupval runs
	// first, lfunc.c:228) — the fixture only checks the close count/order.
	var log []tbcCall
	err := runTbcProgram(t, &log, "for i = 1, 3 do\n  local u <close> = ca\n  if i == 2 then break end\nend\n")
	if err != nil {
		t.Fatalf("program: %v", err)
	}
	if len(log) != 2 {
		t.Fatalf("log = %+v, want 2 closes (i=1 block exit, i=2 break)", log)
	}
	for i, c := range log {
		if c.tag != "ca" || !c.err.IsNil() {
			t.Errorf("close %d = %+v, want ca/nil", i, c)
		}
	}
}

func TestTbcCompiledForFourthClosable(t *testing.T) {
	// Probe r04/t09 shape: the generic-for fourth value registers at
	// TFORPREP (lvm.c:1818-1826 — the fourth result is already in R[A+3]
	// from the iterator-expression call, r04 disassembly: CALL 4-out then
	// TFORPREP) and closes once at loop exit (leaveblock CLOSE).
	var log []tbcCall
	err := runTbcProgram(t, &log, "for k in it4() do end\n")
	if err != nil {
		t.Fatalf("program: %v", err)
	}
	if len(log) != 1 || log[0].tag != "c4" {
		t.Fatalf("log = %+v, want one 'c4' close", log)
	}
	if !log[0].err.IsNil() {
		t.Errorf("err = %v, want nil", log[0].err)
	}
}

func TestTbcCompiledForFourthNonClosable(t *testing.T) {
	// Probe r05 golden, byte-exact: the fourth hidden variable is named
	// "(for state)" (lparser.c:1601-1604 — four new_localvarliteral calls;
	// the fourth is the tbc slot), so the non-closable error at TFORPREP
	// carries that name, decorated with the for statement's line.
	var log []tbcCall
	err := runTbcProgram(t, &log, "for k in it4bad() do end\n")
	if err == nil {
		t.Fatal("program: nil error, want the non-closable failure")
	}
	want := "tbc.lua:1: variable '(for state)' got a non-closable value"
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err, want)
	}
}
