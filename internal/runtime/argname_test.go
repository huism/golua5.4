package runtime

// STD-007 commit A1: the argument-error name seam (runtime/argname.go) —
// the runtime half of the official luaL_argerror's lua_getinfo(L, "n")
// query (lauxlib.c:181). The vm package registers the real resolver in its
// init (wire.go); these tests pin the seam contract itself:
//
//   - no resolver registered (a runtime-only embedder, or this package's
//     own tests) -> ("", "") — the official NULL arm, and the stdlib
//     fallback channel's trigger;
//   - a registered resolver receives the CURRENT frame (L.Ci()) and its
//     answer passes through verbatim;
//   - SetArgNameResolver(nil) restores the no-resolver state (tests may
//     override temporarily — the documented pattern).

import "testing"

func TestArgNameSeam(t *testing.T) {
	L := NewState()

	// Default: nothing registered (the runtime package's tests never link
	// the vm wire) — the NULL arm.
	if name, kind := L.ArgName(); name != "" || kind != "" {
		t.Errorf("unregistered ArgName() = (%q, %q), want (\"\", \"\")", name, kind)
	}

	var seen *CallInfo
	SetArgNameResolver(func(l *State, ci *CallInfo) (string, string) {
		seen = ci
		return "probe", "method"
	})
	defer SetArgNameResolver(nil)

	name, kind := L.ArgName()
	if name != "probe" || kind != "method" {
		t.Errorf("ArgName() = (%q, %q), want (\"probe\", \"method\")", name, kind)
	}
	if seen != L.Ci() {
		t.Error("resolver did not receive the current frame (L.Ci())")
	}

	// The nil restore returns the seam to the NULL arm.
	SetArgNameResolver(nil)
	if name, kind := L.ArgName(); name != "" || kind != "" {
		t.Errorf("after nil restore ArgName() = (%q, %q), want (\"\", \"\")", name, kind)
	}
}
