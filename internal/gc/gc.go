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

// maskColor is the color-bit mask (the official maskcolors, lgc.c:64;
// FINALIZEDBIT stays out: GC-001/GC-002 own no finalized objects).
// Recoloring operations clear exactly these bits and OR in the new color
// pattern.
const maskColor = White0Bit | White1Bit | BlackBit

// maskGCBits is the official maskgcbits (lgc.c:67): the color bits PLUS the
// age bits. Sweeplist's survivor recolor clears ALL of them — `(marked &
// ~maskgcbits) | white`, lgc.c:842 — so the generation age resets to G_NEW
// on every incremental sweep (the generational state machine restarts from
// zero each cycle; GC-004 consumes the reset). SetWhite below keeps the
// makewhite caliber (colors only, lgc.c:71-72) and stays correct while age
// is inert.
const maskGCBits = maskColor | AgeBits

// GCS states — the official nine-state incremental machine (lgc.h:31-39,
// values verbatim). GC-002 implements the full shape; the finalizer states'
// lists (finobj/tobefnz) stay nil until GC-006, so their passes are
// zero-work transitions.
const (
	GCSpropagate   = 0 // GCSpropagate: gray-list propagation
	GCSenteratomic = 1 // GCSenteratomic: one step into the atomic phase
	GCSatomic      = 2 // GCSatomic: the atomic phase's state marker
	GCSswpallgc    = 3 // GCSswpallgc: sweeping the allgc chain
	GCSswpfinobj   = 4 // GCSswpfinobj: sweeping the finalizer list (GC-006)
	GCSswptobefnz  = 5 // GCSswptobefnz: sweeping the pending-finalizer list (GC-006)
	GCSswpend      = 6 // GCSswpend: sweep bookkeeping done
	GCScallfin     = 7 // GCScallfin: running remaining finalizers (GC-006)
	GCSpause       = 8 // GCSpause: cycle complete; debt parked at the threshold
)

// Collector kinds — the official gckind values (lstate.h:151-152). GC-002
// is incremental-only; the generational kind arrives with GC-004.
const (
	KGCInc = 0 // KGC_INC
	KGCGen = 1 // KGC_GEN (GC-004)
)

// gcstp stop codes — lgc.h:155-157 (GCSTPUSR is the user's stop, GCSTPGC
// the construction-time self-stop newstate sets until the state is fully
// built, GCSTPCLS the state-close stop). gcrunning(g) = (gcstp == 0).
const (
	GcStpUsr = 1 // GCSTPUSR
	GcStpGc  = 2 // GCSTPGC
	GcStpCls = 4 // GCSTPCLS
)

// MaxLMEM is the official MAX_LMEM: (l_mem)(MAX_LUMEM >> 1) = 2^62 - 1
// (llimits.h:50) — the debt clamp bound of luaE_setdebt (lstate.c:92-93)
// and the overflow ceiling of setpause's threshold (lgc.c:1068-1070).
const MaxLMEM int64 = 1<<62 - 1

// KeepInvariant mirrors keepinvariant(g) (lgc.h:54): the "black never
// points to white" invariant is enforced while gcstate <= GCSatomic; the
// sweep phase (and the finalizer/pause states) exempt it — swept objects
// turn back to white, so white parents may point to black children until
// the next cycle re-marks everything.
func KeepInvariant(state int) bool { return state <= GCSatomic }

// IsSweepPhase mirrors issweepphase(g) (lgc.h:42-43): GCSswpallgc..
// GCSswpend inclusive — the states where luaC_barrier_'s else branch
// runs (incremental mode demotes the black parent via makewhite).
func IsSweepPhase(state int) bool {
	return state >= GCSswpallgc && state <= GCSswpend
}

// SizeObjectBase is the estimated size of a bare value.Object carrying a
// Header (GC-001 accounting estimates — documented Go struct-layout
// derivations, not measurements; the official sizelstring/sizetable/...
// have no Go counterpart and the absolute count caliber is registered for
// GC-007): Object fields t(1)+pad(7) + string(16) + hash(8) + Payload(16)
// + Header(56: Marked 1+pad 7, Next 8, Gray 8, Size 8, linked 1+pad 7,
// Owner 16) = 104. (GC-002 grew the Header by the Gray link: 96 -> 104.)
const SizeObjectBase = 104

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
//	Next   — the allgc chain link (official nextgc). GC-002 correction: the
//	        official keeps TWO independent links per object — nextgc for the
//	        allgc chain and a per-type gclist field for gray-list membership
//	        — and an object sits in BOTH simultaneously (getgclist /
//	        linkgclist, lgc.c:120-159). The GC-001 note here claimed "an
//	        object is in the chain or a gray list, never both": wrong about
//	        the official; the chain link and the gray-list link coexist.
//	Gray   — the gray-list membership link (GC-002): the official per-type
//	        gclist fields (the getgclist type switch, lgc.c:120-138 — a
//	        C-union artifact of the tt dispatch) unified into ONE field: an
//	        object rides at most one gray list at a time (gray / grayagain;
//	        weak, allweak and ephemeron arrive with GC-005). Distinct from
//	        Next: a gray-listed object stays chained in allgc as well.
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
	Gray   *Header
	Size   int
	linked bool
	Owner  any
}

// IsLinked reports whether the header is chained into a group's allgc.
func (h *Header) IsLinked() bool { return h.linked }

// Size returns the accounted size in bytes.
func (h *Header) SizeBytes() int { return h.Size }

// IsBlack reports the black color bit (official isblack, lgc.h:88).
func IsBlack(h *Header) bool { return h.Marked&BlackBit != 0 }

// IsWhite reports either white bit (official iswhite, lgc.h:87: testbits
// against WHITEBITS — a live unmarked object wears the current white; one
// that missed this cycle's marking wears the stale other white).
func IsWhite(h *Header) bool { return h.Marked&(White0Bit|White1Bit) != 0 }

// IsGray reports the neither-white-nor-black state (official isgray,
// lgc.h:89-90: gray is the negative space of the color bits).
func IsGray(h *Header) bool { return h.Marked&(White0Bit|White1Bit|BlackBit) == 0 }

// IsDeadm reports the official isdeadm(ow, marked) test (lgc.h:95): the
// object wore the OTHER white bit when the cycle flipped, so nothing
// reachable referenced it this cycle. sweeplist's dead test (lgc.c:837).
func IsDeadm(marked, otherWhite byte) bool { return marked&otherWhite != 0 }

// SetGray clears the color bits (the official set2gray state: neither white
// nor black — gray is the negative space, exactly as in lgc.h; lgc.c:75).
// Age bits survive (GC-004's age discipline).
func SetGray(h *Header) { h.Marked &^= maskColor }

// SetBlack recolors to black, preserving the age bits. This is the official
// set2black verbatim (lgc.c:79-80: `(marked & ~WHITEBITS) | BLACKBIT`) —
// the white-bit clear is load-bearing: a string blackened straight from
// white (reallymarkobject's leaf shortcut, lgc.c:301) keeps its current
// white bit otherwise, and after the atomic flip that stale bit IS the
// otherwhite, so sweeplist's isdeadm (lgc.h:95) would free the object even
// though it was marked. propagatemark's nw2black (lgc.h:99-100) adds the
// debug check that the object was not white — structurally guaranteed here
// because only gray or white objects reach a blackening (gray carries no
// color bits, so the clear is a no-op on the gray-list pop path).
func SetBlack(h *Header) { h.Marked = (h.Marked &^ (White0Bit | White1Bit)) | BlackBit }

// SetWhite recolors to the given white pattern, clearing ONLY the color
// bits (the official makewhite, lgc.c:71-72 — age survives). Used by
// luaC_barrier_'s sweep-phase demotion and by Link's birth color. The
// sweeplist survivor recolor is a DIFFERENT operation (maskgcbits: color +
// age cleared) — see SweepList.
func SetWhite(h *Header, white byte) { h.Marked = (h.Marked &^ maskColor) | white }

// Age returns the generation age bits (official getage; consumed by GC-004).
func Age(h *Header) byte { return h.Marked & AgeBits }

// SetAge writes the generation age bits (official setage, lgc.h:104; GC-004).
func SetAge(h *Header, age byte) { h.Marked = (h.Marked &^ AgeBits) | (age & AgeBits) }

// ChangeAge mirrors changeage (lgc.h:105-108): the xor caliber flips exactly
// the age bits from one code to another (`marked ^= from^to`). The official
// wraps a check_exp(getage(o) == from) debug precondition — the callers
// (markold, correctgraylist, genlink, barrierForward's G_OLD0 aging) all
// establish the "from" age at their call sites.
func ChangeAge(h *Header, from, to byte) { h.Marked ^= (from ^ to) }

// IsOld mirrors the isold macro (lgc.h:120): an age above G_SURVIVAL —
// G_OLD0 ("marked old by the frw. barrier in this cycle"), G_OLD1, G_OLD,
// G_TOUCHED1 and G_TOUCHED2 all count. The generational engine's watch
// lists, the forward barrier's G_OLD0 aging and barrierBackward's
// G_TOUCHED1 marking all gate on it.
func IsOld(h *Header) bool { return Age(h) > GSurvival }

// IsFinalized reports the FINALIZEDBIT (official tofinalize, lgc.h:92): the
// object is on the finobj/tobefnz chain, marked for finalization. Set by
// luaC_checkfinalizer (lgc.c:1043) and reset by udata2finalize (lgc.c:896,
// "object is normal again"). The bit lives OUTSIDE maskColor/maskGCBits, so
// every recolor (SetWhite/SetBlack/SetGray, the sweeplist survivor recolor)
// preserves it across a collection cycle.
func IsFinalized(h *Header) bool { return h.Marked&FinalizedBit != 0 }

// SetFinalized sets the FINALIZEDBIT (official l_setbit(o->marked,
// FINALIZEDBIT), lgc.c:1043).
func SetFinalized(h *Header) { h.Marked |= FinalizedBit }

// ResetFinalized clears the FINALIZEDBIT (official resetbit(o->marked,
// FINALIZEDBIT), lgc.c:896 — udata2finalize makes the object "normal" again).
func ResetFinalized(h *Header) { h.Marked &^= FinalizedBit }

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
// luaE_setdebt (lstate.c:89-96, verbatim): VOID return; `g->totalbytes =
// tb - debt; g->GCdebt = debt` so gettotalbytes is unchanged. The
// underflow clamp is mirrored verbatim (lstate.c:92-93): a debt below
// tb - MaxLMEM is raised to tb - MaxLMEM so totalbytes never exceeds
// MaxLMEM (the official keeps totalbytes == MAX_LMEM at the clamp).
func (l *Ledger) SetDebt(debt int64) {
	tb := l.Total()
	debt = max(debt, tb-MaxLMEM) // will make 'totalbytes == MAX_LMEM'
	l.TotalBytes = tb - debt
	l.GCDebt = debt
}

// Group is the per-group GC state — the official global_State's GC fields
// (lstate.h: allgc, currentwhite, the accounting block; GC-002 adds the
// incremental engine control block: the gray lists, the state machine and
// the parameters). One Group is shared by every thread of a lua_State
// group (the official G(L) is shared across coroutines: lua_newthread
// inherits the creator's global_State, lstate.c); golua54 mirrors that with
// State.gc inherited through NewThread.
//
// CurWhite is the current white bit pattern (WHITE0BIT or WHITE1BIT):
// registered objects are born wearing it (official luaC_white(g)); the
// atomic phase flips it at the end of marking (official currentwhite =
// otherwhite(g), lgc.c:1566), so the two whites alternate cycle by cycle.
type Group struct {
	AllGC    *Header // chain head (g->allgc, lgc.c:264)
	CurWhite byte    // born-white pattern (WHITE0Bit/White1Bit)
	Ledger   Ledger

	// --- SEC-002: group-wide resource caps (ADR-0010's restricted-mode
	// budgets; configured by runtime.ApplyLimits on the main thread and
	// inherited by every thread through the shared group — the same
	// inheritance as the Ledger and the budget cell) ---

	// MemLimit is the cumulative memory budget in bytes
	// (Limits.MemoryBudget; 0 = off). The counter is memAlloc: charged at
	// every Link event (eager creation and the lazy net alike) plus the
	// table-growth deltas Link does not see. The runtime's allocation
	// chokepoints probe the projection before committing the memory.
	MemLimit int64
	// TableNodeLimit caps the node count of a single table
	// (Limits.MaxTableNodes; 0 = off) — the logical node total
	// len(array) + len(hkeys). The table package enforces it at the
	// growth chokepoints (growFor/setHash) before the allocation.
	TableNodeLimit int64
	// memAlloc is the cumulative charged bytes. It NEVER decreases: the
	// budget bounds total allocation work, so GC reclamation does not
	// restore capacity — the exhaustion is persistent exactly like the
	// instruction countdown (a host that needs more mints a fresh State).
	memAlloc int64

	// --- GC-002: incremental engine control (the official global_State
	// GC block, lstate.h:394-425 region; verbatim field-for-field) ---

	// Gray is the propagate worklist head (g->gray, lgc.h:20-22: every
	// gray object must be on a gray list so it is visited again before
	// the cycle finishes).
	Gray *Header
	// Grayagain queues objects that must be RE-visited in the atomic
	// phase: every thread traversed during GCSpropagate (traversethread's
	// re-visit rule, lgc.c:636-637 — "the thread can still be modified
	// before the end of the cycle") and every black parent a backward
	// barrier grayed (luaC_barrierback_, lgc.c:230-240).
	Grayagain *Header
	// Weak/AllWeak/Ephemeron are the weak-table lists (g->weak, g->allweak,
	// g->ephemeron; lgc.h:24-30, GC-005). A weak table traversed during
	// GCSpropagate/atomic links itself onto one of them according to what
	// the atomic phase must still do with it (traversetable's dispatch,
	// lgc.c:542-567):
	//   - Weak:       weak-VALUE tables that may hold white values —
	//                 clearbyvalues sweeps their values in atomic.
	//   - AllWeak:    BOTH-weak ('k'+'v') tables — clearbyvalues AND
	//                 clearbykeys run on them ("must clear collected
	//                 entries", lgc.c:560-563).
	//   - Ephemeron:  weak-KEY tables whose values must be re-propagated
	//                 ("have to propagate again", lgc.c:508-511); the
	//                 convergeephemerons fixpoint walks them.
	// All three are gray lists (they ride Header.Gray) and are coalesced
	// into grayagain by correctgraylists (lgc.c:1208-1217) after a
	// generational sweep. Structurally nil until the first weak table is
	// traversed; cleargraylists (lgc.c:394-397) resets them on restart.
	Weak      *Header
	AllWeak   *Header
	Ephemeron *Header
	// Finobj/Tobefnz are the finalizer lists (g->finobj, g->tobefnz;
	// GC-006, lstate.h:278/284). Finobj chains every collectable object
	// marked for finalization (luaC_checkfinalizer links it head-first);
	// Tobefnz chains the objects awaiting a __gc call this cycle
	// (separatetobefnz appends them tail, GCTM/udata2finalize pops the head).
	// Both are nil until the first finalizable object is registered.
	Finobj  *Header
	Tobefnz *Header
	// FinobjSurv/FinobjOld1/FinobjRold are the finobj generation boundaries
	// (g->finobjsur/finobjold1/finobjrold, lstate.h:291-293; GC-006) — the
	// finobj list's mirror of the allgc nursery/survival/old1/reallyold
	// regions. They exist only in generational mode: youngcollection's
	// markold(finobj, finobjrold) + the two sweepgen passes rotate them,
	// atomic2Gen collapses them onto the finobj head, and enterinc nils them.
	// In incremental mode finobjold1 is NULL, so separatetobefnz walks the
	// whole finobj list (lgc.c:983). Structurally nil in incremental mode.
	FinobjSurv *Header
	FinobjOld1 *Header
	FinobjRold *Header
	// Warnf/UdWarn are the warning channel (g->warnf/ud_warn, lstate.h;
	// GC-006): luaE_warning (lstate.c:431-435) dispatches every message part
	// through Warnf when non-nil. A nil Warnf is the official warnfoff
	// default (luaL_newstate lauxlib.c:1121-1128): runtime.Warn's nil arm
	// consumes the "@off"/"@on" control messages and drops the rest. The
	// warnfoff/warnfon/warnfcont protocol + lua_setwarnf (SetWarnFunction) +
	// the `warn` library function landed with STD-001; the CLI -W flag
	// (lua.c:367) is a Phase 10 registration.
	Warnf  func(ud any, msg string, tocont bool)
	UdWarn any
	// SweepGC is the sweep resume slot (g->sweepgc): the official holds a
	// GCObject** (the address of the Next field where the next unvisited
	// object sits); Go mirrors the slot as **Header (field addresses are
	// legal Go values). nil is the DONE state — sweeplist returns NULL at
	// end-of-list (lgc.c:848), which is how sweepstep detects "sweep
	// finished, transition to the next list".
	SweepGC **Header
	// GcState is the nine-state machine position (GCS* constants above).
	GcState int
	// GcKind selects the collector (KGCInc/KGCGen; GC-004 adds the
	// generational engine). isdecGCmodegen also consults LastAtomic
	// (lgc.h:149) — GC-002 keeps it zero, so the incremental path always
	// runs.
	GcKind int
	// GcStp gates the collector (0 = running; GcStpUsr/GcStpGc/GcStpCls
	// stop codes). newstate starts at GcStpGc and the state construction
	// clears it (the f_luaopen mirror, lstate.c:244).
	GcStp int
	// GcStopEm mirrors gcstopem (lgc.c:1592-1648): shape-only in GC-002 —
	// the official flag blocks emergency collections while collecting,
	// and Go's allocation-failure model has no OOM-retry emergency path.
	GcStopEm bool
	// GcEmergency mirrors gcemergency (luaC_fullgc's flag, lgc.c:1738):
	// shapes the finalizer-run and stack-shrink arms (GC-006 / KI-017) —
	// inert until those land.
	GcEmergency bool
	// GCestimate is the official GCestimate (lgc.c:1613): the total at
	// the atomic phase's entry, adjusted by every sweepstep's debt delta
	// (lgc.c:1578). setpause's threshold derives from it.
	GCestimate int64
	// GcPause/GcStepMul store the official parameters DIVIDED BY 4 in a
	// byte (setgcparam, lgc.h:136 — "to allow a maximum value up to 1023"):
	// newstate stores 200/4 and 100/4 (LUAI_GCPAUSE/LUAI_GCMUL, lgc.h:129/
	// 138); GetPause/GetStepMul apply the ×4 (getgcparam, lgc.h:135).
	GcPause   byte
	GcStepMul byte
	// GcStepSize is the official gcstepsize (LUAI_GCSTEPSIZE=13, lgc.h:141
	// — "how much to allocate before next GC step (log2)"): stored raw (a
	// log2 shift amount, not ÷4'd).
	GcStepSize byte
	// LastAtomic is the official lastatomic (lgc.h:147-149; GC-004): the
	// traversed-object count of the last major collection. Non-zero means
	// the last collection was "bad" — isdecGCmodegen stays true while it is
	// set, keeping the collector on the temporary incremental excursion
	// (stepgenfull/genstep, lgc.c:1406-1470) until a "good" collection
	// returns it to generational mode.
	LastAtomic int64

	// --- GC-004: generational engine control (the official global_State's
	// generation list boundaries, lstate.h:38-62 + 287-292, read verbatim
	// 2026-12-15). The allgc chain is segmented by these boundary pointers:
	//
	//	'allgc' -> 'Survival': new objects (the nursery)
	//	'Survival' -> 'Old1': objects that survived one collection
	//	'Old1' -> 'ReallyOld': became old in the last collection
	//	'ReallyOld' -> nil: old for more than one cycle
	//
	// FirstOld1 marks the first OLD1 object ("no OLD1 objects before this
	// point; there can be all kinds after"), vs Old1 ("no objects younger
	// than OLD1 after this point") — the markold restart range (lgc.c:
	// 1222-1233). The finobj generation boundaries (finobjsur/finobjold1/
	// finobjrold) arrive with GC-006 (finalizers); today the finobj/tobefnz
	// lists are structurally nil and their generational passes are no-ops.
	GenMinorMul byte    // stored RAW (lstate.c:413: genminormul = LUAI_GENMINORMUL — no ÷4)
	GenMajorMul byte    // stored ÷4 (setgcparam(genmajormul, LUAI_GENMAJORMUL=100) -> 25)
	Survival    *Header // start of objects that survived one collection
	Old1        *Header // start of OLD1 objects
	ReallyOld   *Header // objects old for more than one cycle ("really old")
	FirstOld1   *Header // first OLD1 object in the list (if any)

	// --- STD-002: the per-type default metatable slot (the official
	// global_State.mt array, lstate.h:299 "Table *mt[LUA_NUMTYPES]") ---
	//
	// StringMeta mirrors G(L)->mt[LUA_TSTRING]: the default metatable for
	// the string type, installed by the string library's createmetatable
	// (lstrlib.c:1851-1862) at luaopen_string time through lua_setmetatable's
	// default arm (lapi.c:962-965: G(L)->mt[ttype(obj)] = mt — strings carry
	// no per-object metatable, the slot is type-global). Readers: lua_getmetatable
	// (lapi.c:788-790 default arm), luaT_gettmbyobj (ltm.c:71-84 default arm)
	// and luaL_getmetafield (lauxlib.c). The atomic phase marks it (markmt,
	// lgc.c:335-339, called at :1541 — "global metatables may be changed by
	// API"). The gc package is a LEAF (it imports nothing from the project),
	// so the slot is typed `any` with the `any`-typed host fields above as
	// precedent: runtime owns the typed view (State.StringMetatable /
	// SetStringMetatable, *table.Table) and atomicPhase's markmt arm marks
	// it. nil until the string library installs the metatable; the official's
	// table/userdata slots of mt[] arrive with their libraries (tables carry
	// per-object metatables traversed by traversetable; userdata is ahead).
	StringMeta any

	// --- STD-006: the registry table (the official g->l_registry, lstate.h:262
	// "TValue l_registry") ---
	//
	// Registry mirrors G(L)->l_registry: the per-group root table created by
	// init_registry (lstate.c:221-230) with its predefined array slots
	// (LUA_RIDX_MAINTHREAD=1 -> the main thread object, LUA_RIDX_GLOBALS=2 ->
	// the global table; lua.h:84-86). It is a GC root marked in atomicPhase
	// (lgc.c:1540 markvalue(g, &g->l_registry)) and restartCollection
	// (lgc.c:406). The loadlib string keys "_LOADED", "_PRELOAD", "_CLIBS" and
	// the "LUA_NOENV" boolean live here (loadlib.c:53/278/603/651/727). The gc
	// package is a LEAF (imports nothing from the project), so the slot is
	// typed `any` with the StringMeta precedent: runtime owns the typed view
	// (State.Registry / Globals / SetGlobals, *table.Table). nil until the main
	// thread's newState builds it (coroutines inherit the shared group).
	Registry any
}

// NewGroup returns a group with the official newstate initial values
// (lstate.c:380-413, verbatim 2026-12-15): the white phase, the state
// machine at GCSpause, the incremental kind, the construction-time stop
// (GcStpGc — the state construction clears it once fully built, the
// f_luaopen mirror), the three parameters at their LUAI defaults
// (gcpause=200, gcstepmul=100 stored ÷4; gcstepsize=13 raw) and the two
// generational multipliers (genminormul=20 RAW, lstate.c:413 — no ÷4;
// genmajormul=100 stored ÷4 -> 25, lstate.c:412).
//
// The starting white phase is not observable (only the alternation is);
// WHITE0BIT is the reference's starting value.
func NewGroup() *Group {
	return &Group{
		CurWhite:    White0Bit,
		GcState:     GCSpause,
		GcKind:      KGCInc,
		GcStp:       GcStpGc,
		GcPause:     200 / 4, // setgcparam(gcpause, LUAI_GCPAUSE)
		GcStepMul:   100 / 4, // setgcparam(gcstepmul, LUAI_GCMUL)
		GcStepSize:  13,      // LUAI_GCSTEPSIZE
		GenMinorMul: 20,      // LUAI_GENMINORMUL (raw; lstate.c:413)
		GenMajorMul: 100 / 4, // setgcparam(genmajormul, LUAI_GENMAJORMUL)
	}
}

// GetPause/GetStepMul mirror getgcparam (lgc.h:135: the stored byte ×4).
func (g *Group) GetPause() int   { return int(g.GcPause) * 4 }
func (g *Group) GetStepMul() int { return int(g.GcStepMul) * 4 }

// SetPause/SetStepMul mirror setgcparam (lgc.h:136: the value ÷4 into the
// lu_byte field — lstate.h:273-274; "some gc parameters are stored
// divided by 4 to allow a maximum value up to 1023 in a 'lu_byte'",
// lgc.h:131-134). The official does NO range validation — values beyond
// the byte silently wrap (probe cg03: setpause(5000) stores 1250 -> byte
// 226 -> reads back 904; setpause(-100) stores -25 -> byte 231 -> 924),
// and GC-003's collectgarbage mirror consumes these verbatim (the
// (int) 32-bit cast lands at the va_arg/optInteger boundary, not here).
// They return nothing, like the official macro; the "previous value"
// reporting reads GetPause/GetStepMul before calling.
func (g *Group) SetPause(v int)   { g.GcPause = byte(v / 4) }
func (g *Group) SetStepMul(v int) { g.GcStepMul = byte(v / 4) }

// GcRunning mirrors the gcrunning macro (lgc.h:158: gcstp == 0).
func (g *Group) GcRunning() bool { return g.GcStp == 0 }

// IsDecGCmodeGen mirrors isdecGCmodegen (lgc.h:149): the generational kind
// OR a non-zero lastatomic — "while in generational mode, the collector can
// go temporarily to incremental mode" after a bad major collection, and the
// lastatomic count is what signals that excursion (lgc.c's stepgenfull
// comment). luaC_step and the mode-name formulas dispatch on it.
func (g *Group) IsDecGCmodeGen() bool {
	return g.GcKind == KGCGen || g.LastAtomic != 0
}

// GetMajorMul mirrors getgcparam(genmajormul) (lgc.h:135: stored ÷4, read
// ×4 — lgc.h:131-134 "to allow a maximum value up to 1023 in a lu_byte").
// genminormul has NO such pair: setminordebt reads the raw field (lgc.c:
// 1322-1324), and the C API stores it raw (lapi.c:1203).
func (g *Group) GetMajorMul() int { return int(g.GenMajorMul) * 4 }

// SetGenMajorMul mirrors setgcparam(genmajormul, v) (lgc.h:136: the value
// ÷4 into the lu_byte field — lapi.c:1205; no range validation, values
// beyond the byte wrap exactly like the official's).
func (g *Group) SetGenMajorMul(v int) { g.GenMajorMul = byte(v / 4) }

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
//
// SEC-002: every Link event charges its size to the cumulative memory
// counter (memAlloc) — the ADR-0004 estimate caliber of the memory
// budget. Link cannot raise (the lazy net runs inside the collector), so
// the enforcement is a probe at the runtime's user-driven allocation
// chokepoints; the charge here keeps the counter honest for every path,
// and the next probe sees it.
func (g *Group) Link(h *Header, size int, owner any) {
	SetWhite(h, g.CurWhite)
	h.Next = g.AllGC
	g.AllGC = h
	h.Size = size
	h.Owner = owner
	h.linked = true
	g.Ledger.Add(size)
	g.memAlloc += int64(size)
}

// MemoryUsed returns the cumulative charged bytes (memAlloc — the
// ADR-0004 estimate caliber: every Link event plus the table-growth
// deltas; never decreased by reclamation).
func (g *Group) MemoryUsed() int64 { return g.memAlloc }

// ChargeMemory adds delta to the cumulative allocation counter — the
// table-growth deltas (growFor/setHash) that the Link path does not see.
// Callers probe MemLimit before charging (the table package raises its
// own table.Error channel; Link-time charges need no probe — they ride
// the next chokepoint's projection).
func (g *Group) ChargeMemory(delta int64) { g.memAlloc += delta }

// SweepList is the official sweeplist verbatim in Go (lgc.c:828-849, read
// 2026-12-15): sweep at most `count` objects from the resume slot `pp`,
// where a dead object is one wearing the OTHER white bit (IsDeadm); dead →
// onDead hook (the freeobj carrier destructor: thread upvalue closing now,
// finalizer runs with GC-006) then splice out + de-account + drop the
// carrier reference; survivors take the official recolor
// `(marked & ~maskgcbits) | white` — color AND age cleared, so the
// generation age resets to G_NEW (lgc.c:842). The scanned count includes
// dead and alive entries alike (official *countout = i, lgc.c:847). After
// a dead splice the walk does NOT advance (the spliced-in successor now
// sits at the same slot), exactly like the official `*p = curr->next`
// without moving p.
//
// The return mirrors lgc.c:848: nil when the slot reached end-of-chain
// (the DONE state — sweepstep's state-transition trigger), otherwise the
// (possibly advanced) resume slot. Go stores the slot as **Header because
// field addresses (&g.AllGC, &curr.Next) are legal values — the official
// GCObject** has no unsafe counterpart here.
func (g *Group) SweepList(pp **Header, count int, onDead func(h *Header)) (**Header, int) {
	ow := OtherWhite(g.CurWhite)
	white := g.CurWhite
	i := 0
	for *pp != nil && i < count {
		curr := *pp
		marked := curr.Marked
		if IsDeadm(marked, ow) { // isdeadm(ow, marked)
			if onDead != nil {
				onDead(curr) // freeobj's carrier destructor
			}
			*pp = curr.Next // remove from list (p does NOT advance)
			curr.Next = nil
			curr.linked = false
			g.Ledger.Del(curr.Size)
			curr.Size = 0
			curr.Owner = nil // drop the last chain reference (Go GC reclaims)
		} else { // change mark to 'white' — maskgcbits: color AND age cleared
			curr.Marked = (marked &^ maskGCBits) | white
			pp = &curr.Next // go to next element
		}
		i++
	}
	if *pp == nil {
		return nil, i // list finished (lgc.c:848's NULL)
	}
	return pp, i
}

// nextAge is the official sweepgen age-transition table verbatim (lgc.c:
// 1124-1132): indexed by the current age, it gives the age after a minor
// collection's sweep. G_TOUCHED1/G_TOUCHED2 do NOT advance here — those old
// objects are usually not swept in the nursery walk; correctgraylist advances
// them (lgc.c's sweepgen comment).
var nextAge = [7]byte{
	GSurvival, // from G_NEW
	GOld1,     // from G_SURVIVAL
	GOld1,     // from G_OLD0
	GOld,      // from G_OLD1
	GOld,      // from G_OLD (do not change)
	GTouched1, // from G_TOUCHED1 (do not change)
	GTouched2, // from G_TOUCHED2 (do not change)
}

// SweepGen mirrors sweepgen (lgc.c:1119-1152, read verbatim 2026-12-15):
// the generational sweep — delete dead objects, advance the ages of the
// survivors and recolor the new ones back to white. The dead test here is
// plain iswhite (NOT SweepList's isdeadm): the generational collection is
// not incremental, so no "new white" objects exist during the sweep and any
// white object is dead (the official's comment + the assert
// !isold && isdead). Survivors:
//
//   - G_NEW objects go back to white with the age reset: marked =
//     (marked & ~maskgcbits) | G_SURVIVAL | current white (lgc.c:1141-1142);
//   - everything else keeps its color and advances through nextAge; an
//     object that lands on G_OLD1 establishes *pfirstold1 when it is still
//     nil (the markold restart range's head).
//
// The walk runs from the resume slot `pp` until it reaches `limit` (a
// boundary pointer; nil walks to the end of the chain — the tobefnz/finobj
// pass shape). Like SweepList, a dead splice does NOT advance pp. The
// returned slot is where the next region's walk starts (youngcollection's
// rotation reads the first old survivor object through it).
//
// pfirstold1 is the official's out-parameter slot (youngcollection passes
// &g->firstold1 for the allgc walks and a dummy for the finobj lists —
// "no firstold1 optimization for finobj lists", lgc.c:1279); GC-006 wires
// those passes. The extra nil guard deviates from the official's bare
// `while ((curr = *p) != limit)`: the official relies on the boundary
// invariant (limit always sits on the chain), while a stale boundary would
// dereference nil here — golua54 stops gracefully instead.
func (g *Group) SweepGen(pp **Header, limit *Header, pfirstold1 **Header, onDead func(h *Header)) **Header {
	white := g.CurWhite
	for *pp != nil && *pp != limit {
		curr := *pp
		if IsWhite(curr) { // is 'curr' dead?
			if onDead != nil {
				onDead(curr) // freeobj's carrier destructor
			}
			*pp = curr.Next // remove 'curr' from list (p does NOT advance)
			curr.Next = nil
			curr.linked = false
			g.Ledger.Del(curr.Size)
			curr.Size = 0
			curr.Owner = nil // drop the last chain reference (Go GC reclaims)
		} else { // correct mark and age
			if Age(curr) == GNew { // new objects go back to white
				curr.Marked = (curr.Marked &^ maskGCBits) | GSurvival | white
			} else { // all other objects become old, and so keep their color
				next := nextAge[Age(curr)]
				SetAge(curr, next)
				if next == GOld1 && *pfirstold1 == nil {
					*pfirstold1 = curr // first OLD1 object in the list
				}
			}
			pp = &curr.Next // go to next element
		}
	}
	return pp
}

// Whitelist mirrors whitelist (lgc.c:1159-1164): walk the chain making every
// element white AND clearing its age — in incremental mode all objects are
// 'new' all the time (the enterinc reset; GC-004's generational engine
// consumes it via changeMode). maskgcbits clears color AND age; the current
// white is OR'd in.
func (g *Group) Whitelist(p *Header) {
	white := g.CurWhite
	for ; p != nil; p = p.Next {
		p.Marked = (p.Marked &^ maskGCBits) | white
	}
}

// BarrierBackward mirrors the luaC_barrierback chain (lgc.h:182-186
// call-site macros + lgc.c:230-240 luaC_barrierback_, GC-004 verbatim):
// when a BLACK parent takes in a WHITE collectable child, the parent goes
// back to gray and gets re-traversed in the atomic phase — which marks the
// child (the rewalk covers key and value alike; the official fires the
// value barrier at lvm.c:347/lvm.h:110 and the key barrier at ltable.c:717).
//
// The child argument is the child's Header, or nil when the child is not
// collectable (the official iscollectable macro gate). There is NO
// keepinvariant branch here — unlike luaC_barrier_, the backward barrier
// runs in every state: during the sweep phase the grayed parent simply
// survives (gray passes the dead test) and the recolor turns it white, so
// the grayagain link is inert until the next cycle's restartCollection
// clears the lists (lgc.h:23-24: "These lists have no meaning when the
// invariant is not being enforced (e.g., sweep phase)").
//
// The GC-004 age arms (lgc.c:234-240): a G_TOUCHED2 parent is already on
// grayagain from the previous touch ("already in gray list?" — correctgraylist
// leaves TOUCHED2 objects linked while blackening them), so it takes
// set2gray WITHOUT a fresh link; everything else links fresh. An old parent
// (isold — only reachable in generational mode; incremental whitelists every
// age back to G_NEW) is marked G_TOUCHED1 ("touched in current cycle") so
// genlink/correctgraylist know it must be revisited. The official's debug
// assert ((gckind == KGC_GEN) == (isold(o) && getage(o) != G_TOUCHED1))
// holds structurally: a black TOUCHED1 parent skips the isblack gate.
func BarrierBackward(g *Group, parent *Header, child *Header) {
	if parent == nil || !IsBlack(parent) {
		return // macro condition: isblack(p)
	}
	if child == nil || !IsWhite(child) {
		return // macro conditions: iscollectable(v) && iswhite(o)
	}
	if Age(parent) == GTouched2 {
		SetGray(parent) // make it gray to become touched1 (no fresh link)
	} else {
		parent.Gray = g.Grayagain // linkobjgclist(o, g->grayagain)
		g.Grayagain = parent
		SetGray(parent)
	}
	if IsOld(parent) {
		SetAge(parent, GTouched1) // touched in current cycle
	}
}

// Sweep walks the chain and collects — the GC-001 stop-the-world form
// (caller-supplied dead predicate; the closure-based shape GC-001's tests
// pin). GC-002's engine runs SweepList (the official sweeplist verbatim,
// with the maskgcbits recolor); Sweep remains for the tests and GC-007's
// state-close path. Its survivor recolor uses the SetWhite (makewhite)
// caliber — observationally identical to the official while age is inert
// (every object is born G_NEW).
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

// UnlinkAt splices the object at slot *pp out of the chain and de-accounts
// it — the dead-object branch of the official sweeps (freeobj's list splice:
// `*p = curr->next` then the destructor). The runtime's sweep2Old uses it
// because the `linked` flag is package-private; the caller keeps the slot
// position exactly like the official's `**p` walk (the slot then advances or
// terminates the walk).
func (g *Group) UnlinkAt(pp **Header, curr *Header) {
	*pp = curr.Next // remove from list
	curr.Next = nil
	curr.linked = false
	g.Ledger.Del(curr.Size)
	curr.Size = 0
	curr.Owner = nil // drop the last chain reference (Go GC reclaims)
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

// DeleteList frees every chained object up to — but NOT including — limit:
// the state-close teardown of the official deletelist (lgc.c:1502-1508),
// read 2026-12-15. The official walk saves the successor, runs freeobj (the
// per-type carrier destructor, lgc.c:776-808 — for a thread that is
// luaE_freethread's luaF_closeupval, lstate.c:320-327) and steps to the
// successor WITHOUT splicing the list (the allgc head is left dangling —
// harmless because close_state tears the whole state down right after).
//
// golua54 has no manual free (ADR-0004: physical reclamation is the Go GC's
// job), so each object must instead be SPLICED out, de-accounted and
// reference-dropped — otherwise the chain head and the ledger would dangle
// over freed memory and the closed State would pin every freed object's Go
// carrier through its stale chain links. The observable end state therefore
// matches the official (everything before limit gone, the ledger back to its
// baseline) while the chain itself stays clean: after the call g.AllGC ==
// limit (limit == nil frees the whole chain). onDead is the freeobj carrier
// destructor hook (the runtime passes sweepOnDead — a dead thread closes its
// open upvalues before going away), invoked BEFORE the splice exactly like
// the official runs freeobj before stepping to the successor.
func (g *Group) DeleteList(limit *Header, onDead func(h *Header)) {
	p := &g.AllGC
	for *p != nil && *p != limit {
		curr := *p
		if onDead != nil {
			onDead(curr) // freeobj's carrier destructor (lgc.c:1505)
		}
		g.UnlinkAt(p, curr) // splice out + de-account + drop the carrier ref
		// UnlinkAt set *p = curr.Next, so p now addresses the successor
		// slot and the loop re-reads it — the official's `p = next` step.
	}
}
