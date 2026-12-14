package runtime

import (
	"golua54/internal/gc"
	"golua54/internal/table"
	"golua54/internal/value"
)

// GC engine (GC-001, ADR-0004): a stop-the-world atomic mark/sweep cycle.
//
// Official mirror map (5.4.9 reference, verbatim reads of 2026-12-15):
//
//	official                                golua54            notes
//	atomic() (lgc.c:1529-1568)              Collect            root mark → flip → sweep
//	restartcollection (lgc.c:403-409)       root set           mainthread + running L
//	markvalue (lgc.c:283-295)               markValue          + lazy-registration net
//	reallymarkobject (lgc.c:297-332)        markObject/Upvalue color dance
//	traversethread (lgc.c:633-661)          traverseThread     stack + openupvals + dead slice
//	traversestrongtable (lgc.c:523-539)     table arm          keys + values (weak = GC-005)
//	traverseproto (lgc.c:570-590)           markProto          k[] + p[] via GCProto
//	traverseLclosure/Cclosure               function arm       upvalues (+ proto)
//	sweeplist (lgc.c:828-852)               Group.Sweep        prev-splice + survivor recolor
//	luaE_freethread (lstate.c:320-327)      sweep onDead       closeupval before the thread goes
//	twups/remarkupvals (lgc.c:1546-1553)    SUBSUMED           Upvalue.Owner chase replaces it
//	luaC_newobjdt (lgc.c:258-268)           Group.Link         chain prepend + white + account
//
// Stop-the-world means no mutator interleaves with marking, so the
// incremental machinery (gray lists as resumable structures, write
// barriers, the parser's mid-parse object protection — lparser.c:184/380/
// 709-710/750/1935 barrier sites) has no observable to mirror yet; those
// land with GC-002 (registered open question in docs/TASKS.md GC-001).
// The worklist is a Go slice where the official uses linked gray lists:
// for a full drain to a fixpoint the two are observationally equivalent
// (both converge on "every reachable object visited exactly once").

// --- GC size estimates (GC-001) ---------------------------------------------
//
// The official per-type size functions (sizelstring lstring.h:33,
// sizetable, sizeLclosure/sizeCclosure lobject.h, sizeudata, the thread's
// LX+stack) have no Go counterparts — Go's allocator owns the physical
// layout. These are documented struct-layout ESTIMATES: GC-001's tests
// assert relative deltas (a collected graph returns the ledger to its
// baseline), and the absolute count caliber is registered for GC-007.

const (
	gcValueSize   = 32  // value.Value: tag+pad 8 + int 8 + float 8 + object ptr 8
	upvalueGCSize = 96  // Upvalue{Value 32, StackIdx 8, Owner 8, Header 48}
	stateBase     = 160 // State struct estimate (see threadGCSize)
	functionBase  = 56  // Function{16} + Closure{Proto iface 16 + Upvalues slice 24}
)

// threadGCSize returns the estimated accounting size of this thread's
// object: object base + State estimate + the stack region at birth (the
// official thread object counts the LX header plus its stack, lstate.c
// stack_init; stack growth is NOT re-accounted — registered estimate
// deviation).
func (L *State) threadGCSize() int {
	return gc.SizeObjectBase + stateBase + cap(L.stack)*gcValueSize
}

// sizeOfObject returns the estimated accounting size of o — the official
// freeobj/sweeplist size caliber, Go-ized (see the estimate block above).
func sizeOfObject(o *value.Object) int {
	switch o.Kind() {
	case value.KindString:
		// official sizelstring = sizeof(TString) + l + 1 (lstring.h:33);
		// Go strings carry no NUL, so the +1 is dropped (estimate).
		return gc.SizeObjectBase + len(o.String())
	case value.KindTable:
		if t, ok := o.Payload.(*table.Table); ok {
			return t.GCSize()
		}
	case value.KindFunction:
		if f, ok := o.Payload.(*Function); ok {
			if f.Closure != nil {
				return gc.SizeObjectBase + functionBase + len(f.Closure.Upvalues)*8
			}
			return gc.SizeObjectBase + 8 // native function pointer only
		}
	case value.KindThread:
		if st, ok := o.Payload.(*State); ok {
			return st.threadGCSize()
		}
	}
	return gc.SizeObjectBase
}

// --- group accessors ---------------------------------------------------------

// GCGroup returns the thread's GC group — the official G(L), shared by
// every thread of the lua_State group (lstate.h: the global_State link;
// lua_newthread inherits the creator's G, lstate.c:293-317).
func (L *State) GCGroup() *gc.Group { return L.gc }

// JoinTable binds t to this thread's group (GC-001 design D): called where
// a table enters a Lua context (the VM's OP_NEWTABLE does this at creation;
// host-built tables join lazily through the collector's net).
func (L *State) JoinTable(t *table.Table) { t.Join(L.gc) }

// --- the cycle ----------------------------------------------------------------

// collector carries one stop-the-world cycle's state: the group and the
// mark worklist (entries are *value.Object or *Upvalue — the two carrier
// types with headers).
type collector struct {
	g    *gc.Group
	work []any
}

// Collect runs one full stop-the-world GC cycle: mark from the root set →
// white flip → sweep. This is the golua54 form of the official
// luaC_fullgc/atomic path (lgc.c:1529-1568) — GC-003's collectgarbage
// "collect" option will call it.
//
// Root set (the official atomic/restartcollection roots reduced to what
// golua54 has):
//
//   - the MAIN thread — the official keeps it gray forever on the fixedgc
//     chain (luaC_fix; the !iswhite(mainthread) invariant); golua54 achieves
//     the same immunity by always traversing it as a root (registered
//     simplification: no fixedgc chain);
//   - the RUNNING thread when it is not the main thread — the official
//     atomic() marks the running L, so collectgarbage("collect") inside a
//     coroutine roots it;
//   - the registry (g->l_registry) and the global-metatable array (g->mt[]):
//     no golua54 counterparts yet — the registry arrives with Phase 8, the
//     stdlib metatables are host-owned Go objects outside the chain (both
//     registered deviations, docs/TASKS.md GC-001).
//
// The official twups/remarkupvals arm (lgc.c:1546-1553: white threads with
// open upvalues get their upvalue CONTENT marked) is SUBSUMED here: a
// reachable closure marks its upvalue chain directly (function arm) and an
// open upvalue marks its owner's slot content (upvalue arm — the Owner
// pointer chase is the golua54 form of the official up->v pointer), so the
// value behind an escaped capture is marked without a thread registry.
func (L *State) Collect() {
	g := L.gc
	if g == nil {
		return // no group: nothing Lua-managed (cannot happen post-newState)
	}
	c := &collector{g: g}
	// The roots are the thread OBJECTS (official markobject(mainthread) /
	// markobject(running L), lgc.c:1531/404): marking the object runs
	// traverseThread through the thread arm on drain — traversing a stack
	// without marking its own object would leave the thread object itself
	// white and sweepable (the official's !iswhite(mainthread) invariant
	// exists precisely because the object IS the root).
	c.markObject(L.mainthread.threadObj)
	if L != L.mainthread {
		c.markObject(L.threadObj)
	}
	// Drain the worklist to a fixpoint (the official propagateall +
	// grayagain convergence: keep propagating until nothing gray remains).
	for len(c.work) > 0 {
		w := c.work[len(c.work)-1]
		c.work = c.work[:len(c.work)-1]
		switch item := w.(type) {
		case *value.Object:
			c.traverseObject(item)
		case *Upvalue:
			c.traverseUpvalue(item)
		}
	}
	// White flip — the official atomic tail (lgc.c:1563:
	// g->currentwhite = otherwhite(g)).
	g.CurWhite = gc.OtherWhite(g.CurWhite)
	// Sweep — the official sweeplist (lgc.c:828-852). After a full drain
	// every reachable object is black; anything else wore white at birth
	// and is dead. Physical reclamation is the Go GC's job (ADR-0004):
	// unlinking drops the chain's Go pointers — for threads, onDead first
	// runs the luaE_freethread mirror (below).
	c.g.Sweep(
		func(h *gc.Header) bool { return !gc.IsBlack(h) },
		func(h *gc.Header) {
			// luaE_freethread mirror (lstate.c:320-327): a collected
			// thread closes its open upvalues BEFORE going away —
			// luaF_closeupval moves the slot values into the upvalue
			// objects, so a surviving escaped closure keeps reading
			// "alive" (the g03 golden; the resurrection's other half
			// after the upvalue-arm content marking). Owner is the
			// carrier object; a thread carrier's Payload is the *State
			// whose open-upvalue list must close.
			if o, ok := h.Owner.(*value.Object); ok {
				if st, ok := o.Payload.(*State); ok {
					st.CloseUpvalues(0) // level 0: close ALL open upvalues
				}
			}
		},
		g.CurWhite, // post-flip: survivors recolor to the new white
	)
}

// --- mark phase ----------------------------------------------------------------

// markValue mirrors markvalue (lgc.c:283-295): checkliveness + white check;
// golua54 adds the lazy-registration net (design D) for objects the pure
// constructors left unchained — first Lua-visible sighting chains them with
// their per-kind estimated size.
func (c *collector) markValue(v value.Value) {
	if o := v.Object(); o != nil {
		c.markObject(o)
	}
}

// markObject mirrors reallymarkobject's entry (lgc.c:297-332): already-black
// objects are skipped (visited), white ones go gray and join the worklist.
func (c *collector) markObject(o *value.Object) {
	h := &o.GC
	if !h.IsLinked() {
		c.g.Link(h, sizeOfObject(o), o)
	}
	if gc.IsBlack(h) {
		return
	}
	gc.SetGray(h)
	c.work = append(c.work, any(o))
}

// markUpvalue mirrors the UPVAL arm of reallymarkobject (lgc.c:313-320):
// open upvalues stay gray and their content is marked on traversal; closed
// upvalues take the same worklist path.
func (c *collector) markUpvalue(uv *Upvalue) {
	if uv == nil {
		return
	}
	h := &uv.GC
	if !h.IsLinked() {
		c.g.Link(h, upvalueGCSize, uv)
	}
	if gc.IsBlack(h) {
		return
	}
	gc.SetGray(h)
	c.work = append(c.work, any(uv))
}

// traverseObject runs on worklist pop — the official propagatearm dispatch
// (lgc.c:664-700 dispatches by tt).
func (c *collector) traverseObject(o *value.Object) {
	gc.SetBlack(&o.GC)
	switch o.Kind() {
	case value.KindString:
		// leaf — official: strings go set2black with nothing to visit
		// (reallymarkobject lgc.c:299-303).
	case value.KindTable:
		t, ok := o.Payload.(*table.Table)
		if !ok {
			return
		}
		if mt := t.Metatable(); mt != nil {
			// official traversetable marks the metatable (lgc.c:545);
			// Wrap gives the object, the lazy net chains it.
			c.markObject(mt.Wrap().Object())
		}
		// Strong arm (traversestrongtable lgc.c:523-539): every live
		// entry's key and value. Weak modes (TM_MODE 'k'/'v', the
		// allweak/ephemeron lists) are GC-005 — table.flags is reserved.
		t.Traverse(func(k, v value.Value) {
			c.markValue(k)
			c.markValue(v)
		})
	case value.KindFunction:
		f, ok := o.Payload.(*Function)
		if !ok || f.Closure == nil {
			return // native: leaf — Function.Native carries no upvalue
			// field (the official CClosure upvals array and the VLCF
			// light-C-function tag have no golua54 counterparts)
		}
		for _, uv := range f.Closure.Upvalues {
			c.markUpvalue(uv)
		}
		c.markProto(f.Closure.Proto)
	case value.KindThread:
		st, ok := o.Payload.(*State)
		if !ok {
			return
		}
		c.traverseThread(st)
	case value.KindUserdata:
		// No KindUserdata creation site in golua54 yet (design D); the
		// official traverseudata arm (metatable + uv[] user values)
		// arrives with the userdata API.
	}
}

// traverseUpvalue runs on worklist pop: the official reallymarkobject's
// post-gray content marking for upvalues (lgc.c:313-320).
func (c *collector) traverseUpvalue(uv *Upvalue) {
	gc.SetBlack(&uv.GC)
	if uv.StackIdx != slotNone {
		// open: the content lives in the owner's stack slot — the read
		// follows Owner like every upvalue access (probe x10/p06).
		c.markValue(uv.Owner.Get(uv.StackIdx))
	} else {
		c.markValue(uv.Value)
	}
}

// markProto walks a prototype's markable content (official traverseproto,
// lgc.c:570-590: the k[] literals and the nested p[] protos are the
// GC-relevant arms — the source string and locvar names are plain Go
// strings in golua54, not objects). The proto object itself is NOT chained
// in GC-001 (bytecode ⊥ runtime import direction; registered deviation:
// proto bytes stay unaccounted and reclamation falls to the Go GC).
func (c *collector) markProto(p ProtoInfo) {
	gp, ok := p.(GCProto)
	if !ok {
		return // proto without the GC view: literals stay invisible
	}
	for _, lit := range gp.GCLiterals() {
		c.markValue(lit)
	}
	for _, sub := range gp.GCChildProtos() {
		if sub != nil {
			c.markProto(sub)
		}
	}
}

// traverseThread mirrors traversethread (lgc.c:633-661): mark the stack
// region [0, top) and the open-upvalue chain ("open upvalues cannot be
// collected"), then — the official atomic branch (lgc.c:650-658) — nil the
// dead stack slice [top, len(stack)) so stale slots hold no references.
// The official luaD_shrinkstack here has no golua54 counterpart (KI-017:
// boundaries never shrink).
func (c *collector) traverseThread(st *State) {
	if st == nil {
		return
	}
	for i := 0; i < st.top; i++ {
		c.markValue(st.stack[i])
	}
	for _, uv := range st.openupvals {
		c.markUpvalue(uv)
	}
	for i := st.top; i < len(st.stack); i++ {
		st.stack[i] = value.Nil()
	}
}
