// Package table implements the Lua 5.4 table object (ADR-0003): an
// array+hash hybrid with the official 5.4.9 behavioral contract, verified
// against the reference implementation (ltable.c study + probes p26-p33).
//
// Layout (Go-ized, unobservable per ADR-0003 — behavior is the contract):
//
//   - The array part is a slice whose length is always a power of two (or
//     zero); slot i holds integer key i+1 and holes are allowed. Array
//     sizing mirrors the official computesizes: live integer keys are
//     counted per power-of-two range (nums, maintained incrementally),
//     and an integer key that does not fit the current array triggers the
//     official optimal-size computation over all live keys plus itself.
//     The official rehashes only when its hash part runs out of free
//     nodes; recomputing on every non-fitting insertion yields the same
//     sizes at O(64) per trigger instead of O(n), and the stale official
//     arrays are never larger than the fresh optimum, so the layouts stay
//     behaviorally equivalent (probe p33: powers-of-two keys keep the
//     official array at 4 — the sizing must not run away).
//   - The hash part keeps insertion-ordered live and dead entries in
//     parallel slices plus a key->index map, giving O(1) Get/Set and O(1)
//     Next() resumption. Dead entries (key retained, value nil) mirror the
//     official luaH_finishset node retention, which is what makes
//     deleting the current key during pairs() traversal legal.
//   - Invariant: integer keys stored in the hash part are all greater
//     than the array length (official luaH_getint relies on the same
//     invariant).
//
// The package implements RAW operations only (no metamethod dispatch);
// __index/__newindex/__len/__pairs belong to the runtime/VM layer
// (luaV_finishget/luaV_finishset, Phase 4/5). Metatable storage lives
// here. Weak-table modes and ephemerons are reserved (flags field) for
// the GC layer (Phase 7, ADR-0003/ADR-0004).
//
// Documented deviations from the official implementation (see
// docs/KNOWN_ISSUES.md):
//
//   - The array never shrinks (official luaH_resize shrinking is an
//     allocation optimization with no observable effect).
//   - Dead hash entries are purged when the array grows (the rehash
//     equivalent). The official purges them when the hash part runs out
//     of free nodes, which is layout- and history-dependent; next() with
//     a deleted key is outside the manual's documented contract either
//     way (KI-012).
//   - "#" replicates the official getn state machine including its alimit
//     border-hint cache, so border selection matches for identical
//     histories; the remaining divergence is that the array never
//     shrinks, so after histories where the official rehash shrinks it
//     (mass deletion then a hash-full rehash) the two may return
//     different valid borders (KI-013).
//   - "table overflow" (official setnodevector at MAXHBITS) is unreachable
//     here: Go maps grow until the runtime refuses. The SEC phase (SEC-002)
//     adds the configurable resource caps this note anticipated: the
//     single-table node ceiling (Limits.MaxTableNodes, enforced at
//     growFor/setHash before the allocation) and the cumulative memory
//     budget (Limits.MemoryBudget, charged at the growth deltas) —
//     registered in docs/compatibility/security.md (KI-014 closed).
package table

import (
	"math"
	"math/bits"

	"github.com/huism/golua54/internal/gc"
	"github.com/huism/golua54/internal/value"
)

// GC size estimates for a table object (GC-001, design D in
// docs/TASKS.md): the official sizetable counts the header, the array part
// (allocsizenode... ltable.c) and the hash node vector; golua54 estimates
// from its own layout — every constant is a documented Go struct-size
// estimate, not a measurement (the absolute count caliber is registered for
// GC-007; relative deltas are what GC-001's tests assert).
const (
	tableStructBase = 320                      // Table struct: slices 3*24 + map 8 + nums 200 + scalars
	valueSize       = 32                       // value.Value: tag+pad 8 + int 8 + float 8 + object ptr 8
	keySize         = 48                       // key: tag+pad 8 + int 8 + float 8 + string 16 + object 8
	hashEntrySize   = keySize + valueSize + 64 // entry + hpos map slot estimate
)

// GCSize returns the estimated accounting size of this table's object
// (official luaH_resize/sizetable caliber, Go-ized estimates). Called by
// Wrap/Join when the object is chained into the group allgc.
func (t *Table) GCSize() int {
	size := gc.SizeObjectBase + tableStructBase
	size += cap(t.array) * valueSize
	size += len(t.hkeys) * hashEntrySize
	if t.hpos != nil {
		size += 64 // map header estimate
	}
	return size
}

// maxArrayCap bounds the array part length. The official bound is
// memory-driven (MAXASIZE via luaM_limitN); this cap keeps a single
// pathological table from allocating unbounded Go memory in DEFAULT mode
// (no budget configured). Reaching it requires ~2^24 densely packed
// integer keys (512 MB of slots), comparable to the official
// memory-limited behavior. The SEC-002 node ceiling (Limits.
// MaxTableNodes) layers below it in restricted mode and fires first; the
// internal ceiling stays unconditional beyond 2^24 (registered in
// docs/compatibility/security.md).
const maxArrayCap = int64(1) << 24

// EmptyGCSize returns the estimated accounting size of a freshly created
// empty table — the GCSize caliber at zero entries (object base + struct
// estimate). The VM's OP_NEWTABLE memory probe (SEC-002) uses it as the
// projection estimate before table.New commits the allocation.
func EmptyGCSize() int { return gc.SizeObjectBase + tableStructBase }

// numsRanges is the number of power-of-two key ranges tracked in nums:
// ranges 0..24 cover the array-eligible keys 1..2^24 (= maxArrayCap),
// mirroring the official nums[MAXABITS+1] / countint bookkeeping.
const numsRanges = 25

// Error is a table-operation error carrying the official Lua message text.
// The runtime layer turns these into protected-call errors with source
// positions (the luaG_runerror sites), exactly as it does for
// value.OpError.
type Error struct {
	Msg string
}

// Error implements the error interface.
func (e *Error) Error() string { return e.Msg }

// Table is a Lua table (ADR-0003). The zero value is not usable; create
// tables with New. Tables are not safe for concurrent use (mirroring the
// official single-threaded-per-state model).
type Table struct {
	// array holds integer keys 1..len(array); its length is always a
	// power of two (or zero) and holes are allowed. It never shrinks.
	array []value.Value

	// Hash part: hkeys/hvals are parallel slices in insertion order;
	// hvals[i].IsNil() marks a dead entry (key retained, value cleared —
	// official node-retention semantics). hpos maps each key (live or
	// dead) to its index for O(1) Next() resumption. Integer keys stored
	// here are all > len(array) (invariant).
	hkeys []key
	hvals []value.Value
	hpos  map[key]int // lazily created; nil while the hash part is empty

	// hkeysObj is parallel to hkeys and retains the key value's birth
	// object for string keys (GC-009): the official node holds the TString
	// itself, so iscleared's string arm (lgc.c:186-193) marks it on every
	// key-reading path — golua54 stores keyStr by content (the key struct
	// stays map-comparable, key.go), so the object rides this slice.
	// nil for non-string keys and for slots whose entry died (the marking
	// paths skip dead entries; a rehash purges both together). The slot is
	// written only when a NEW slot is appended: an overwrite keeps the
	// first key's object exactly like the official node-key retention
	// (luaH_finishset updates the value, never the key pointer).
	hkeysObj []*value.Object

	// nums[i] counts live integer keys k in (2^(i-1), 2^i] with
	// 1 <= k <= maxArrayCap — the official countint/nums bookkeeping,
	// maintained incrementally so computesizesOpt is O(len(nums)) instead
	// of a full key scan. Keys outside [1, maxArrayCap] are never counted
	// (official arrayindex excludes them) and live in the hash part only.
	nums [numsRanges]int64

	// alimit/alimitReal replicate the official array-size hint state
	// (t->alimit + the BITRAS "not real size" flag): alimit is the real
	// array size when alimitReal, otherwise a cached border hint below the
	// real size. luaH_getn consults and updates it (ltable.c getn), and it
	// selects which valid border "#" returns for tables with holes, so it
	// is replicated for border fidelity (see Len and KI-013). Invariant:
	// alimit <= len(array); realAsize() <= len(array) always.
	alimit int64
	// alimitReal mirrors isrealasize(t) (the BITRAS flag inverted).
	alimitReal bool

	// obj is the single value.Object wrapping this table, created lazily
	// by Wrap. The ADR-0002 invariant (one object per Lua object) makes
	// object pointers valid reference-key identity.
	obj *value.Object

	// mt is the metatable (storage only in Phase 3; dispatch lives in the
	// runtime/VM layer).
	mt *Table

	// flags reserves the weak-key/weak-value/ephemeron mode bits for the
	// GC layer (Phase 7, ADR-0003/ADR-0004). Always zero so far; no weak
	// semantics are implemented yet.
	flags uint8

	// gc is the group this table belongs to for GC purposes (GC-001), set
	// by Join when the table enters a Lua context (the VM's OP_NEWTABLE,
	// the harness). A nil gc means host-owned: the table's object is not
	// chained at Wrap time and reclamation falls to the Go GC (registered
	// deviation). Child registration is NOT eager here in GC-001: the
	// collector's lazy net chains children on first traversal with correct
	// per-kind sizing (eager child chaining arrives with GC-005, where
	// weak-table dead-key detection requires it — see docs/TASKS.md GC-001).
	gc *gc.Group
}

// Join binds the table to a GC group (GC-001): from now on the table's
// object is chained into the group's allgc when created (Wrap), and the
// collector can reach its contents. Joining an already-wrapped table chains
// its existing object immediately. The official analog is every table being
// born into g->allgc (luaH_new -> luaC_newobj, ltable.c); golua54 chains at
// the Lua-context boundary because table.New is a pure constructor.
func (t *Table) Join(g *gc.Group) {
	t.gc = g
	if t.obj != nil {
		g.Link(&t.obj.GC, t.GCSize(), t.obj)
	}
}

// barrierBackward fires the official write barrier for a table store (the
// luaC_barrierback chain: lgc.h:182-186 macro conditions + lgc.c:230-240
// luaC_barrierback_): when a BLACK parent table takes in a WHITE
// collectable child, the parent is grayed and queued on grayagain so the
// atomic phase re-traverses it — the rewalk marks key and value alike.
// The official fires the VALUE barrier at every store site (luaV_
// finishfastset lvm.h:110, luaV_finishset lvm.c:347, OP_SETLIST lvm.c:
// 1873) and the KEY barrier inside luaH_newkey (ltable.c:717); golua54
// concentrates them here because every VM and host write path funnels
// through Set/SetList/setHash.
//
// No-op for host-owned tables (no group) or unwrapped/unchained objects
// (invisible to Lua-level collection — reclamation falls to the Go GC,
// design D). A nil child is not collectable and skips (the macro's
// iscollectable gate).
func (t *Table) barrierBackward(child value.Value) {
	if t.gc == nil || t.obj == nil || !t.obj.GC.IsLinked() {
		return
	}
	var ch *gc.Header
	if o := child.Object(); o != nil {
		ch = &o.GC
	}
	gc.BarrierBackward(t.gc, &t.obj.GC, ch)
}

// GCAccounted reports whether this table's object is chained into a group
// (diagnostics and tests).
func (t *Table) GCAccounted() bool { return t.obj != nil && t.obj.GC.IsLinked() }

// --- GC-005: weak-table traversal + clearing support -------------------------
//
// The official weak-table machinery (traverseweakvalue / traverseephemeron /
// clearbyvalues / clearbykeys, lgc.c:446-766) distinguishes the array part
// from the hash part and colors keys/values by GC-object liveness — concerns
// that live in internal/runtime (it owns the Header color model). The table
// package owns the STORAGE, so it exposes exactly the iteration and mutation
// the runtime's weak arms need, and nothing more:
//
//   - 5.4.9 Tables carry NO weak bits (lobject.h:737-747 — `flags` is the
//     TM-absence cache, bit 7 is BITRAS); weakness is derived from the
//     metatable's __mode per traversal (traversetable, lgc.c:542-567). The
//     `flags` field above therefore stays zero (the GC-005 task row's
//     "table flags weak 位激活" premise is a 5.1-era carryover — corrected).
//   - Only REFERENCE-kind keys/values are collectable. Integer/float/bool
//     keys are never collectable; string keys are content-stored (keyStr —
//     golua54 has no per-node string object, TD-005(3)), so the runtime's
//     whiteness predicates see a reference object or nothing.

// ArrayLen returns the array part's slot count. This is the official
// luaH_realasize caliber (clearbyvalues/traverseephemeron array bound) and
// serves traverseweakvalue's hasclears hint ("if there is array part, assume
// it may have white values", lgc.c:451-453 — the official reads h->alimit,
// golua54 reads the real slice length; both mean "array part present").
func (t *Table) ArrayLen() int { return len(t.array) }

// HashLen returns the hash part's slot count (live + dead entries). It feeds
// the runtime's uniform weak-table work estimate (the official traversetable
// returns `1 + alimit + 2*allocsizenode` regardless of arm, lgc.c:565).
func (t *Table) HashLen() int { return len(t.hkeys) }

// ForEachGC walks the table's parts for the runtime's weak-table arms,
// handing it exactly what those arms may see:
//
//   - arrayF, when non-nil, is called for every array slot's VALUE (integer
//     keys are never collectable, so no key is yielded; nil/hole values are
//     yielded and the caller's whiteness check skips them);
//   - hashF, when non-nil, is called for every LIVE hash entry. keyObj is the
//     key's reference object for keyRef keys; for string keys it is the
//     RETAINED birth object (GC-009) yielded only while it is linked — an
//     unlinked bare-Str constant stays invisible to Lua-level collection
//     (the TD-005(2)/(3) caliber, mirroring the official's intern-hit no
//     charge). nil for the other non-collectable keys (int/float/bool).
//     val is the entry value.
//
// Dead hash entries (nil value) are skipped: the official clearkey release of
// a dead entry's key (lgc.c:171-175) is a no-op in golua54 — dead entries are
// never marked, so the key object is swept by the color scheme and physical
// reclamation stays with the Go GC (ADR-0004).
func (t *Table) ForEachGC(arrayF func(v value.Value), hashF func(keyObj *value.Object, val value.Value)) {
	if arrayF != nil {
		for _, v := range t.array {
			arrayF(v)
		}
	}
	if hashF != nil {
		for i := range t.hkeys {
			if t.hvals[i].IsNil() {
				continue // dead entry (node-retained)
			}
			k := &t.hkeys[i]
			var ko *value.Object
			switch k.t {
			case keyRef:
				ko = k.o
			case keyStr:
				// GC-009: the retained key object, gated on IsLinked —
				// the official node holds the TString itself and
				// iscleared's string arm marks it; unlinked constants
				// stay untracked (TD-005(2)/(3)).
				if o := t.hkeysObj[i]; o != nil && o.GC.IsLinked() {
					ko = o
				}
			}
			hashF(ko, t.hvals[i])
		}
	}
}

// ClearValues mirrors clearbyvalues (lgc.c:748-766): every entry whose VALUE
// satisfies cleared (the runtime's iscleared predicate) is set empty, in both
// the array part (luaH_realasize bound) and the hash part. A cleared hash
// entry keeps its key node-retained (the official clearkey(n) that follows an
// emptied value releases the key pointer for C-memory free; golua54's dead
// entries are never marked, so the key object is swept by color and physical
// reclamation stays with Go — ADR-0004). Live-integer-key bookkeeping (nums)
// is decremented for each slot that goes dead, matching SetList/setHash.
// Returns the number of entries cleared.
func (t *Table) ClearValues(cleared func(value.Value) bool) int {
	n := 0
	for i := range t.array {
		v := t.array[i]
		if !v.IsNil() && cleared(v) {
			t.array[i] = value.Nil()
			if t.countsInt(int64(i) + 1) {
				t.nums[ceilLog2(int64(i)+1)]-- // slot goes dead
			}
			n++
		}
	}
	for i := range t.hkeys {
		v := t.hvals[i]
		if v.IsNil() {
			continue // dead entry
		}
		if cleared(v) {
			t.hvals[i] = value.Nil()
			if k := &t.hkeys[i]; k.t == keyInt && t.countsInt(k.i) {
				t.nums[ceilLog2(k.i)]-- // hash integer-key slot goes dead
			}
			n++
		}
		// clearkey no-op: dead entries retain their key node.
	}
	return n
}

// ClearKeys mirrors clearbykeys (lgc.c:729-740): in the HASH part only (the
// array is untouched — integer keys are non-collectable), every live entry
// whose KEY satisfies clearedKey is set empty (the official's setempty(gval)
// on an iscleared key). String keys are never cleared — but iscleared's
// string arm (lgc.c:186-193) MARKS the key as its side effect (GC-009): the
// retained birth object, gated on IsLinked (the official marks the node's
// TString itself; unlinked bare-Str constants stay invisible to Lua-level
// collection — TD-005(2)/(3)). Integer/float/bool keys are never
// collectable (the official's gckeyN yields NULL for them). A cleared entry
// keeps its key node-retained (clearkey no-op, as in ClearValues).
// Returns the number of entries cleared.
func (t *Table) ClearKeys(clearedKey func(value.Value) bool) int {
	n := 0
	for i := range t.hkeys {
		if t.hvals[i].IsNil() {
			continue // dead entry
		}
		k := &t.hkeys[i]
		switch k.t {
		case keyRef:
			if clearedKey(value.Ref(k.o)) {
				t.hvals[i] = value.Nil() // setempty
				n++
			}
		case keyStr:
			// iscleared's string arm: mark (never cleared). The IsLinked
			// gate keeps unlinked constants untracked (TD-005(2)/(3)).
			if o := t.hkeysObj[i]; o != nil && o.GC.IsLinked() {
				clearedKey(value.Ref(o))
			}
		}
		// clearkey no-op: dead entries retain their key node.
	}
	return n
}

// GCGroup returns the GC group this table belongs to, or nil for a host-owned
// table (not chained — Go GC territory). The runtime's eager child-registration
// seam (RegisterTableStore/RegisterTableSetList) gates on it: only a grouped
// table's reference children are chained eagerly so weak-table dead-key
// detection sees a meaningful color (GC-001's registered deferral).
func (t *Table) GCGroup() *gc.Group { return t.gc }

// New returns an empty table.
func New() *Table {
	return &Table{alimitReal: true} // official: alimit=0 with the real-size flag set
}

// Wrap returns t as a table-kind value.Value. The first call allocates
// t's single value.Object (Payload holds *Table); later calls reuse it,
// preserving the reference identity that keyRef comparison relies on.
// When the table is joined to a GC group (Join), the object is chained
// into the group's allgc here (GC-001 design D: the pure constructor has
// no State context, so chaining rides the Lua-context boundary).
func (t *Table) Wrap() value.Value {
	if t.obj == nil {
		t.obj = value.NewRefObject(value.KindTable, t)
		if t.gc != nil {
			t.gc.Link(&t.obj.GC, t.GCSize(), t.obj)
		}
	}
	return value.Ref(t.obj)
}

// AsTable extracts the *Table behind a table-kind value — the inverse of
// Wrap (official hvalue()). The VM's table instructions (VM-002), the
// metamethod machinery and the GC layer read the concrete table this way;
// ok is false for non-table values or values whose payload is not a
// *Table (malformed host input).
func AsTable(v value.Value) (*Table, bool) {
	if v.Kind() != value.KindTable || v.Object() == nil {
		return nil, false
	}
	t, ok := v.Object().Payload.(*Table)
	return t, ok
}

// Metatable returns the table's metatable, or nil.
func (t *Table) Metatable() *Table { return t.mt }

// SetMetatable sets the table's metatable (nil removes it). Phase 3 only
// stores it; metamethod dispatch happens in the runtime/VM layer.
func (t *Table) SetMetatable(mt *Table) { t.mt = mt }

// Get returns t[key], mirroring the official luaH_get (raw, no __index):
// a nil key and any absent key yield nil; integral float keys normalize
// to integer keys (F2Ieq, including -0.0 -> 0); NaN keys never match;
// string keys compare by content; reference keys by object identity.
func (t *Table) Get(k value.Value) value.Value {
	switch k.Kind() {
	case value.KindNil:
		return value.Nil()
	case value.KindInt:
		return t.getInt(k.Int())
	case value.KindFloat:
		f := k.Float()
		if i, ok := value.FltToInt(f, value.F2Ieq); ok {
			return t.getInt(i)
		}
		// Non-integral or out-of-range float: hash lookup with tag-exact
		// matching. NaN falls out naturally: Go map equality rejects it
		// and no NaN key can ever be stored (official numeq: NaN != NaN).
		return t.getHash(key{t: keyFloat, f: f})
	default:
		nk, _ := normalizeKey(k)
		return t.getHash(nk)
	}
}

// getInt mirrors official luaH_getint for the raw path: integer keys in
// [1, len(array)] read array slots; all others read the hash part. (The
// official "Xmilia trick" is an internal alimit-cache optimization with
// no behavioral content and is not replicated.)
func (t *Table) getInt(i int64) value.Value {
	if i >= 1 && i <= int64(len(t.array)) {
		return t.array[i-1]
	}
	return t.getHash(key{t: keyInt, i: i})
}

// getHash looks up k in the hash part. Dead entries are present with nil
// values and read as nil, matching the official dead-node behavior.
func (t *Table) getHash(k key) value.Value {
	if t.hpos != nil {
		if pos, ok := t.hpos[k]; ok {
			return t.hvals[pos]
		}
	}
	return value.Nil()
}

// Set assigns t[key] = v, mirroring the official luaH_finishset /
// luaH_newkey (raw, no __newindex):
//
//   - a nil key raises the official "table index is nil" error;
//   - a NaN float key raises "table index is NaN" (checked before the
//     nil-value rule, matching newkey's order — probe p26 family);
//   - integral float keys (F2Ieq) normalize to integer keys;
//   - assigning nil to an existing key clears the value but retains the
//     key (official node retention: pairs() may delete the current key,
//     and next(t, deletedKey) resumes from it until a purge);
//   - assigning nil to an absent key is a no-op (official newkey returns
//     without inserting nil values);
//   - integer keys within the array part write array slots directly;
//     others follow the growth policy or land in the hash part.
func (t *Table) Set(k, v value.Value) error {
	nk, ok := normalizeKey(k)
	if !ok {
		return &Error{Msg: "table index is nil"}
	}
	if nk.t == keyFloat && math.IsNaN(nk.f) {
		return &Error{Msg: "table index is NaN"}
	}
	if nk.t == keyInt && nk.i >= 1 {
		i := nk.i
		if i <= int64(len(t.array)) {
			if t.array[i-1].IsNil() && !v.IsNil() {
				t.nums[ceilLog2(i)]++ // slot goes live
			} else if !t.array[i-1].IsNil() && v.IsNil() {
				t.nums[ceilLog2(i)]-- // slot goes dead
			}
			t.array[i-1] = v     // covers both clear (v nil) and store
			t.barrierBackward(v) // existing-slot value barrier (lvm.h:110)
			return nil
		}
		if i <= maxArrayCap && !v.IsNil() {
			// Official rehash sizing: the optimal array size for all
			// live integer keys plus this one. Growing only when the
			// optimum exceeds the current length keeps sparse key sets
			// (powers of two, huge keys) out of a runaway array (p33).
			// The sizing runs only for keys NOT already present: the
			// official newkey is reached only for absent keys (an existing
			// key goes through luaH_finishset, which updates the node
			// without any sizing), and re-running it for a present key
			// would double-count the key in computesizesOpt (the key is
			// already live in nums) and grow the array needlessly.
			if _, present := t.hpos[key{t: keyInt, i: i}]; !present {
				if opt := t.computesizesOpt(i); opt > int64(len(t.array)) {
					if err := t.growFor(opt); err != nil {
						return err // SEC-002: the growth was rejected (cap or budget)
					}
					if i <= int64(len(t.array)) {
						// The slot is in the freshly grown region (i exceeded
						// the old length), hence nil; the key goes live.
						t.nums[ceilLog2(i)]++
						t.array[i-1] = v
						t.barrierBackward(v) // newkey value barrier (lvm.c:347; the integer key needs no key barrier — not collectable)
						return nil
					}
				}
			}
		}
		// Fall through to the hash part.
	}
	if v.IsNil() {
		if pos, ok := t.hpos[nk]; ok {
			if !t.hvals[pos].IsNil() {
				t.hvals[pos] = value.Nil() // dead entry: key retained
				if nk.t == keyInt && t.countsInt(nk.i) {
					t.nums[ceilLog2(nk.i)]-- // live -> dead
				}
			}
		}
		return nil // absent key + nil value: nothing inserted
	}
	return t.setHash(nk, v, k.Object())
}

// countsInt reports whether integer key i participates in the nums
// bookkeeping (official countint: only keys in [1, MAXASIZE] are array
// candidates; here [1, maxArrayCap]).
func (t *Table) countsInt(i int64) bool {
	return i >= 1 && i <= maxArrayCap
}

// computesizesOpt mirrors the official computesizes loop (ltable.c): the
// optimal array size given nums (live integer keys per power-of-two
// range) plus the tentative extra key. It does not mutate nums; the
// caller's insertion path owns the bookkeeping. The loop stops when the
// candidate size twotoi satisfies pna <= twotoi/2 (fewer keys than half
// the array would hold), exactly like the official.
func (t *Table) computesizesOpt(extra int64) int64 {
	r := ceilLog2(extra)
	var pna int64
	for _, c := range t.nums {
		pna += c
	}
	pna++ // the extra key joins the live set (official: na += countint(ek))
	var a, opt int64
	for i := 0; i < len(t.nums); i++ {
		twotoi := int64(1) << i
		if pna <= twotoi/2 {
			break
		}
		a += t.nums[i]
		if i == r {
			a++ // extra key counted in its range
		}
		if a > twotoi/2 {
			opt = twotoi
		}
	}
	return opt
}

// ceilLog2 returns the smallest n with 2^n >= x (official luaO_ceillog2
// for x >= 1: the bit length of x-1).
func ceilLog2(x int64) int {
	return bits.Len64(uint64(x) - 1)
}

// growFor grows the array part to newLen (a power of two), moves every
// live integer hash key <= newLen into its array slot, and purges dead
// hash entries (the rehash equivalent; see the package doc and KI-012).
// The hash invariant (integer hash keys > len(array)) holds afterwards:
// keys <= newLen moved; survivors were > oldLen and any survivor <= newLen
// would have moved, so survivors are > newLen. Liveness of every key is
// unchanged, so nums needs no adjustment.
//
// SEC-002 enforcement (group caps; host-owned tables — t.gc == nil —
// carry no caps and grow unbounded: the host manages its own side,
// ADR-0010's native boundary). Both checks run BEFORE the allocation —
// a budget must reject before the memory is committed — and before any
// mutation, so a rejected growth leaves the table exactly as it was (the
// error is catchable):
//
//   - the node ceiling (TableNodeLimit) projects the post-growth total:
//     the new array length plus the surviving hash entries (live keys
//     that are neither moved into the array nor purged dead slots — the
//     same classification the move loop performs);
//   - the memory budget charges the logical array-growth delta
//     (newLen - len(array)) × valueSize — the GCSize estimate caliber —
//     after probing the projection against MemLimit.
func (t *Table) growFor(newLen int64) error {
	if t.gc != nil {
		if limit := t.gc.TableNodeLimit; limit > 0 {
			survivors := int64(0)
			for j, k := range t.hkeys {
				if t.hvals[j].IsNil() {
					continue // purged (rehash equivalent)
				}
				if !(k.t == keyInt && k.i >= 1 && k.i <= newLen) {
					survivors++
				}
			}
			if newLen+survivors > limit {
				return &Error{Msg: "table capacity budget exhausted"}
			}
		}
		if delta := (newLen - int64(len(t.array))) * valueSize; delta > 0 {
			if lim := t.gc.MemLimit; lim > 0 && t.gc.MemoryUsed()+delta > lim {
				return &Error{Msg: "memory budget exhausted"}
			}
			t.gc.ChargeMemory(delta)
		}
	}
	newArr := make([]value.Value, newLen)
	copy(newArr, t.array)
	var keys []key
	var vals []value.Value
	var objs []*value.Object
	var pos map[key]int
	if len(t.hkeys) > 0 {
		pos = make(map[key]int, len(t.hkeys))
		keys = make([]key, 0, len(t.hkeys))
		vals = make([]value.Value, 0, len(t.hkeys))
		objs = make([]*value.Object, 0, len(t.hkeys))
		for j, k := range t.hkeys {
			v := t.hvals[j]
			if v.IsNil() {
				continue // purge dead entries (rehash equivalent)
			}
			if k.t == keyInt && k.i >= 1 && k.i <= newLen {
				newArr[k.i-1] = v // move into the array part
				continue
			}
			pos[k] = len(keys)
			keys = append(keys, k)
			vals = append(vals, v)
			objs = append(objs, t.hkeysObj[j]) // GC-009: parallel retention
		}
	}
	t.array = newArr
	t.hkeys, t.hvals, t.hpos, t.hkeysObj = keys, vals, pos, objs
	// Official luaH_resize ends with alimit = newasize and the real-size
	// flag set (setlimittosize at rehash entry normalized any stale hint).
	t.alimit = newLen
	t.alimitReal = true
	return nil
}

// SetList fills keys last-n+1..last (n = len(vals)) from vals in order —
// the table side of OP_SETLIST (lvm.c:1866-1874 + luaH_resizearray,
// ltable.c:590-593). Mirrors the official in three parts:
//
//   - growth: when last exceeds the real array size (luaH_realasize), the
//     array part grows to EXACTLY last — luaH_resize's grow path (clear
//     the new slots, move every live integer hash key <= last into its
//     array slot, purge dead hash entries). growFor performs precisely
//     that rehash equivalent, and the state it leaves (alimit = last with
//     the real-size flag) is the official luaH_resize tail. Keys > last
//     stay in the hash part (probes 2026-12-14: {[10]="x",1,2,3} keeps
//     key 10 in hash; {[2]="x",[5]="y",1,2,3} moves key 2, keeps 5).
//     Documented internal-layout divergence (KI-013 family): the official
//     reinserts old-hash entries through luaH_set during resize, which can
//     rehash mid-reinsert when a live hash integer key exceeds newasize;
//     the probed observables (#, traversal, get) are identical to the
//     direct move, so golua54 performs the direct move.
//   - fill: vals[j] lands on key (last-n)+1+j, written unconditionally —
//     nil values become array holes (the official setobj2t overwrites
//     without deleting the key), so a fill overwrites whatever the growth
//     moved into the slot (probe: {[2]="x",1,2} -> t[2]=2).
//   - nums: each slot's liveness transition (nil<->live) adjusts the
//     countint bucket exactly like the Set array path; moved hash keys
//     keep their existing counts (liveness unchanged, as in growFor).
//
// Precondition (the VM's SETLIST handler derives both operands from the
// same instruction): last >= int64(len(vals)) >= 0. last > maxArrayCap
// fails the way the official allocation does (luaH_resizearray ->
// luaM_reallocvector beyond MAXASIZE -> luaM_error, "not enough memory");
// the caller raises it as a Lua error value (rawSet pattern). The
// realAsize() <= len(array) invariant the growth check relies on is the
// golua54 analog of the official "realasize == allocated size" invariant
// (ltable.c:239-241 comment); the cache guards in Len keep it.
func (t *Table) SetList(last int64, vals ...value.Value) error {
	n := int64(len(vals))
	if last > maxArrayCap {
		return &Error{Msg: "not enough memory"}
	}
	if last > t.realAsize() {
		if err := t.growFor(last); err != nil { // exact-size growth + rehash equivalent
			return err // SEC-002: the growth was rejected (cap or budget)
		}
	}
	for j, v := range vals {
		slot := last - n + int64(j) // 0-based; key = slot+1
		if t.array[slot].IsNil() && !v.IsNil() {
			t.nums[ceilLog2(slot+1)]++ // slot goes live
		} else if !t.array[slot].IsNil() && v.IsNil() {
			t.nums[ceilLog2(slot+1)]-- // slot goes dead
		}
		t.array[slot] = v
		t.barrierBackward(v) // SETLIST value barrier (lvm.c:1873)
	}
	return nil
}

// setHash inserts or replaces k in the hash part. An existing dead entry
// is revived in place (its traversal position is preserved, matching the
// official in-place node update); a new key appends to the insertion
// order. Live-integer-key bookkeeping (nums) is updated here for keys
// that were not already counted by the Set insertion path.
//
// SEC-002: the append is the hash growth — the node ceiling (TableNodeLimit)
// projects the new total (len(array) + len(hkeys) + 1) and the memory
// budget charges the entry estimate (hashEntrySize, the GCSize caliber),
// group caps only (host-owned tables exempt). Both checks run before any
// mutation — a rejected append leaves the table exactly as it was, and
// the revive path (an existing dead slot) is not a growth and stays
// ungated.
func (t *Table) setHash(k key, v value.Value, keyObj *value.Object) error {
	if t.hpos == nil {
		t.hpos = make(map[key]int)
	}
	if pos, ok := t.hpos[k]; ok {
		if t.hvals[pos].IsNil() && k.t == keyInt && t.countsInt(k.i) {
			t.nums[ceilLog2(k.i)]++ // revive: dead -> live
		}
		t.hvals[pos] = v
		t.barrierBackward(v) // existing-slot value barrier (lvm.h:110)
		// hkeysObj[pos] stays: the official node's key pointer survives a
		// value overwrite (luaH_finishset updates the value only) — the
		// first key's retained object remains (GC-009 node-key caliber).
		return nil
	}
	if t.gc != nil {
		if limit := t.gc.TableNodeLimit; limit > 0 &&
			int64(len(t.array))+int64(len(t.hkeys))+1 > limit {
			return &Error{Msg: "table capacity budget exhausted"}
		}
		if lim := t.gc.MemLimit; lim > 0 && t.gc.MemoryUsed()+hashEntrySize > lim {
			return &Error{Msg: "memory budget exhausted"}
		}
		t.gc.ChargeMemory(hashEntrySize)
	}
	if k.t == keyInt && t.countsInt(k.i) {
		t.nums[ceilLog2(k.i)]++ // new live integer key
	}
	t.hpos[k] = len(t.hkeys)
	t.hkeys = append(t.hkeys, k)
	// GC-009 retention: a string key's birth object rides the parallel
	// slice (the key struct stays map-comparable — key.go). The official
	// node holds the TString itself; the retained object is what the
	// marking paths color (iscleared's string arm). Unlinked constants
	// are retained too but stay invisible to Lua-level collection (the
	// IsLinked gates in ForEachGC/ClearKeys — TD-005(2)/(3)).
	var ko *value.Object
	if k.t == keyStr {
		ko = keyObj
	}
	t.hkeysObj = append(t.hkeysObj, ko)
	// Key barrier (ltable.c:716-717): setnodekey then barrierback(t, key)
	// — a collectable key (reference object) grays the parent before the
	// node's value is committed. String keys are stored BY CONTENT (no
	// object exists to barrier — TD-005 caliber); integer/float/bool keys
	// are never collectable.
	if k.t == keyRef {
		t.barrierBackward(value.Ref(k.o))
	}
	t.hvals = append(t.hvals, v)
	// Value barrier (lvm.c:347 via luaV_finishset): the newkey path's
	// value protection; a no-op when the key barrier already grayed the
	// parent (the isblack gate fails).
	t.barrierBackward(v)
	return nil
}

// Next implements the official luaH_next/findindex traversal: it returns
// the first live key/value pair strictly after k in traversal order —
// array-part keys 1..len(array) in index order, then hash-part keys in
// insertion order. A nil key starts from the beginning.
//
// Positional resume rules (verified by probes p27/p30/p31):
//   - an integer key in [1, len(array)] resumes at the next array slot
//     even when its own slot is empty (no presence check, no error);
//   - any other key must exist in the hash part (dead entries count, so
//     next(t, deletedKey) resumes from it), else Next reports the
//     official "invalid key to 'next'" error;
//   - float keys are never normalized here: next(t, 2.0) does not match
//     integer key 2 (official findindex checks ttisinteger only).
//
// When no live entry follows, more is false. The stdlib layer builds
// next()/pairs() on top of this primitive.
func (t *Table) Next(k value.Value) (nk, nv value.Value, more bool, err error) {
	arrayStart := -1 // >= 0: scan the array from this 0-based slot
	hashStart := 0
	switch k.Kind() {
	case value.KindNil:
		arrayStart = 0
	case value.KindInt:
		i := k.Int()
		if i >= 1 && i <= int64(len(t.array)) {
			arrayStart = int(i) // 0-based slot of key i+1: strictly after i
		} else {
			pos, ok := t.hpos[key{t: keyInt, i: i}]
			if !ok {
				return nk, nv, false, &Error{Msg: "invalid key to 'next'"}
			}
			hashStart = pos + 1
		}
	default:
		// Float/bool/string/reference keys: hash part only, tag-exact,
		// no normalization (mirrors findindex's getgeneric path).
		var hk key
		switch k.Kind() {
		case value.KindFloat:
			hk = key{t: keyFloat, f: k.Float()}
		case value.KindBool:
			hk = key{t: keyBool}
			if k.Bool() {
				hk.i = 1
			}
		case value.KindString:
			hk = key{t: keyStr, s: k.Str()}
		default:
			hk = key{t: keyRef, o: k.Object()}
		}
		pos, ok := t.hpos[hk]
		if !ok {
			return nk, nv, false, &Error{Msg: "invalid key to 'next'"}
		}
		hashStart = pos + 1
	}
	if arrayStart >= 0 {
		for i := arrayStart; i < len(t.array); i++ {
			if v := t.array[i]; !v.IsNil() {
				return value.Int(int64(i) + 1), v, true, nil
			}
		}
		hashStart = 0
	}
	for i := hashStart; i < len(t.hkeys); i++ {
		if v := t.hvals[i]; !v.IsNil() {
			return t.hkeys[i].keyValue(), v, true, nil
		}
	}
	return nk, nv, false, nil
}

// Len returns a border for the table's sequence part, replicating the
// official luaH_getn state machine exactly (ltable.c; verified by probes
// p28/p29/p34/p37 and the differential corpus):
//
//  1. If the hint key (alimit) slot is empty, a border exists before it:
//     alimit-1 when the slot before is live (caching it as the new hint
//     when the real size is a power of two), else a binary search over
//     the array (official binsearch, hint-cached the same way).
//  2. If the hint is not the real size and the hint slot holds a live
//     value: when the slot after the hint is empty the hint is the border;
//     otherwise the search extends over the real size (binsearch from the
//     old hint, cached as the new one).
//  3. Otherwise the array tail is live: if key alimit+1 is absent (or the
//     hash part is empty) alimit is the border; else the search continues
//     into the hash part (official hash_search: double until absent, then
//     binary-search; a present MaxInt64 is its own border).
//
// The alimit/BITRAS hint state is part of the official behavior: it
// selects WHICH valid border "#" returns for tables with holes (the
// manual only requires n == 0 or (t[n] live and t[n+1] absent)). It is
// replicated here so border selection matches the official reference for
// identical operation histories. The remaining divergence (KI-013): this
// implementation never shrinks the array, so after histories where the
// official rehash shrinks it (mass deletion followed by a hash-full
// rehash) the two may return different valid borders.
func (t *Table) Len() int64 {
	limit := t.alimit
	if limit > 0 && t.array[limit-1].IsNil() {
		// Case (1): a border precedes the hint slot.
		if limit >= 2 && !t.array[limit-2].IsNil() {
			// 'limit - 1' is a border; cache it as the new hint when the
			// real size is a power of two (official ispow2realasize).
			if t.ispow2realAsize() && !isPow2(limit-1) {
				t.alimit = limit - 1
				t.alimitReal = false
			}
			return limit - 1
		}
		// Search for a border in [0, limit].
		boundary := int64(binsearch(t.array, 0, int(limit)))
		if t.ispow2realAsize() && boundary > t.realAsize()/2 {
			t.alimit = boundary
			t.alimitReal = false
		}
		return boundary
	}
	// The hint is zero or its slot holds a live value.
	if !t.limitequalsAsize() {
		// Case (2): the hint is below the real size.
		if t.array[limit].IsNil() {
			return limit // the slot after the hint is empty: it is the border
		}
		limit = t.realAsize()
		if t.array[limit-1].IsNil() {
			// A border exists in the array after the old hint; it is a
			// valid new limit (official caches it unconditionally here).
			boundary := int64(binsearch(t.array, int(t.alimit), int(limit)))
			t.alimit = boundary
			return boundary
		}
		// Else the tail is live: fall through to case (3).
	}
	// Case (3): limit is the real size and its slot is live.
	if t.getInt(limit + 1).IsNil() {
		return limit // key limit+1 is absent (empty hash included)
	}
	return t.hashSearch(limit)
}

// realAsize mirrors the official luaH_realasize: alimit itself when
// limitequalsAsize, else the smallest power of two >= alimit. It never
// exceeds len(array) (alimit <= len(array) and len is a power of two).
func (t *Table) realAsize() int64 {
	if t.limitequalsAsize() {
		return t.alimit
	}
	size := t.alimit
	size |= size >> 1
	size |= size >> 2
	size |= size >> 4
	size |= size >> 8
	size |= size >> 16
	size |= size >> 32
	return size + 1
}

// limitequalsAsize mirrors the official macro: isrealasize(t) ||
// ispow2(alimit). Note the official ispow2(0) is true (0 & -1 == 0).
func (t *Table) limitequalsAsize() bool {
	return t.alimitReal || isPow2(t.alimit)
}

// ispow2realAsize mirrors the official helper of the same name (the same
// predicate as limitequalsAsize, under a name describing its getn use).
func (t *Table) ispow2realAsize() bool {
	return t.alimitReal || isPow2(t.alimit)
}

// isPow2 is the official ispow2 macro: x & (x-1) == 0 (true for 0).
func isPow2(x int64) bool {
	return x&(x-1) == 0
}

// binsearch mirrors the official ltable.c binsearch: arr is 0-based,
// keys are 1-based (arr[m-1] is key m); it returns the largest known
// present index in [i, j) whose successor is the first known absent one.
func binsearch(arr []value.Value, i, j int) int {
	for j-i > 1 {
		m := (i + j) / 2
		if arr[m-1].IsNil() {
			j = m
		} else {
			i = m
		}
	}
	return i
}

// hashSearch mirrors the official ltable.c hash_search. Precondition:
// t[limit+1] is live (case 3 caller), which also makes t[limit] live
// (or limit == 0, bumped to 1). It doubles j from limit until getInt(j)
// is absent, then binary-searches between the last present and first
// absent key. A present MaxInt64 is returned directly (the official
// "weird case": the maximum integer is its own border).
func (t *Table) hashSearch(limit int64) int64 {
	// Unsigned arithmetic mirrors the official lua_Unsigned j/i/m: the
	// binary search's (i+j)/2 must not overflow when i and j approach
	// MaxInt64 (both <= MaxInt64, so the uint64 sum fits).
	j := uint64(limit)
	if j == 0 {
		j++ // caller guarantees t[1] is live
	}
	const maxI = uint64(math.MaxInt64)
	var i uint64
	for {
		i = j
		if j <= maxI/2 {
			j *= 2
		} else {
			j = maxI
			if t.getInt(int64(j)).IsNil() {
				break // j is now absent
			}
			return int64(j) // MaxInt64 present: it is the border
		}
		if t.getInt(int64(j)).IsNil() {
			break
		}
	}
	for j-i > 1 {
		m := (i + j) / 2
		if t.getInt(int64(m)).IsNil() {
			j = m
		} else {
			i = m
		}
	}
	return int64(i)
}
