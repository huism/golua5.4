package runtime

// GC-003 unit tests for the lua_gc mirror (gcapi.go) — every branch of
// lapi.c:1134-1229: the entry gate, the option switch arms, the step debt
// arithmetic, the parameter truncations and the GCGen boundary. Golden
// anchors: the /tmp/gc003 probes cg01-cg09 (official 5.4.9 binary,
// captured 2026-12-15 BEFORE this implementation); the library-level
// mirror of the same goldens lives in internal/stdlib/base and
// tests/integration.

import (
	"testing"

	"github.com/huism/golua54/internal/gc"
	"github.com/huism/golua54/internal/table"
)

func TestGCStopRestartIsRunning(t *testing.T) {
	// cg02 shape: a fresh state runs (the construction-time stop, GcStpGc,
	// is cleared by newState — state.go's f_luaopen mirror), stop makes
	// isrunning false, restart brings it back and zeroes the debt
	// (luaE_setdebt(g, 0), lapi.c:1148).
	L := NewState()
	if res, err := L.GC(GCIsRunning); err != nil || res != 1 {
		t.Errorf("fresh isrunning = (%d, %v), want (1, nil)", res, err)
	}
	if res, err := L.GC(GCStop); err != nil || res != 0 {
		t.Errorf("stop = (%d, %v), want (0, nil)", res, err)
	}
	if res, _ := L.GC(GCIsRunning); res != 0 {
		t.Errorf("isrunning while stopped = %d, want 0", res)
	}
	if L.GCGroup().GcStp != gc.GcStpUsr {
		t.Errorf("gcstp = %d, want GcStpUsr", L.GCGroup().GcStp)
	}
	if res, err := L.GC(GCRestart); err != nil || res != 0 {
		t.Errorf("restart = (%d, %v), want (0, nil)", res, err)
	}
	if res, _ := L.GC(GCIsRunning); res != 1 {
		t.Errorf("isrunning after restart = %d, want 1", res)
	}
	if debt := L.GCGroup().Ledger.GCDebt; debt != 0 {
		t.Errorf("GCdebt after restart = %d, want 0", debt)
	}
}

func TestGCStpGcGateAllOptions(t *testing.T) {
	// The entry gate (lapi.c:1140-1141): an internal stop (GCSTPGC — the
	// finalizer/close era, GC-006/007) invalidates EVERY option, including
	// GCGen (the gate precedes the boundary error) and the invalid codes.
	// Unreachable from scripts until GC-006/007 — set the flag directly.
	L := NewState()
	g := L.GCGroup()
	saved := g.GcStp
	g.GcStp = gc.GcStpGc // the gate flag itself: gcstp & GCSTPGC (lapi.c:1140)
	defer func() { g.GcStp = saved }()
	for _, what := range []int{
		GCStop, GCRestart, GCCollect, GCCount, GCCountB, GCStep,
		GCSetPause, GCSetStepMul, GCIsRunning, GCGen, GCInc, 8, 99,
	} {
		res, err := L.GC(what, 100, 200, 300)
		if err != nil || res != -1 {
			t.Errorf("GC(%d) while GCSTPGC = (%d, %v), want (-1, nil)", what, res, err)
		}
	}
	// No side effects: the gate flag is preserved by every gated call.
	if g.GcStp != gc.GcStpGc {
		t.Errorf("gcstp = %d, want the gate flag preserved", g.GcStp)
	}
}

func TestGCCountCountBSplit(t *testing.T) {
	// lapi.c:1155-1163: count = totalbytes >> 10 (KB), countb = the
	// & 0x3ff remainder; the library recombines k + b/1024 into the KB
	// float (lbaselib.c:216). The absolute value is the structural-estimate
	// caliber (TD-005(7)) — pin the arithmetic, not the official's bytes.
	L := NewState()
	total := L.GCGroup().Ledger.Total()
	k, err := L.GC(GCCount)
	if err != nil {
		t.Fatal(err)
	}
	b, err := L.GC(GCCountB)
	if err != nil {
		t.Fatal(err)
	}
	if k != int(int32(total>>10)) {
		t.Errorf("count = %d, want %d", k, total>>10)
	}
	if b != int(total&0x3ff) {
		t.Errorf("countb = %d, want %d", b, total&0x3ff)
	}
	if want := float64(total) / 1024.0; float64(k)+float64(b)/1024.0 != want {
		t.Errorf("k + b/1024 = %v, want %v", float64(k)+float64(b)/1024.0, want)
	}
}

func TestGCStepBasicSignal(t *testing.T) {
	// cg04 line 1: a basic step (data == 0) on the fresh state runs the
	// small heap to the end of the cycle -> the cycle-end signal 1
	// (lapi.c:1180-1182: debt > 0 && gcstate == GCSpause).
	L := NewState()
	if L.GCGroup().GcState != gc.GCSpause {
		t.Fatalf("fresh gcstate = %d, want GCSpause", L.GCGroup().GcState)
	}
	res, err := L.GC(GCStep, 0)
	if err != nil {
		t.Fatal(err)
	}
	if res != 1 {
		t.Errorf("step(0) fresh = %d, want 1 (the small heap completes the cycle)", res)
	}
	if L.GCGroup().GcState != gc.GCSpause {
		t.Errorf("gcstate after step = %d, want GCSpause", L.GCGroup().GcState)
	}
}

func TestGCStepWhileStopped(t *testing.T) {
	// cg04 lines 4-6 + the lapi.c:1179 restore: a user-stopped collector
	// still steps (the temporary gcstp clear lets it run) and stays
	// stopped afterwards.
	L := NewState()
	if _, err := L.GC(GCStop); err != nil {
		t.Fatal(err)
	}
	res, err := L.GC(GCStep, 0)
	if err != nil {
		t.Fatal(err)
	}
	if res != 1 {
		t.Errorf("step(0) while stopped = %d, want 1 (the temporary clear lets it run)", res)
	}
	if L.GCGroup().GcStp != gc.GcStpUsr {
		t.Errorf("gcstp = %d after step, want GcStpUsr (restored)", L.GCGroup().GcStp)
	}
	if res, _ := L.GC(GCIsRunning); res != 0 {
		t.Errorf("isrunning = %d, want 0 (still stopped)", res)
	}
}

func TestGCStepDeepParkSmallData(t *testing.T) {
	// The lapi.c:1176-1182 debt <= 0 arm: a small step() against a deeply
	// parked debt does NOT run the collector (checkGC stays inert) and
	// reports no cycle end even at GCSpause — the s07b accumulation shape
	// (repeated small steps add 1024 bytes each until the debt crosses
	// zero). Synthetic park: SetDebt preserves the total, so the state
	// stays well-defined.
	L := NewState()
	total := L.GCGroup().Ledger.Total()
	L.GCGroup().Ledger.SetDebt(-total - 100000)
	oldDebt := L.GCGroup().Ledger.GCDebt
	res, err := L.GC(GCStep, 1) // debt = 1024 + oldDebt < 0 -> inert
	if err != nil {
		t.Fatal(err)
	}
	if res != 0 {
		t.Errorf("step(1) deeply parked = %d, want 0 (the summed debt stayed <= 0)", res)
	}
	if want := oldDebt + 1024; L.GCGroup().Ledger.GCDebt != want {
		t.Errorf("GCdebt = %d, want %d (the datum was added, no step ran)",
			L.GCGroup().Ledger.GCDebt, want)
	}
	if L.GCGroup().GcState != gc.GCSpause {
		t.Errorf("gcstate = %d, want GCSpause (the cycle never ran)", L.GCGroup().GcState)
	}
}

func TestGCStepBigDataSweepsGarbage(t *testing.T) {
	// cg04 line 3 shape: step(1000000) adds ~1GB to the debt -> checkGC
	// fires -> the tiny heap completes inside the huge budget -> the
	// cycle-end signal 1, and the unreachable garbage is swept back to the
	// baseline (the exact reclamation caliber GC-001/GC-002 pinned).
	L := NewState()
	baseTotal := L.GCGroup().Ledger.Total()
	// Garbage: 50 wrapped tables (the GC-002 test pattern — Wrap allocates
	// the object and chains it, which is what grows the ledger; Join alone
	// defers to Wrap for an unwrapped table, and strings inside a dead
	// table are never counted: the lazy net links at first MARK, which
	// unreachable garbage never sees). No Lua root holds them after this
	// block: the collector's root set (stack, globals) never reaches them.
	for range 50 {
		tb := table.New()
		L.JoinTable(tb)
		tb.Wrap() // chain + account
	}
	if L.GCGroup().Ledger.Total() <= baseTotal {
		t.Fatalf("accounted total %d did not grow over base %d",
			L.GCGroup().Ledger.Total(), baseTotal)
	}
	res, err := L.GC(GCStep, 1000000)
	if err != nil {
		t.Fatal(err)
	}
	if res != 1 {
		t.Errorf("step(1000000) = %d, want 1 (the cycle completed)", res)
	}
	if got := L.GCGroup().Ledger.Total(); got != baseTotal {
		t.Errorf("total after sweep = %d, want base %d (garbage reclaimed exactly)",
			got, baseTotal)
	}
}

func TestGCSetPauseStepMulChoreography(t *testing.T) {
	// The cg03 golden sequence at the runtime level — the previous-value
	// semantics, the no-arg sets-0 quirk (optinteger's default), the
	// lu_byte truncation (5000 -> 904) and the 32-bit (int) cast
	// (4294967596 -> 300). Pure arithmetic: heap-independent.
	L := NewState()
	g := L.GCGroup()
	if g.GetPause() != 200 || g.GetStepMul() != 100 {
		t.Fatalf("fresh params = (%d, %d), want (200, 100) (LUAI defaults)",
			g.GetPause(), g.GetStepMul())
	}
	seq := []struct {
		what int
		data []int
		want int
	}{
		{GCSetPause, nil, 200},             // no-arg: sets 0, returns 200
		{GCSetPause, []int{300}, 0},        // returns the value just set
		{GCSetPause, nil, 300},             // no-arg: sets 0, returns 300
		{GCSetStepMul, nil, 100},           // no-arg: sets 0, returns 100
		{GCSetStepMul, []int{400}, 0},      // returns 0
		{GCSetPause, []int{5000}, 0},       // previous pause was 0
		{GCSetPause, nil, 904},             // 5000/4 = 1250 -> byte 226 -> x4
		{GCSetPause, []int{4294967596}, 0}, // previous pause was 0
		{GCSetPause, nil, 300},             // int32(2^32+300) = 300
	}
	for i, s := range seq {
		got, err := L.GC(s.what, s.data...)
		if err != nil {
			t.Fatal(err)
		}
		if got != s.want {
			t.Errorf("step %d: GC(%d, %v) = %d, want %d", i, s.what, s.data, got, s.want)
		}
	}
	// The sequence ended with a no-arg setpause: pause is 0, stepmul is
	// 400 (step 4's value, untouched since).
	if g.GetPause() != 0 || g.GetStepMul() != 400 {
		t.Errorf("params after sequence = (%d, %d), want (0, 400)",
			g.GetPause(), g.GetStepMul())
	}
	// The truncation read-backs: lu_byte caliber (lgc.h:131-136 +
	// lstate.h:273-274) and the negative wrap (C assigns -100/4 = -25 to
	// lu_byte -> 231 -> 924).
	if _, err := L.GC(GCSetPause, 5000); err != nil {
		t.Fatal(err)
	}
	if got := g.GetPause(); got != 904 {
		t.Errorf("GetPause after setpause(5000) = %d, want 904", got)
	}
	if _, err := L.GC(GCSetStepMul, 5000); err != nil {
		t.Fatal(err)
	}
	if got := g.GetStepMul(); got != 904 {
		t.Errorf("GetStepMul after setstepmul(5000) = %d, want 904", got)
	}
	if _, err := L.GC(GCSetPause, -100); err != nil {
		t.Fatal(err)
	}
	if got := g.GetPause(); got != 924 {
		t.Errorf("GetPause after setpause(-100) = %d, want 924 (byte(-25) = 231)", got)
	}
}

func TestGCIncParamsAndMode(t *testing.T) {
	// cg05 shape at the runtime level: res is the PREVIOUS mode (GCInc —
	// golua54 runs incremental until GC-004), the parameters apply only
	// when non-zero (lapi.c:1216-1222), and changemode's tail zeroes
	// lastatomic (lgc.c:1372).
	L := NewState()
	g := L.GCGroup()
	res, err := L.GC(GCInc) // no args: nothing applied
	if err != nil || res != GCInc {
		t.Fatalf("GCInc no-arg = (%d, %v), want (%d, nil)", res, err, GCInc)
	}
	if g.GetPause() != 200 || g.GetStepMul() != 100 || int(g.GcStepSize) != 13 {
		t.Errorf("params after no-arg GCInc = (%d, %d, %d), want (200, 100, 13) unchanged",
			g.GetPause(), g.GetStepMul(), g.GcStepSize)
	}
	res, err = L.GC(GCInc, 300, 400, 20)
	if err != nil || res != GCInc {
		t.Fatalf("GCInc(300,400,20) = (%d, %v), want (%d, nil)", res, err, GCInc)
	}
	if g.GetPause() != 300 || g.GetStepMul() != 400 || int(g.GcStepSize) != 20 {
		t.Errorf("params = (%d, %d, %d), want (300, 400, 20)",
			g.GetPause(), g.GetStepMul(), g.GcStepSize)
	}
	if g.LastAtomic != 0 {
		t.Errorf("LastAtomic = %d, want 0 (changemode tail)", g.LastAtomic)
	}
	// The gcstepsize lu_byte truncation (lapi.c:1220-1221: the raw field
	// assignment into lu_byte).
	if _, err := L.GC(GCInc, 0, 0, 300); err != nil {
		t.Fatal(err)
	}
	if int(g.GcStepSize) != 44 { // byte(300) = 44
		t.Errorf("GcStepSize = %d, want 44 (byte truncation)", g.GcStepSize)
	}
	// The previous-mode formula (isdecGCmodegen, lgc.h:149): a generational
	// kind or a non-zero lastatomic reports GCGen. GC-004: the formula is
	// script-reachable now (the kind switches for real — TestGCGenSwitch);
	// pin both synthetic arms plus changemode's LIVE enterinc: a GCInc from
	// the generational kind whitelists everything and parks at GCSpause.
	g.GcKind = gc.KGCGen
	if res, _ := L.GC(GCInc, 0, 0, 0); res != GCGen {
		t.Errorf("GCInc with KGCGen kind = %d, want %d (previous-mode formula)", res, GCGen)
	}
	if g.GcKind != gc.KGCInc || g.GcState != gc.GCSpause {
		t.Errorf("after enterinc: kind/state = (%d, %d), want (KGCInc, GCSpause)",
			g.GcKind, g.GcState)
	}
	if h := g.AllGC; h != nil && gc.Age(h) != gc.GNew {
		t.Errorf("whitelisted head age = %d, want G_NEW", gc.Age(h))
	}
	g.GcKind = gc.KGCInc
	g.LastAtomic = 7
	if res, _ := L.GC(GCInc, 0, 0, 0); res != GCGen {
		t.Errorf("GCInc with lastatomic != 0 = %d, want %d", res, GCGen)
	}
	if g.LastAtomic != 0 {
		t.Errorf("LastAtomic = %d after GCInc, want 0 (changemode tail)", g.LastAtomic)
	}
}

func TestGCGenSwitch(t *testing.T) {
	// GC-004 live (was the registered ErrUnimplemented boundary): lapi.c:
	// 1200-1209 — res is the PREVIOUS mode, genminormul stores RAW (no ÷4,
	// lapi.c:1203) while genmajormul goes through setgcparam (÷4, lapi.c:
	// 1205), both only when non-zero, then luaC_changemode(KGC_GEN) runs
	// entergen for real. Probe gn03 pins the script-visible shape (the
	// mode NAME before the switch); this test pins the C-API mechanics.
	L := NewState()
	g := L.gc
	res, err := L.GC(GCGen) // no args: the switch only
	if err != nil || res != GCInc {
		t.Fatalf("GCGen from incremental = (%d, %v), want (%d, nil)", res, err, GCInc)
	}
	if g.GcKind != gc.KGCGen {
		t.Errorf("kind = %d, want KGCGen", g.GcKind)
	}
	if g.GenMinorMul != 20 || g.GenMajorMul != 25 {
		t.Errorf("gen params = (%d, %d), want (20, 25) untouched (no args)",
			g.GenMinorMul, g.GenMajorMul)
	}
	// entergen's shape: boundaries collapsed, memory base taken, debt parked.
	if g.ReallyOld != g.AllGC || g.Survival != g.AllGC || g.Old1 != g.AllGC {
		t.Error("boundaries not collapsed onto the chain head")
	}
	if g.GCestimate != g.Ledger.Total() {
		t.Errorf("GCestimate = %d, want total %d", g.GCestimate, g.Ledger.Total())
	}
	if g.LastAtomic != 0 {
		t.Errorf("LastAtomic = %d, want 0", g.LastAtomic)
	}
	// The parameter calibers: minormul RAW (byte truncation), majormul ÷4.
	// Probe gn03's (30, 150): raw 30; 150/4 = 37 -> reads back 148.
	res, err = L.GC(GCGen, 30, 150)
	if err != nil || res != GCGen {
		t.Fatalf("GCGen(30,150) from generational = (%d, %v), want (%d, nil)", res, err, GCGen)
	}
	if g.GenMinorMul != 30 {
		t.Errorf("GenMinorMul = %d, want 30 (raw field)", g.GenMinorMul)
	}
	if g.GenMajorMul != 37 || g.GetMajorMul() != 148 {
		t.Errorf("GenMajorMul = %d (reads %d), want (37, 148)", g.GenMajorMul, g.GetMajorMul())
	}
	// The lu_byte truncation (raw assignment, lapi.c:1203).
	if _, err := L.GC(GCGen, 300, 0); err != nil {
		t.Fatal(err)
	}
	if g.GenMinorMul != 44 { // byte(300) = 44
		t.Errorf("GenMinorMul = %d, want 44 (byte truncation)", g.GenMinorMul)
	}
	// The 32-bit va_arg truncation at the datum boundary (gcDataAt).
	if _, err := L.GC(GCGen, 4294967396, 0); err != nil { // 2^32 + 100
		t.Fatal(err)
	}
	if g.GenMinorMul != 100 { // int32(2^32+100) = 100
		t.Errorf("GenMinorMul = %d, want 100 (the (int) cast, probe cg03's caliber)", g.GenMinorMul)
	}
	// The same-kind switch: only the unconditional tail (lastatomic = 0).
	g.LastAtomic = 5
	if res, err := L.GC(GCGen, 0, 0); err != nil || res != GCGen {
		t.Fatalf("same-kind GCGen = (%d, %v), want (%d, nil)", res, err, GCGen)
	}
	if g.LastAtomic != 0 {
		t.Errorf("LastAtomic = %d, want 0 (changemode's tail)", g.LastAtomic)
	}
}

func TestGCInvalidOption(t *testing.T) {
	// The default arm (lapi.c:1226-1227): unknown codes — including the
	// enum's unused 8 — report -1.
	L := NewState()
	for _, what := range []int{8, 12, 99, -1} {
		res, err := L.GC(what, 0)
		if err != nil || res != -1 {
			t.Errorf("GC(%d) = (%d, %v), want (-1, nil)", what, res, err)
		}
	}
}
