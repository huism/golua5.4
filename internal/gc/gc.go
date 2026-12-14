// Package gc provides the Lua-layer garbage-collection primitives
// (ADR-0004, GC-001): the object header mirroring the official marked-byte
// layout (lgc.h), the intrusive allgc chain (g->allgc, lgc.c:258-268), and
// the per-group memory ledger (the official global_State accounting fields,
// lstate.h:394-403, and the lmem.c debt arithmetic).
//
// This package is a LEAF: it imports nothing from the project (no value,
// table, runtime), so every layer can carry a Header without import cycles.
// The mark/sweep ENGINE lives in internal/runtime (it must name the concrete
// table/value/runtime types; the official lgc.c likewise sits beside the
// object implementations).
//
// Semantics mirrored, code not transplanted (ADR-0004: 不移植代码): the bit
// CONSTANTS are ported from lgc.h verbatim (WHITE0BIT=3, WHITE1BIT=4,
// BLACKBIT=5, FINALIZEDBIT=6, TESTBIT=7, AGEBITS=3 and the G_* age codes)
// because GC-004 (generational mode) consumes them; the color DANCE below is
// a golua54 equivalent of the official white-flip scheme, documented at each
// operation.
package gc

// Marked-byte bit layout — lgc.h constants (2026-12-15 verbatim read):
// the color bits live at 3..5, FINALIZEDBIT at 6 (GC-006), TESTBIT at 7
// (test hooks); bits 0..2 are the generation age (G_* codes, GC-004).
const (
	White0Bit    byte = 1 << 3 // WHITE0BIT (lgc.h)
	White1Bit    byte = 1 << 4 // WHITE1BIT (lgc.h)
	BlackBit     byte = 1 << 5 // BLACKBIT (lgc.h)
	FinalizedBit byte = 1 << 6 // FINALIZEDBIT (lgc.h; GC-006)
	TestBit      byte = 1 << 7 // TESTBIT (lgc.h; test hooks)
	AgeBits      byte = 0x07   // AGEBITS (lgc.h): bits 0..2 hold the age
)

// Generation age codes — the official G_* enum (lgc.h). GC-001 registers
// every object at age G_NEW (zero: the age bits stay 0); the codes are
// defined here so GC-004 can consume the ported layout without re-deriving.
const (
	GNew      byte = 0 // G_NEW
	GSurvival byte = 1 // G_SURVIVAL
	GOld0     byte = 2 // G_OLD0
	GOld1     byte = 3 // G_OLD1
	GOld      byte = 4 // G_OLD
	GTouched1 byte = 5 // G_TOUCHED1
	GTouched2 byte = 6 // G_TOUCHED2
)

// maskColor is the color-bit mask (the official maskgcbits without
// FINALIZEDBIT: GC-001 owns no finalized objects). Recoloring operations
// clear exactly these bits and OR in the new color pattern.
const maskColor = White0Bit | White1Bit | BlackBit

// SizeObjectBase is the estimated size of a bare value.Object carrying a
// Header (GC-001 accounting estimates — documented Go struct-layout
// derivations, not measurements; the official sizelstring/sizetable/...
// have no Go counterpart and the absolute count caliber is registered for
// GC-007): Object fields t(1)+pad(7) + string(16) + hash(8) + Payload(16)
// + Header(48: Marked 1+pad 7, Next 8, Size 8, linked 1+pad 7, Owner 16)
// = 96.
const SizeObjectBase = 96

// Header is the GC record prefixing every collectible object — the official
// CommonHeader's GC fields (lgc.h: `next`, `marked`, `tt`; the size rides
// the lmem.c accounting rather than the header officially, but golua54 keeps
// it here so the ledger and the header stay consistent per object).
//
// Fields:
//
//	Marked — color + age bits (layout above). Registered objects carry the
//	        group's current white at birth (official luaC_newobjdt:
//	        o->marked = luaC_white(g), lgc.c:262); the mark phase recolors
//	        gray (color bits cleared) then black (BlackBit set); sweep
//	        recolors survivors to the new current white.
//	Next   — the allgc chain link (official nextgc). GC-001 uses it for the
//	        chain only; GC-002's gray lists will reuse it exactly like the
//	        official does (an object is in the chain or a gray list, never
//	        both).
//	Size   — the accounting size in bytes (official lmem.c bookkeeping:
//	        GCdebt += size at allocation, -= size at free).
//	linked — golua54 addition: the object is chained into the group's
//	        allgc AND accounted. Pure value constructors (value.Str,
//	        value.NewRefObject) have no State context, so chaining happens
//	        at container-write chokepoints (design D, docs/TASKS.md GC-001)
//	        plus a lazy net at traversal time; an unlinked object is
//	        invisible to Lua-level collection and reclamation falls to the
//	        Go GC (registered deviation).
//	Owner  — the carrier object behind the header (the *value.Object or
//	        *runtime.Upvalue that embeds it). The official recovers the
//	        carrier by container_of (C pointer arithmetic — forbidden here);
//	        golua54 stores it explicitly. Consumer: sweep-time thread
//	        cleanup (luaE_freethread's luaF_closeupval, lstate.c:320-327)
//	        and the GC-005/GC-006 weak/finalizer arms.
type Header struct {
	Marked byte
	Next   *Header
	Size   int
	linked bool
	Owner  any
}

// IsLinked reports whether the header is chained into a group's allgc.
func (h *Header) IsLinked() bool { return h.linked }

// Size returns the accounted size in bytes.
func (h *Header) SizeBytes() int { return h.Size }

// IsBlack reports the black color bit (official isblack, lgc.h).
func IsBlack(h *Header) bool { return h.Marked&BlackBit != 0 }

// SetGray clears the color bits (the official set2gray state: neither white
// nor black — gray is the negative space, exactly as in lgc.h).
func SetGray(h *Header) { h.Marked &^= maskColor }

// SetBlack sets the black color bit, preserving the age bits.
func SetBlack(h *Header) { h.Marked |= BlackBit }

// SetWhite recolors to the given white pattern (official sweeplist's
// survivor recolor: `(marked & ~maskgcbits) | white`, lgc.c:848).
func SetWhite(h *Header, white byte) { h.Marked = (h.Marked &^ maskColor) | white }

// Age returns the generation age bits (official getage; consumed by GC-004).
func Age(h *Header) byte { return h.Marked & AgeBits }

// SetAge writes the generation age bits (official setage; GC-004).
func SetAge(h *Header, age byte) { h.Marked = (h.Marked &^ AgeBits) | (age & AgeBits) }

// Ledger mirrors the official global_State memory accounting (lstate.h:394
// gettotalbytes = totalbytes + GCdebt; the lmem.c arithmetic: malloc adds to
// GCdebt — lmem.c:212, free subtracts — lmem.c:187).
//
// GC-001 keeps TotalBytes at zero (no incremental debt scheduling yet —
// GC-002 owns the debt/threshold machinery and luaE_setdebt's use there);
// Total() is the sum of every linked object's Size.
type Ledger struct {
	TotalBytes int64
	GCDebt     int64
}

// Total returns the official gettotalbytes: totalbytes + GCdebt
// (lstate.h:394).
func (l *Ledger) Total() int64 { return l.TotalBytes + l.GCDebt }

// Add accounts size bytes as allocated — the official luaM_malloc_ debt
// increment (lmem.c:212: g->GCdebt += size).
func (l *Ledger) Add(size int) { l.GCDebt += int64(size) }

// Del unaccounts size bytes as freed — the official free-path debt
// decrement (lmem.c:187: g->GCdebt -= osize).
func (l *Ledger) Del(size int) { l.GCDebt -= int64(size) }

// SetDebt sets GCdebt to debt while preserving the total — the official
// luaE_setdebt (lstate.c:89-95, verbatim read 2026-12-15: VOID return;
// `g->totalbytes = tb - debt; g->GCdebt = debt` so gettotalbytes is
// unchanged). The official underflow clamp (debt < tb - MAX_LMEM ->
// debt = tb - MAX_LMEM) has no golua54 counterpart yet — GC-002's debt
// scheduling lands with the MAX_LMEM constant.
func (l *Ledger) SetDebt(debt int64) {
	tb := l.Total()
	l.TotalBytes = tb - debt
	l.GCDebt = debt
}

// Group is the per-group GC state — the official global_State's GC fields
// (lstate.h: allgc, currentwhite, the accounting block). One Group is shared
// by every thread of a lua_State group (the official G(L) is shared across
// coroutines: lua_newthread inherits the creator's global_State, lstate.c);
// golua54 mirrors that with State.gc inherited through NewThread.
//
// curWhite is the current white bit pattern (WHITE0BIT or WHITE1BIT):
// registered objects are born wearing it (official luaC_white(g)); the
// atomic cycle flips it at the end of marking (official currentwhite =
// otherwhite(g), lgc.c:1563), so the two whites alternate cycle by cycle.
type Group struct {
	AllGC    *Header // chain head (g->allgc, lgc.c:262)
	CurWhite byte    // born-white pattern (WHITE0Bit/White1Bit)
	Ledger   Ledger
}

// NewGroup returns a group with the official initial white phase. The
// starting phase is not observable (only the alternation is); WHITE0BIT is
// the reference's starting value (lgc.c newstate region).
func NewGroup() *Group {
	return &Group{CurWhite: White0Bit}
}

// OtherWhite returns the opposite white pattern (the official otherwhite
// macro: the white bit that is not the current one).
func OtherWhite(white byte) byte {
	if white == White0Bit {
		return White1Bit
	}
	return White0Bit
}

// Link chains h into the group's allgc and accounts it — the official
// luaC_newobjdt tail (lgc.c:258-268): `o->marked = luaC_white(g);
// o->next = g->allgc; g->allgc = o` plus the lmem.c allocation accounting.
// Idempotence is the caller's responsibility (the linked check).
func (g *Group) Link(h *Header, size int, owner any) {
	SetWhite(h, g.CurWhite)
	h.Next = g.AllGC
	g.AllGC = h
	h.Size = size
	h.Owner = owner
	h.linked = true
	g.Ledger.Add(size)
}

// Sweep walks the chain and collects — the official sweeplist loop shape
// (lgc.c:828-852): a prev-pointer splice (no O(n²) rescans), dead(h) true →
// onDead hook (thread upvalue closing, future finalizer runs) then unlink +
// de-account + drop the carrier reference; survivors recolored to white
// (the official survivor recolor `(marked & ~maskgcbits) | white`,
// lgc.c:848). After the hook and splice, the walk does NOT advance (the
// spliced-in successor now sits at the same position), exactly like the
// official `*p = next` without moving p.
func (g *Group) Sweep(dead func(h *Header) bool, onDead func(h *Header), white byte) {
	p := &g.AllGC
	for *p != nil {
		h := *p
		if dead(h) {
			if onDead != nil {
				onDead(h)
			}
			*p = h.Next
			h.Next = nil
			h.linked = false
			g.Ledger.Del(h.Size)
			h.Size = 0
			h.Owner = nil // drop the last chain reference (Go GC reclaims)
		} else {
			SetWhite(h, white)
			p = &h.Next
		}
	}
}

// Unlink removes h from the chain (the official sweeplist unlink, lgc.c:
// the dead-object branch splices the node out). The caller must have the
// chain position (sweep walks with a prev pointer, exactly like sweeplist);
// this helper serves single-object removal (tests, State close).
func (g *Group) Unlink(h *Header) {
	p := &g.AllGC
	for *p != nil {
		if *p == h {
			*p = h.Next
			h.Next = nil
			h.linked = false
			g.Ledger.Del(h.Size)
			h.Size = 0
			return
		}
		p = &(*p).Next
	}
}
