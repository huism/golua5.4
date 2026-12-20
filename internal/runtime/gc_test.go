package runtime

import (
	"testing"

	"github.com/huism/golua54/internal/gc"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// GC-001 engine tests: the official behaviors pinned by the 2026-12-15
// probe battery (/tmp/gc001, official 5.4.9) are mirrored at the Go level
// because collectgarbage("collect") itself lands with GC-003:
//
//	g01: a cyclic reference graph is collected (delta falls back)
//	g02: 10000 integer tables reclaim to EXACTLY 0.0 KB delta
//	g03: an escaped closure whose owning coroutine died still reads
//	     "alive" (open-upvalue resurrection: remarkupvals content marking
//	     + luaE_freethread's closeupval)
//
// Goldens here assert the same semantics: reclamation returns the ledger
// to baseline, reachable suspended stacks survive, and resurrection keeps
// the captured value readable.

// --- g01/g02 semantics: unreachable cyclic graphs are fully reclaimed -----

func TestGCCollectsUnreachableCyclicTables(t *testing.T) {
	L := NewState()
	base := L.GCGroup().Ledger.Total() // main thread object accounted
	// Two tables referencing each other through string keys — a cycle the
	// Go GC alone would also collect, but the Lua-layer ledger must return
	// to baseline exactly (g02's 0.0 KB delta golden).
	t1 := table.New()
	L.JoinTable(t1)
	t2 := table.New()
	L.JoinTable(t2)
	v1 := t1.Wrap() // chained at Wrap (joined table)
	v2 := t2.Wrap()
	if err := t1.Set(value.Str("peer"), v2); err != nil {
		t.Fatalf("t1.Set: %v", err)
	}
	if err := t2.Set(value.Str("peer"), v1); err != nil {
		t.Fatalf("t2.Set: %v", err)
	}
	// The Go locals v1/v2 keep the objects physically alive (Go GC roots),
	// but NOTHING Lua-rooted references them: main's stack holds no table
	// value, so the collector must find the pair unreachable.
	after := L.GCGroup().Ledger.Total()
	if after <= base {
		t.Fatalf("ledger did not grow on table chaining: base=%d after=%d", base, after)
	}
	L.Collect()
	if got := L.GCGroup().Ledger.Total(); got != base {
		t.Errorf("ledger after collect = %d, want %d (g02 exact-reclamation golden)", got, base)
	}
	if v1.Object().GC.IsLinked() {
		t.Error("t1 object still chained after collect (expected unlink)")
	}
	if v2.Object().GC.IsLinked() {
		t.Error("t2 object still chained after collect (expected unlink)")
	}
	// A second cycle is a no-op on the ledger (idempotence).
	L.Collect()
	if got := L.GCGroup().Ledger.Total(); got != base {
		t.Errorf("ledger after second collect = %d, want %d", got, base)
	}
}

// Closure mutual-reference cycle (design matrix item "循环引用 closure 互引"):
// clA's upvalue holds clB, clB's upvalue holds clA. Reachable first (the
// lazy net chains all four objects during collect #1), then dropped and
// collected again — the worklist color dance must terminate on the cycle
// and sweep must unlink every member.
func TestGCCollectsCyclicClosures(t *testing.T) {
	L := NewState()
	base := L.GCGroup().Ledger.Total()
	uvA := NewClosedUpvalue(value.Nil()) // filled in below (cycle)
	uvB := NewClosedUpvalue(value.Nil())
	clA := WrapFunction(&Function{Closure: &Closure{Upvalues: []*Upvalue{uvA}}})
	clB := WrapFunction(&Function{Closure: &Closure{Upvalues: []*Upvalue{uvB}}})
	uvA.Value = clB // clA -> uvA -> clB
	uvB.Value = clA // clB -> uvB -> clA
	if err := L.Push(clA); err != nil {
		t.Fatal(err)
	}
	L.Collect() // chains clA/clB/uvA/uvB through the lazy net
	if linked := clA.Object().GC.IsLinked() && clB.Object().GC.IsLinked() &&
		uvA.GC.IsLinked() && uvB.GC.IsLinked(); !linked {
		t.Fatal("cycle members not chained by the lazy net")
	}
	marked := L.GCGroup().Ledger.Total()
	if marked <= base {
		t.Fatalf("ledger did not grow on cycle chaining: base=%d marked=%d", base, marked)
	}
	if err := L.SetTop(1); err != nil { // drop the root: the cycle is now unreachable
		t.Fatal(err)
	}
	L.Collect()
	if got := L.GCGroup().Ledger.Total(); got != base {
		t.Errorf("ledger after cyclic-closure sweep = %d, want %d (base)", got, base)
	}
	for name, o := range map[string]*gc.Header{
		"clA": &clA.Object().GC, "clB": &clB.Object().GC,
		"uvA": &uvA.GC, "uvB": &uvB.GC,
	} {
		if o.IsLinked() {
			t.Errorf("%s still chained after collect", name)
		}
	}
}

// --- g03 golden: open-upvalue resurrection across owner-thread death ------

func TestGCOpenUpvalueResurrection(t *testing.T) {
	L := NewState()
	// A coroutine captures a local through an open upvalue; the capturing
	// closure escapes to the main thread; the coroutine itself loses every
	// Lua-level reference (it is never pushed anywhere).
	co := NewThread(L)
	secret := value.Str("secret-value")
	co.Set(1, secret)
	if err := co.SetTopUnfilled(2); err != nil { // top past the captured local
		t.Fatalf("SetTopUnfilled: %v", err)
	}
	uv := co.FindUpvalue(1) // open upvalue, chained at birth (GC-001)
	g := WrapFunction(&Function{Closure: &Closure{Upvalues: []*Upvalue{uv}}})
	if err := L.Push(g); err != nil { // the escaped closure is a root
		t.Fatalf("Push: %v", err)
	}
	L.Collect()
	// g03 golden: "after-collect G(): alive" — the sweep closed the dead
	// thread's open upvalues (luaE_freethread mirror, lstate.c:320-327),
	// moving the slot value into the upvalue object, and the upvalue-arm
	// content marking kept the value itself alive.
	fn, ok := AsFunction(L.Get(L.top - 1))
	if !ok {
		t.Fatal("escaped closure lost from main stack")
	}
	got := fn.Closure.Upvalues[0]
	if got.StackIdx != slotNone {
		t.Error("upvalue still open after owner sweep (expected closeupval)")
	}
	if v := L.UpvalueValue(got); !v.IsString() || v.Str() != "secret-value" {
		t.Errorf("resurrected value = %v, want %q (g03 golden 'alive')", v.Kind(), "secret-value")
	}
	if !got.GC.IsLinked() {
		t.Error("surviving upvalue was unchained (expected survival)")
	}
	if co.threadObj.GC.IsLinked() {
		t.Error("dead coroutine thread still chained (expected sweep)")
	}
	if !secret.Object().GC.IsLinked() {
		t.Error("captured secret object was collected (must stay alive via upvalue arm)")
	}
}

// --- reachable suspended coroutine: stack survives (g03 second half) ------

func TestGCReachableSuspendedCoroutineSurvives(t *testing.T) {
	L := NewState()
	co := NewThread(L)
	held := value.Str("held-value")
	if err := co.Push(held); err != nil {
		t.Fatalf("co.Push: %v", err)
	}
	if err := L.Push(NewThreadValue(co)); err != nil { // main roots the coroutine
		t.Fatalf("Push thread: %v", err)
	}
	L.Collect()
	if !co.threadObj.GC.IsLinked() {
		t.Error("reachable coroutine swept (must survive via main stack root)")
	}
	if !held.Object().GC.IsLinked() {
		t.Error("held value swept (must survive via coroutine stack traversal)")
	}
	if v := co.Get(1); !v.IsString() || v.Str() != "held-value" {
		t.Errorf("suspended stack value = %v, want %q", v.Kind(), "held-value")
	}
	// The thread's open-upvalue list is rooted too (traversethread marks
	// it — "open upvalues cannot be collected", lgc.c:633-661).
	uv := co.FindUpvalue(1)
	L.Collect()
	if !uv.GC.IsLinked() {
		t.Error("open upvalue swept (traversethread must root the chain)")
	}
}

// --- root coverage matrix ---------------------------------------------------

// gcProto is the GC-facing prototype stand-in (runtime tests cannot
// import bytecode — bytecode imports runtime; the interface boundary is
// exactly what GC-001 traverses).
type gcProto struct {
	lits []value.Value
	subs []ProtoInfo
}

func (f *gcProto) Source() string             { return "@fake" }
func (f *gcProto) SourceNil() bool            { return false }
func (f *gcProto) LineAt(pc int) int          { return -1 }
func (f *gcProto) GCLiterals() []value.Value  { return f.lits }
func (f *gcProto) GCChildProtos() []ProtoInfo { return f.subs }

// STD-009 ProtoInfo extensions: inert defaults (the GC fixtures never arm
// hooks; traversal only reads the GCLiterals/GCChildProtos arms).
func (f *gcProto) SizeCode() int            { return 0 }
func (f *gcProto) ParamCount() int          { return 0 }
func (f *gcProto) HasVararg() bool          { return false }
func (f *gcProto) NumUpvalues() int         { return 0 }
func (f *gcProto) UpvalueName(n int) string { return "" }
func (f *gcProto) FirstLineDefined() int    { return 0 }
func (f *gcProto) LastLineDefined() int     { return 0 }
func (f *gcProto) LocalVars() []LocVarInfo  { return nil }

func TestGCRootCoverageMatrix(t *testing.T) {
	t.Run("stack-slot", func(t *testing.T) {
		L := NewState()
		v := value.Str("s")
		if err := L.Push(v); err != nil {
			t.Fatal(err)
		}
		L.Collect()
		if !v.Object().GC.IsLinked() {
			t.Error("stack-rooted object collected")
		}
	})
	t.Run("table-entry", func(t *testing.T) {
		L := NewState()
		tb := table.New()
		L.JoinTable(tb)
		// Reference key: the hash part stores keyRef (object identity),
		// so Traverse marks the key OBJECT — it must survive.
		keyTbl := table.New()
		L.JoinTable(keyTbl)
		k := keyTbl.Wrap()
		val := value.Str("v")
		if err := tb.Set(k, val); err != nil {
			t.Fatal(err)
		}
		if err := L.Push(tb.Wrap()); err != nil {
			t.Fatal(err)
		}
		L.Collect()
		if !k.Object().GC.IsLinked() {
			t.Error("reference key collected (Traverse must mark keys)")
		}
		if !val.Object().GC.IsLinked() {
			t.Error("table value collected")
		}
		// String keys are stored BY CONTENT (keyStr normalization; the
		// official interns TStrings so the node's key pointer IS the
		// string object): the original string object is Lua-unreachable
		// once only the table references it, so it is correctly swept —
		// content comparison keeps every lookup identical (registered
		// caliber note: no interning, docs/TASKS.md GC-001).
		sk := value.Str("sk")
		if err := tb.Set(sk, value.Str("sv")); err != nil {
			t.Fatal(err)
		}
		L.Collect()
		if sk.Object().GC.IsLinked() {
			t.Error("content-key string object unexpectedly chained-survived")
		}
	})
	t.Run("thread-openupval-chain", func(t *testing.T) {
		// The upvalue is referenced ONLY by the thread's open-upvalue
		// list (no closure holds it) — traversethread's chain arm must
		// root it.
		L := NewState()
		co := NewThread(L)
		if err := co.Push(value.Str("x")); err != nil {
			t.Fatal(err)
		}
		uv := co.FindUpvalue(1)
		if err := L.Push(NewThreadValue(co)); err != nil {
			t.Fatal(err)
		}
		L.Collect()
		if !uv.GC.IsLinked() {
			t.Error("thread-rooted open upvalue collected")
		}
		if v := L.UpvalueValue(uv); !v.IsString() || v.Str() != "x" {
			t.Errorf("upvalue content = %v, want %q", v.Kind(), "x")
		}
	})
	t.Run("proto-literals", func(t *testing.T) {
		// Closure literals reach the collector through the GCProto view
		// (traverseproto's k[]/p[] arms); the lazy net chains them on
		// first sighting.
		L := NewState()
		lit := value.Str("lit")
		nested := value.Str("nested-lit")
		p := &gcProto{
			lits: []value.Value{lit},
			subs: []ProtoInfo{&gcProto{lits: []value.Value{nested}}},
		}
		g := WrapFunction(&Function{Closure: &Closure{Proto: p}})
		if err := L.Push(g); err != nil {
			t.Fatal(err)
		}
		L.Collect()
		if !lit.Object().GC.IsLinked() {
			t.Error("proto literal collected")
		}
		if !nested.Object().GC.IsLinked() {
			t.Error("nested proto literal collected")
		}
	})
	t.Run("metatable", func(t *testing.T) {
		L := NewState()
		tb := table.New()
		L.JoinTable(tb)
		mt := table.New()
		mtv := value.Str("mtval")
		if err := mt.Set(value.Str("mtkey"), mtv); err != nil {
			t.Fatal(err)
		}
		tb.SetMetatable(mt)
		if err := L.Push(tb.Wrap()); err != nil {
			t.Fatal(err)
		}
		L.Collect()
		if !mtv.Object().GC.IsLinked() {
			t.Error("metatable value collected (traversetable marks the metatable)")
		}
		if !mt.GCAccounted() {
			t.Error("metatable object not chained (lazy net must register it on first sight)")
		}
	})
	t.Run("closed-upvalue-harness-shape", func(t *testing.T) {
		// NewClosedUpvalue is a pure constructor (the harness env-upvalue
		// shape): the lazy net must chain it on first traversal.
		L := NewState()
		uv := NewClosedUpvalue(value.Str("closed-val"))
		g := WrapFunction(&Function{Closure: &Closure{Upvalues: []*Upvalue{uv}}})
		if err := L.Push(g); err != nil {
			t.Fatal(err)
		}
		L.Collect()
		if !uv.GC.IsLinked() {
			t.Error("closed upvalue not chained by the lazy net")
		}
		if v := L.UpvalueValue(uv); !v.IsString() || v.Str() != "closed-val" {
			t.Errorf("closed upvalue content = %v, want %q", v.Kind(), "closed-val")
		}
	})
}

// --- main thread immunity + white flip + stale slots ------------------------

func TestGCMainThreadNeverSwept(t *testing.T) {
	L := NewState()
	for i := range 3 {
		L.Collect()
		if !L.threadObj.GC.IsLinked() {
			t.Fatalf("main thread object swept on cycle %d (official: fixed, gray forever — luaC_fix)", i+1)
		}
	}
}

func TestGCWhiteFlipsEachCycle(t *testing.T) {
	L := NewState()
	w0 := L.GCGroup().CurWhite
	L.Collect()
	w1 := L.GCGroup().CurWhite
	if w1 == w0 {
		t.Error("currentwhite did not flip (official atomic tail: currentwhite = otherwhite, lgc.c:1563)")
	}
	L.Collect()
	w2 := L.GCGroup().CurWhite
	if w2 != w0 {
		t.Errorf("white alternation broken: %d -> %d -> %d", w0, w1, w2)
	}
}

func TestGCStaleStackSlotsNilCleared(t *testing.T) {
	L := NewState()
	v := value.Str("stale")
	if err := L.Push(v); err != nil {
		t.Fatal(err)
	}
	if err := L.SetTop(1); err != nil { // drop the value below... above top: stale
		t.Fatal(err)
	}
	L.Collect()
	// Official traversethread atomic branch (lgc.c:650-658): the dead
	// stack slice [top, stack_last] is nil-cleared so stale slots hold no
	// references.
	if got := L.Get(1); !got.IsNil() {
		t.Errorf("stale slot = %v, want nil (dead-slice clearing)", got.Kind())
	}
	// The stale object was never Lua-visible at any collect (above top),
	// so the lazy net never chained it: reclamation is the Go GC's job
	// (registered deviation — transient objects stay unaccounted).
	if v.Object().GC.IsLinked() {
		t.Error("stale-only object unexpectedly chained")
	}
}

// --- accounting invariants ---------------------------------------------------

func TestGCAccountingAddDelTotal(t *testing.T) {
	L := NewState()
	g := L.GCGroup()
	base := g.Ledger.Total()
	if base <= 0 {
		t.Fatalf("main thread object not accounted at creation: total=%d", base)
	}
	h := &gc.Header{}
	g.Link(h, 100, nil)
	if got := g.Ledger.Total(); got != base+100 {
		t.Errorf("after Link(100): total=%d, want %d", got, base+100)
	}
	if !h.IsLinked() || h.SizeBytes() != 100 {
		t.Error("Link did not set linked/size")
	}
	g.Unlink(h)
	if got := g.Ledger.Total(); got != base {
		t.Errorf("after Unlink: total=%d, want %d", got, base)
	}
	if h.IsLinked() {
		t.Error("Unlink did not clear linked")
	}
}

func TestGCSetDebtPreservesTotal(t *testing.T) {
	var l gc.Ledger
	l.Add(500)
	total := l.Total()
	l.SetDebt(-100) // official luaE_setdebt (lstate.c:89-95, void): total invariant
	if l.Total() != total {
		t.Errorf("total after SetDebt = %d, want %d", l.Total(), total)
	}
	if l.GCDebt != -100 {
		t.Errorf("GCDebt = %d, want -100", l.GCDebt)
	}
}

func TestGCThreadObjectChainedAtBirth(t *testing.T) {
	L := NewState()
	if !L.threadObj.GC.IsLinked() {
		t.Error("main thread object not chained at creation (official: threads chain from birth)")
	}
	co := NewThread(L)
	if !co.threadObj.GC.IsLinked() {
		t.Error("coroutine thread object not chained at creation")
	}
	if co.GCGroup() != L.GCGroup() {
		t.Error("coroutine did not inherit the group (official: lua_newthread shares G)")
	}
	// Identity: NewThreadValue returns the same object every call (the
	// official suite coroutine.lua:788 requirement).
	o1 := NewThreadValue(co).Object()
	o2 := NewThreadValue(co).Object()
	if o1 != o2 {
		t.Error("NewThreadValue identity broken")
	}
}
