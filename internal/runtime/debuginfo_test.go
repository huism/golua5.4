package runtime

// STD-009 commit A2: unit tests for the debug introspection primitives
// (debuginfo.go) and the C-API stack rotation helpers (state.go). These pin
// the runtime-layer behavior against the official ldebug.c / lapi.c sources;
// the full debug library (internal/stdlib/debug) and its golden battery
// verify the integrated path against compiled code.

import (
	"testing"

	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// dbgProto is a configurable ProtoInfo for the debug-introspection tests: the
// runtime cannot import bytecode, so these tests stand in a prototype with
// the fields the query layer reads (source, lines, locvars, upvalue names).
type dbgProto struct {
	src         string
	srcNil      bool  // SourceNil() arm — the official p->source == NULL
	lines       []int // LineAt(pc); -1 when out of range
	size        int   // SizeCode
	params      int
	vararg      bool
	upnames     []string // UpvalueName(n) = upnames[n-1]
	lineDef     int
	lastLineDef int
	locals      []LocVarInfo
}

func (p *dbgProto) Source() string { return p.src }

func (p *dbgProto) SourceNil() bool { return p.srcNil }
func (p *dbgProto) LineAt(pc int) int {
	if pc < 0 || pc >= len(p.lines) {
		return -1
	}
	return p.lines[pc]
}
func (p *dbgProto) SizeCode() int    { return p.size }
func (p *dbgProto) ParamCount() int  { return p.params }
func (p *dbgProto) HasVararg() bool  { return p.vararg }
func (p *dbgProto) NumUpvalues() int { return len(p.upnames) }
func (p *dbgProto) UpvalueName(n int) string {
	if n < 1 || n > len(p.upnames) {
		return ""
	}
	return p.upnames[n-1]
}
func (p *dbgProto) FirstLineDefined() int   { return p.lineDef }
func (p *dbgProto) LastLineDefined() int    { return p.lastLineDef }
func (p *dbgProto) LocalVars() []LocVarInfo { return p.locals }

func dbgFunc(p ProtoInfo, ups ...*Upvalue) *Function {
	return &Function{Closure: &Closure{Proto: p, Upvalues: ups}}
}

func dbgClosure(p ProtoInfo, ups ...*Upvalue) value.Value {
	return WrapFunction(dbgFunc(p, ups...))
}

func nativeFn() *Function {
	return &Function{Native: func(L *State) (int, error) { return 0, nil }}
}

// --- C-API stack rotation (state.go, lapi.c:241-252 / lua.h:401-403) -------

func TestStackRotateInsertRemovePop(t *testing.T) {
	L := NewState()
	for _, x := range []int64{1, 2, 3} {
		if err := L.Push(value.Int(x)); err != nil {
			t.Fatal(err)
		}
	}
	base := L.Top() // slots base-3=1, base-2=2, base-1=3

	// Insert(-3) = Rotate(-3, 1): move the top (3) to the front -> [3,1,2].
	L.Insert(-3)
	if !value.Equal(L.Get(base-3), value.Int(3)) ||
		!value.Equal(L.Get(base-2), value.Int(1)) ||
		!value.Equal(L.Get(base-1), value.Int(2)) {
		t.Errorf("Insert(-3): stack = [%v %v %v], want [3 1 2]",
			L.Get(base-3), L.Get(base-2), L.Get(base-1))
	}

	// Remove(-3) = Rotate(-3, -1) + Pop(1): drop the slot at -3 (the 3).
	L.Remove(-3)
	if L.Top() != base-1 {
		t.Errorf("after Remove top = %d, want %d", L.Top(), base-1)
	}
	if !value.Equal(L.Get(base-3), value.Int(1)) || !value.Equal(L.Get(base-2), value.Int(2)) {
		t.Errorf("Remove(-3): stack = [%v %v], want [1 2]", L.Get(base-3), L.Get(base-2))
	}

	// Pop(1) discards the top without reordering.
	topBefore := L.Top()
	if err := L.Push(value.Int(9)); err != nil {
		t.Fatal(err)
	}
	L.Pop(1)
	if L.Top() != topBefore {
		t.Errorf("Pop: top = %d, want %d", L.Top(), topBefore)
	}
}

func TestStackRotateGeneral(t *testing.T) {
	L := NewState()
	for _, x := range []int64{1, 2, 3, 4} {
		if err := L.Push(value.Int(x)); err != nil {
			t.Fatal(err)
		}
	}
	base := L.Top() // base-4=1, base-3=2, base-2=3, base-1=4

	// Rotate(-2, 1): the segment [3,4] rotated by 1 -> [4,3]; the prefix stays.
	L.Rotate(-2, 1)
	if !value.Equal(L.Get(base-4), value.Int(1)) || !value.Equal(L.Get(base-3), value.Int(2)) {
		t.Errorf("Rotate(-2,1): head = [%v %v], want [1 2]", L.Get(base-4), L.Get(base-3))
	}
	if !value.Equal(L.Get(base-2), value.Int(4)) || !value.Equal(L.Get(base-1), value.Int(3)) {
		t.Errorf("Rotate(-2,1): tail = [%v %v], want [4 3]", L.Get(base-2), L.Get(base-1))
	}
}

// --- frame walk (lua_getstack, ldebug.c:163-177) ----------------------------

func TestGetStack(t *testing.T) {
	L := NewState()
	if _, ok := L.GetStack(0); ok {
		t.Error("level 0 with no frames must fail")
	}
	if _, ok := L.GetStack(-1); ok {
		t.Error("negative level must fail")
	}

	f := dbgClosure(&dbgProto{src: "=t", size: 1})
	if err := L.Push(f); err != nil {
		t.Fatal(err)
	}
	funcIdx := L.Top() - 1
	ciA := &CallInfo{Func: funcIdx, Top: L.Top() + MinStack}
	L.PushFrame(ciA)
	ciB := &CallInfo{Func: funcIdx, Top: L.Top() + MinStack}
	L.PushFrame(ciB)

	if ci, ok := L.GetStack(0); !ok || ci != ciB {
		t.Error("level 0 should resolve to the current frame")
	}
	if ci, ok := L.GetStack(1); !ok || ci != ciA {
		t.Error("level 1 should resolve to the caller")
	}
	if _, ok := L.GetStack(2); ok {
		t.Error("level 2 (past the sentinel) must fail")
	}
}

// --- upvalue identity / join (lapi.c:1432-1462) -----------------------------

func TestUpvalueIDIdentity(t *testing.T) {
	L := NewState()
	p := &dbgProto{src: "=t", upnames: []string{"x"}}
	shared := NewClosedUpvalue(value.Int(1))
	distinct := NewClosedUpvalue(value.Int(2))
	for _, f := range []value.Value{
		dbgClosure(p, shared),
		dbgClosure(p, shared), // shares 'shared' with the first
		dbgClosure(p, distinct),
	} {
		if err := L.Push(f); err != nil {
			t.Fatal(err)
		}
	}
	i1, ok1 := L.UpvalueID(L.Top()-3, 1)
	i2, ok2 := L.UpvalueID(L.Top()-2, 1)
	i3, ok3 := L.UpvalueID(L.Top()-1, 1)
	if !ok1 || !ok2 || !ok3 {
		t.Fatal("expected every Lua-closure upvalue id to resolve")
	}
	if i1.Kind() != value.KindLightUserdata {
		t.Errorf("id kind = %v, want lightuserdata", i1.Kind())
	}
	if i1.Object() != i2.Object() {
		t.Error("two closures sharing an upvalue must yield equal ids")
	}
	if i1.Object() == i3.Object() {
		t.Error("distinct upvalues must yield distinct ids")
	}
	if again, _ := L.UpvalueID(L.Top()-3, 1); again.Object() != i1.Object() {
		t.Error("upvalue id token is not stable across queries")
	}
	if _, ok := L.UpvalueID(L.Top()-3, 2); ok {
		t.Error("upvalue id beyond the closure's upvalues must be NULL")
	}
}

func TestUpvalueJoin(t *testing.T) {
	L := NewState()
	p := &dbgProto{src: "=t", upnames: []string{"x"}}
	uvA := NewClosedUpvalue(value.Int(1))
	uvB := NewClosedUpvalue(value.Int(2))
	fn1, fn2 := dbgFunc(p, uvA), dbgFunc(p, uvB)
	if err := L.Push(WrapFunction(fn1)); err != nil {
		t.Fatal(err)
	}
	if err := L.Push(WrapFunction(fn2)); err != nil {
		t.Fatal(err)
	}
	i1, i2 := L.Top()-2, L.Top()-1

	if err := L.UpvalueJoin(i1, 1, i2, 1); err != nil {
		t.Fatal(err)
	}
	if fn1.Closure.Upvalues[0] != uvB {
		t.Error("join did not retarget f1's upvalue to uvB")
	}
	// Writing through f1's upvalue now lands in the joined target uvB.
	if err := L.Push(value.Int(42)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := L.SetUpvalue(i1, 1); err != nil {
		t.Fatal(err)
	}
	if !value.Equal(uvB.Value, value.Int(42)) {
		t.Errorf("uvB = %v, want 42 (joined target)", uvB.Value)
	}

	// A C function (no Lua closure) is rejected: "Lua function expected".
	if err := L.Push(WrapFunction(nativeFn())); err != nil {
		t.Fatal(err)
	}
	nativeIdx := L.Top() - 1
	if err := L.UpvalueJoin(nativeIdx, 1, i2, 1); err == nil {
		t.Error("joining a C function must report an error")
	}
	if err := L.UpvalueJoin(i1, 1, nativeIdx, 1); err == nil {
		t.Error("joining from a C function must report an error")
	}
	// An out-of-range upvalue index is rejected.
	if err := L.UpvalueJoin(i1, 9, i2, 1); err == nil {
		t.Error("an out-of-range upvalue index must report an error")
	}
}

// --- upvalue get/set (lapi.c:1383-1408) -------------------------------------

func TestGetSetUpvalue(t *testing.T) {
	L := NewState()
	p := &dbgProto{src: "=t", upnames: []string{"x", "y"}}
	uv0 := NewClosedUpvalue(value.Int(10))
	uv1 := NewClosedUpvalue(value.Int(20))
	fn := dbgClosure(p, uv0, uv1)
	if err := L.Push(fn); err != nil {
		t.Fatal(err)
	}
	funcIdx := L.Top() - 1

	name, found, err := L.GetUpvalue(funcIdx, 1)
	if err != nil || !found || name != "x" {
		t.Fatalf("GetUpvalue(1) = (%q, %v, %v), want (\"x\", true, nil)", name, found, err)
	}
	if got := L.Get(L.Top() - 1); !value.Equal(got, value.Int(10)) {
		t.Errorf("upvalue 1 value = %v, want 10", got)
	}
	L.Pop(1)

	// A NULL proto name renders "(no name)".
	pNoName := &dbgProto{src: "=t", upnames: []string{""}}
	if err := L.Push(dbgClosure(pNoName, NewClosedUpvalue(value.Int(5)))); err != nil {
		t.Fatal(err)
	}
	name, _, err = L.GetUpvalue(L.Top()-1, 1)
	if err != nil || name != "(no name)" {
		t.Errorf("GetUpvalue unnamed = (%q, %v), want (\"(no name)\", nil)", name, err)
	}
	L.Pop(2) // value + function

	// setupvalue pops the pushed value and writes through the upvalue.
	if err := L.Push(value.Int(99)); err != nil {
		t.Fatal(err)
	}
	name, _, err = L.SetUpvalue(funcIdx, 2)
	if err != nil || name != "y" {
		t.Fatalf("SetUpvalue(2) = (%q, %v), want (\"y\", nil)", name, err)
	}
	if !value.Equal(uv1.Value, value.Int(99)) {
		t.Errorf("uv1 = %v, want 99", uv1.Value)
	}
	if L.Top() != funcIdx+1 {
		t.Errorf("top after setupvalue = %d, want %d (value popped)", L.Top(), funcIdx+1)
	}

	// Out of range -> NULL (found=false), nothing pushed/popped.
	topBefore := L.Top()
	if name, found, err := L.GetUpvalue(funcIdx, 3); err != nil || found || name != "" {
		t.Errorf("GetUpvalue(3) = (%q, %v, %v), want (\"\", false, nil)", name, found, err)
	}
	if L.Top() != topBefore {
		t.Error("failed GetUpvalue must not touch the stack")
	}
}

// --- VCCL upvalue arms (KI-030: C closures carrying an upvalue array) -------

// The official CClosure family: math.random/randomseed each hold the shared
// RanState userdata in their OWN upvalue[] array (setrandfunc, lmathlib.c:
// 653-659 — luaL_setfuncs with n=1). The VCCL arms of GetUpvalue/
// SetUpvalue/UpvalueID (and the GetInfo 'u' count) operate on the plain
// slots — no shared UpVal boxes. The m09 golden battery pins the e2e shape.
func TestUpvalueVCCLArms(t *testing.T) {
	L := NewState()
	ud := L.NewUserdata("rng")
	native := func(L *State) (int, error) { return 0, nil }
	f1 := &Function{Native: native, Upvals: []value.Value{ud}}
	f2 := &Function{Native: native, Upvals: []value.Value{ud}} // separate array
	if err := L.Push(WrapFunction(f1)); err != nil {
		t.Fatal(err)
	}
	if err := L.Push(WrapFunction(f2)); err != nil {
		t.Fatal(err)
	}
	i1, i2 := L.Top()-2, L.Top()-1

	// GetUpvalue: name "" (the VCCL arm has no debug name), the raw slot.
	name, found, err := L.GetUpvalue(i1, 1)
	if err != nil || !found || name != "" {
		t.Fatalf("GetUpvalue(1) = (%q, %v, %v), want (\"\", true, nil)", name, found, err)
	}
	if got := L.Get(L.Top() - 1); got.Object() != ud.Object() {
		t.Errorf("upvalue 1 = %v, want the shared userdata", got)
	}
	L.Pop(1)

	// Out of range and a native without upvalues report NULL (found=false),
	// without touching the stack.
	topBefore := L.Top()
	if _, found, _ := L.GetUpvalue(i1, 2); found {
		t.Error("GetUpvalue(2) must report NULL (nupvalues=1)")
	}
	if err := L.Push(WrapFunction(&Function{Native: native})); err != nil {
		t.Fatal(err)
	}
	if _, found, _ := L.GetUpvalue(L.Top()-1, 1); found {
		t.Error("a native without upvalues must report NULL")
	}
	L.Pop(1)
	if L.Top() != topBefore {
		t.Error("failed GetUpvalue must not touch the stack")
	}

	// SetUpvalue replaces the slot in place and pops the value; the sibling
	// closure's separate array is untouched (the official allocates one
	// upvalue[] per closure).
	if err := L.Push(value.Int(42)); err != nil {
		t.Fatal(err)
	}
	name, found, err = L.SetUpvalue(i1, 1)
	if err != nil || !found || name != "" {
		t.Fatalf("SetUpvalue(1) = (%q, %v, %v), want (\"\", true, nil)", name, found, err)
	}
	if !value.Equal(f1.Upvals[0], value.Int(42)) {
		t.Errorf("f1 slot = %v, want 42", f1.Upvals[0])
	}
	if f2.Upvals[0].Object() != ud.Object() {
		t.Error("SetUpvalue must not touch the sibling closure's slot")
	}
	if L.Top() != i2+1 {
		t.Errorf("top after setupvalue = %d, want %d (value popped)", L.Top(), i2+1)
	}

	// UpvalueID: one stable token per closure+slot (the official slot
	// address, lapi.c:1438-1441), DISTINCT across closures — the m09
	// golden pins cross-closure false.
	idA, okA := L.UpvalueID(i1, 1)
	idA2, _ := L.UpvalueID(i1, 1)
	idB, okB := L.UpvalueID(i2, 1)
	if !okA || !okB {
		t.Fatal("expected every VCCL upvalue id to resolve")
	}
	if idA.Kind() != value.KindLightUserdata {
		t.Errorf("id kind = %v, want lightuserdata", idA.Kind())
	}
	if idA.Object() != idA2.Object() {
		t.Error("the VCCL id token must be stable per closure+slot")
	}
	if idA.Object() == idB.Object() {
		t.Error("distinct closures must yield distinct id tokens")
	}
	if _, ok := L.UpvalueID(i1, 2); ok {
		t.Error("upvalue id beyond the array must be NULL")
	}

	// GetInfo 'u': a C closure WITH upvalues reports its count (the
	// official f->c.nupvalues, ldebug.c:346 — math.random -> 1) with the
	// !LuaClosure defaults (isvararg=1, nparams=0).
	if err := L.Push(WrapFunction(f1)); err != nil {
		t.Fatal(err)
	}
	var ar Debug
	if _, err := L.GetInfo(">u", &ar); err != nil {
		t.Fatal(err)
	}
	if ar.NUps != 1 || !ar.IsVararg || ar.NParams != 0 {
		t.Errorf("'u' fields = nups %d vararg %v nparams %d, want 1/true/0",
			ar.NUps, ar.IsVararg, ar.NParams)
	}
}

// --- local variables (luaG_findlocal / lua_getlocal / lua_setlocal) ---------

func TestGetSetLocal(t *testing.T) {
	L := NewState()
	p := &dbgProto{
		src: "=t", size: 5, lineDef: 1,
		locals: []LocVarInfo{
			{Name: "a", StartPc: 0, EndPc: 5},
			{Name: "b", StartPc: 0, EndPc: 5},
		},
	}
	fn := dbgClosure(p)
	if err := L.Push(fn); err != nil {
		t.Fatal(err)
	}
	funcIdx := L.Top() - 1
	if err := L.Push(value.Int(10)); err != nil { // local "a"
		t.Fatal(err)
	}
	if err := L.Push(value.Int(20)); err != nil { // local "b"
		t.Fatal(err)
	}
	ci := &CallInfo{Func: funcIdx, Top: L.Top() + MinStack, SavedPc: 0}
	L.PushFrame(ci)
	ar := &Debug{I_ci: ci}

	name, err := L.GetLocal(ar, 1)
	if err != nil || name != "a" {
		t.Fatalf("GetLocal(1) = (%q, %v), want (\"a\", nil)", name, err)
	}
	if got := L.Get(L.Top() - 1); !value.Equal(got, value.Int(10)) {
		t.Errorf("local 1 = %v, want 10", got)
	}
	L.Pop(1)

	name, _ = L.GetLocal(ar, 2)
	if name != "b" {
		t.Errorf("GetLocal(2) = %q, want \"b\"", name)
	}
	L.Pop(1)

	// n=3 has no debug name and is outside the 2-slot region -> NULL.
	if name, _ := L.GetLocal(ar, 3); name != "" {
		t.Errorf("GetLocal(3) = %q, want \"\"", name)
	}

	// setlocal writes the pushed value and pops it.
	if err := L.Push(value.Int(99)); err != nil {
		t.Fatal(err)
	}
	name, err = L.SetLocal(ar, 1)
	if err != nil || name != "a" {
		t.Fatalf("SetLocal(1) = (%q, %v), want (\"a\", nil)", name, err)
	}
	if got := L.Get(funcIdx + 1); !value.Equal(got, value.Int(99)) {
		t.Errorf("local a = %v, want 99", got)
	}
	if L.Top() != funcIdx+3 {
		t.Errorf("top after setlocal = %d, want %d (value popped)", L.Top(), funcIdx+3)
	}
}

// TestGetLocalNonActive covers the lua_getlocal ar == nil form (ldebug.c:
// 226-231): the function on top of the stack, its parameters as the live
// variables at pc 0.
func TestGetLocalNonActive(t *testing.T) {
	L := NewState()
	p := &dbgProto{
		src: "=t", size: 3, params: 2, lineDef: 1,
		locals: []LocVarInfo{
			{Name: "p1", StartPc: 0, EndPc: 3},
			{Name: "p2", StartPc: 0, EndPc: 3},
		},
	}
	if err := L.Push(dbgClosure(p)); err != nil {
		t.Fatal(err)
	}
	name, err := L.GetLocal(nil, 1)
	if err != nil || name != "p1" {
		t.Errorf("GetLocal(nil, 1) = (%q, %v), want (\"p1\", nil)", name, err)
	}
	name, _ = L.GetLocal(nil, 2)
	if name != "p2" {
		t.Errorf("GetLocal(nil, 2) = %q, want \"p2\"", name)
	}
	// A non-Lua function on top -> NULL.
	L.Pop(1)
	if err := L.Push(WrapFunction(nativeFn())); err != nil {
		t.Fatal(err)
	}
	if name, _ := L.GetLocal(nil, 1); name != "" {
		t.Errorf("GetLocal on a C function = %q, want \"\"", name)
	}
}

// --- funcinfo / collectvalidlines / getinfo (ldebug.c:259-416) -------------

func TestFuncInfo(t *testing.T) {
	// C function / non-closure: "=[C]", what "C", lines -1.
	var arC Debug
	funcInfo(&arC, nil)
	if arC.Source != "=[C]" || arC.SrcLen != 4 || arC.What != "C" ||
		arC.LineDefined != -1 || arC.LastLineDefined != -1 {
		t.Errorf("C funcinfo = %+v", arC)
	}
	if arC.ShortSrc != "[C]" { // chunkid("=[C]") strips the '=' prefix
		t.Errorf("C short_src = %q, want \"[C]\"", arC.ShortSrc)
	}

	// Lua closure.
	p := &dbgProto{src: "=chunk", lineDef: 5, lastLineDef: 10, size: 3}
	funcInfo(&arC, dbgFunc(p))
	if arC.Source != "=chunk" || arC.SrcLen != 6 || arC.What != "Lua" ||
		arC.LineDefined != 5 || arC.LastLineDefined != 10 {
		t.Errorf("Lua funcinfo = %+v", arC)
	}
	if arC.ShortSrc != "chunk" {
		t.Errorf("Lua short_src = %q, want \"chunk\"", arC.ShortSrc)
	}

	// A main chunk (linedefined == 0) reports what = "main".
	pMain := &dbgProto{src: "@file", lineDef: 0, lastLineDef: 20}
	var arM Debug
	funcInfo(&arM, dbgFunc(pMain))
	if arM.What != "main" || arM.ShortSrc != "file" {
		t.Errorf("main funcinfo = what %q short_src %q", arM.What, arM.ShortSrc)
	}
}

func TestCollectValidLines(t *testing.T) {
	L := NewState()
	p := &dbgProto{src: "=t", size: 3, lines: []int{5, 6, 7}, lineDef: 5}
	v, err := L.collectValidLines(dbgFunc(p))
	if err != nil {
		t.Fatal(err)
	}
	tbl, ok := table.AsTable(v)
	if !ok {
		t.Fatal("expected a table for a Lua closure")
	}
	for _, line := range []int{5, 6, 7} {
		got := tbl.Get(value.Int(int64(line)))
		if !got.IsBool() || !got.Bool() {
			t.Errorf("line %d not marked true", line)
		}
	}
	// A C function pushes nil.
	if nv, err := L.collectValidLines(nil); err != nil || !nv.IsNil() {
		t.Errorf("C function activelines = %v, want nil", nv)
	}
	// A vararg function skips instruction 0 (OP_VARARGPREP).
	pv := &dbgProto{src: "=t", size: 3, lines: []int{100, 5, 6}, vararg: true, lineDef: 4}
	vv, _ := L.collectValidLines(dbgFunc(pv))
	tbl2, _ := table.AsTable(vv)
	if g := tbl2.Get(value.Int(100)); g.IsBool() && g.Bool() {
		t.Error("vararg instruction-0 line must be skipped")
	}
	if g := tbl2.Get(value.Int(5)); !g.IsBool() || !g.Bool() {
		t.Error("vararg line 5 should be marked")
	}
}

func TestGetInfoFunctionArg(t *testing.T) {
	L := NewState()
	base := L.Top() // NewState reserves one baseline slot
	p := &dbgProto{
		src: "=chunk", size: 2, params: 1, lineDef: 3, lastLineDef: 8,
		lines: []int{3, 4}, upnames: []string{"a"},
	}
	fn := dbgClosure(p, NewClosedUpvalue(value.Int(1)))

	// The '>' form pops the function and fills S/u/l (no frame: currentline
	// is -1); nothing is pushed without 'f'/'L'.
	if err := L.Push(fn); err != nil {
		t.Fatal(err)
	}
	var ar Debug
	ok, err := L.GetInfo(">Sul", &ar)
	if err != nil || !ok {
		t.Fatalf("GetInfo(\">Sul\") = (%v, %v)", ok, err)
	}
	if ar.What != "Lua" || ar.Source != "=chunk" || ar.LineDefined != 3 || ar.LastLineDefined != 8 {
		t.Errorf("'S' fields = %+v", ar)
	}
	if ar.NUps != 1 || ar.NParams != 1 || ar.IsVararg {
		t.Errorf("'u' fields = nups %d nparams %d vararg %v", ar.NUps, ar.NParams, ar.IsVararg)
	}
	if ar.Currentline != -1 {
		t.Errorf("currentline = %d, want -1 (the '>' form has no frame)", ar.Currentline)
	}
	if L.Top() != base {
		t.Errorf("top = %d, want %d (function popped, nothing pushed)", L.Top(), base)
	}

	// An invalid option character clears the status (the function is still
	// popped by the '>' arm).
	if err := L.Push(fn); err != nil {
		t.Fatal(err)
	}
	if status, _ := L.GetInfo(">Sz", &ar); status {
		t.Error("invalid option must clear the status")
	}
	if L.Top() != base {
		t.Errorf("top = %d, want %d after the invalid option", L.Top(), base)
	}

	// 'f' pushes the function back onto the stack.
	if err := L.Push(fn); err != nil {
		t.Fatal(err)
	}
	if _, err := L.GetInfo(">f", &ar); err != nil {
		t.Fatal(err)
	}
	if L.Top() != base+1 {
		t.Errorf("top after '>f' = %d, want %d (function pushed)", L.Top(), base+1)
	}
	if _, isFn := AsFunction(L.Get(base)); !isFn {
		t.Error("'>f' should push the function value")
	}
	L.Pop(1)

	// 'L' pushes the activelines table.
	if err := L.Push(fn); err != nil {
		t.Fatal(err)
	}
	if _, err := L.GetInfo(">L", &ar); err != nil {
		t.Fatal(err)
	}
	if L.Top() != base+1 {
		t.Errorf("top after '>L' = %d, want %d (table pushed)", L.Top(), base+1)
	}
	if _, isTable := table.AsTable(L.Get(base)); !isTable {
		t.Error("'>L' should push the activelines table")
	}
}
