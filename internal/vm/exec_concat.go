package vm

// VM-002 OP_CONCAT (official lvm.c:1588-1595 + luaV_concat, lvm.c:651-692).
//
// Opcode case: n = GETARG_B; L->top = ra+n (mark the end of the operands);
// luaV_concat(L, n); the case comment notes luaV_concat itself ensures the
// correct top — the result lands at ra and top ends at ra+1.
//
// luaV_concat concatenates the 'total' values in [top-total, top) left to
// right, one pass at a time (lvm.c:654-691):
//   - the official short-circuit `!(ttisstring(p1) || cvt2str(p1)) ||
//     !tostring(p2)` runs tostring(p2) ONLY when p1 is string/number — a
//     bad p1 goes to luaT_tryconcatTM WITHOUT coercing p2 (no side effects);
//   - tostring coerces numbers IN PLACE (the macro writes the string back
//     into the operand slot, lvm.c:628-631) — observable after the
//     instruction (R1 of "v="..42 holds "42");
//   - an empty SECOND operand keeps the (coerced) first (result = tostring(p1));
//     an empty FIRST operand copies the second over it (setobjs2s);
//   - otherwise collect as many consecutive tostring-able values as possible
//     (right to left — top-1 is counted first, the loop extends left while
//     n < total), build one string, store it at top-n;
//   - each pass pops n-1 slots (total -= n-1; top -= n-1) and repeats while
//     total > 1.
//
// Divergences (documented):
//   - "string length overflow" (lvm.c:672-675, MAX_SIZE headroom guard) is
//     unreachable in Go — the allocator fails first.
//   - B=0 is a hand-built-only shape (the official do-while would read below
//     R[A]); golua54 rejects it as an illegal instruction.
//
// The tryconcatTM branch FALLS THROUGH to the per-pass bookkeeping (the
// official "may invalidate 'top'" comment, lvm.c:659): the TM result replaces
// the FIRST operand slot (res = top-2) and becomes the second operand of the
// next pass — concat with __concat is RIGHT-TO-LEFT (probe p16:
// "pre" .. tm .. "post" -> "preAL"). callTMres leaves top at func (the top
// at call time), so the local 'top' stays valid for the bookkeeping.

import (
	"strings"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/value"
)

// execConcat runs OP_CONCAT (lvm.c:1588-1595).
func (x *execCtx) execConcat(i bytecode.Instruction) error {
	aIdx, err := x.regIdx(i.A(), "A")
	if err != nil {
		return err
	}
	n := i.B()
	if n < 1 {
		// B=0: the official do-while would read R[A-2]/R[A-1] below the
		// frame — hand-built shapes only; report instead.
		return x.illegal("OP_CONCAT requires B >= 1")
	}
	if _, err := x.regIdx(i.A()+n-1, "A+B-1"); err != nil {
		return err
	}
	if err := x.L.SetTopUnfilled(aIdx + n); err != nil { // L->top = ra+n
		return err
	}
	if err := x.luaVConcat(n); err != nil {
		return err
	}
	// luaV_concat ensures top = ra+1 (lvm.c:1593 comment); make it explicit.
	if err := x.L.SetTopUnfilled(aIdx + 1); err != nil {
		return err
	}
	x.L.CheckGC() // lvm.c:1593: the OP_CONCAT step site (checkGC at top)
	return nil
}

// luaVConcat is luaV_concat (lvm.c:651-692): concatenate the 'total' values
// in [L.Top()-total, L.Top()) into one string, in place, top shrinking by
// n-1 per pass until a single result remains at L.Top()-1. Top is RE-READ
// at every pass start (lvm.c:655) — the tryconcatTM call may move it (the
// official comment "may invalidate 'top'", lvm.c:659).
func (x *execCtx) luaVConcat(total int) error {
	if total == 1 {
		return nil // "all" values already concatenated (lvm.c:652-653)
	}
	for {
		top := x.L.Top() // re-read each pass (lvm.c:655)
		n := 2           // elements handled in this pass (at least 2)
		p1 := x.L.Get(top - 2)
		p1ok := p1.IsString() || p1.IsNumber() // cvt2str is exactly IsNumber
		p2ok := false
		if p1ok {
			p2ok = x.tostring(top - 1) // short-circuit: only when p1 is usable
		}
		if !p1ok || !p2ok {
			// luaT_tryconcatTM (ltm.c:167-172): res = top-2 — the TM result
			// replaces the FIRST operand slot; the official then FALLS
			// THROUGH to the bookkeeping below (no early return). The TM
			// result becomes the second operand of the next pass, so concat
			// with __concat runs RIGHT-TO-LEFT (probe p16). callTMres leaves
			// top at func — the top at call time — so 'top' stays valid.
			if err := x.tryConcatTM(p1, x.L.Get(top-1), top-2); err != nil {
				return err
			}
		} else {
			p2 := x.L.Get(top - 1)
			if p2.IsString() && len(p2.Str()) == 0 {
				// isemptystr(top-1): the result is the first operand (coerced).
				x.tostring(top - 2)
			} else if p1.IsString() && len(p1.Str()) == 0 {
				// isemptystr(top-2): the result is the second operand.
				x.L.Set(top-2, p2) // setobjs2s
			} else {
				// At least two non-empty strings: collect as many consecutive
				// tostring-able values as possible (right to left).
				parts := []string{p2.Str()}
				for nn := 1; nn < total; nn++ {
					idx := top - nn - 1
					if !x.tostring(idx) {
						break
					}
					parts = append(parts, x.L.Get(idx).Str())
				}
				// SEC-002: the result-length gate before the join — the exact
				// result length through CheckStringBuild (the single-string
				// ceiling plus the memory projection). The official "string
				// length overflow" MAX_SIZE guard is unreachable in Go
				// (registered divergence); this is the budget caliber.
				resultLen := 0
				for _, part := range parts {
					resultLen += len(part)
				}
				if err := x.L.CheckStringBuild(int64(resultLen)); err != nil {
					return err
				}
				// copy2buff (lvm.c:636-644) runs top-n .. top-1 left to right;
				// the collection ran right to left, so reverse.
				for l, r := 0, len(parts)-1; l < r; l, r = l+1, r-1 {
					parts[l], parts[r] = parts[r], parts[l]
				}
				// GC-008: creation-side charge + eager chain (official
				// luaV_concat -> luaS_newlstr -> luaC_newobj caliber).
				x.L.Set(top-len(parts), x.L.NewString(strings.Join(parts, "")))
				n = len(parts)
			}
		}
		// "string length overflow" (lvm.c:672-675): unreachable in Go
		// (the allocator fails first — documented divergence).
		total -= n - 1 // popped 'n' strings, pushed one
		if err := x.L.SetTopUnfilled(top - (n - 1)); err != nil {
			return err
		}
		if total <= 1 {
			return nil // repeat until only 1 result left (lvm.c:691)
		}
	}
}

// tostring coerces the value at idx to a string IN PLACE — the official
// tostring macro (lvm.c:628-631): a string passes through; a number is
// converted via luaO_tostring (the string is written back into the operand
// slot — observable); anything else reports false WITHOUT touching the slot.
func (x *execCtx) tostring(idx int) bool {
	v := x.L.Get(idx)
	switch {
	case v.IsString():
		return true
	case v.IsNumber():
		// GC-008: the official luaO_tostring number arm creates the string
		// through luaS_newlstr — charged at creation (lmem.c:212).
		x.L.Set(idx, x.L.NewString(value.NumberToString(v)))
		return true
	}
	return false
}
