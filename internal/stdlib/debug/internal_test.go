package debuglib

// STD-009 internal tests: the library-private helpers that the harness-driven
// behaviors battery cannot reach directly — the mask codec (makemask/
// unmakemask, ldblib.c:342-362) and db_gethook's pushfail / "external hook"
// arms on a bare runtime.State (no compiled chunk involved).

import (
	"testing"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

func TestMakeMask(t *testing.T) {
	tests := []struct {
		smask string
		count int
		want  int
	}{
		{"cr", 10, runtime.MaskCall | runtime.MaskReturn | runtime.MaskCount},
		{"l", 0, runtime.MaskLine},
		{"clr", 5, runtime.MaskCall | runtime.MaskLine | runtime.MaskReturn | runtime.MaskCount},
		{"x", 5, runtime.MaskCount}, // no recognized characters: only the count bit
		{"", 0, 0},
		{"call", 3, runtime.MaskCall | runtime.MaskLine | runtime.MaskCount}, // 'c' and 'l' both match
	}
	for _, tt := range tests {
		if got := makemask(tt.smask, tt.count); got != tt.want {
			t.Errorf("makemask(%q, %d) = %d, want %d", tt.smask, tt.count, got, tt.want)
		}
	}
}

func TestUnmakeMask(t *testing.T) {
	tests := []struct {
		mask int
		want string
	}{
		{runtime.MaskCall | runtime.MaskReturn | runtime.MaskCount, "cr"},
		{runtime.MaskLine, "l"},
		{runtime.MaskCall | runtime.MaskLine | runtime.MaskReturn, "crl"},
		{runtime.MaskCount, ""}, // the COUNT bit has no character (the count is a separate result)
		{0, ""},
	}
	for _, tt := range tests {
		if got := unmakemask(tt.mask); got != tt.want {
			t.Errorf("unmakemask(%d) = %q, want %q", tt.mask, got, tt.want)
		}
	}
	// Round-trip: the codec is lossy only in the count bit (by design — the
	// official carries the count separately).
	for _, s := range []string{"c", "r", "l", "cr", "cl", "rl", "crl"} {
		if got := unmakemask(makemask(s, 0)); got != s {
			t.Errorf("round-trip %q = %q", s, got)
		}
	}
}

// TestGetHookArms drives db_gethook on a bare state: the no-hook pushfail arm
// (one nil result) and the "external hook" arm (a host-installed *runtime.Hook
// that is not the library sentinel — three results: the literal, the mask
// string, the count).
func TestGetHookArms(t *testing.T) {
	L := runtime.NewState()

	// No hook: pushfail — exactly one nil result (the official's
	// lua_gethook == NULL arm, ldblib.c db_gethook).
	n, err := dbGetHook(L)
	if err != nil {
		t.Fatalf("dbGetHook (no hook): %v", err)
	}
	if n != 1 {
		t.Fatalf("dbGetHook (no hook) returned %d results, want 1", n)
	}
	if v := L.Get(L.Top() - 1); !v.IsNil() {
		t.Errorf("no-hook result = %v (%s), want nil", v, v.TypeName())
	}

	// External hook: a *runtime.Hook installed directly through the runtime
	// API — pointer-different from hookSentinel, so db_gethook reports the
	// literal "external hook" plus the mask/count (the official's
	// hook != hookf arm).
	ext := &runtime.Hook{Fn: func(*runtime.State, *runtime.Debug) error { return nil }}
	L.SetHook(ext, runtime.MaskCall|runtime.MaskLine, 7)
	n, err = dbGetHook(L)
	if err != nil {
		t.Fatalf("dbGetHook (external): %v", err)
	}
	if n != 3 {
		t.Fatalf("dbGetHook (external) returned %d results, want 3", n)
	}
	if v := L.Get(L.Top() - 3); !v.IsString() || v.Str() != "external hook" {
		t.Errorf("result 1 = %v, want the string \"external hook\"", v)
	}
	if v := L.Get(L.Top() - 2); !v.IsString() || v.Str() != "cl" {
		t.Errorf("result 2 = %v, want the mask string \"cl\"", v)
	}
	if v := L.Get(L.Top() - 1); v.TypeName() != "number" || v.Int() != 7 {
		t.Errorf("result 3 = %v (%s), want the number 7", v, v.TypeName())
	}

	// The sentinel identity: hookSentinel is a distinct *runtime.Hook value —
	// the library's own hook (installed via sethook) must NOT compare equal.
	if hookSentinel == ext {
		t.Fatal("hookSentinel compares equal to an external hook — the gethook discriminator is broken")
	}
}

// TestHookfArms drives hookf's three pre-dispatch arms on a bare state: the
// missing-table arm (rawget miss -> no hook function), the missing-entry arm
// (table exists, no function for this thread), and the invalid-event arm (a
// function entry + an out-of-range event -> explicit refusal). The Lua-level
// firing battery covers the dispatch itself (both Currentline arms).
func TestHookfArms(t *testing.T) {
	L := runtime.NewState()

	// No hook table: the official's rawget-miss arm (ldblib.c hookf).
	if err := hookf(L, &runtime.Debug{Event: 0, Currentline: -1}); err != nil {
		t.Fatalf("hookf (no table): %v", err)
	}

	// Table exists but no entry for this thread.
	getHookTable(L)
	if err := hookf(L, &runtime.Debug{Event: 0, Currentline: -1}); err != nil {
		t.Fatalf("hookf (no entry): %v", err)
	}

	// A function entry + an out-of-range event: explicit refusal (the official
	// lua_asserts hooknames[event]; golua54 raises instead of faking success).
	tbl, _ := getHookTable(L)
	fn := runtime.WrapFunction(&runtime.Function{
		Native: func(*runtime.State) (int, error) { return 0, nil },
	})
	if err := tbl.Set(runtime.NewThreadValue(L), fn); err != nil {
		t.Fatalf("set hook entry: %v", err)
	}
	if err := hookf(L, &runtime.Debug{Event: 99}); err == nil {
		t.Fatal("hookf (invalid event): expected an error, got nil")
	}
}

// TestGetHookRegistryMiss drives db_gethook's defensive nil push: the library
// sentinel is installed WITHOUT a registry hook table (the official assumes
// sethook always created it, so the arm is unreachable from Lua — but the
// official code path exists and must not crash). Three results: nil, the mask
// string, the count.
func TestGetHookRegistryMiss(t *testing.T) {
	L := runtime.NewState()
	L.SetHook(hookSentinel, runtime.MaskCall, 3)

	n, err := dbGetHook(L)
	if err != nil {
		t.Fatalf("dbGetHook: %v", err)
	}
	if n != 3 {
		t.Fatalf("dbGetHook returned %d results, want 3", n)
	}
	if v := L.Get(L.Top() - 3); !v.IsNil() {
		t.Errorf("result 1 = %v (%s), want nil (no hook-table entry)", v, v.TypeName())
	}
	if v := L.Get(L.Top() - 2); !v.IsString() || v.Str() != "c" {
		t.Errorf("result 2 = %v, want the mask string \"c\"", v)
	}
	if v := L.Get(L.Top() - 1); v.TypeName() != "number" || v.Int() != 3 {
		t.Errorf("result 3 = %v (%s), want the number 3", v, v.TypeName())
	}
}

// TestUserValueHasArms drives the has-value arms of db_getuservalue /
// db_setuservalue through the lua_newuserdatauv seam (runtime.NewUserdataUV):
// the pure-Lua surface cannot create a userdata with user-values (newproxy is
// gone in 5.4), so the has arms are host territory — this test stands in for
// the future embedding API. A fresh nil slot still reports PRESENCE (the
// official's LUA_TNIL != LUA_TNONE distinction), the set writes the slot, and
// the read-back returns the stored value with the presence flag.
func TestUserValueHasArms(t *testing.T) {
	L := runtime.NewState()
	uv := L.NewUserdataUV("payload", 2)

	// getuservalue(uv, 1): a fresh (nil) slot is present -> (nil, true).
	if err := L.Push(uv); err != nil {
		t.Fatal(err)
	}
	if err := L.Push(value.Int(1)); err != nil {
		t.Fatal(err)
	}
	n, err := dbGetUserValue(L)
	if err != nil {
		t.Fatalf("dbGetUserValue (fresh): %v", err)
	}
	if n != 2 {
		t.Fatalf("dbGetUserValue (fresh) returned %d results, want 2", n)
	}
	if v := L.Get(L.Top() - 2); !v.IsNil() {
		t.Errorf("value = %v (%s), want nil (fresh slot)", v, v.TypeName())
	}
	if v := L.Get(L.Top() - 1); !v.IsBool() || !v.Bool() {
		t.Errorf("presence = %v, want true", v)
	}

	// setuservalue(uv, "hello", 1): writes the slot; the result is the userdata.
	L.Pop(4)
	if err := L.Push(uv); err != nil {
		t.Fatal(err)
	}
	if err := L.Push(value.Str("hello")); err != nil {
		t.Fatal(err)
	}
	if err := L.Push(value.Int(1)); err != nil {
		t.Fatal(err)
	}
	n, err = dbSetUserValue(L)
	if err != nil {
		t.Fatalf("dbSetUserValue: %v", err)
	}
	if n != 1 {
		t.Fatalf("dbSetUserValue returned %d results, want 1", n)
	}
	if v := L.Get(L.Top() - 1); v.Kind() != value.KindUserdata {
		t.Errorf("result = %v (%s), want the userdata", v, v.TypeName())
	}

	// getuservalue(uv, 1) again: the stored value comes back with the flag.
	L.Pop(1)
	if err := L.Push(uv); err != nil {
		t.Fatal(err)
	}
	if err := L.Push(value.Int(1)); err != nil {
		t.Fatal(err)
	}
	n, err = dbGetUserValue(L)
	if err != nil {
		t.Fatalf("dbGetUserValue (set): %v", err)
	}
	if n != 2 {
		t.Fatalf("dbGetUserValue (set) returned %d results, want 2", n)
	}
	if v := L.Get(L.Top() - 2); !v.IsString() || v.Str() != "hello" {
		t.Errorf("value = %v, want \"hello\"", v)
	}
	if v := L.Get(L.Top() - 1); !v.IsBool() || !v.Bool() {
		t.Errorf("presence = %v, want true", v)
	}
}

// TestSetFieldPositiveIndex pins lua_setfield's positive-index arm against
// the official caliber (probe 2026-12-18, Lua 5.4.9 reference build):
// lua_setfield(L, 1, "k") with [table, value] on the stack sets table.k = 7
// and leaves gettop = 1. At base level the frame's function slot is the nil
// 'function' placeholder (lstate.c:183-204), so index 1 is slot 1 — the
// table. The official resolves the index before popping the value
// (lua_setfield -> auxsetstr(L, index2value(L, idx), k), lapi.c:871-874),
// matching setField's convert-then-pop order. golua54's positive arm once
// carried Func+idx-1 (an off-by-one against lapi.c:95-98) — latent because
// every in-tree caller passes idx = -2.
func TestSetFieldPositiveIndex(t *testing.T) {
	L := runtime.NewState()
	tbl := value.Ref(value.NewRefObject(value.KindTable, table.New()))
	if err := L.Push(tbl); err != nil {
		t.Fatal(err)
	}
	if err := L.Push(value.Int(7)); err != nil {
		t.Fatal(err)
	}
	if err := setField(L, 1, "k"); err != nil {
		t.Fatalf(`setField(L, 1, "k"): %v`, err)
	}
	if got := L.GetTop(); got != 1 {
		t.Errorf("gettop = %d, want 1", got)
	}
	back, ok := table.AsTable(L.Get(1))
	if !ok {
		t.Fatalf("slot 1 = %v, want the table", L.Get(1))
	}
	if got := back.Get(value.Str("k")).Int(); got != 7 {
		t.Errorf("table.k = %d, want 7", got)
	}
}
