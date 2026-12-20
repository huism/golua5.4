package integration

// GC-010 per-site unit battery — the string-creation charge wiring
// (docs/TASKS.md GC-010: 全部字符串创建站点经计费路径). The 2026-12-19
// audit enumerated the remaining creation sites (io 28 / table 8 / utf8 7 /
// debug 21 / os 12 / coroutine 6 / math 4 / base 余部 / runtime 13 /
// lexer); every wired site now goes through State.NewString, which charges
// the ledger (Ledger.Add) and eagerly chains the object (lgc.c:143-152 ->
// lmem.c:212 caliber, GC-008) instead of value.Str's uncharged construction.
//
// What this battery pins: the EXACT charge delta (SizeObjectBase + len, the
// Go-side structural estimate caliber — TD-005(7)) of representative wired
// sites per package family, measured on a fresh State around a direct
// native call:
//
//	base.type(1)      -> "number"   SizeObjectBase+6   (TypeNative)
//	base.type(nil)    -> "nil"      SizeObjectBase+3
//	math.type(1)      -> "integer"  SizeObjectBase+7   (MathTypeNative)
//	math.type(1.5)    -> "float"    SizeObjectBase+5
//	utf8.char(65)     -> "A"        SizeObjectBase+1   (CharNative single-codepoint arm)
//	utf8.len(42)      -> 2          SizeObjectBase+2   (checkString's tolstring
//	                                                slot replacement: NumberToString
//	                                                "42" re-stored via NewString,
//	                                                the lua_tolstring caliber)
//	RaiseRunError     -> charge     SizeObjectBase+len (the raise message is a
//	                                                charged Lua value — error.go;
//	                                                applyErrfunc is charge-free with
//	                                                no errfunc installed)
//	base.OpenBase     -> 2875       26 charged strings: the 23 openBaseRegs
//	                                                names + "_G" + "_VERSION" +
//	                                                luaVersion "Lua 5.4";
//	                                                sum(len) = 171 (collectgarbage
//	                                                is 14), so 26*104 + 171 = 2875.
//	                                                WrapFunction
//	                                                charges nothing (value.Ref only),
//	                                                and table growth bills memAlloc
//	                                                (ChargeMemory), not debt — the
//	                                                delta is the pure string sum.
//
// Coverage boundary (honest scope): the io/os/debug/coroutine/string/table
// packages carry the same mechanical value.Str -> L.NewString wiring (the
// diff audit marks every site with a GC-010 comment; deliberately-unwired
// sites carry the official zero-creation justification inline, e.g. the
// utf8.codes iterator pushing the ORIGINAL string — lua_pushvalue,
// lutf8lib.c:265, zero creation zero charge). Their behavioral parity is
// pinned by the differential battery
// (tests/differential/gc010_billing_diff_test.go); the suite-context
// re-verification is scripts/test-conformance.sh (EXIT 0, unexpected FAIL 0)
// plus TestVarargGCRaise — the billing-pacing regression pin: a GC step
// inside the OP_VARARG MultRet growth must not clobber the running
// expression's registers (the files.lua testerr failure shape).
//
// Registered caliber deviation (TD-005(3), gc-memory.md): the official bills
// only on intern MISSES and golua54 does not intern — every creation is a
// miss, so repeated identical strings charge every time. Both deviations run
// conservative: the collector steps at least as often as the official one.
// That is why this battery pins per-call deltas (deterministic), not pacing
// parity for repeated identical strings.

import (
	"testing"

	"github.com/huism/golua54/internal/gc"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/stdlib/base"
	mathlib "github.com/huism/golua54/internal/stdlib/math"
	"github.com/huism/golua54/internal/stdlib/utf8"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

const (
	chargeBase   = gc.SizeObjectBase // 104 — the Go-side structural estimate caliber
	openBaseStrs = 26                // 23 openBaseRegs names + "_G" + "_VERSION" + luaVersion
	openBaseLens = 171               // sum of the 26 charged string lengths (header derivation)
)

// siteState is the fresh-State measurement scaffold: push the argument,
// record the debt, run the native, read the single result, report the delta.
type siteResult struct {
	delta int64
	value value.Value
}

func runSite(t *testing.T, arg value.Value, native func(*runtime.State) (int, error), wantResults int) siteResult {
	t.Helper()
	L := runtime.NewState()
	if err := L.Push(arg); err != nil {
		t.Fatal(err)
	}
	debt0 := L.GCGroup().Ledger.GCDebt
	n, err := native(L)
	if err != nil {
		t.Fatalf("native error: %v", err)
	}
	if n != wantResults {
		t.Fatalf("native returned %d results, want %d", n, wantResults)
	}
	return siteResult{
		delta: L.GCGroup().Ledger.GCDebt - debt0,
		value: L.Get(L.Top() - 1),
	}
}

func checkDelta(t *testing.T, name string, got, want int64) {
	t.Helper()
	if got != want {
		t.Errorf("%s: charge delta = %d, want %d (SizeObjectBase %d + len)", name, got, want, chargeBase)
	}
}

func checkString(t *testing.T, name string, v value.Value, want string) {
	t.Helper()
	if !v.IsString() || v.Str() != want {
		t.Errorf("%s = %v (%v), want %q", name, v, v.Kind(), want)
	}
}

func TestGC010BillingSites(t *testing.T) {
	t.Run("base/type/number", func(t *testing.T) {
		r := runSite(t, value.Int(1), base.TypeNative, 1)
		checkString(t, "type(1)", r.value, "number")
		checkDelta(t, "type(1)", r.delta, chargeBase+6)
	})

	t.Run("base/type/nil", func(t *testing.T) {
		r := runSite(t, value.Nil(), base.TypeNative, 1)
		checkString(t, "type(nil)", r.value, "nil")
		checkDelta(t, "type(nil)", r.delta, chargeBase+3)
	})

	t.Run("math/type/integer", func(t *testing.T) {
		r := runSite(t, value.Int(1), mathlib.MathTypeNative, 1)
		checkString(t, "math.type(1)", r.value, "integer")
		checkDelta(t, "math.type(1)", r.delta, chargeBase+7)
	})

	t.Run("math/type/float", func(t *testing.T) {
		r := runSite(t, value.Float(1.5), mathlib.MathTypeNative, 1)
		checkString(t, "math.type(1.5)", r.value, "float")
		checkDelta(t, "math.type(1.5)", r.delta, chargeBase+5)
	})

	t.Run("utf8/char", func(t *testing.T) {
		r := runSite(t, value.Int(65), utf8.CharNative, 1)
		checkString(t, "utf8.char(65)", r.value, "A")
		checkDelta(t, "utf8.char(65)", r.delta, chargeBase+1)
	})

	t.Run("utf8/len/tolstring-slot", func(t *testing.T) {
		// utf8.len(42) does NOT error: checkString's number arm rewrites the
		// argument slot with the tolstring rendering (the lua_tolstring
		// caliber) — the replacement string "42" goes through NewString.
		r := runSite(t, value.Int(42), utf8.LenNative, 1)
		if !r.value.IsNumber() || r.value.Int() != 2 {
			t.Errorf("utf8.len(42) = %v (%v), want 2", r.value, r.value.Kind())
		}
		checkDelta(t, "utf8.len(42)", r.delta, chargeBase+2)
	})

	t.Run("runtime/raise-message", func(t *testing.T) {
		// The raise message is a charged Lua value (error.go RaiseRunError ->
		// NewString); applyErrfunc adds nothing with no errfunc installed.
		L := runtime.NewState()
		debt0 := L.GCGroup().Ledger.GCDebt
		if err := L.RaiseRunError("boom"); err == nil {
			t.Fatal("RaiseRunError returned nil")
		}
		checkDelta(t, `RaiseRunError("boom")`, L.GCGroup().Ledger.GCDebt-debt0, chargeBase+4)
	})

	t.Run("base/OpenBase-registration", func(t *testing.T) {
		L := runtime.NewState()
		debt0 := L.GCGroup().Ledger.GCDebt
		env := table.New()
		if err := base.OpenBase(L, env); err != nil {
			t.Fatal(err)
		}
		checkDelta(t, "OpenBase", L.GCGroup().Ledger.GCDebt-debt0,
			int64(openBaseStrs)*chargeBase+openBaseLens)
	})
}
