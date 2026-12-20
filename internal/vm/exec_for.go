package vm

// VM-003 for-loop execution: the numeric-for family (OP_FORPREP
// lvm.c:1811-1817, OP_FORLOOP lvm.c:1792-1810, with the official helpers
// forprep lvm.c:208-260, forlimit lvm.c:178-205, floatforloop
// lvm.c:268-281 and the conversions luaV_tointeger lvm.c:154-159 /
// luaV_tonumber_ lvm.c:105-117) and the generic-for family (OP_TFORPREP
// lvm.c:1818-1826, OP_TFORCALL lvm.c:1827-1843, OP_TFORLOOP
// lvm.c:1844-1852).
//
// Register layout (lopcodes.h:290-300; golua54's compiler mirrors the
// official forbody/forlist — verified CMP-005):
//
//	numeric for:  R[A]   internal index (integer: loop counter; float: index)
//	              R[A+1] loop counter (integer) / limit (float)
//	              R[A+2] step
//	              R[A+3] control variable (the visible loop variable)
//	generic for:  R[A]   iterator function   R[A+1] state
//	              R[A+2] control variable    R[A+3] to-be-closed (hidden)
//	              R[A+4..] declared variables (TFORCALL results land there)
//
// Jump offsets: the official pc is post-fetch when Bx is applied, golua54's
// x.pc is the current instruction — the compiler stores plain distances
// (fixforjump: forward = dest-(pc+1), backward negated), so the golua54
// targets are: FORPREP skip -> x.pc+Bx+2 (lands past FORLOOP), FORLOOP /
// TFORLOOP continue -> x.pc+1-Bx (body start), TFORPREP -> x.pc+1+Bx (lands
// on TFORCALL). Bx can be negative (backward jumps) — the loop's pc bounds
// check catches malformed code.
//
// savestate/updatestack (the official hook and stack-relocation points
// around the for opcodes) have no Go analog: stack indices survive
// reallocation (frame.go), and hooks/traps are Phase 5/8.

import (
	"math"
	"strconv"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// execFor runs the for family: the numeric-for and generic-for opcodes.
func (x *execCtx) execFor(op bytecode.OpCode, i bytecode.Instruction) error {
	switch op {
	case bytecode.OpForprep:
		return x.execForprep(i)
	case bytecode.OpForloop:
		return x.execForloop(i)
	case bytecode.OpTforprep:
		return x.execTforprep(i)
	case bytecode.OpTforcall:
		return x.execTforcall(i)
	case bytecode.OpTforloop:
		return x.execTforloop(i)
	default:
		return x.illegal("opcode " + op.String() + " in for family")
	}
}

// forWindow resolves the loop's R[A] and verifies the hidden-register run
// [A, A+n) stays inside the frame window. The compiler always reserves it
// (fornum: 3 hidden + 1 control; forlist: 4 hidden + declared vars), so
// this only fires for hand-built protos — the official release build would
// read/write past the window (lua_assert only); golua54 reports instead
// (package doc boundary policy).
func (x *execCtx) forWindow(i bytecode.Instruction, n int) (int, error) {
	ra, err := x.regIdx(i.A(), "A")
	if err != nil {
		return 0, err
	}
	if i.A()+n > x.fsize {
		return 0, x.illegal("for-loop registers R[A]..R[A+" + strconv.Itoa(n-1) +
			"] exceed frame window [0," + strconv.Itoa(x.fsize) + ")")
	}
	return ra, nil
}

// --- numeric for -----------------------------------------------------------

// toInteger mirrors luaV_tointeger (lvm.c:154-159): a numeric string is
// converted first (l_strton), then the value itself — integers pass
// through, floats round per mode (luaV_tointegerns lvm.c:140-147 ->
// value.FltToInt), anything else fails.
func toInteger(v value.Value, mode value.F2Imode) (int64, bool) {
	if v.Kind() == value.KindString {
		n, ok := value.Str2Num(v.Str())
		if !ok {
			return 0, false
		}
		v = n
	}
	switch v.Kind() {
	case value.KindInt:
		return v.Int(), true
	case value.KindFloat:
		return value.FltToInt(v.Float(), mode)
	default:
		return 0, false
	}
}

// toNumberFloat mirrors the tonumber macro's luaV_tonumber_ (lvm.c:105-
// 117): a numeric string converts first (l_strton), then floats pass
// through and integers cast to float; anything else fails.
func toNumberFloat(v value.Value) (float64, bool) {
	if v.Kind() == value.KindString {
		n, ok := value.Str2Num(v.Str())
		if !ok {
			return 0, false
		}
		v = n
	}
	switch v.Kind() {
	case value.KindFloat:
		return v.Float(), true
	case value.KindInt:
		return float64(v.Int()), true
	default:
		return 0, false
	}
}

// forerror mirrors luaG_forerror (ldebug.c:781-784): "bad 'for' %s (number
// expected, got %s)" with the official object type name (luaT_objtypename:
// metatable __name, else the standard type name — x.objTypeName).
func (x *execCtx) forerror(v value.Value, what string) error {
	return x.raiseRunError("bad 'for' " + what +
		" (number expected, got " + x.objTypeName(v) + ")")
}

// forlimit mirrors the official forlimit (lvm.c:178-205): coerce the limit
// to an integer rounding per the step direction (step<0 -> ceil, else
// floor, with numeric-string coercion); when that fails, fall back to the
// float domain and clip — a positive out-of-range limit becomes MaxInt64
// (and skips the loop when step<0: no integer is below it), a negative one
// becomes MinInt64 (skipping when step>0). A non-number limit raises
// "bad 'for' limit". The return mirrors the official: the (possibly
// clipped) integer limit and whether the loop must not run at all
// (step>0: init > limit; step<0: init < limit).
func (x *execCtx) forlimit(init int64, lim value.Value, step int64) (int64, bool, error) {
	mode := value.F2Ifloor
	if step < 0 {
		mode = value.F2Iceil
	}
	limit, ok := toInteger(lim, mode)
	if !ok {
		// Not coercible to an integer: try the float domain.
		flim, ok2 := toNumberFloat(lim)
		if !ok2 {
			return 0, false, x.forerror(lim, "limit")
		}
		if flim > 0 { // luai_numlt(0, flim): positive -> too large
			if step < 0 {
				return 0, true, nil // initial value must be less than it
			}
			limit = math.MaxInt64 // LUA_MAXINTEGER truncate (lvm.c:196)
		} else {
			// Less than min integer (or -0.0/NaN-free negative).
			if step > 0 {
				return 0, true, nil // initial value must be greater than it
			}
			limit = math.MinInt64 // LUA_MININTEGER truncate (lvm.c:199)
		}
	}
	if step > 0 {
		return limit, init > limit, nil // not to run?
	}
	return limit, init < limit, nil
}

// forprep mirrors the official forprep (lvm.c:208-260): prepare the four
// loop registers and report whether the loop must be skipped. Integer
// loop (initial and step both integers): the control variable is seeded,
// the limit coerced, and the loop counter computed with unsigned wrap
// arithmetic (l_castS2U; Go's uint64 conversions wrap identically). The
// counter replaces the limit slot. Otherwise everything becomes floats and
// the registers are re-stored as floats ("make sure internal values are
// all floats", lvm.c:255-259).
func (x *execCtx) forprep(ra int) (bool, error) {
	pinit := x.L.Get(ra)
	plimit := x.L.Get(ra + 1)
	pstep := x.L.Get(ra + 2)
	if pinit.Kind() == value.KindInt && pstep.Kind() == value.KindInt {
		// Integer loop (ttisinteger(pinit) && ttisinteger(pstep)).
		init := pinit.Int()
		step := pstep.Int()
		if step == 0 {
			return false, x.raiseRunError("'for' step is zero") // lvm.c:216-217
		}
		x.L.Set(ra+3, value.Int(init)) // control variable (lvm.c:219)
		limit, skip, err := x.forlimit(init, plimit, step)
		if err != nil {
			return false, err
		}
		if skip {
			return true, nil // skip the loop (lvm.c:221-222)
		}
		// Prepare the loop counter in place of the limit (lvm.c:224-238).
		var count uint64
		if step > 0 {
			count = uint64(limit) - uint64(init)
			if step != 1 { // avoid division in the too common case
				count /= uint64(step)
			}
		} else {
			count = uint64(init) - uint64(limit)
			// 'step+1' avoids negating 'mininteger' (official comment).
			count /= uint64(-(step + 1)) + 1
		}
		x.L.Set(ra+1, value.Int(int64(count))) // l_castU2S(count)
		return false, nil
	}
	// Float loop: coerce limit, step, initial value in that order
	// (lvm.c:241-249); the first failure names its own operand.
	limitF, ok := toNumberFloat(plimit)
	if !ok {
		return false, x.forerror(plimit, "limit")
	}
	stepF, ok := toNumberFloat(pstep)
	if !ok {
		return false, x.forerror(pstep, "step")
	}
	initF, ok := toNumberFloat(pinit)
	if !ok {
		return false, x.forerror(pinit, "initial value")
	}
	if stepF == 0 {
		return false, x.raiseRunError("'for' step is zero") // lvm.c:246-247
	}
	// Skip check with the official's native float comparisons (NaN-safe:
	// every comparison involving NaN is false, matching luai_numlt).
	if stepF > 0 {
		if limitF < initF {
			return true, nil
		}
	} else {
		if initF < limitF {
			return true, nil
		}
	}
	// Make sure internal values are all floats (lvm.c:255-259).
	x.L.Set(ra+1, value.Float(limitF)) // limit
	x.L.Set(ra+2, value.Float(stepF))  // step
	x.L.Set(ra, value.Float(initF))    // internal index
	x.L.Set(ra+3, value.Float(initF))  // control variable
	return false, nil
}

// floatforloop mirrors the official floatforloop (lvm.c:268-281): advance
// the internal index by the step and report whether the loop continues
// (step>0: idx <= limit; step<0: limit <= idx — luai_numle, NaN-safe).
// The integer case is written inline in execForloop "for performance"
// (official comment) — golua54 mirrors that split.
func floatforloop(ra int, L *runtime.State) bool {
	step := L.Get(ra + 2).Float()
	limit := L.Get(ra + 1).Float()
	idx := L.Get(ra).Float() // internal index
	idx += step              // luai_numadd
	var cont bool
	if step > 0 {
		cont = idx <= limit // luai_numle(idx, limit)
	} else {
		cont = limit <= idx // luai_numle(limit, idx)
	}
	if cont {
		L.Set(ra, value.Float(idx))   // chgfltvalue: internal index
		L.Set(ra+3, value.Float(idx)) // and control variable
	}
	return cont
}

// execForprep runs OP_FORPREP (lvm.c:1811-1817): prepare the loop and jump
// past it (pc += Bx+1 post-fetch -> x.next = x.pc+Bx+2, landing one past
// FORLOOP — the loop exit) when the loop must not run. The savestate hook
// point is Phase 5/8.
func (x *execCtx) execForprep(i bytecode.Instruction) error {
	ra, err := x.forWindow(i, 4)
	if err != nil {
		return err
	}
	skip, err := x.forprep(ra)
	if err != nil {
		return err
	}
	if skip {
		x.next = x.pc + i.Bx() + 2 // skip the loop (lvm.c:1815)
	}
	return nil // otherwise fall through into the body
}

// execForloop runs OP_FORLOOP (lvm.c:1792-1810): advance the loop and jump
// back to the body start (pc -= Bx post-fetch -> x.next = x.pc+1-Bx) while
// iterations remain. The integer path decrements the unsigned counter and
// adds the step with two's-complement wrap (intop(+), lvm.c:1801 — Go's
// int64 addition wraps identically). A step slot that is neither integer
// nor float cannot occur in compiled code (FORPREP normalizes both loops);
// golua54 reports it for hand-built protos instead of reading it as
// garbage like the official release build would.
func (x *execCtx) execForloop(i bytecode.Instruction) error {
	ra, err := x.forWindow(i, 4)
	if err != nil {
		return err
	}
	if pstep := x.L.Get(ra + 2); pstep.Kind() == value.KindInt {
		// Integer loop: count > 0 -> still more iterations? (lvm.c:1794-1795)
		count := uint64(x.L.Get(ra + 1).Int()) // l_castS2U(ivalue)
		if count > 0 {
			step := pstep.Int()
			idx := x.L.Get(ra).Int()                 // internal index
			x.L.Set(ra+1, value.Int(int64(count-1))) // chgivalue: counter--
			idx = idx + step                         // intop(+): wraps
			x.L.Set(ra, value.Int(idx))              // internal index
			x.L.Set(ra+3, value.Int(idx))            // and control variable
			x.next = x.pc + 1 - i.Bx()               // pc -= Bx: jump back
		}
	} else if pstep.Kind() == value.KindFloat {
		if floatforloop(ra, x.L) {
			x.next = x.pc + 1 - i.Bx() // pc -= Bx: jump back
		}
	} else {
		return x.illegal("OP_FORLOOP step register is not a number")
	}
	// updatetrap (lvm.c:1808: "allows a signal to break the loop") — the
	// sync runs on EVERY path through the handler (jump or loop exit), like
	// the official's post-branch position.
	x.syncTrap()
	return nil
}

// --- generic for -----------------------------------------------------------

// execTforprep runs OP_TFORPREP (lvm.c:1818-1826): create the to-be-closed
// upvalue for R[A+3] (halfProtect(luaF_newtbcupval)), then jump to the
// TFORCALL (pc += Bx post-fetch -> x.next = x.pc+1+Bx; the official fetches
// the next instruction and lua_asserts it is OP_TFORCALL — golua54 jumps
// straight there and the loop's bounds check covers the fetch).
//
// newtbcupval is a no-op for false/nil (l_isfalse, lfunc.c:171-173) — the
// normal case: adjust_assign nil-pads the fourth hidden register whenever
// the iterator expression yields fewer than four values. A non-false slot
// registers on the to-be-closed list (VM-008: runtime.NewTbcUpvalue — the
// fourth value is already in R[A+3] at prep time because the forlist
// codegen runs the iterator expression with 4 results BEFORE TFORPREP;
// official r04 disassembly "CALL 2 1 5 ; 0 in 4 out" then "TFORPREP 2 3").
// The entry closes once at loop exit (leaveblock CLOSE) or on any exit
// path (break/goto — probes r04/t09/u08); a non-closable fourth value
// raises here (probe r05: "variable '(for state)' got a non-closable
// value"). The official halfProtect savestate is unobservable in golua54
// (no traps/hooks; SavedPc stamped per instruction).
func (x *execCtx) execTforprep(i bytecode.Instruction) error {
	ra, err := x.forWindow(i, 4)
	if err != nil {
		return err
	}
	if err := x.L.NewTbcUpvalue(ra + 3); err != nil {
		return err
	}
	x.next = x.pc + 1 + i.Bx() // pc += Bx: go to TFORCALL (lvm.c:1822)
	return nil
}

// execTforcall runs OP_TFORCALL (lvm.c:1827-1843): copy the iterator
// function, state and control variable to R[A+4..A+6] (the official memcpy
// of 3 slots), set top for the call area, and invoke the iterator through
// runtime.Call — a C-entry call, so the nCcalls budget applies exactly like
// the official ProtectNT(luaD_call(L, ra+4, C)) (ldo.c:672). C is the
// number of results = the visible control variables (lopcodes.h:298; the
// golua54 compiler emits it from forlist's nvars — see the CMP-005
// transcription correction in docs). The official then fetches the next
// instruction and lua_asserts OP_TFORLOOP; golua54 falls through (x.next
// default) and the loop dispatches TFORLOOP. The official updatestack(ci)
// ("stack may have changed") has no analog: ra is an index, not a pointer
// (frame.go).
func (x *execCtx) execTforcall(i bytecode.Instruction) error {
	ra, err := x.forWindow(i, 7)
	if err != nil {
		return err
	}
	// Push function, state, and control variable (memcpy ra+4 <- ra,
	// 3 slots) and set top for the call (lvm.c:1834-1836). The raw top
	// set leaves the extended slots unfilled, matching SetTopUnfilled.
	if err := x.L.SetTopUnfilled(ra + 7); err != nil {
		return err
	}
	x.L.Set(ra+4, x.L.Get(ra))   // iterator function
	x.L.Set(ra+5, x.L.Get(ra+1)) // state
	x.L.Set(ra+6, x.L.Get(ra+2)) // control variable
	// luaD_call(L, ra+4, C): nCcalls accounting per runtime.Call. The
	// official wraps the call in ProtectNT (lvm.c:1838) — the iterator can
	// run arbitrary code (including sethook), so the trap syncs after it.
	if err := x.L.Call(ra+4, i.C()); err != nil {
		return err
	}
	x.syncTrap()
	return nil
}

// execTforloop runs OP_TFORLOOP (lvm.c:1844-1852): while the iterator's
// first result R[A+4] is not nil, store it into the control variable R[A+2]
// and jump back to the body start (pc -= Bx post-fetch -> x.next =
// x.pc+1-Bx); a nil result ends the loop (fall through).
func (x *execCtx) execTforloop(i bytecode.Instruction) error {
	ra, err := x.forWindow(i, 5)
	if err != nil {
		return err
	}
	if v := x.L.Get(ra + 4); !v.IsNil() {
		x.L.Set(ra+2, v)           // save control variable (setobjs2s)
		x.next = x.pc + 1 - i.Bx() // pc -= Bx: jump back
	}
	return nil
}
