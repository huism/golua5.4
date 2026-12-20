package table

// STD-003 commit C: the quicksort engine (ltablib.c:216-402 — IdxT,
// l_randomizePivot, RANLIMIT, set2, sort_comp, partition, choosePivot,
// auxsort, sort). The engine is a stack-level port: it mirrors the
// official's push/pop protocol through the golua54 stack primitives
// (L.Push/L.Get/L.SetTopUnfilled) and reads/writes elements through the
// STD-003 C-API seams (L.GetIndexed/L.SetIndexed/L.Compare), so the
// comparator sees exactly the official's operand geometry — raw elements
// through lua_compare OPLT (the primitive arm) or through the Lua
// comparator's two arguments (the function arm, lua_call =
// luaD_callnoyield: a yield inside dies with the C-call boundary error,
// probe tb06).
//
// Stability: the official quicksort is UNSTABLE, and for n <= RANLIMIT it
// is fully DETERMINISTIC (rnd stays 0 — the median-of-3 pivot selection
// never consults randomness). The tb07 goldens pin the exact permutations
// (all-equal sequences, comparator-call fingerprints, the LCG-seeded
// n=100 order) — those pins are only reproducible because the port keeps
// the official's comparison count and order, not merely its result.
//
// l_randomizePivot substitution (registered deviation): the official sums
// the bytes of clock() and time(NULL) (ltablib.c:236-249); clock() is libc
// and unavailable without cgo (CLAUDE.md §1: CGO_ENABLED=0), so the wall
// clock (time.Now) stands in. The observable class is identical: a
// non-reproducible uint32 consulted only after an imbalanced partition
// ((up-lo)/128 > n), and arrays with n <= RANLIMIT never reach it. The
// goldens' large-array pins (n=200/300/150) assert sortedness and
// permutation properties — pivot-choice independent by design.

import (
	"math"
	"time"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// IdxT is the official array-index type (ltablib.c:222: unsigned int).
type idxT = uint32

// ranLimit is RANLIMIT (ltablib.c:234): arrays larger than this may use
// randomized pivots.
const ranLimit uint32 = 100

// getiPush is lua_geti(L, 1, key) + api_incr_top (lapi.c:695-709): push
// t[key] — the metamethod-aware value — onto the sort frame's stack. The
// seam resolves pseudo-index 1 against the native frame (the table).
func getiPush(L *runtime.State, key int64) error {
	v, err := L.GetIndexed(1, value.Int(key))
	if err != nil {
		return err
	}
	return L.Push(v)
}

// setiAt is lua_seti(L, 1, key) (lapi.c:877-893): pop the value from top
// and store it (the metamethod-aware write; a duck's __newindex observes
// it). The official pops the value (L->top.p--); SetTopUnfilled keeps the
// slot's contents for the stack-reuse contract (state.go).
func setiAt(L *runtime.State, key int64) error {
	v := L.Get(L.Top() - 1)
	if err := L.SetIndexed(1, value.Int(key), v); err != nil {
		return err
	}
	return L.SetTopUnfilled(L.Top() - 1)
}

// set2 is the official set2 (ltablib.c:266-269): seti(i) then seti(j) —
// both pop, and the LIFO order is what makes the official's three-value
// dances (the median placement, the pivot swap) work: the first seti
// stores the top value at i, the second stores what was beneath it at j.
func set2(L *runtime.State, i, j idxT) error {
	if err := setiAt(L, int64(i)); err != nil {
		return err
	}
	return setiAt(L, int64(j))
}

// sortComp is the official sort_comp (ltablib.c:270-285): whether the
// value at absolute stack slot absA is less than the value at absB,
// according to the sort's order. The official takes indices resolved by
// index2addr; the function branch's pushvalue(a-1)/pushvalue(b-2) "-1/-2"
// corrections compensate the function push under RELATIVE addressing —
// with absolute slots they dissolve (the operand slots never move).
//
// The nil branch reproduces the official's lua_isnil(L, 2) default: the
// comparator slot (frame index 2 — nil-filled by sort's lua_settop when
// absent) yields the primitive lua_compare OPLT, metamethod-aware through
// the Compare seam. The function branch pushes (comp, a, b) and calls
// through CallNoYield — lua_call IS luaD_callnoyield (lapi.c:1004-1023),
// unconditionally: no isLuacode branch here (unlike the VM's callTMres,
// which mirrors ltm.c's own dispatch).
func sortComp(L *runtime.State, absA, absB int) (bool, error) {
	funcIdx := L.Ci().Func
	if L.Get(funcIdx + 2).IsNil() { // no function?
		// lua_compare(L, a, b, LUA_OPLT) — the pseudo-indices resolve
		// against the same frame.
		return L.Compare(absA-funcIdx, absB-funcIdx, runtime.CmpLt) // a < b
	}
	// function: pushvalue(2), pushvalue(a), pushvalue(b), lua_call(2, 1).
	top := L.Top() // the comparator's slot after the pushes below
	if err := L.Push(L.Get(funcIdx + 2)); err != nil {
		return false, err
	}
	if err := L.Push(L.Get(absA)); err != nil {
		return false, err
	}
	if err := L.Push(L.Get(absB)); err != nil {
		return false, err
	}
	if err := L.CallNoYield(top, 1); err != nil { // lua_call(L, 2, 1)
		return false, err
	}
	// The single result sits at funcIdx with top = funcIdx+1 (the ccall
	// contract — callTMres's comment); lua_toboolean + lua_pop(1).
	res := L.Get(L.Top() - 1)
	if err := L.SetTopUnfilled(L.Top() - 1); err != nil {
		return false, err
	}
	return res.IsTrue(), nil
}

// partition is the official partition (ltablib.c:307-341). Precondition:
// a[lo] <= P == a[up-1] <= a[up] (auxsort's median placement), with the
// pivot P on the stack top on entry — so the scan runs lo+1..up-2 and the
// loop invariant a[lo..i] <= P <= a[j..up] holds from the start.
// Pos-condition: a[lo..i-1] <= a[i] == P <= a[i+1..up]; returns i.
//
// The two bare "invalid order function for sorting" errors fire when the
// comparator contradicts the boundary elements (probe tb06: an always-true
// comparator on n >= 4 — the scan runs off the guarded end). The stack
// protocol is mirrored exactly: loop1 leaves a[i] on top when it stops,
// loop2 stacks a[j] above it, and the two exits are the pivot swap
// (j < i: pop a[j], set2(up-1, i) — the LIFO stores a[i] at up-1 and P at
// i) and the invariant swap (set2(i, j) — a[j] lands at i, a[i] at j).
func partition(L *runtime.State, lo, up idxT) (idxT, error) {
	i := lo     // will be incremented before first use
	j := up - 1 // will be decremented before first use
	// loop invariant: a[lo .. i] <= P <= a[j .. up]
	for {
		// next loop: repeat ++i while a[i] < P
		for {
			i++
			if err := getiPush(L, int64(i)); err != nil {
				return 0, err
			}
			comp, err := sortComp(L, L.Top()-1, L.Top()-2) // a[i] < P?
			if err != nil {
				return 0, err
			}
			if comp {
				if i == up-1 { // a[i] < P but a[up-1] == P ??
					return 0, libError(L, "invalid order function for sorting")
				}
				if err := L.SetTopUnfilled(L.Top() - 1); err != nil { // remove a[i]
					return 0, err
				}
				continue
			}
			break // after the loop, a[i] >= P; a[i] stays on the stack
		}
		// after the loop, a[i] >= P and a[lo .. i-1] < P
		// next loop: repeat --j while P < a[j]
		for {
			j--
			if err := getiPush(L, int64(j)); err != nil {
				return 0, err
			}
			comp, err := sortComp(L, L.Top()-3, L.Top()-1) // P < a[j]?
			if err != nil {
				return 0, err
			}
			if comp {
				if j < i { // j < i but a[j] > P ??
					return 0, libError(L, "invalid order function for sorting")
				}
				if err := L.SetTopUnfilled(L.Top() - 1); err != nil { // remove a[j]
					return 0, err
				}
				continue
			}
			break // after the loop, a[j] <= P; a[j] stays on the stack
		}
		// after the loop, a[j] <= P and a[j+1 .. up] >= P
		if j < i { // no elements out of place?
			if err := L.SetTopUnfilled(L.Top() - 1); err != nil { // pop a[j]
				return 0, err
			}
			// swap pivot (a[up-1]) with a[i]: set2(up-1, i) — the first
			// seti pops a[i] -> t[up-1], the second pops P -> t[i].
			if err := set2(L, up-1, i); err != nil {
				return 0, err
			}
			return i, nil
		}
		// otherwise, swap a[i] - a[j]: set2(i, j) — the first seti pops
		// a[j] -> t[i], the second pops a[i] -> t[j].
		if err := set2(L, i, j); err != nil {
			return 0, err
		}
	}
}

// choosePivot is the official choosePivot (ltablib.c:296-301): an element
// in the middle (2nd-3rd quarters) of [lo,up], randomized by rnd. The
// official lua_assert(lo+r4 <= p <= up-r4) has no golua54 counterpart
// (release builds compile it out), and the arithmetic guarantees it:
// choosePivot only runs for up-lo >= RANLIMIT, so r4 >= 25 and the
// modulo lands p within [lo+r4, lo+3*r4] subset of [lo, up].
func choosePivot(lo, up, rnd uint32) idxT {
	r4 := (up - lo) / 4 // range/4
	return rnd%(r4*2) + (lo + r4)
}

// randomizePivot replaces l_randomizePivot (ltablib.c:236-249): the
// official memcpys clock() and time(NULL) into a uint32 array and sums
// the words. clock() is libc (unavailable without cgo), so the wall
// clock stands in — two uint32 words of time.Now().UnixNano(), summed
// exactly as the official sums its buffer. The observable class is
// identical (package doc): a non-reproducible seed consulted only after
// an imbalanced partition; the same-nanosecond collision the official's
// coarse clock() shares has no reachable consequence (each re-randomize
// is preceded by comparator work).
func randomizePivot() uint32 {
	ns := uint64(time.Now().UnixNano())
	var rnd uint32
	rnd += uint32(ns)       // sof(clock_t) word 1... the official's
	rnd += uint32(ns >> 32) // buffer width; the sum is what matters
	return rnd
}

// auxsort is the official quicksort (ltablib.c:344-388), a stack-level
// port: it sorts t[lo..up] (1-based IdxT bounds; the table sits at
// pseudo-index 1 of the sort frame — auxsort runs inside the native, so
// Ci().Func never changes). The tail-loop + smaller-half recursion
// mirrors the official exactly (the Go call stack takes the C recursion's
// place; the smaller-half guarantee keeps the depth O(log n)).
//
// The stack protocol is mirrored instruction for instruction: the median
// placement leaves the pivot P on top for partition (the official's
// pushvalue(-1) copy survives the set2 dance), and every pop matches the
// official's lua_pop sites.
func auxsort(L *runtime.State, lo, up idxT, rnd uint32) error {
	for lo < up { // loop for tail recursion
		// Sort elements 'lo', 'p', and 'up'.
		if err := getiPush(L, int64(lo)); err != nil {
			return err
		}
		if err := getiPush(L, int64(up)); err != nil {
			return err
		}
		comp, err := sortComp(L, L.Top()-1, L.Top()-2) // a[up] < a[lo]?
		if err != nil {
			return err
		}
		if comp {
			if err := set2(L, lo, up); err != nil { // swap a[lo] - a[up]
				return err
			}
		} else {
			if err := L.SetTopUnfilled(L.Top() - 2); err != nil { // remove both values
				return err
			}
		}
		if up-lo == 1 { // only 2 elements?
			return nil // already sorted
		}
		var p idxT
		if up-lo < ranLimit || rnd == 0 { // small interval or no randomize?
			p = (lo + up) / 2 // middle element is a good pivot
		} else { // for larger intervals, it is worth a random pivot
			p = choosePivot(lo, up, rnd)
		}
		if err := getiPush(L, int64(p)); err != nil {
			return err
		}
		if err := getiPush(L, int64(lo)); err != nil {
			return err
		}
		comp, err = sortComp(L, L.Top()-2, L.Top()-1) // a[p] < a[lo]?
		if err != nil {
			return err
		}
		if comp {
			if err := set2(L, p, lo); err != nil { // swap a[p] - a[lo]
				return err
			}
		} else {
			if err := L.SetTopUnfilled(L.Top() - 1); err != nil { // remove a[lo]
				return err
			}
			if err := getiPush(L, int64(up)); err != nil {
				return err
			}
			comp, err = sortComp(L, L.Top()-1, L.Top()-2) // a[up] < a[p]?
			if err != nil {
				return err
			}
			if comp {
				if err := set2(L, p, up); err != nil { // swap a[up] - a[p]
					return err
				}
			} else {
				if err := L.SetTopUnfilled(L.Top() - 2); err != nil { // remove both
					return err
				}
			}
		}
		if up-lo == 2 { // only 3 elements?
			return nil // already sorted
		}
		// Swap the pivot (a[p]) with a[up-1]; the stack keeps P for
		// partition (the official's pushvalue(-1) copy).
		if err := getiPush(L, int64(p)); err != nil { // get middle element (Pivot)
			return err
		}
		if err := L.Push(L.Get(L.Top() - 1)); err != nil { // pushvalue(-1): push Pivot
			return err
		}
		if err := getiPush(L, int64(up-1)); err != nil { // push a[up-1]
			return err
		}
		// set2(p, up-1): the first seti pops a[up-1] -> t[p], the second
		// pops the P copy -> t[up-1]. The stack keeps P.
		if err := set2(L, p, up-1); err != nil {
			return err
		}
		p, err = partition(L, lo, up) // P is at the stack top on entry
		if err != nil {
			return err
		}
		// a[lo .. p-1] <= a[p] == P <= a[p+1 .. up]
		var n idxT       // size of the smaller interval
		if p-lo < up-p { // lower interval is smaller?
			if err := auxsort(L, lo, p-1, rnd); err != nil { // recurse lower
				return err
			}
			n = p - lo
			lo = p + 1 // tail call for [p+1 .. up] (upper interval)
		} else {
			if err := auxsort(L, p+1, up, rnd); err != nil { // recurse upper
				return err
			}
			n = up - p
			up = p - 1 // tail call for [lo .. p-1] (lower interval)
		}
		if (up-lo)/128 > n { // partition too imbalanced?
			rnd = randomizePivot() // try a new randomization
		}
	} // tail call auxsort(L, lo, up, rnd)
	return nil
}

// SortNative is sort (ltablib.c:390-402): the metamethod-aware length
// (aux_getn TAB_RW — a duck's __newindex observes the writes), the
// non-trivial-interval gate (n > 1), the INT_MAX guard (unreachable in
// practice — a table of 2^31+ elements cannot be built; ported for
// fidelity), the comparator checktype (only when argument 2 exists and is
// non-nil), and lua_settop(L, 2) — which nil-fills the comparator slot
// so sort_comp's lua_isnil(L, 2) default arm is deterministic (the
// official's settop guarantee, lapi.c:181-192).
func SortNative(L *runtime.State) (int, error) {
	const fname = "sort"
	n, err := auxGetn(L, 1, tabRW, fname)
	if err != nil {
		return 0, err
	}
	if n > 1 { // non-trivial interval?
		// luaL_argcheck(L, n < INT_MAX, 1, "array too big") — unreachable
		// for any buildable table; the guard is ported for fidelity.
		if n >= math.MaxInt32 {
			return 0, argError(L, 1, fname, "array too big")
		}
		if v, ok := stackArg(L, 2); ok && !v.IsNil() { // is there a 2nd argument?
			if _, isFn := runtime.AsFunction(v); !isFn {
				return 0, typeError(L, 2, fname, "function", v.TypeName()) // must be a function
			}
		}
		// lua_settop(L, 2): make sure there are two arguments (index 2 ->
		// absolute slot Func+3 is the new top; nil-filled when absent).
		if err := L.SetTop(L.Ci().Func + 3); err != nil {
			return 0, err
		}
		if err := auxsort(L, 1, idxT(n), 0); err != nil {
			return 0, err
		}
	}
	return 0, nil
}
