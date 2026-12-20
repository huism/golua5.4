package vm

// VM-002 table-family opcodes (official lvm.c:1257-1401), the chain
// machinery luaV_finishget / luaV_finishset (lvm.c:289-375) and
// luaV_objlen (lvm.c:698-724).
//
// Access pattern (every GET/SET case): a raw fastget against the object
// first — a table with the key present stores/overwrites RAW (luaV_finishfastset,
// setobj2t: metamethods are NOT consulted on a hit); a miss (or a non-table
// object) falls into luaV_finishget / luaV_finishset, which follow the
// __index / __newindex chain. The official fastget/fastgeti/luaH_getshortstr/
// luaH_getstr distinction (lvm.h:85-116) is performance-only: golua54's
// table.Get mirrors luaH_get (raw, key normalization included), one path.
//
// finishget/finishset loop at most MAXTAGLOOP (2000) times. Each iteration
// resolves the metamethod of the current t:
//   - t a table without the metamethod: finishget stores nil into the result
//     (official setnilvalue), finishset stores RAW (luaH_finishset — key
//     errors "table index is nil"/"table index is NaN" surface here);
//   - t not a table without the metamethod: luaG_typeerror(t, "index") — the
//     message says "index" even on the __newindex path (probe-verified);
//   - the metamethod is a function: executed (VM-007) — finishget via
//     callTMres (result into R[A]), finishset via callTM (return ignored),
//     each under a savestate mirroring the official Protect site;
//   - otherwise the metamethod VALUE becomes the new t (chain following —
//     it is never called here); a chain-table key HIT on the finishset path
//     stores raw into that entry (setobj2t).
//
// Window orders mirror the operand reads of each official case:
//   GETTABUP A(result) -> B(upvalue index) -> C(K string)   lvm.c:1257-1268
//   GETTABLE A -> B -> C                                    lvm.c:1270-1284
//   GETI     A -> B (C = raw integer key, synthesized)      lvm.c:1285-1299
//   GETFIELD A -> B (C = K string)                          lvm.c:1300-1312
//   SETTABUP A(upvalue index) -> B(K string) -> C(RK)       lvm.c:1313-1325
//   SETTABLE A -> B -> C(RK)                                lvm.c:1326-1340
//   SETI     A (B = raw integer key, C = RK value)          lvm.c:1341-1355
//   SETFIELD A -> B(K string) -> C(RK)                      lvm.c:1356-1368
//   NEWTABLE A (+ the mandatory EXTRAARG word)              lvm.c:1369-1387
//   SELF     A -> A+1 -> B -> key(RKC string)               lvm.c:1388-1401
//
// NEWTABLE divergence (documented): the official pre-sizes via B/C and the
// EXTRAARG word (k=1 adds Ax*(MAXARG_C+1), lvm.c:1371-1378); golua54 ignores
// the size hints — the table package grows on demand (capacity-hint
// approximation) — but still consumes and validates the EXTRAARG word
// (the official reads *pc unconditionally, pc++).
//
// SELF copies R[B] into R[A+1] BEFORE the lookup (setobj2s(ra+1, rb),
// lvm.c:1394); golua54 validates the key first (the official tsvalue assert
// covers the string requirement of both RK forms).

import (
	"strconv"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// rawSet is the official luaH_finishset / luaV_finishfastset raw store: no
// metamethod, and the key errors (nil/NaN) are raised as Lua error values
// (luaH_newkey -> luaG_runerror, ltable.c).
func (x *execCtx) rawSet(t value.Value, key, val value.Value) error {
	tbl, _ := table.AsTable(t)
	if err := tbl.Set(key, val); err != nil {
		return x.raiseRunError(err.Error())
	}
	// GC-005: eagerly chain reference-kind children of a grouped table so
	// weak-table dead-key detection sees a meaningful color (an unlinked child
	// reads non-white and would never be cleared). No-op for host-owned tables
	// and for children already chained at creation.
	x.L.RegisterTableStore(tbl, key, val)
	return nil
}

// finishGet is luaV_finishget (lvm.c:289-322): resolve resIdx = obj[key]
// following the __index chain. t starts as obj; a table without __index
// yields nil; a non-table without __index raises typeerror(t, "index"); a
// function __index is executed (official Protect site, lvm.c:1267/1282/...:
// callTMres(tm, t, key, val) — t is the chain-position object, probe p03:
// same-as-base=true on every hop, raw keys including non-strings); any other
// __index value becomes the new t and is fastget-ed against (a chain-table
// hit stores).
//
// uvIdx is the upvalue-cell identity of the ENTRY object: GETTABUP passes
// the official upvalue cell pointer (cl->upvals[B]->v.p, lvm.c:1257-1268)
// through luaV_finishget, so a hop-0 typeerror names the upvalue via
// getupvalname's pointer match (ldebug.c:702-717). golua54 threads the
// index instead (values, not pointers); -1 for every register-origin site.
// reg is the ENTRY object's frame register (the official vRB(i) slot the
// caller passes as t, lvm.c:1270-1311/1388-1401): hop-0 typeerrors name it
// through varInfoReg. Chain positions (loop > 0) are table-field values —
// never cells nor slots — so both identity arms apply at loop 0 only.
func (x *execCtx) finishGet(obj, key value.Value, resIdx, uvIdx, reg int) error {
	t := obj
	isTable := t.Kind() == value.KindTable
	for loop := 0; loop < maxTagLoop; loop++ {
		tm, found := x.getTMByObj(t, tmIndex)
		if !found {
			if isTable {
				// Official slot!=NULL branch: fasttm absent -> setnilvalue(val).
				x.L.Set(resIdx, value.Nil())
				return nil
			}
			// Official slot==NULL branch: gettmbyobj absent -> typeerror.
			// The blamed pointer is the caller's (lvm.c:298 luaG_typeerror(L,
			// t, "index")): hop 0 carries the entry identity — upvalue cell
			// (uvIdx) or the operand's register (reg); chain positions (loop
			// > 0) and unknown origins blame the luaT_gettmbyobj-returned
			// pointer (a metatable-array slot or the nilvalue singleton,
			// ltm.c:55-95), which is never a frame slot nor a cell — the
			// official message is bare there.
			if loop == 0 {
				if uvIdx >= 0 {
					return x.luaTypeErrorUpval(t, "index", uvIdx)
				}
				if reg >= 0 {
					return x.luaTypeErrorReg(t, "index", reg)
				}
			}
			return x.luaTypeErrorBare(t, "index")
		}
		if isFunctionValue(tm) {
			// Official: Protect(luaT_callTMres(L, tm, t, key, val)) — the
			// metamethod receives the chain-position object t and the raw key.
			if err := x.savestate(); err != nil {
				return err
			}
			return x.callTMres(tm, t, key, resIdx)
		}
		t = tm // try to access tm[key] (chain following)
		if tbl, ok := table.AsTable(t); ok {
			// Official luaV_fastget(t, key, slot, luaH_get): a hit stores.
			if v := tbl.Get(key); !v.IsNil() {
				x.L.Set(resIdx, v)
				return nil
			}
			isTable = true
		} else {
			isTable = false // fastget sets slot=NULL for a non-table
		}
	}
	return x.raiseRunError("'__index' chain too long; possible loop")
}

// finishSet is luaV_finishset (lvm.c:332-375): perform obj[key] = val
// following the __newindex chain. A table without __newindex stores RAW
// (luaH_finishset — the nil/NaN key errors surface from the table package);
// a non-table without __newindex raises typeerror(t, "index") — the message
// says "index", NOT "newindex" (probe-verified). A chain-table key HIT
// stores raw into that entry (setobj2t); a miss keeps the chain going.
//
// uvIdx is the upvalue-cell identity of the ENTRY object (SETTABUP passes
// the official upvalue cell pointer, lvm.c:1313-1325 — see finishGet's
// doc); -1 for every register-origin site. reg is the ENTRY object's frame
// register (the official s2v(RA(i)) slot the caller passes as t,
// lvm.c:1326-1368): hop-0 typeerrors name it through varInfoReg.
func (x *execCtx) finishSet(obj, key, val value.Value, uvIdx, reg int) error {
	t := obj
	isTable := t.Kind() == value.KindTable
	for loop := 0; loop < maxTagLoop; loop++ {
		tm, found := x.getTMByObj(t, tmNewindex)
		if !found {
			if isTable {
				return x.rawSet(t, key, val) // luaH_finishset: raw store
			}
			// slot==NULL: "index", not "newindex" (lvm.c:355) — the blamed
			// pointer carries the entry identity at hop 0 and is the
			// unnameable gettmbyobj pointer thereafter (finishGet's doc).
			if loop == 0 {
				if uvIdx >= 0 {
					return x.luaTypeErrorUpval(t, "index", uvIdx)
				}
				if reg >= 0 {
					return x.luaTypeErrorReg(t, "index", reg)
				}
			}
			return x.luaTypeErrorBare(t, "index")
		}
		if isFunctionValue(tm) {
			// Official: Protect(luaT_callTM(L, tm, t, key, val)) (finishset
			// sites, lvm.c:1313/1326/1341/1356) — four slots, zero results:
			// the metamethod's return value is ignored (probe p04). t is the
			// chain-position object (probe p04: t-is-b=true).
			if err := x.savestate(); err != nil {
				return err
			}
			return x.callTM(tm, t, key, val)
		}
		t = tm
		if tbl, ok := table.AsTable(t); ok {
			// Official fastget hit -> setobj2t(slot, val): raw store.
			if v := tbl.Get(key); !v.IsNil() {
				return x.rawSet(t, key, val)
			}
			isTable = true
		} else {
			isTable = false
		}
	}
	return x.raiseRunError("'__newindex' chain too long; possible loop")
}

// execLen is luaV_objlen (lvm.c:698-724): R[A] = #R[B]. A table consults
// __len (fasttm on its own metatable) else luaH_getn; a string yields its
// byte length; everything else consults gettmbyobj and raises
// typeerror(o, "get length of") when absent (the string/function default
// metatables are Phase 8 — in the bare core only tables can carry __len).
// The official OP_LEN site wraps objlen in Protect (lvm.c:1583-1596) — the
// found-metamethod branches savestate here; callTMres receives the SAME
// object twice (callTMres(tm, rb, rb, ra), lvm.c:711/722 — probe p06).
//
// reg is the operand's frame register (the official vRB(i) slot objlen
// blames — luaG_typeerror(L, rb, "get length of"), lvm.c:698-724): the
// raise names it through varInfoReg; -1 (the C-API seam) yields the bare
// form the official's isLua gate produces for a C frame.
func (x *execCtx) execLen(o value.Value, resIdx, reg int) error {
	switch o.Kind() {
	case value.KindTable:
		if tm, found := x.getTMByObj(o, tmLen); found {
			if err := x.savestate(); err != nil {
				return err
			}
			return x.callTMres(tm, o, o, resIdx)
		}
		tbl, _ := table.AsTable(o)
		x.L.Set(resIdx, value.Int(tbl.Len())) // luaH_getn (border, KI-013)
		return nil
	case value.KindString:
		// Official LUA_VSHRSTR/LUA_VLNGSTR: shrlen / lnglen — the byte
		// length (golua54 strings are one kind; UTF-8 lead bytes count).
		x.L.Set(resIdx, value.Int(int64(len(o.Str()))))
		return nil
	default:
		if tm, found := x.getTMByObj(o, tmLen); found {
			if err := x.savestate(); err != nil {
				return err
			}
			return x.callTMres(tm, o, o, resIdx)
		}
		if reg >= 0 {
			return x.luaTypeErrorReg(o, "get length of", reg)
		}
		return x.luaTypeErrorBare(o, "get length of")
	}
}

// selfKey resolves SELF's RKC key (lvm.c:1392-1393, tsvalue assert): k=1
// reads K[C] (must be a string constant), k=0 reads R[C] (golua54 requires a
// string there too — the compiler only emits SELF with string keys).
func (x *execCtx) selfKey(i bytecode.Instruction) (value.Value, error) {
	if i.K() != 0 {
		return x.stringKey(i.C())
	}
	v, err := x.getReg(i.C(), "C")
	if err != nil {
		return value.Nil(), err
	}
	if !v.IsString() {
		return value.Nil(), x.illegal("register C=" + strconv.Itoa(i.C()) +
			" is not a string")
	}
	return v, nil
}

// execTable runs the table family.
func (x *execCtx) execTable(op bytecode.OpCode, i bytecode.Instruction) error {
	switch op {
	case bytecode.OpGettabup:
		// lvm.c:1257-1268: R[A] := UpValue[B][K[C]]; K[C] is a short string.
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		obj, err := x.upvalueValue(i.B()) // B = upvalue index
		if err != nil {
			return err
		}
		key, err := x.stringKey(i.C())
		if err != nil {
			return err
		}
		if tbl, ok := table.AsTable(obj); ok {
			if v := tbl.Get(key); !v.IsNil() {
				x.L.Set(aIdx, v) // fastget hit (luaH_getshortstr)
				return nil
			}
		}
		// GETTABUP entry object: the official upvalue cell (i.B()) — the
		// getupvalname pointer-match arm (ldebug.c:702-717).
		return x.finishGet(obj, key, aIdx, i.B(), -1)

	case bytecode.OpGettable:
		// lvm.c:1270-1284: R[A] := R[B][R[C]]; an integer key takes the
		// fastgeti track (performance-only — table.Get normalizes).
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		bIdx, err := x.regIdx(i.B(), "B")
		if err != nil {
			return err
		}
		cIdx, err := x.regIdx(i.C(), "C")
		if err != nil {
			return err
		}
		obj, key := x.L.Get(bIdx), x.L.Get(cIdx)
		if tbl, ok := table.AsTable(obj); ok {
			if v := tbl.Get(key); !v.IsNil() {
				x.L.Set(aIdx, v) // fastgeti / fastget hit
				return nil
			}
		}
		return x.finishGet(obj, key, aIdx, -1, i.B())

	case bytecode.OpGeti:
		// lvm.c:1285-1299: R[A] := R[B][C] with C the RAW 0..255 integer
		// key; a miss synthesizes the integer key for finishget. Negative
		// keys cannot be encoded (the compiler uses GETTABLE + LOADK).
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		bIdx, err := x.regIdx(i.B(), "B")
		if err != nil {
			return err
		}
		obj := x.L.Get(bIdx)
		key := value.Int(int64(i.C())) // raw C (setivalue(&key, c), lvm.c:1295)
		if tbl, ok := table.AsTable(obj); ok {
			if v := tbl.Get(key); !v.IsNil() {
				x.L.Set(aIdx, v) // fastgeti hit
				return nil
			}
		}
		return x.finishGet(obj, key, aIdx, -1, i.B())

	case bytecode.OpGetfield:
		// lvm.c:1300-1312: R[A] := R[B][K[C]]; K[C] is a short string.
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		bIdx, err := x.regIdx(i.B(), "B")
		if err != nil {
			return err
		}
		key, err := x.stringKey(i.C())
		if err != nil {
			return err
		}
		obj := x.L.Get(bIdx)
		if tbl, ok := table.AsTable(obj); ok {
			if v := tbl.Get(key); !v.IsNil() {
				x.L.Set(aIdx, v) // fastget hit (luaH_getshortstr)
				return nil
			}
		}
		return x.finishGet(obj, key, aIdx, -1, i.B())

	case bytecode.OpSettabup:
		// lvm.c:1313-1325: UpValue[A][K[B]] := RK(C) — A is the upvalue
		// index, K[B] a short string. A raw hit stores (finishfastset).
		obj, err := x.upvalueValue(i.A())
		if err != nil {
			return err
		}
		key, err := x.stringKey(i.B())
		if err != nil {
			return err
		}
		val, err := x.rkValue(i.C(), i.K())
		if err != nil {
			return err
		}
		if tbl, ok := table.AsTable(obj); ok {
			if v := tbl.Get(key); !v.IsNil() {
				return x.rawSet(obj, key, val) // finishfastset: raw store
			}
		}
		// SETTABUP entry object: the official upvalue cell (i.A()).
		return x.finishSet(obj, key, val, i.A(), -1)

	case bytecode.OpSettable:
		// lvm.c:1326-1340: R[A][R[B]] := RK(C) — the table is R[A], the key
		// R[B]; an integer key takes the fastgeti track.
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		bIdx, err := x.regIdx(i.B(), "B")
		if err != nil {
			return err
		}
		val, err := x.rkValue(i.C(), i.K())
		if err != nil {
			return err
		}
		obj, key := x.L.Get(aIdx), x.L.Get(bIdx)
		if tbl, ok := table.AsTable(obj); ok {
			if v := tbl.Get(key); !v.IsNil() {
				return x.rawSet(obj, key, val) // finishfastset: raw store
			}
		}
		return x.finishSet(obj, key, val, -1, i.A())

	case bytecode.OpSeti:
		// lvm.c:1341-1355: R[A][B] := RK(C) with B the RAW integer key.
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		val, err := x.rkValue(i.C(), i.K())
		if err != nil {
			return err
		}
		obj := x.L.Get(aIdx)
		key := value.Int(int64(i.B())) // raw B (setivalue(&key, c), lvm.c:1351)
		if tbl, ok := table.AsTable(obj); ok {
			if v := tbl.Get(key); !v.IsNil() {
				return x.rawSet(obj, key, val) // finishfastset: raw store
			}
		}
		return x.finishSet(obj, key, val, -1, i.A())

	case bytecode.OpSetfield:
		// lvm.c:1356-1368: R[A][K[B]] := RK(C); K[B] a short string.
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		key, err := x.stringKey(i.B())
		if err != nil {
			return err
		}
		val, err := x.rkValue(i.C(), i.K())
		if err != nil {
			return err
		}
		obj := x.L.Get(aIdx)
		if tbl, ok := table.AsTable(obj); ok {
			if v := tbl.Get(key); !v.IsNil() {
				return x.rawSet(obj, key, val) // finishfastset: raw store
			}
		}
		return x.finishSet(obj, key, val, -1, i.A())

	case bytecode.OpNewtable:
		// lvm.c:1369-1387: create a table into R[A], raise top to R[A]+1,
		// consume the EXTRAARG word (pc++ unconditional). Size hints are
		// ignored (file doc: capacity-hint approximation).
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		w := x.pc + 1
		if w >= len(x.code) {
			return x.illegalAt(x.pc, "OP_NEWTABLE requires the following OP_EXTRAARG")
		}
		ex := x.code[w]
		if ex.Opcode() != bytecode.OpExtraarg {
			return x.illegalAt(w, "expected OP_EXTRAARG after OP_NEWTABLE")
		}
		// SEC-002: the birth probe — the empty-table estimate (EmptyGCSize,
		// the GCSize caliber at zero entries) through the memory projection.
		// The probe gates; the JoinTable charge then accounts the actual
		// size (the projection is relative to what is already charged).
		if err := x.L.CheckMemory(int64(table.EmptyGCSize())); err != nil {
			return err
		}
		tbl := table.New()
		// GC-001 design D: the table enters a Lua context here, so it
		// joins the group — Wrap then chains the object into the allgc
		// (the official chains every table from birth, luaH_new ->
		// luaC_newobj).
		x.L.JoinTable(tbl)
		x.L.Set(aIdx, tbl.Wrap())
		if err := x.L.SetTopUnfilled(aIdx + 1); err != nil { // L->top = ra+1
			return err
		}
		x.L.CheckGC()  // lvm.c:1385: the OP_NEWTABLE step site (checkGC ra+1; the official pre-hook's top bump serves the OOM message — no counterpart)
		x.next = w + 1 // skip the EXTRAARG word (official pc++)
		return nil

	case bytecode.OpSelf:
		// lvm.c:1388-1401: R[A+1] := R[B]; R[A] := R[B][RK(C)] — the self
		// copy happens BEFORE the lookup (golua54 validates the key first).
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		if _, err := x.regIdx(i.A()+1, "A+1"); err != nil {
			return err
		}
		bIdx, err := x.regIdx(i.B(), "B")
		if err != nil {
			return err
		}
		key, err := x.selfKey(i) // RKC must be a string
		if err != nil {
			return err
		}
		obj := x.L.Get(bIdx)
		x.L.Set(aIdx+1, obj) // setobj2s(ra+1, rb), lvm.c:1394
		if tbl, ok := table.AsTable(obj); ok {
			if v := tbl.Get(key); !v.IsNil() {
				x.L.Set(aIdx, v) // fastget hit (luaH_getstr)
				return nil
			}
		}
		return x.finishGet(obj, key, aIdx, -1, i.B())
	}
	return nil // unreachable: dispatch routes only table opcodes here
}
