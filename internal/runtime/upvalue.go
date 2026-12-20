package runtime

import (
	"github.com/huism/golua54/internal/gc"
	"github.com/huism/golua54/internal/value"
)

// Open-upvalue machinery (VM-003): the official lfunc.c UpVal lifecycle —
// newupval (lfunc.c:64-80), luaF_findupval (lfunc.c:87-99), closeupval
// (lfunc.c:193-207) and luaF_close (lfunc.c:227-237). A Lua local captured
// by a nested closure is referenced through an *Upvalue whose value lives in
// the stack slot while the capturing frame is alive ("open"); closing the
// frame moves the value into the UpVal itself ("closed"). The upvalues of one
// thread form the official L->openupval list, kept sorted by descending
// stack level (lstate.h: "list of open upvalues of the thread, sorted by
// decreasing stack level").
//
// golua54 representation: L.openupvals is a slice in the same descending
// order (the official doubly-linked list with insertion points becomes index
// arithmetic). Stack slots are indices, so stack growth never invalidates an
// open upvalue — the official savestack/restorestack dance has no Go analog.
// The twups thread registry (lfunc.c:74-78) is NOT replicated: GC-002's
// design decision #4 rides every upvalue on the gray worklist (the pop
// re-reads the content), which subsumes the official remarkupvals revisit
// (lgc.c:367-391) — see runtime.gc.go's markUpvalue.
//
// Ownership (COR-006 fix): the official UpVal's v pointer targets the stack
// of the thread that captured the local (lstate.h), so any thread running a
// closure that holds the upvalue reads and writes the OWNER's slot. Every
// open upvalue therefore records its Owner; L.openupvals is owner-local by
// construction (only FindUpvalue appends, and only on the owner), which is
// why the official's identity check up->v == s2v(level) reduces to slot
// equality within one owner's stack.

// FindUpvalue returns the open upvalue referencing the stack slot at level,
// creating and linking it when absent — the official luaF_findupval
// (lfunc.c:87-99): walk the descending list past entries at or above level;
// an exact level match is REUSED (upvalue identity: every closure capturing
// the same local shares one UpVal, so a write through one is visible through
// the others), otherwise the new UpVal is inserted at the walk position
// (official newupval, lfunc.c:64-80: the value stays in the stack slot until
// the frame closes).
func (L *State) FindUpvalue(level int) *Upvalue {
	i := 0
	for ; i < len(L.openupvals); i++ {
		uv := L.openupvals[i]
		if uv.StackIdx == level {
			return uv // existing open upvalue: reuse (identity)
		}
		if uv.StackIdx < level {
			break // insertion point: the list is sorted descending
		}
		// uv.StackIdx > level: keep walking (official 'uplevel(p) >= level')
	}
	nuv := &Upvalue{Value: value.Nil(), StackIdx: level, Owner: L}
	// GC-001: chain the upvalue at birth — the official newupval creates
	// the UpVal through the collector's object path (LUA_VUPVAL is a chain
	// type; lfunc.c:64-80 + lgc.c:258-268), and the open/closed color
	// discipline (reallymarkobject lgc.c:313-320) needs the object's
	// identity from the start.
	L.gc.Link(&nuv.GC, upvalueGCSize, nuv)
	L.openupvals = append(L.openupvals, nil)
	copy(L.openupvals[i+1:], L.openupvals[i:])
	L.openupvals[i] = nuv
	return nuv
}

// HasOpenUpvalue reports whether an open upvalue already exists at the
// stack level — FindUpvalue's reuse predicate, search-only (the SEC-002
// closure probe counts the upvalues a creation would ADD without creating
// any). The list is sorted descending by StackIdx (FindUpvalue's
// insertion walk), so the scan stops below the level.
func (L *State) HasOpenUpvalue(level int) bool {
	for _, uv := range L.openupvals {
		if uv.StackIdx == level {
			return true
		}
		if uv.StackIdx < level {
			break // sorted descending: no later entry matches
		}
	}
	return false
}

// CloseUpvalues closes every open upvalue at or above level — the official
// luaF_closeupval (lfunc.c:193-207): unlink from the open list, move the
// value out of the stack slot into the UpVal (official 'setobj(&uv->u.value,
// uv->v.p); uv->v.p = &uv->u.value'), so the upvalue becomes "closed" and
// owns its value. Entries below level stay open (the official loop stops at
// the first uplevel < level). The to-be-closed walk of luaF_close
// (lfunc.c:230-235) lives in tbc.go: the Close mirror runs this function
// FIRST (lfunc.c:229) and then the tbc entries. The direct luaF_closeupval
// call sites map onto this function: OP_TAILCALL k=1 (lvm.c:1711 — a
// tailcall closes upvalues and asserts no pending tbc entry, lvm.c:1712)
// and the state teardown (sweepOnDead, level 0 — gc.go). The luaF_close
// sites (OP_RETURN k=1, OP_CLOSE, finishpcallk, closepaux, lua_settop)
// route through Close.
func (L *State) CloseUpvalues(level int) {
	n := 0
	for ; n < len(L.openupvals); n++ {
		uv := L.openupvals[n]
		if uv.StackIdx < level {
			break
		}
		moved := uv.Owner.Get(uv.StackIdx) // move value to the UpVal
		uv.Value = moved
		uv.StackIdx = slotNone // now closed
		uv.Owner = nil         // closed: no live stack slot
		// GC-002 color discipline (luaF_closeupval, lfunc.c:201-205,
		// verbatim): a visited (non-white) upvalue cannot stay gray once
		// closed — the official blackens it ("closed upvalues cannot be
		// gray") and barriers the moved value so the invariant survives
		// the transition. golua54's gray upvalues also ride the Gray list
		// (design #4: the pop re-reads the closed content), so the
		// explicit dance is belt-and-suspenders here — but it matches the
		// official and marks the content without waiting for the pop.
		if !gc.IsWhite(&uv.GC) {
			gc.SetBlack(&uv.GC) // nw2black
			L.barrierForward(&uv.GC, moved)
		}
	}
	L.openupvals = L.openupvals[n:]
}

// WriteUpvalue writes v through the upvalue — the official 'setobj(uv->v.p,
// v)' of OP_SETUPVAL (lvm.c:1250-1256): an open upvalue writes its stack
// slot on the OWNING thread (uv.Owner — the write follows the pointer like
// the read; a coroutine body assigning a main-thread capture lands in the
// owner's slot, probe x10), a closed one its stored value.
//
// GC-002: the write barrier rides here (the official luaC_barrier(uv,
// s2v(ra)), lvm.c:1254): a black — already visited — upvalue taking in a
// white value marks the value now, keeping "black never points to white"
// across the whole cycle (the s11 golden: a value written into a closed
// black upvalue mid-cycle survives). Gray upvalues skip the barrier —
// their Gray-list pop re-reads the content (design #4). slotNone is
// package-private, so external writers (the VM's SETUPVAL) go through here.
//
// Naming: this is the low-level write-through primitive; the C-API pair
// GetUpvalue/SetUpvalue (debuginfo.go, mirroring lua_getupvalue/lua_setupvalue)
// resolves an upvalue by function index + number and then rides this write.
func (L *State) WriteUpvalue(uv *Upvalue, v value.Value) {
	if uv.StackIdx != slotNone {
		uv.Owner.Set(uv.StackIdx, v)
	} else {
		uv.Value = v
	}
	L.barrierForward(&uv.GC, v)
}

// OpenUpvalues returns the count of open upvalues of this thread (test and
// diagnostic surface; the official list is L->openupval, lstate.h).
func (L *State) OpenUpvalues() int { return len(L.openupvals) }
