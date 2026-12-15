package gc

// GC-004 unit tests for the generational primitives that live in the gc
// package: the age discipline (ChangeAge/IsOld/nextAge), the two generational
// chain walks (SweepGen/Whitelist), the backward barrier's age arms and the
// group's generational parameters. Golden anchors: the official lgc.c reads
// of 2026-12-15 (sweepgen lgc.c:1119-1152, whitelist 1159-1164, barrierback_
// 230-240, lstate.c:412-413 defaults) and the /tmp/gc004 probe goldens
// (official 5.4.9 binary, captured 2026-12-15 BEFORE the implementation).

import "testing"

// linkBare chains a stack-allocated header (test scaffolding — the carrier
// is nil; sweepOnDead's carrier checks are nil-safe).
func linkBare(g *Group, h *Header, size int) {
	g.Link(h, size, nil)
}

func TestGroupGenDefaults(t *testing.T) {
	// lstate.c:412-413 (verbatim): genmajormul via setgcparam(100) -> the
	// stored byte 25; genminormul RAW 20 (lu_byte, no ÷4).
	g := NewGroup()
	if g.GenMinorMul != 20 {
		t.Errorf("GenMinorMul = %d, want 20 (LUAI_GENMINORMUL, raw)", g.GenMinorMul)
	}
	if g.GenMajorMul != 25 {
		t.Errorf("GenMajorMul = %d, want 25 (100/4 stored)", g.GenMajorMul)
	}
	if got := g.GetMajorMul(); got != 100 {
		t.Errorf("GetMajorMul = %d, want 100 (LUAI_GENMAJORMUL)", got)
	}
	if g.IsDecGCmodeGen() {
		t.Error("fresh group reports generational decision, want false")
	}
	// setgcparam caliber (lgc.h:136): ÷4 into the byte — probe gn03's
	// generational(30, 150): majormul 150 -> byte 37 -> reads back 148.
	g.SetGenMajorMul(150)
	if g.GenMajorMul != 37 || g.GetMajorMul() != 148 {
		t.Errorf("SetGenMajorMul(150) = (%d, %d), want (37, 148)", g.GenMajorMul, g.GetMajorMul())
	}
	// isdecGCmodegen (lgc.h:149): the kind OR a non-zero lastatomic.
	g.GcKind = KGCGen
	if !g.IsDecGCmodeGen() {
		t.Error("KGCGen kind: IsDecGCmodeGen = false, want true")
	}
	g.GcKind = KGCInc
	g.LastAtomic = 7
	if !g.IsDecGCmodeGen() {
		t.Error("lastatomic != 0: IsDecGCmodeGen = false, want true (temporary excursion)")
	}
}

func TestChangeAgeAndIsOld(t *testing.T) {
	// changeage (lgc.h:105-108): the xor caliber flips exactly the age bits
	// — the color bits must survive untouched.
	var h Header
	h.Marked = BlackBit | GOld1 // a color + an age
	ChangeAge(&h, GOld1, GOld)
	if h.Marked != BlackBit|GOld {
		t.Errorf("ChangeAge(OLD1->OLD) = %#x, want %#x (age flipped, color intact)",
			h.Marked, BlackBit|GOld)
	}
	// isold (lgc.h:120): age above G_SURVIVAL.
	for age, want := range map[byte]bool{
		GNew: false, GSurvival: false,
		GOld0: true, GOld1: true, GOld: true, GTouched1: true, GTouched2: true,
	} {
		SetAge(&h, age)
		if got := IsOld(&h); got != want {
			t.Errorf("IsOld(age %d) = %v, want %v", age, got, want)
		}
	}
}

func TestNextAgeTable(t *testing.T) {
	// The official sweepgen table verbatim (lgc.c:1124-1132) — including
	// the do-not-change entries (TOUCHED1/TOUCHED2 advance in
	// correctgraylist, not here).
	want := [7]byte{GSurvival, GOld1, GOld1, GOld, GOld, GTouched1, GTouched2}
	if nextAge != want {
		t.Errorf("nextAge = %v, want %v", nextAge, want)
	}
}

func TestSweepGenAgesAndRecolor(t *testing.T) {
	// The two survivor paths (lgc.c:1136-1148): G_NEW objects go back to
	// white with the age reset to G_SURVIVAL (maskgcbits clears color AND
	// age); everything else keeps its color and advances through nextAge.
	// A survivor landing on G_OLD1 with the slot still nil establishes
	// firstold1.
	g := NewGroup()
	var hNew, hSurv, hOld0, hOld1, hOld, hT1, hT2 Header
	// Link prepends — link oldest-first so the chain reads old..new the
	// way a real allocation history would (newest at the head).
	for _, p := range []*Header{&hT2, &hT1, &hOld, &hOld1, &hOld0, &hSurv, &hNew} {
		linkBare(g, p, 8)
	}
	SetAge(&hNew, GNew)
	SetAge(&hSurv, GSurvival)
	SetAge(&hOld0, GOld0)
	SetAge(&hOld1, GOld1)
	SetAge(&hOld, GOld)
	SetAge(&hT1, GTouched1)
	SetAge(&hT2, GTouched2)
	// Color the survivors black — the minor collection's sweep runs after
	// the atomic phase, so every survivor is marked (the official's
	// iswhite==dead premise) and the G_NEW survivor's recolor branch then
	// clears its color back to white with G_SURVIVAL.
	for _, p := range []*Header{&hNew, &hSurv, &hOld0, &hOld1, &hOld, &hT1, &hT2} {
		SetBlack(p)
	}
	// The walk terminates at the chain end: the returned slot (the official
	// returns the slot pointer unconditionally — sweeplist's NULL end is a
	// DIFFERENT function) holds nil.
	end := g.SweepGen(&g.AllGC, nil, &g.FirstOld1, nil)
	if *end != nil {
		t.Error("SweepGen did not walk to the chain end")
	}
	cases := []struct {
		h     *Header
		age   byte
		white bool
	}{
		{&hT2, GTouched2, false}, // unchanged (color kept)
		{&hT1, GTouched1, false}, // unchanged
		{&hOld, GOld, false},     // unchanged
		{&hOld1, GOld, false},    // OLD1 -> OLD
		{&hOld0, GOld1, false},   // OLD0 -> OLD1
		{&hSurv, GOld1, false},   // SURVIVAL -> OLD1
		{&hNew, GSurvival, true}, // NEW -> SURVIVAL + current white
	}
	for _, c := range cases {
		if got := Age(c.h); got != c.age {
			t.Errorf("age = %d, want %d", got, c.age)
		}
		if got := IsWhite(c.h); got != c.white {
			t.Errorf("IsWhite = %v, want %v", got, c.white)
		}
	}
	// firstold1: the first OLD1 in walk order — the chain reads
	// hNew -> hSurv -> hOld0 -> ..., so hSurv is the first to land on
	// G_OLD1.
	if g.FirstOld1 != &hSurv {
		t.Error("FirstOld1 is not the hSurv header (first G_OLD1 in walk order)")
	}
	// The blackened aged objects stay black (nw2black caliber: color kept).
	if !IsBlack(&hOld1) || !IsBlack(&hOld0) {
		t.Error("aged survivors lost their color")
	}
}

func TestSweepGenDeadFreed(t *testing.T) {
	// The dead branch (lgc.c:1134-1138): plain iswhite (NOT SweepList's
	// isdeadm — the generational sweep is non-incremental, so any white is
	// dead), onDead hook, splice without advancing, de-account.
	g := NewGroup()
	var keep1, dead, keep2 Header
	linkBare(g, &keep2, 10)
	SetBlack(&keep2)
	SetAge(&keep2, GOld)
	linkBare(g, &dead, 20)
	SetWhite(&dead, OtherWhite(g.CurWhite)) // the stale white: dead
	SetAge(&dead, GNew)
	linkBare(g, &keep1, 30)
	SetBlack(&keep1)
	SetAge(&keep1, GNew)
	total := g.Ledger.Total()
	freed := false
	end := g.SweepGen(&g.AllGC, nil, &g.FirstOld1, func(h *Header) {
		if h == &dead {
			freed = true
		}
	})
	if *end != nil {
		t.Error("SweepGen did not walk to the chain end")
	}
	if !freed {
		t.Error("the dead object was not passed to onDead")
	}
	if dead.linked || dead.Next != nil || dead.Owner != nil {
		t.Error("dead object not spliced/cleared")
	}
	if got := g.Ledger.Total(); got != total-20 {
		t.Errorf("total = %d, want %d (de-accounted)", got, total-20)
	}
	// The survivors keep their ages/colors; the walk visited them all.
	if Age(&keep1) != GSurvival || Age(&keep2) != GOld {
		t.Errorf("survivor ages = (%d, %d), want (G_SURVIVAL, G_OLD)", Age(&keep1), Age(&keep2))
	}
}

func TestSweepGenLimit(t *testing.T) {
	// The region walk (lgc.c:1133): stops AT the limit (the boundary object
	// belongs to the next region) and returns the slot where it stopped —
	// youngcollection's rotation reads the first old survivor through it.
	g := NewGroup()
	var new1, new2, boundary, oldHeader Header
	linkBare(g, &oldHeader, 8)
	SetAge(&oldHeader, GOld)
	SetBlack(&oldHeader)
	linkBare(g, &boundary, 8)
	SetAge(&boundary, GSurvival)
	SetBlack(&boundary)
	linkBare(g, &new2, 8)
	SetAge(&new2, GNew)
	SetBlack(&new2) // marked survivors: the gen sweep's iswhite==dead premise
	linkBare(g, &new1, 8)
	SetAge(&new1, GNew)
	SetBlack(&new1)
	// Region 1: [AllGC, boundary) — the two new objects only.
	end := g.SweepGen(&g.AllGC, &boundary, &g.FirstOld1, nil)
	if *end != &boundary {
		t.Error("end slot does not hold the boundary object")
	}
	if Age(&new1) != GSurvival || Age(&new2) != GSurvival {
		t.Error("region-1 objects not advanced to G_SURVIVAL")
	}
	if Age(&boundary) != GSurvival {
		t.Error("the boundary object was walked (belongs to region 2)")
	}
	// Region 2 starts at the returned slot: the boundary advances to OLD1
	// and establishes firstold1.
	g.SweepGen(end, &oldHeader, &g.FirstOld1, nil)
	if Age(&boundary) != GOld1 || g.FirstOld1 != &boundary {
		t.Errorf("region 2: boundary age = %d, firstold1 wrong; want age G_OLD1 and the boundary header",
			Age(&boundary))
	}
}

func TestWhitelist(t *testing.T) {
	// whitelist (lgc.c:1159-1164): color AND age cleared, current white in —
	// in incremental mode every object is 'new' all the time (enterinc's
	// reset; the official's comment).
	g := NewGroup()
	var h1, h2 Header
	linkBare(g, &h1, 8)
	linkBare(g, &h2, 8)
	SetAge(&h1, GOld)
	SetBlack(&h1)
	SetAge(&h2, GTouched2)
	SetWhite(&h2, OtherWhite(g.CurWhite))
	g.Whitelist(g.AllGC)
	for _, h := range []*Header{&h1, &h2} {
		if Age(h) != GNew {
			t.Errorf("age = %d, want G_NEW (cleared)", Age(h))
		}
		if !IsWhite(h) || IsBlack(h) {
			t.Errorf("marked = %#x, want the current white", h.Marked)
		}
	}
}

func TestBarrierBackwardGenArms(t *testing.T) {
	// The GC-004 age arms (lgc.c:234-240): a TOUCHED2 parent is already on
	// grayagain (correctgraylist leaves it linked while blackening) — set2gray
	// WITHOUT a fresh link; an old parent is marked G_TOUCHED1 ("touched in
	// current cycle"); an incremental (G_NEW) parent takes the plain link
	// with no age change.
	g := NewGroup()
	child := &Header{Marked: g.CurWhite} // a white collectable child
	var young, oldBlack, touched2Black Header

	// Young (incremental) parent: plain link + gray, age untouched.
	SetBlack(&young)
	SetAge(&young, GNew)
	BarrierBackward(g, &young, child)
	if !IsGray(&young) || g.Grayagain != &young || young.Gray != nil {
		t.Error("young parent: want gray, linked at grayagain's head")
	}
	if Age(&young) != GNew {
		t.Errorf("young parent age = %d, want G_NEW (isold false)", Age(&young))
	}

	// Old black parent (OLD): fresh link + gray + G_TOUCHED1.
	g.Grayagain = nil
	SetBlack(&oldBlack)
	SetAge(&oldBlack, GOld)
	BarrierBackward(g, &oldBlack, child)
	if !IsGray(&oldBlack) || g.Grayagain != &oldBlack {
		t.Error("old parent: want gray, linked at grayagain's head")
	}
	if Age(&oldBlack) != GTouched1 {
		t.Errorf("old parent age = %d, want G_TOUCHED1", Age(&oldBlack))
	}

	// TOUCHED2 black parent: already on the list — gray it WITHOUT relinking
	// (its .Gray link must survive) and re-mark TOUCHED1.
	g.Grayagain = &touched2Black
	var ahead Header
	touched2Black.Gray = &ahead
	SetBlack(&touched2Black)
	SetAge(&touched2Black, GTouched2)
	BarrierBackward(g, &touched2Black, child)
	if !IsGray(&touched2Black) {
		t.Error("TOUCHED2 parent: want gray")
	}
	if g.Grayagain != &touched2Black {
		t.Error("TOUCHED2 parent was relinked (the official links only fresh)")
	}
	if touched2Black.Gray != &ahead {
		t.Error("TOUCHED2 parent lost its grayagain link")
	}
	if Age(&touched2Black) != GTouched1 {
		t.Errorf("TOUCHED2 parent age = %d, want G_TOUCHED1", Age(&touched2Black))
	}

	// The gates: a black parent with a non-collectable child skips; a
	// non-black parent skips (the macro conditions).
	g.Grayagain = nil
	var blackParent, grayParent Header
	SetBlack(&blackParent)
	BarrierBackward(g, &blackParent, nil)
	if g.Grayagain != nil {
		t.Error("nil child linked the parent (iscollectable gate)")
	}
	SetGray(&grayParent)
	BarrierBackward(g, &grayParent, child)
	if g.Grayagain != nil {
		t.Error("gray parent linked (isblack gate)")
	}
}

func TestUnlinkAt(t *testing.T) {
	// The dead-splice helper sweep2Old consumes: slot spliced, fields
	// cleared, size de-accounted.
	g := NewGroup()
	var a, b Header
	linkBare(g, &a, 10)
	linkBare(g, &b, 20) // chain: b -> a
	total := g.Ledger.Total()
	g.UnlinkAt(&g.AllGC, &b)
	if g.AllGC != &a || b.linked || b.Next != nil || b.Owner != nil {
		t.Error("UnlinkAt did not splice/clear the head")
	}
	if got := g.Ledger.Total(); got != total-20 {
		t.Errorf("total = %d, want %d", got, total-20)
	}
}
