package vm

// VM-003 OP_SETLIST execution (lvm.c:1853-1876): fill the array part of
// the table at R[A] with the values in R[A+1..A+B], for keys last-n+1..
// last. Operands (lopcodes.h:301): B = number of values (0 = "up to top",
// the MULTRET/VARARG case), C = base index of the last key, k=1 adds
// GETARG_Ax(*pc)*(MAXARG_C+1) from the following OP_EXTRAARG word and
// consumes it (pc++). The table-side growth + fill is table.SetList
// (VM-003), whose goldens were derived from luac disassembly and official
// probes (internal/table/setlist_test.go).
//
// The official reads the values downward (array[last-1] <- ra+n, lvm.c:
// 1870-1874); golua54 collects them into a slice and lets SetList fill
// upward (slot last-n+j <- vals[j]) — the same final layout, and the
// resize-before-fill order matches the official (resizearray then the fill
// loop; lvm.c:1868-1869).

import (
	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// execSetlist runs OP_SETLIST.
func (x *execCtx) execSetlist(i bytecode.Instruction) error {
	ra, err := x.regIdx(i.A(), "A")
	if err != nil {
		return err
	}
	h, ok := table.AsTable(x.L.Get(ra))
	if !ok {
		// hvalue(s2v(ra)) (lvm.c:1857): the official assumes a table
		// (compiler invariant; lua_assert only in debug builds). Hand-built
		// violations are reported instead of reinterpreting the bits.
		return x.illegal("OP_SETLIST operand R[A] is not a table")
	}
	n := i.B()
	last := int64(i.C())
	if n == 0 {
		// n = top - ra - 1: "get up to the top" (lvm.c:1859-1860) — the
		// values were placed below top by the preceding MULTRET call or
		// OP_VARARG C=0.
		n = x.L.Top() - ra - 1
		if n < 0 {
			// Malformed frame geometry (ra above top): the official would
			// compute a negative last and silently do nothing; golua54
			// reports instead.
			return x.illegal("negative list count (ra above top)")
		}
	} else {
		// "correct top in case of emergency GC" (lvm.c:1861-1862): restore
		// top to the frame window end. No observable effect in golua54 (the
		// stack never relocates and Go's GC traces it whole); mirrored for
		// fidelity — it also makes a hand-built B=0 SETLIST after a B>0 one
		// read top the way the official would.
		if err := x.L.SetTopUnfilled(x.ci.Top); err != nil {
			return err
		}
	}
	last += int64(n)
	if i.K() != 0 {
		// last += GETARG_Ax(*pc) * (MAXARG_C + 1); pc++ (lvm.c:1864-1867):
		// consume the following OP_EXTRAARG word (the k bit marks it).
		w := x.pc + 1
		if w >= len(x.code) {
			return x.illegalAt(x.pc, "OP_SETLIST k=1 requires the following OP_EXTRAARG")
		}
		ex := x.code[w]
		if ex.Opcode() != bytecode.OpExtraarg {
			return x.illegalAt(w, "expected OP_EXTRAARG after OP_SETLIST")
		}
		last += int64(ex.Ax()) * 256 // MAXARG_C + 1
		x.next = w + 1               // skip the EXTRAARG word (official pc++)
	}
	// The values must sit below top: for B=0 they were just placed there
	// (ra+n = top-1); for B>0 top is the frame window end and the compiler
	// packed the values inside it. Hand-built violations are reported.
	if ra+n > x.L.Top() {
		return x.illegal("list values exceed top")
	}
	vals := make([]value.Value, n)
	for j := 0; j < n; j++ {
		vals[j] = x.L.Get(ra + 1 + j)
	}
	if err := h.SetList(last, vals...); err != nil {
		// The official luaM_error ("not enough memory" beyond MAXASIZE)
		// surfaces as a Lua error value (rawSet pattern, exec_table.go).
		return x.raiseRunError(err.Error())
	}
	// GC-005: SETLIST keys are integer array slots (never collectable), so
	// only the VALUES are eagerly chained for weak-table dead detection.
	x.L.RegisterTableSetList(h, vals)
	return nil
}
