package string

// BC-005 battery for DumpNative (str_dump, lstrlib.c:233-245): the
// byte-identity goldens, the strip truthiness table, the extra-argument
// drop, and the dump->load->execute round trip inside golua54.
//
// Golden discipline (CLAUDE.md §6): every expectation here was captured
// from the official Lua 5.4.9 reference build BEFORE the implementation
// ran —
//
//	/tmp/bc005/hexcapture.lua  (md5 eb74ebee2434a68695bada9a877b63fc)
//	  -> hex-encoded string.dump stdout (md5 76d5dd6da0fd55fe7d86df4d3469d6bb)
//	/tmp/bc005/hexcapture2.lua (md5 238feec55311362623247945105d8377)
//	  -> the stripped D5s capture (md5 3884463881e06ce45dea581951190591)
//
// for six fixed functions. The chunknames go through load() with
// controlled names — the source field serializes verbatim, so a
// script-path source would leak host facts into the goldens. The
// end-to-end shapes (the global string.dump path, pcall error strings,
// round trips, the lua_load slot-0 binding quirk pinned by identity)
// live in tests/integration/std002_string_test.go's s08 program,
// captured from the same reference build (script md5
// bc388b3c05f48d0e5e391071c0f64d23, golden md5
// 13e4e586b34416d6a18a65583e570c10).

import (
	"encoding/hex"
	"testing"

	"github.com/huism/golua54/internal/loader"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"

	_ "github.com/huism/golua54/internal/vm" // wire the VM seams: the round-trip arms execute loaded clones
)

// loadFn builds f = load(src[, chunkname]) through the real loader path —
// the official luaB_load chunkname semantics (lbaselib.c:386-403: the
// default chunkname IS the source text). The bare state's globals play the
// _ENV role; dump never serializes upvalue values, so the binding is
// irrelevant to the bytes.
func loadFn(t *testing.T, L *runtime.State, src, chunkname string) value.Value {
	t.Helper()
	if chunkname == "" {
		chunkname = src // luaB_load default (lbaselib.c:395)
	}
	fn, errObj, gerr := loader.Load(L, src, chunkname, loader.ModeNil, L.Globals().Wrap())
	if gerr != nil {
		t.Fatalf("Load: %v", gerr)
	}
	if !errObj.IsNil() {
		t.Fatalf("Load %q: Lua error %v", src, errObj)
	}
	if fn.IsNil() {
		t.Fatalf("Load %q: nil function", src)
	}
	return fn
}

// dumpVia pushes f (plus the optional extra arguments) onto L, runs
// DumpNative, reads the single pushed string result, restores the stack —
// returning the bytes as lowercase hex, the golden comparison form.
func dumpVia(t *testing.T, L *runtime.State, f value.Value, extra ...value.Value) string {
	t.Helper()
	base := L.Top()
	args := make([]value.Value, 0, 1+len(extra))
	args = append(args, f)
	args = append(args, extra...)
	if err := L.PushMany(args); err != nil {
		t.Fatal(err)
	}
	n, err := DumpNative(L)
	if err != nil {
		t.Fatalf("DumpNative: %v", err)
	}
	if n != 1 {
		t.Fatalf("DumpNative nres = %d, want 1", n)
	}
	got := L.Get(L.Top() - 1) // the pushed result — Top() is the next-free index
	if err := L.SetTop(base); err != nil {
		t.Fatal(err)
	}
	if !got.IsString() {
		t.Fatalf("DumpNative result kind = %v, want string", got.Kind())
	}
	return hex.EncodeToString([]byte(got.Str()))
}

// callOne calls fn with no arguments and returns the first result — the
// loader battery's callLoaded pattern (the VM is wired by the blank
// import above).
func callOne(t *testing.T, L *runtime.State, fn value.Value) value.Value {
	t.Helper()
	funcIdx := L.Top()
	if err := L.Push(fn); err != nil {
		t.Fatal(err)
	}
	if err := L.Call(funcIdx, 1); err != nil {
		t.Fatalf("call: %v", err)
	}
	out := L.Get(funcIdx)
	if err := L.SetTop(funcIdx); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestDumpNativeByteIdentity pins golua54's string.dump bytes against the
// official captures — the BC-005 acceptance criterion ("string.dump(f)/
// string.dump(f,true) 官方 golden 字节一致"). The size guard catches
// truncation or extension independently of the hex comparison.
func TestDumpNativeByteIdentity(t *testing.T) {
	cases := []struct {
		name      string
		src       string
		chunkname string
		strip     bool
		wantSize  int
		wantHex   string
	}{
		{
			name:      "D1 default chunkname (source text verbatim)",
			src:       "return 1",
			chunkname: "", // the default IS the source text (lbaselib.c:395)
			wantSize:  82,
			wantHex:   "1b4c7561540019930d0a1a0a04080878560000000000000000000000287740018972657475726e2031808000010284510000000100008046000201460001018081010000808401000000808081855f454e56",
		},
		{
			name:      "D2 named chunkname ('=' prefix kept verbatim in the source)",
			src:       "local x = 40\nreturn x + 2",
			chunkname: "=named",
			wantSize:  94,
			wantHex:   "1b4c7561540019930d0a1a0a0408087856000000000000000000000028774001873d6e616d65648080000102865100000001801380950000812f008106c6000201c60001018081010000808601000100000080818278828681855f454e56",
		},
		{
			name:      "D3 stripped (source collapses to NULL, debug counts zero)",
			src:       "local x = 40\nreturn x + 2",
			chunkname: "=named",
			strip:     true,
			wantSize:  73,
			wantHex:   "1b4c7561540019930d0a1a0a0408087856000000000000000000000028774001808080000102865100000001801380950000812f008106c6000201c600010180810100008080808080",
		},
		{
			name:      "D4 upvalue closure (descriptor serialized, not the value)",
			src:       "local v = 7\nreturn function() return v end",
			chunkname: "=inner",
			wantSize:  123,
			wantHex:   "1b4c7561540019930d0a1a0a0408087856000000000000000000000028774001873d696e6e65728080000102855100000001000380cf000000c6800201c68001018081010000818082820000028309000000480002004700010080810100008083000000808081827685010001000080818276828581855f454e56",
		},
		{
			name:      "D5 line info (lineinfo, locvars a/b, upvalue name _ENV)",
			src:       "local a = 1\nlocal b = 2\nreturn a + b\n",
			chunkname: "=lines",
			wantSize:  103,
			wantHex:   "1b4c7561540019930d0a1a0a0408087856000000000000000000000028774001873d6c696e6573808000010387510000000100008081800080220100012e000106460102014601010180810100008087010001010000008082826182878262838781855f454e56",
		},
		{
			name:      "D5s stripped line info",
			src:       "local a = 1\nlocal b = 2\nreturn a + b\n",
			chunkname: "=lines",
			strip:     true,
			wantSize:  77,
			wantHex:   "1b4c7561540019930d0a1a0a040808785600000000000000000000002877400180808000010387510000000100008081800080220100012e000106460102014601010180810100008080808080",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			L := runtime.NewState()
			f := loadFn(t, L, c.src, c.chunkname)
			var extra []value.Value
			if c.strip {
				extra = append(extra, value.Bool(true))
			}
			got := dumpVia(t, L, f, extra...)
			if len(got)/2 != c.wantSize {
				t.Errorf("dump size = %d bytes, want %d (official capture)", len(got)/2, c.wantSize)
			}
			if got != c.wantHex {
				t.Errorf("dump mismatch:\n got %s\nwant %s", got, c.wantHex)
			}
		})
	}
}

// TestDumpNativeStripTruthiness pins the lua_toboolean semantics of the
// strip flag (lstrlib.c:235 — read BEFORE the type check): only nil and
// false are false; 0 and "" are truthy and strip; a missing argument reads
// false (stackArg's !ok — the official's absent-slot read, pinned by the
// s08 capture's first line). The full and stripped forms must be
// byte-stable across the equivalent flag values.
func TestDumpNativeStripTruthiness(t *testing.T) {
	L := runtime.NewState()
	f := loadFn(t, L, "local x = 1\nlocal y = 2\nreturn x + y", "=strip")
	full := dumpVia(t, L, f)
	stripped := dumpVia(t, L, f, value.Bool(true))
	if full == stripped {
		t.Fatal("full and stripped forms are identical — the debug sections did not collapse")
	}
	for _, tc := range []struct {
		name  string
		extra []value.Value
		want  string
	}{
		{"missing", nil, full},
		{"nil", []value.Value{value.Nil()}, full},
		{"false", []value.Value{value.Bool(false)}, full},
		{"true", []value.Value{value.Bool(true)}, stripped},
		{"zero is truthy", []value.Value{value.Int(0)}, stripped},
		{"empty string is truthy", []value.Value{value.Str("")}, stripped},
		{"nonzero is truthy", []value.Value{value.Int(1)}, stripped},
		{"string is truthy", []value.Value{value.Str("x")}, stripped},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := dumpVia(t, L, f, tc.extra...); got != tc.want {
				t.Errorf("strip form mismatch (%d bytes vs %d)", len(got)/2, len(tc.want)/2)
			}
		})
	}
}

// TestDumpNativeExtraArgsDropped pins lua_settop(L, 1) (lstrlib.c:237):
// extra arguments after the function are dropped and the strip flag still
// applies; the single result is unaffected (the official's top-of-stack
// read for lua_dump has no golua54 counterpart — the proto is passed
// explicitly and the result moveresults takes the last nres values).
func TestDumpNativeExtraArgsDropped(t *testing.T) {
	L := runtime.NewState()
	f := loadFn(t, L, "return 42", "=extra")
	stripped := dumpVia(t, L, f, value.Bool(true))
	got := dumpVia(t, L, f, value.Bool(true), value.Str("x"), value.Int(7))
	if got != stripped {
		t.Errorf("dump with extra args = %d bytes, stripped = %d bytes — the extra args changed the result", len(got)/2, len(stripped)/2)
	}
}

// TestDumpNativeRoundTrip executes the dumped bytes through golua54's own
// loader (BC-004's binary path over BC-003's undumper) — the self-interop
// leg of the chain; BC-006 adds the official-side legs and the fuzz
// battery.
func TestDumpNativeRoundTrip(t *testing.T) {
	L := runtime.NewState()
	f := loadFn(t, L, "local x = 1\nreturn x + 1", "=rt")
	for _, strip := range []bool{false, true} {
		var extra []value.Value
		if strip {
			extra = append(extra, value.Bool(true))
		}
		h := dumpVia(t, L, f, extra...)
		bin, err := hex.DecodeString(h)
		if err != nil {
			t.Fatal(err)
		}
		clone, errObj, gerr := loader.Load(L, string(bin), "=rt-clone", loader.ModeNil, L.Globals().Wrap())
		if gerr != nil {
			t.Fatalf("Load clone (strip=%v): %v", strip, gerr)
		}
		if !errObj.IsNil() {
			t.Fatalf("Load clone (strip=%v): %v", strip, errObj)
		}
		got := callOne(t, L, clone)
		if got.Kind() != value.KindInt || got.Int() != 2 {
			t.Errorf("clone (strip=%v) = %v, want 2", strip, got)
		}
	}
}

// TestDumpNativeCloneSlot0Binding pins the lua_load guard quirk that
// wrapUndumpedMain mirrors (lapi.c:1098 — ANY loaded chunk with >=1
// upvalue gets slot 0 bound to env, regardless of the descriptor's
// meaning): a dumped capturing closure's clone reads slot 0 — the env
// table — instead of the captured 7. The dump serializes the upvalue
// DESCRIPTOR, never the captured value. s08 pins the official identity
// (cl == _G) end-to-end; here the kind, plus the pre-dump inner value.
func TestDumpNativeCloneSlot0Binding(t *testing.T) {
	L := runtime.NewState()
	mk := loadFn(t, L, "local v = 7\nreturn function() return v end", "=mk")
	inner := callOne(t, L, mk)
	if inner.Kind() != value.KindFunction {
		t.Fatalf("mk() kind = %v, want function", inner.Kind())
	}
	if got := callOne(t, L, inner); got.Kind() != value.KindInt || got.Int() != 7 {
		t.Fatalf("inner() = %v, want 7", got)
	}
	h := dumpVia(t, L, inner)
	bin, err := hex.DecodeString(h)
	if err != nil {
		t.Fatal(err)
	}
	clone, errObj, gerr := loader.Load(L, string(bin), "=clone", loader.ModeNil, L.Globals().Wrap())
	if gerr != nil {
		t.Fatalf("Load clone: %v", gerr)
	}
	if !errObj.IsNil() {
		t.Fatalf("Load clone: %v", errObj)
	}
	got := callOne(t, L, clone)
	if got.Kind() != value.KindTable {
		t.Errorf("clone() kind = %v, want table — the env-bound slot 0 (lapi.c:1098 guard), not the captured 7", got.Kind())
	}
}
