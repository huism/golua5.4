package base

// STD-012 canonical light-C-function value tests — the official VLCF
// identity contract (nextvar.lua:72 family, CONF-001/B6) under golua54's
// ref-object function representation:
//
//   - within a group: ipairs{} == ipairs{} and select(1, pairs(t)) ==
//     next — one canonical ref object per key, shared by the global
//     registration and the native pushes;
//   - across groups: the canonical values are DISTINCT objects — the GC
//     ownership invariant (one object per group). The pre-STD-012
//     process-level sharing put the same header into two groups' mark
//     traversals and raced them; lua.TestMultiStateParallel pins that
//     race under -race (discovery record: PROGRESS Phase 12, STD-012);
//   - coroutines see the creator group's cache (newState inherits the
//     libValues pointer — the VLCF one-pointer-per-function caliber).
//
// Bare-state pattern of the other base tests (runtime.NewState + direct
// native calls). Official derivations: f10b7b0 probes (2026-12-19) +
// nextvar.lua conformance (official suite, 2026-12-19/20).

import (
	"testing"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
	// IpairsAuxNative reads through runtime.GetIndexed, whose
	// metamethod-aware implementation the vm package registers at init
	// (same blank import as library_test.go).
	_ "github.com/huism/golua54/internal/vm"
)

// TestCanonicalWithinGroupIdentity pins the within-group identity
// contract: two IpairsNative calls on one state push the same canonical
// iterator, the OpenBase "next" registration is the value PairsNative
// pushes, and a coroutine thread sees the creator group's cache.
func TestCanonicalWithinGroupIdentity(t *testing.T) {
	L := runtime.NewState()
	tbl := mkTable(t)

	// ipairsaux: two calls, one state — the first result of each is the
	// canonical iterator value.
	if err := L.PushMany([]value.Value{tbl.Wrap()}); err != nil {
		t.Fatal(err)
	}
	if _, err := IpairsNative(L); err != nil {
		t.Fatal(err)
	}
	first := L.Get(L.Top() - 3)
	if err := L.PushMany([]value.Value{tbl.Wrap()}); err != nil {
		t.Fatal(err)
	}
	if _, err := IpairsNative(L); err != nil {
		t.Fatal(err)
	}
	second := L.Get(L.Top() - 3)
	if !value.Equal(first, second) {
		t.Fatal("ipairsaux: within-group identity broken — two calls on one state pushed different canonical values")
	}

	// next: the registered global and the PairsNative push are one value.
	env := table.New()
	if err := OpenBase(L, env); err != nil {
		t.Fatal(err)
	}
	registered := env.Get(value.Str("next"))
	if err := L.PushMany([]value.Value{tbl.Wrap()}); err != nil {
		t.Fatal(err)
	}
	if _, err := PairsNative(L); err != nil {
		t.Fatal(err)
	}
	pushed := L.Get(L.Top() - 3)
	if !value.Equal(registered, pushed) {
		t.Fatal("next: the OpenBase registration and the PairsNative push are different values")
	}

	// coroutine: a thread of the group sees the creator's cache.
	co := runtime.NewThread(L)
	if err := co.PushMany([]value.Value{tbl.Wrap()}); err != nil {
		t.Fatal(err)
	}
	if _, err := IpairsNative(co); err != nil {
		t.Fatal(err)
	}
	coIter := co.Get(co.Top() - 3)
	if !value.Equal(first, coIter) {
		t.Fatal("coroutine: the canonical ipairsaux differs from the group's — libValues not inherited")
	}
}

// TestCanonicalNotSharedAcrossGroups pins the group isolation: two
// states' canonical values are distinct objects. Before STD-012 this was
// RED (the process-level sharing made them equal) — the sharing raced two
// groups' GC mark traversals (lua.TestMultiStateParallel, -race).
func TestCanonicalNotSharedAcrossGroups(t *testing.T) {
	la := runtime.NewState()
	lb := runtime.NewState()

	ra := callBase(t, IpairsNative, mkTable(t).Wrap())
	rb := callBase(t, IpairsNative, mkTable(t).Wrap())
	if value.Equal(ra[0], rb[0]) {
		t.Fatal("canonical ipairsaux shared across groups — the GC ownership invariant (one object per group) is broken")
	}

	envA, envB := table.New(), table.New()
	if err := OpenBase(la, envA); err != nil {
		t.Fatal(err)
	}
	if err := OpenBase(lb, envB); err != nil {
		t.Fatal(err)
	}
	if value.Equal(envA.Get(value.Str("next")), envB.Get(value.Str("next"))) {
		t.Fatal("canonical next shared across groups — the GC ownership invariant (one object per group) is broken")
	}
}
