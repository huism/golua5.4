package gc

import "testing"

// GC-001 primitive tests: the header color helpers, the ledger arithmetic
// (the official lmem.c debt rules) and the chain operations (Link/Unlink/
// Sweep — the official luaC_newobjdt/sweeplist shapes).

func TestLedgerAddDelTotal(t *testing.T) {
	var l Ledger
	if l.Total() != 0 {
		t.Errorf("empty ledger total = %d, want 0", l.Total())
	}
	l.Add(100) // official luaM_malloc_: GCdebt += size (lmem.c:212)
	if l.Total() != 100 || l.GCDebt != 100 {
		t.Errorf("after Add(100): total=%d debt=%d, want 100/100", l.Total(), l.GCDebt)
	}
	l.Del(40) // official free path: GCdebt -= osize (lmem.c:187)
	if l.Total() != 60 {
		t.Errorf("after Del(40): total=%d, want 60", l.Total())
	}
}

func TestLedgerSetDebtInvariant(t *testing.T) {
	var l Ledger
	l.Add(1000)
	total := l.Total()
	l.SetDebt(-250) // official luaE_setdebt (lstate.c:89-95, void)
	if l.Total() != total {
		t.Errorf("SetDebt broke the total invariant: total %d, want %d", l.Total(), total)
	}
	if l.GCDebt != -250 || l.TotalBytes != total+250 {
		t.Errorf("SetDebt fields: debt=%d totalbytes=%d, want -250/%d", l.GCDebt, l.TotalBytes, total+250)
	}
}

func TestColorHelpers(t *testing.T) {
	var h Header
	if IsBlack(&h) {
		t.Error("zero header must not be black")
	}
	SetWhite(&h, White1Bit)
	if h.Marked&White1Bit == 0 || h.Marked&White0Bit != 0 {
		t.Errorf("SetWhite(White1Bit) = %08b, want only WHITE1BIT", h.Marked)
	}
	SetGray(&h)
	if h.Marked&maskColor != 0 {
		t.Errorf("SetGray left color bits: %08b", h.Marked)
	}
	SetBlack(&h)
	if !IsBlack(&h) {
		t.Error("SetBlack did not set BLACKBIT")
	}
	// Age bits survive every recolor (the official keeps age and color in
	// separate bit ranges of the same byte, lgc.h).
	SetAge(&h, GOld1)
	SetWhite(&h, White0Bit)
	SetBlack(&h)
	if Age(&h) != GOld1 {
		t.Errorf("age lost across recolors: %d, want %d", Age(&h), GOld1)
	}
	if OtherWhite(White0Bit) != White1Bit || OtherWhite(White1Bit) != White0Bit {
		t.Error("OtherWhite broken")
	}
}

func TestGroupLinkChainsAndAccounts(t *testing.T) {
	g := NewGroup()
	var a, b Header
	g.Link(&a, 10, &a)
	g.Link(&b, 20, &b)
	// LIFO chain (official luaC_newobjdt prepends: o->next = g->allgc;
	// g->allgc = o, lgc.c:262-264).
	if g.AllGC != &b || b.Next != &a || a.Next != nil {
		t.Error("chain order broken (expected LIFO prepend)")
	}
	if a.Marked&g.CurWhite == 0 {
		t.Errorf("linked object not born the current white: %08b", a.Marked)
	}
	if g.Ledger.Total() != 30 {
		t.Errorf("ledger total = %d, want 30", g.Ledger.Total())
	}
	if !a.IsLinked() || a.Owner != any(&a) || a.SizeBytes() != 10 {
		t.Error("Link did not set linked/owner/size")
	}
}

func TestGroupSweepSplicesAndRecolors(t *testing.T) {
	g := NewGroup()
	var objs [4]Header
	for i := range objs {
		g.Link(&objs[i], 10*(i+1), &objs[i])
	}
	total := g.Ledger.Total()
	// Mark b and d black (the engine's contract: survivors are black).
	SetBlack(&objs[1])
	SetBlack(&objs[3])
	white := g.CurWhite
	deadCount := 0
	var deadOwner []any
	g.Sweep(
		func(h *Header) bool { return !IsBlack(h) },
		func(h *Header) {
			deadCount++
			deadOwner = append(deadOwner, h.Owner)
		},
		white,
	)
	if deadCount != 2 {
		t.Errorf("onDead ran %d times, want 2", deadCount)
	}
	// LIFO chain d->c->b->a: the walk meets c (dead) before a (dead).
	if deadOwner[0] != any(&objs[2]) || deadOwner[1] != any(&objs[0]) {
		t.Errorf("onDead carrier order unexpected: %v %v", deadOwner[0], deadOwner[1])
	}
	// Chain: d -> b only (c and a spliced out), LIFO order preserved.
	if g.AllGC != &objs[3] || objs[3].Next != &objs[1] || objs[1].Next != nil {
		t.Error("sweep did not splice correctly")
	}
	if g.Ledger.Total() != total-40 {
		t.Errorf("ledger after sweep = %d, want %d", g.Ledger.Total(), total-40)
	}
	for _, i := range []int{0, 2} {
		if objs[i].IsLinked() || objs[i].Owner != nil {
			t.Errorf("dead header %d not fully cleared", i)
		}
	}
	for _, i := range []int{1, 3} {
		if !objs[i].IsLinked() {
			t.Errorf("survivor %d unlinked", i)
		}
		if objs[i].Marked&white == 0 {
			t.Errorf("survivor %d not recolored to the new white: %08b", i, objs[i].Marked)
		}
	}
}

func TestGroupUnlinkSingle(t *testing.T) {
	g := NewGroup()
	var a, b, c Header
	g.Link(&a, 10, nil)
	g.Link(&b, 20, nil)
	g.Link(&c, 30, nil)
	g.Unlink(&b) // head-of-chain... b is the head (LIFO)
	if g.AllGC != &c {
		t.Error("Unlink(head) did not move the head")
	}
	g.Unlink(&a) // tail
	if a.IsLinked() || g.Ledger.Total() != 30 {
		t.Errorf("Unlink(tail): linked=%v total=%d", a.IsLinked(), g.Ledger.Total())
	}
	g.Unlink(&Header{}) // absent: no-op, no panic
}
