package runtime

import "github.com/huism/golua54/internal/gc"

// GC-003 — the lua_gc mirror: the C API's garbage-collector control
// surface (lapi.c:1134-1229, read verbatim 2026-12-15). The library
// collectgarbage (internal/stdlib/base) sits on top of this; the option
// codes are the LUA_GC enum (lua.h:330-340).

// The LUA_GC option codes (lua.h:330-340, verbatim — code 8 is unused in
// the official enum).
const (
	GCStop       = 0  // LUA_GCSTOP: stop the collector (a user stop)
	GCRestart    = 1  // LUA_GCRESTART: restart after a stop, debt reset to 0
	GCCollect    = 2  // LUA_GCCOLLECT: perform a full collection
	GCCount      = 3  // LUA_GCCOUNT: current memory use, KB (totalbytes >> 10)
	GCCountB     = 4  // LUA_GCCOUNTB: the remainder of the KB split (& 0x3ff)
	GCStep       = 5  // LUA_GCSTEP: run one incremental "step" of the collector
	GCSetPause   = 6  // LUA_GCSETPAUSE: set the pause parameter, get the previous
	GCSetStepMul = 7  // LUA_GCSETSTEPMUL: set the step multiplier, get the previous
	GCIsRunning  = 9  // LUA_GCISRUNNING: whether the collector is running
	GCGen        = 10 // LUA_GCGEN: switch to generational mode (GC-004)
	GCInc        = 11 // LUA_GCINC: switch to incremental mode
)

// GC is the lua_gc mirror (lapi.c:1134-1229). 'what' is one of the GC*
// constants; 'data' carries the option's numeric arguments exactly where
// the official reads them via va_arg int — the C API's int is 32-bit, so
// each datum is truncated at this boundary (gcDataAt), mirroring
// lapi.c:1167/1184/1190/1200-1201/1213-1215. A missing datum reads as 0:
// the official's va_arg on a short list is undefined behavior, and the
// library always passes the luaL_optinteger default (0), so golua54
// mirrors the well-defined library path.
//
// The return is the official 'res': 0 for the stop/restart/collect family,
// the KB / remainder split for count/countb, the previous parameter value
// for setpause/setstepmul, the cycle-end signal for step, the previous
// mode code for generational/incremental, and -1 when the call is invalid
// — either an unknown option (the default arm, lapi.c:1226-1227) or the
// internal-stop gate (GCSTPGC set: every option is invalid, lapi.c:
// 1140-1141; unreachable from scripts until finalizers/close land,
// GC-006/007 — the unit tests set the flag directly).
//
// GC-004: the GCGen arm is live — the generational engine (entergen/
// atomic2gen/setminordebt, lgc.c:1333-1341; genminormul/genmajormul,
// lapi.c:1200-1207) landed in gcgen.go, and the mode switch runs
// luaC_changemode for real (no more ErrUnimplemented boundary).
func (L *State) GC(what int, data ...int) (int, error) {
	g := L.gc
	if g == nil {
		return -1, nil // no group: no collector to control (cannot happen post-newState)
	}
	if g.GcStp&gc.GcStpGc != 0 {
		// Entry gate (lapi.c:1140-1141, verbatim): an internal stop
		// invalidates EVERY option — the library maps -1 to
		// luaL_pushfail (nil) exactly where the official does
		// (checkvalres / pushmode's -1 arm).
		return -1, nil
	}
	switch what {
	case GCStop:
		g.GcStp = gc.GcStpUsr // stopped by the user (lapi.c:1144-1146)
		return 0, nil
	case GCRestart:
		g.Ledger.SetDebt(0) // luaE_setdebt(g, 0) (lapi.c:1147-1150)
		g.GcStp = 0         // (GCSTPGC must be already zero here)
		return 0, nil
	case GCCollect:
		// luaC_fullgc(L, 0) (lapi.c:1151-1154). No gcrunning gate: a
		// full collection runs even while the collector is user-stopped
		// (probe cg01: stop -> collect -> 0).
		L.Collect()
		return 0, nil
	case GCCount:
		// res = cast_int(gettotalbytes(g) >> 10) (lapi.c:1155-1159): the
		// KB half of the split; gettotalbytes = totalbytes + GCdebt
		// (lstate.h:394). The cast_int is the official's 32-bit int
		// truncation — identical for every realistic heap.
		return int(int32(g.Ledger.Total() >> 10)), nil
	case GCCountB:
		return int(g.Ledger.Total() & 0x3ff), nil // lapi.c:1160-1163
	case GCStep:
		return L.gcStep(gcDataAt(data, 0)), nil
	case GCSetPause:
		// res = getgcparam(gcpause); setgcparam(gcpause, data)
		// (lapi.c:1184-1189). The stored byte ×4 / ÷4 pair (lgc.h:
		// 135-136) mirrors the official lu_byte fields (lstate.h:
		// 273-274 — "some gc parameters are stored divided by 4 to
		// allow a maximum value up to 1023 in a 'lu_byte'", lgc.h:
		// 131-134), so values above 1020 truncate exactly as the
		// official's do (probe cg03: setpause(5000) reads back 904).
		old := g.GetPause()
		g.SetPause(gcDataAt(data, 0))
		return old, nil
	case GCSetStepMul:
		old := g.GetStepMul() // lapi.c:1190-1194
		g.SetStepMul(gcDataAt(data, 0))
		return old, nil
	case GCIsRunning:
		if g.GcRunning() { // gcrunning macro: gcstp == 0 (lgc.h:158)
			return 1, nil
		}
		return 0, nil
	case GCGen:
		// lapi.c:1200-1209 (verbatim): res = the PREVIOUS mode (the
		// isdecGCmodegen formula, lapi.c:1202); minormul/majormul arrive
		// as va_arg ints (32-bit truncation at gcDataAt); genminormul is
		// the RAW lu_byte field (lapi.c:1203 — no ÷4, unlike setgcparam's
		// pair); genmajormul goes through setgcparam (lapi.c:1205, ÷4);
		// both apply only when non-zero; then luaC_changemode(L, KGC_GEN)
		// (lapi.c:1207) — entergen runs the atomic cycle when the kind
		// differs. The GCSTPGC gate above still takes precedence (probe
		// order: gate first, lapi.c:1140).
		res := GCInc // isdecGCmodegen(g) ? LUA_GCGEN : LUA_GCINC (lapi.c:1202)
		if g.IsDecGCmodeGen() {
			res = GCGen
		}
		minormul := gcDataAt(data, 0) // va_arg (lapi.c:1200)
		majormul := gcDataAt(data, 1) // va_arg (lapi.c:1201)
		if minormul != 0 {
			g.GenMinorMul = byte(minormul) // raw field, lu_byte truncation (lapi.c:1203)
		}
		if majormul != 0 {
			g.SetGenMajorMul(majormul) // setgcparam (lapi.c:1205)
		}
		L.changeMode(gc.KGCGen) // lapi.c:1207
		return res, nil
	case GCInc:
		return L.gcInc(gcDataAt(data, 0), gcDataAt(data, 1), gcDataAt(data, 2)), nil
	default:
		return -1, nil // invalid option (lapi.c:1226-1227)
	}
}

// gcStep mirrors the LUA_GCSTEP case (lapi.c:1166-1183, verbatim): the
// debt starts at 1 ("=1 to signal that it did an actual step"), gcstp is
// temporarily cleared so the step runs even while the collector is
// user-stopped (GCSTPGC is guaranteed zero by the entry gate), then
// restored. data == 0 does a basic step (setdebt(0) + luaC_step); data > 0
// adds data*1024 bytes to the debt and lets luaC_checkGC decide — the
// step runs only when the summed debt went positive, so a small data
// against a deeply parked debt does NOT step and reports no cycle end
// (the s07b accumulation shape: repeated small steps add 1024 bytes each
// until the debt crosses zero). The return signals the end of a cycle:
// debt > 0 AND gcstate == GCSpause after the step machinery (probe cg04:
// a stopped collector still steps, and isrunning stays false).
func (L *State) gcStep(data int) int {
	g := L.gc
	var debt int64 = 1 // =1 to signal that it did an actual step
	oldStp := g.GcStp
	g.GcStp = 0 // allow GC to run (GCSTPGC must be zero here)
	if data == 0 {
		g.Ledger.SetDebt(0) // do a basic step (lapi.c:1170-1172)
		L.Step()            // luaC_step (lgc.c:1695-1705)
	} else {
		debt = int64(data)*1024 + g.Ledger.GCDebt // add 'data' to total debt
		g.Ledger.SetDebt(debt)
		L.CheckGC() // luaC_checkGC: step only when the debt is positive
	}
	g.GcStp = oldStp // restore previous state (lapi.c:1179)
	if debt > 0 && g.GcState == gc.GCSpause {
		return 1 // signal it (lapi.c:1180-1182): end of cycle
	}
	return 0
}

// gcInc mirrors the LUA_GCINC case (lapi.c:1211-1226, verbatim): res is
// the PREVIOUS mode (isdecGCmodegen — lgc.h:149: gckind == KGC_GEN ||
// lastatomic != 0), the three parameters are applied only when non-zero
// (the ÷4 byte pair for pause/stepmul, lapi.c:1216-1220; the raw lu_byte
// gcstepsize, lapi.c:1221-1222), then luaC_changemode(L, KGC_INC).
//
// changemode (lgc.c:1364-1373) runs enterinc only when the kind differs
// (GC-004: the generational kind is reachable — probe gn01's alternation),
// then the UNCONDITIONAL tail: lastatomic = 0. Probe cg05/gn03: the
// library reports the mode BEFORE the switch.
func (L *State) gcInc(pause, stepmul, stepsize int) int {
	g := L.gc
	res := GCInc // isdecGCmodegen(g) ? LUA_GCGEN : LUA_GCINC (lapi.c:1215)
	if g.IsDecGCmodeGen() {
		res = GCGen
	}
	if pause != 0 {
		g.SetPause(pause) // setgcparam(gcpause, pause) (lapi.c:1216-1217)
	}
	if stepmul != 0 {
		g.SetStepMul(stepmul) // setgcparam(gcstepmul, stepmul) (lapi.c:1218-1219)
	}
	if stepsize != 0 {
		g.GcStepSize = byte(stepsize) // raw field, lu_byte truncation (lapi.c:1220-1221)
	}
	L.changeMode(gc.KGCInc) // luaC_changemode (lapi.c:1223)
	return res
}

// gcDataAt reads the i-th lua_gc datum with the official int width: the C
// API takes 'int' (32-bit) through va_arg (lapi.c:1167/1184/1190/
// 1200-1201/1213-1215) — golua54's Go int is 64-bit, so the boundary
// truncates here (probe cg03: setpause(4294967596) stores 300, the
// (int) 2^32 wrap). A missing datum reads as 0 (the library's
// luaL_optinteger default); the official's short va_arg list is undefined
// behavior, so golua54 mirrors the well-defined library path.
func gcDataAt(data []int, i int) int {
	if i >= len(data) {
		return 0
	}
	return int(int32(data[i]))
}
