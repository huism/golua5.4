package runtime

// VM-008 unit tests: the to-be-closed mechanism (official lfunc.c:95-240 +
// ldo.c:932-995). Goldens are derived from the official 5.4.9 source and
// cross-checked against the probe series /tmp/vm008 (t01-t20, u01-u13);
// each test cites the official lines it mirrors.
//
// Structure notes (design record):
//   - golua54 keeps the tbc list as an explicit []int of ascending stack
//     indices (head = last element). The official delta chain
//     (StackValue.tbclist overlaying the TValue storage, lobject.h:151-157)
//     with MAXDELTA dummy nodes exists only to fit the list into the stack
//     itself — a C-implementation artifact; an index list is relocation-safe
//     by construction and observationally identical (probes t03/u12 pin the
//     LIFO order, t05/u12 the error-object flow).
//   - The ordering invariant level > head (official lua_assert, lfunc.c:170)
//     is a caller contract the compiler guarantees (movegotosout/createlabel
//     emit the CLOSEs that keep the list drained on every jump path — probes
//     u05/u07/u08); a hand-built proto that violates it panics
//     (ADR-0008 case (a): internal-invariant violations never fake success).

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// --- fixtures ----------------------------------------------------------------

// closeCall records one __close invocation: the tag of the closable, the
// self and error arguments it received, and the open-upvalue count at call
// time (pins the luaF_close ordering: closeupval FIRST, lfunc.c:228).
type closeCall struct {
	tag     string
	self    value.Value
	err     value.Value
	openUps int
}

// closableFixture builds a table carrying __close that records (self, err)
// into log. The official <close> object is any value with a callable
// __close; a table + metamethod is the corpus shape (probe t01-t20).
func closableFixture(tag string, log *[]closeCall) value.Value {
	return closableFixtureErr(tag, log, nil)
}

// closableFixtureErr is closableFixture with a __close that fails: the
// native returns failErr instead of recording-and-returning-0 (probe t06/
// u12: a failing __close replaces the error in flight).
func closableFixtureErr(tag string, log *[]closeCall, failErr error) value.Value {
	tbl := table.New()
	mt := table.New()
	fn := WrapFunction(&Function{Native: func(L *State) (int, error) {
		funcIdx := L.Ci().Func
		*log = append(*log, closeCall{
			tag:     tag,
			self:    L.Get(funcIdx + 1),
			err:     L.Get(funcIdx + 2),
			openUps: L.OpenUpvalues(),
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

// pushVal pushes v and returns its stack index.
func pushVal(t *testing.T, L *State, v value.Value) int {
	t.Helper()
	if err := L.Push(v); err != nil {
		t.Fatalf("push: %v", err)
	}
	return L.Top() - 1
}

// setTbcNamer installs a tbcVarNamer stub for the test and restores the
// previous one afterwards (write-once seam, same pattern as call_test.go's
// hook stubs).
func setTbcNamer(t *testing.T, fn func(L *State, ci *CallInfo, idx int) string) {
	t.Helper()
	prev := tbcVarNamer
	t.Cleanup(func() { tbcVarNamer = prev })
	SetTbcVarNamer(fn)
}

// --- luaF_newtbcupval (lfunc.c:169-179) ----------------------------------------

func TestTbcNewTbcUpvalueSkipsFalsey(t *testing.T) {
	// lfunc.c:171-173: l_isfalse(slot) -> return (nil AND false need no
	// close; probe t12: a false/nil fourth value runs silently).
	L := NewState()
	iNil := pushVal(t, L, value.Nil())
	iFalse := pushVal(t, L, value.Bool(false))
	if err := L.NewTbcUpvalue(iNil); err != nil {
		t.Fatalf("nil slot: %v", err)
	}
	if err := L.NewTbcUpvalue(iFalse); err != nil {
		t.Fatalf("false slot: %v", err)
	}
	if _, ok := L.TbcHead(); ok {
		t.Error("tbc list non-empty after falsey registrations, want empty")
	}
}

func TestTbcNewTbcUpvalueRegisters(t *testing.T) {
	L := NewState()
	var log []closeCall
	a := closableFixture("a", &log)
	b := closableFixture("b", &log)
	ia := pushVal(t, L, a)
	ib := pushVal(t, L, b)
	if err := L.NewTbcUpvalue(ia); err != nil {
		t.Fatalf("register a: %v", err)
	}
	if err := L.NewTbcUpvalue(ib); err != nil {
		t.Fatalf("register b: %v", err)
	}
	head, ok := L.TbcHead()
	if !ok || head != ib {
		t.Errorf("TbcHead = (%d, %v), want (%d, true)", head, ok, ib)
	}
	// The registered value survives (the slot is NOT moved — the tbc entry
	// is an index into the live stack, unlike an open upvalue).
	if !value.Equal(L.Get(ib), b) {
		t.Error("slot value changed after registration")
	}
}

func TestTbcNewTbcUpvalueNonClosable(t *testing.T) {
	// lfunc.c:124-133 checkclosemth: ttisnil(gettmbyobj(obj, TM_CLOSE)) ->
	// "variable '%s' got a non-closable value" with the luaG_findlocal name
	// (NULL -> "?"). Probe t08 pins the message shape at the chunk level.
	tests := []struct {
		name  string
		v     value.Value
		metam func(tbl *table.Table) // metatable shaping, if any
	}{
		{"number", value.Int(42), nil},
		{"string", value.Str("s"), nil},
		{"true", value.Bool(true), nil},
		{"table without metatable", table.New().Wrap(), nil},
		{"metatable without __close", table.New().Wrap(), func(tbl *table.Table) {
			mt := table.New()
			if err := mt.Set(value.Str("__index"), value.Int(1)); err != nil {
				panic(err)
			}
			tbl.SetMetatable(mt)
		}},
		{"__close nil", table.New().Wrap(), func(tbl *table.Table) {
			mt := table.New()
			if err := mt.Set(value.Str("__close"), value.Nil()); err != nil {
				panic(err)
			}
			tbl.SetMetatable(mt)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// The namer names every case; the geometry fallback gets its
			// own test below (TestTbcNonClosableNameGeometry).
			setTbcNamer(t, func(L *State, ci *CallInfo, idx int) string { return "x" })
			if tt.metam != nil {
				tt.metam(asTable(t, tt.v))
			}
			L := NewState()
			i := pushVal(t, L, tt.v)
			err := L.NewTbcUpvalue(i)
			if err == nil {
				t.Fatal("NewTbcUpvalue: nil error, want non-closable failure")
			}
			if want := "variable 'x' got a non-closable value"; err.Error() != want {
				t.Errorf("error = %q, want %q", err, want)
			}
			if _, ok := L.TbcHead(); ok {
				t.Error("failed registration left a list entry")
			}
		})
	}
}

func TestTbcNonClosableNameGeometry(t *testing.T) {
	// luaG_findlocal's fallback layer (ldebug.c): when the prototype names
	// nothing, a valid slot inside the frame window is "(temporary)" (Lua
	// frame) / "(C temporary)" (C frame); n <= 0 or a slot outside the
	// window is NULL -> checkclosemth's "?". Compiled code always carries
	// the local names (CMP-008), so these shapes are hand-built only.
	setTbcNamer(t, func(L *State, ci *CallInfo, idx int) string { return "" })
	tests := []struct {
		name string
		run  func(t *testing.T) string // returns the raised message
		want string
	}{
		{
			name: "lua frame, slot in window",
			run: func(t *testing.T) string {
				L := NewState()
				fnIdx := pushVal(t, L, WrapFunction(&Function{
					Native: func(L *State) (int, error) { return 0, nil },
				}))
				L.PushFrame(&CallInfo{Func: fnIdx}) // Status 0 = Lua
				i := pushVal(t, L, value.Int(1))    // first local, top above it
				err := L.NewTbcUpvalue(i)
				return errMsg(t, err)
			},
			want: "variable '(temporary)' got a non-closable value",
		},
		{
			name: "c frame (base sentinel)",
			run: func(t *testing.T) string {
				L := NewState() // sentinel frame: Status CistC
				i := pushVal(t, L, value.Int(1))
				err := L.NewTbcUpvalue(i)
				return errMsg(t, err)
			},
			want: "variable '(C temporary)' got a non-closable value",
		},
		{
			name: "slot outside window",
			run: func(t *testing.T) string {
				L := NewState()
				fnIdx := pushVal(t, L, WrapFunction(&Function{
					Native: func(L *State) (int, error) { return 0, nil },
				}))
				L.PushFrame(&CallInfo{Func: fnIdx})
				L.Set(fnIdx+2, value.Int(1)) // R1 slot WITHOUT raising top
				err := L.NewTbcUpvalue(fnIdx + 2)
				return errMsg(t, err)
			},
			want: "variable '?' got a non-closable value",
		},
		{
			name: "n <= 0 (the func slot itself)",
			run: func(t *testing.T) string {
				L := NewState()
				fnIdx := pushVal(t, L, WrapFunction(&Function{
					Native: func(L *State) (int, error) { return 0, nil },
				}))
				L.PushFrame(&CallInfo{Func: fnIdx})
				err := L.NewTbcUpvalue(fnIdx) // n = 0
				return errMsg(t, err)
			},
			want: "variable '?' got a non-closable value",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.run(t); got != tt.want {
				t.Errorf("message = %q, want %q", got, tt.want)
			}
		})
	}
}

// errMsg extracts the message string, failing the test on a nil error.
func errMsg(t *testing.T, err error) string {
	t.Helper()
	if err == nil {
		t.Fatal("want non-closable error, got nil")
	}
	return err.Error()
}

// asTable unwraps a table value for fixture shaping (test-only).
func asTable(t *testing.T, v value.Value) *table.Table {
	t.Helper()
	tbl, ok := table.AsTable(v)
	if !ok {
		t.Fatalf("value %v is not a table", v)
	}
	return tbl
}

func TestTbcNewTbcUpvalueNamerIndex(t *testing.T) {
	// lfunc.c:127: idx = level - ci->func (1-based local index); the namer
	// seam receives the 0-based register (level - ci.Func - 1) so the VM can
	// feed luaF_getlocalname directly (lfunc.c:283-292).
	var gotIdx = -999
	setTbcNamer(t, func(L *State, ci *CallInfo, idx int) string {
		gotIdx = idx
		return "shadow"
	})
	L := NewState()
	// A real Lua-shaped frame: Func points at the function slot.
	fnIdx := pushVal(t, L, WrapFunction(&Function{Native: func(L *State) (int, error) { return 0, nil }}))
	L.PushFrame(&CallInfo{Func: fnIdx}) // Status 0 = Lua frame
	i := pushVal(t, L, value.Int(7))    // register 1 (first local above func)
	err := L.NewTbcUpvalue(i)
	if err == nil {
		t.Fatal("want non-closable error")
	}
	if !strings.Contains(err.Error(), "variable 'shadow'") {
		t.Errorf("error = %q, want the namer's name", err)
	}
	if want := i - fnIdx - 1; gotIdx != want {
		t.Errorf("namer idx = %d, want %d", gotIdx, want)
	}
}

func TestTbcNewTbcUpvalueOrderingPanic(t *testing.T) {
	// lfunc.c:170 lua_assert(level > L->tbclist.p): registering at or below
	// the head is a caller-contract violation (the compiler's CLOSE emission
	// keeps the list drained on every path — movegotosout lparser.c:625-640,
	// createlabel lparser.c:608-624). ADR-0008 case (a): panic, never fake.
	L := NewState()
	var log []closeCall
	L.Push(closableFixture("a", &log))
	L.Push(closableFixture("b", &log))
	if err := L.NewTbcUpvalue(1); err != nil {
		t.Fatalf("register 1: %v", err)
	}
	if err := L.NewTbcUpvalue(2); err != nil {
		t.Fatalf("register 2: %v", err)
	}
	var recovered any
	func() {
		defer func() { recovered = recover() }()
		_ = L.NewTbcUpvalue(2) // == head: violation
	}()
	if recovered == nil {
		t.Fatal("want panic on out-of-order registration, got none")
	}
	if s := fmt.Sprint(recovered); !strings.Contains(s, "to-be-closed") {
		t.Errorf("panic = %q, want it to mention the to-be-closed list", s)
	}
}

// --- luaF_close (lfunc.c:226-237) + prepcallclosemth/callclosemethod ---------

func TestTbcCloseLifo(t *testing.T) {
	// lfunc.c:229-236: traverse DOWN the list (head = highest level = most
	// recent registration first). Probe t03: "b / a" (LIFO).
	L := NewState()
	var log []closeCall
	a := closableFixture("a", &log)
	b := closableFixture("b", &log)
	ia := pushVal(t, L, a)
	ib := pushVal(t, L, b)
	if err := L.NewTbcUpvalue(ia); err != nil {
		t.Fatalf("register a: %v", err)
	}
	if err := L.NewTbcUpvalue(ib); err != nil {
		t.Fatalf("register b: %v", err)
	}
	if err := L.Close(ia, CloseOK, nil, true); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if len(log) != 2 {
		t.Fatalf("log = %d calls, want 2", len(log))
	}
	if log[0].tag != "b" || log[1].tag != "a" {
		t.Errorf("close order = [%s %s], want [b a] (LIFO)", log[0].tag, log[1].tag)
	}
	if !value.Equal(log[0].self, b) || !value.Equal(log[1].self, a) {
		t.Error("__close self argument is not the closing slot's value")
	}
	for _, c := range log {
		if !c.err.IsNil() {
			t.Errorf("close %s: err = %v, want nil (normal close)", c.tag, c.err)
		}
	}
	if _, ok := L.TbcHead(); ok {
		t.Error("list not drained after Close")
	}
}

func TestTbcCloseErrorObjectPlacement(t *testing.T) {
	// lfunc.c:145-158 prepcallclosemth, non-CLOSEKTOP branch: the error
	// object is written AT level+1 (luaD_seterrorobj) and the call area sits
	// RIGHT ABOVE it (level+2) — "everything after that won't be used
	// again" (lfunc.c:141-144). Probe t05: __close receives the decorated
	// error object.
	L := NewState()
	var log []closeCall
	i := pushVal(t, L, closableFixture("x", &log))
	pushVal(t, L, value.Str("sentinel")) // level+1: receives the error object
	if err := L.NewTbcUpvalue(i); err != nil {
		t.Fatalf("register: %v", err)
	}
	boom := &Error{Value: value.Str("boom")}
	if err := L.Close(i, CloseOK, boom, true); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if len(log) != 1 {
		t.Fatalf("log = %d calls, want 1", len(log))
	}
	if !log[0].err.IsString() || log[0].err.Str() != "boom" {
		t.Errorf("__close err = %v, want the error object 'boom'", log[0].err)
	}
	// level+1 keeps the written error object (the call area overwrote
	// level+2..4, never level+1).
	if got := L.Get(i + 1); !got.IsString() || got.Str() != "boom" {
		t.Errorf("slot level+1 = %v, want the error object placed by seterrorobj", got)
	}
}

func TestTbcCloseTopPlacement(t *testing.T) {
	// lfunc.c:147-150: status CLOSEKTOP -> errobj = nil REGARDLESS of any
	// error in flight, and the call area is pushed at L->top ("the top of
	// the stack"), leaving every slot below untouched. Probe t01: a normal
	// function-return close passes err=nil.
	L := NewState()
	var log []closeCall
	i := pushVal(t, L, closableFixture("x", &log))
	pushVal(t, L, value.Str("sentinel")) // level+1: must survive
	pushVal(t, L, value.Str("padding"))  // headroom for the call area at top
	if err := L.NewTbcUpvalue(i); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := L.Close(i, CloseTop, &Error{Value: value.Str("ignored")}, true); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if len(log) != 1 {
		t.Fatalf("log = %d calls, want 1", len(log))
	}
	if !log[0].err.IsNil() {
		t.Errorf("__close err = %v, want nil (CLOSEKTOP forces nil errobj)", log[0].err)
	}
	if got := L.Get(i + 1); !got.IsString() || got.Str() != "sentinel" {
		t.Errorf("slot level+1 = %v, want the untouched sentinel", got)
	}
}

func TestTbcCloseUpvaluesFirst(t *testing.T) {
	// lfunc.c:228: luaF_closeupval runs BEFORE the tbc chain — closures
	// captured by a __close method observe moved-out values, and the open
	// list is already drained when __close runs. Probe u09: __close prints
	// the loop variable through a captured (closed) upvalue.
	L := NewState()
	var log []closeCall
	i := pushVal(t, L, closableFixture("x", &log))
	pushVal(t, L, value.Int(7)) // target of an open upvalue above level
	uv := L.FindUpvalue(i + 1)
	if uv == nil {
		t.Fatal("FindUpvalue: nil upvalue")
	}
	if L.OpenUpvalues() != 1 {
		t.Fatalf("open upvalues = %d, want 1", L.OpenUpvalues())
	}
	if err := L.NewTbcUpvalue(i); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := L.Close(i, CloseOK, nil, true); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if len(log) != 1 {
		t.Fatalf("log = %d calls, want 1", len(log))
	}
	if log[0].openUps != 0 {
		t.Errorf("open upvalues at __close time = %d, want 0 (closeupval runs first)", log[0].openUps)
	}
}

func TestTbcCloseErrorPropagation(t *testing.T) {
	// lfunc.c:231-234: poptbclist runs BEFORE prepcallclosemth — a failing
	// __close is popped and NEVER retried; the entries below it stay in the
	// list for the boundary (luaD_closeprotected ldo.c:954-972) to retry
	// with the new error. Probe u12: b fails, a still closes (with the
	// replacement error).
	L := NewState()
	var log []closeCall
	a := closableFixture("a", &log)
	bFail := closableFixtureErr("b", &log, &Error{Value: value.Str("b-fail")})
	ia := pushVal(t, L, a)
	ib := pushVal(t, L, bFail)
	if err := L.NewTbcUpvalue(ia); err != nil {
		t.Fatalf("register a: %v", err)
	}
	if err := L.NewTbcUpvalue(ib); err != nil {
		t.Fatalf("register b: %v", err)
	}
	err := L.Close(ia, CloseOK, &Error{Value: value.Str("orig")}, true)
	if err == nil {
		t.Fatal("Close: nil error, want the __close failure")
	}
	var luaErr *Error
	if !errors.As(err, &luaErr) || luaErr.Value.Str() != "b-fail" {
		t.Fatalf("Close error = %v (%T), want *Error 'b-fail'", err, err)
	}
	// b (the head) was popped even though it failed; a remains.
	head, ok := L.TbcHead()
	if !ok || head != ia {
		t.Errorf("TbcHead = (%d, %v), want (%d, true) — a must remain", head, ok, ia)
	}
	// The boundary retry closes a — now with the replacement error object.
	if err := L.Close(ia, CloseOK, luaErr, true); err != nil {
		t.Fatalf("retry Close: %v", err)
	}
	if len(log) != 2 {
		t.Fatalf("log = %d calls, want 2", len(log))
	}
	if log[1].tag != "a" {
		t.Errorf("second close = %s, want a", log[1].tag)
	}
	if !log[1].err.IsString() || log[1].err.Str() != "b-fail" {
		t.Errorf("a's err = %v, want the replacement 'b-fail'", log[1].err)
	}
}

func TestTbcCloseMetamethodRemoved(t *testing.T) {
	// callclosemethod (lfunc.c:110) re-fetches __close AT CLOSE TIME: a
	// metamethod removed after registration pushes nil, and the call itself
	// fails. Probe t13: "attempt to call a nil value (metamethod 'close')"
	// — the suffix comes from the VM's namer (funcnamefromcode OP_CLOSE/
	// OP_RETURN arm, ldebug.c:652); at this layer the namer is unwired, so
	// the bare call-error message is the golden.
	L := NewState()
	tbl := table.New()
	mt := table.New()
	if err := mt.Set(value.Str("__close"), WrapFunction(&Function{
		Native: func(L *State) (int, error) {
			t.Error("__close ran after removal, want the nil-call error")
			return 0, nil
		},
	})); err != nil {
		t.Fatal(err)
	}
	tbl.SetMetatable(mt)
	v := tbl.Wrap()
	i := pushVal(t, L, v)
	if err := L.NewTbcUpvalue(i); err != nil {
		t.Fatalf("register: %v", err)
	}
	tbl.SetMetatable(nil)
	err := L.Close(i, CloseOK, nil, true)
	if err == nil {
		t.Fatal("Close: nil error, want the nil-metamethod call failure")
	}
	if !strings.Contains(err.Error(), "attempt to call a nil value") {
		t.Errorf("error = %q, want the nil call error", err)
	}
}

// --- luaD_closeprotected (ldo.c:954-972) ---------------------------------------

func TestTbcCloseProtectedReplacement(t *testing.T) {
	// The u12 golden at unit level: LIFO close with the ORIGINAL error, a
	// failing __close REPLACES it, and the retry closes the remaining
	// entries with the NEW error object; the boundary returns the LAST
	// status (ldo.c:963: "return pcl.status" — the status passed into the
	// successful iteration).
	L := NewState()
	var log []closeCall
	a := closableFixture("a", &log)
	bFail := closableFixtureErr("b", &log, &Error{Value: value.Str("b-fail")})
	ia := pushVal(t, L, a)
	ib := pushVal(t, L, bFail)
	if err := L.NewTbcUpvalue(ia); err != nil {
		t.Fatalf("register a: %v", err)
	}
	if err := L.NewTbcUpvalue(ib); err != nil {
		t.Fatalf("register b: %v", err)
	}
	orig := &Error{Value: value.Str("orig")}
	final := L.CloseProtected(ia, orig)
	if final == nil || final.Error() != "b-fail" {
		t.Fatalf("CloseProtected = %v, want 'b-fail' (replacement)", final)
	}
	if len(log) != 2 || log[0].tag != "b" || log[1].tag != "a" {
		t.Fatalf("log = %+v, want [b a] (LIFO)", log)
	}
	if !log[0].err.IsString() || log[0].err.Str() != "orig" {
		t.Errorf("b's err = %v, want the original error", log[0].err)
	}
	if !log[1].err.IsString() || log[1].err.Str() != "b-fail" {
		t.Errorf("a's err = %v, want the replacement error", log[1].err)
	}
	if _, ok := L.TbcHead(); ok {
		t.Error("list not drained")
	}
}

func TestTbcCloseProtectedPassthrough(t *testing.T) {
	// ldo.c:962-963: no error during close -> the ORIGINAL status is
	// returned untouched (probe t05: pcall still reports the original).
	L := NewState()
	var log []closeCall
	i := pushVal(t, L, closableFixture("x", &log))
	if err := L.NewTbcUpvalue(i); err != nil {
		t.Fatalf("register: %v", err)
	}
	orig := &Error{Value: value.Str("orig")}
	final := L.CloseProtected(i, orig)
	if final != orig {
		t.Errorf("CloseProtected = %v, want the original error unchanged", final)
	}
	if len(log) != 1 || log[0].err.Str() != "orig" {
		t.Errorf("log = %+v, want one call with the original error object", log)
	}
	// nil err: nothing in flight — Close still runs, boundary returns nil.
	j := pushVal(t, L, closableFixture("y", &log))
	if err := L.NewTbcUpvalue(j); err != nil {
		t.Fatalf("register: %v", err)
	}
	if final := L.CloseProtected(j, nil); final != nil {
		t.Errorf("CloseProtected(nil) = %v, want nil", final)
	}
}

func TestTbcCloseProtectedGoError(t *testing.T) {
	// A Go-level failure inside __close is NOT a Lua error (pcall.go
	// taxonomy): CloseProtected returns it immediately — no replacement, no
	// retry — after restoring the frame state the failed call leaked
	// (precallC leaks its frame on error; the official rawrunprotected
	// restores L->ci, ldo.c:967).
	L := NewState()
	goFail := errors.New("go-level failure")
	i := pushVal(t, L, closableFixtureErr("x", &[]closeCall{}, goFail))
	if err := L.NewTbcUpvalue(i); err != nil {
		t.Fatalf("register: %v", err)
	}
	before := L.FrameCount()
	err := L.CloseProtected(i, &Error{Value: value.Str("orig")})
	if !errors.Is(err, goFail) {
		t.Fatalf("CloseProtected = %v, want the Go-level error", err)
	}
	if after := L.FrameCount(); after != before {
		t.Errorf("FrameCount = %d, want %d (frame state restored)", after, before)
	}
	if _, ok := L.TbcHead(); ok {
		t.Error("list not drained (the failed entry is popped, never retried)")
	}
}
