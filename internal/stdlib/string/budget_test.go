package string

// SEC-002 string-library battery: the driver-side wiring of the two
// resource dimensions — the matcher-step budget (PatternBudget: find/gsub
// set StepsLeft once per operation, gmatch at generator construction so
// the ceiling covers the whole iteration sequence) and the string-build
// gates (rep's result length, format's accumulated result, gsub's
// builder at each replacement boundary and at the final push).
//
// Geometry: the frame-less bare state (the callBase convention) — the
// budget raises and the libError decorations resolve Where(1) to nothing,
// so the messages arrive bare, exactly as callBaseErr pins for the
// official family.

import (
	"errors"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

const (
	budgetPatternMsg = "pattern complexity budget exhausted"
	budgetStringMsg  = "string length budget exhausted"
)

// budgetState returns a state with the limits applied. The birth baseline
// (registry/globals/thread) is charged before the ceilings install —
// ApplyLimits' contract.
func budgetState(t *testing.T, limits runtime.Limits) *runtime.State {
	t.Helper()
	L := runtime.NewState()
	L.ApplyLimits(limits)
	return L
}

// nativeErr runs the native on a fresh limited state with the args and
// returns the Lua error message (the frame-less bare shape).
func nativeErr(t *testing.T, limits runtime.Limits, fn runtime.NativeFunc, args ...value.Value) string {
	t.Helper()
	L := budgetState(t, limits)
	if err := L.PushMany(args); err != nil {
		t.Fatal(err)
	}
	if _, err := fn(L); err == nil {
		t.Fatal("want a Lua error")
	} else {
		var luaErr *runtime.Error
		if !errors.As(err, &luaErr) {
			t.Fatalf("err = %v (%T), want *runtime.Error", err, err)
		}
		return luaErr.Value.Str()
	}
	return ""
}

// nativeOK runs the native on a fresh limited state and fails the test on
// any error.
func nativeOK(t *testing.T, limits runtime.Limits, fn runtime.NativeFunc, args ...value.Value) {
	t.Helper()
	L := budgetState(t, limits)
	if err := L.PushMany(args); err != nil {
		t.Fatal(err)
	}
	if _, err := fn(L); err != nil {
		t.Fatalf("native: %v, want success under %+v", err, limits)
	}
}

func TestFindPatternBudget(t *testing.T) {
	// "a+" against 200 'a's: the maxExpand scan charges one step per
	// character — a budget of 50 fires mid-scan. The literal fast path
	// (NoSpecials → LMemFind) runs no matcher and is exempt by caliber.
	big := strings.Repeat("a", 200)
	if got := nativeErr(t, runtime.Limits{PatternBudget: 50}, FindNative,
		value.Str(big), value.Str("a+")); got != budgetPatternMsg {
		t.Errorf("message = %q, want %q", got, budgetPatternMsg)
	}
	nativeOK(t, runtime.Limits{PatternBudget: 100000}, FindNative, value.Str(big), value.Str("a+"))
	nativeOK(t, runtime.Limits{}, FindNative, value.Str(big), value.Str("a+"))
}

func TestGsubPatternBudget(t *testing.T) {
	big := strings.Repeat("a", 200)
	if got := nativeErr(t, runtime.Limits{PatternBudget: 50}, GsubNative,
		value.Str(big), value.Str("a+"), value.Str("b")); got != budgetPatternMsg {
		t.Errorf("message = %q, want %q", got, budgetPatternMsg)
	}
	nativeOK(t, runtime.Limits{PatternBudget: 100000}, GsubNative,
		value.Str(big), value.Str("a+"), value.Str("b"))
}

func TestGmatchBudgetCoversTheIteration(t *testing.T) {
	// The ceiling is wired at generator construction: construction itself
	// matches nothing (the pattern is not even validated there), and the
	// budget covers the WHOLE iteration sequence — the first iterator call
	// fires it.
	L := budgetState(t, runtime.Limits{PatternBudget: 10})
	if err := L.PushMany([]value.Value{
		value.Str(strings.Repeat("a", 200)),
		value.Str("a+"),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := GmatchNative(L); err != nil {
		t.Fatalf("generator construction: %v", err)
	}
	idx := L.Top() - 1 // the iterator closure sits on top
	err := L.CallNoYield(idx, 1)
	if err == nil {
		t.Fatal("the iterator ran under an exhausted budget")
	}
	var luaErr *runtime.Error
	if !errors.As(err, &luaErr) {
		t.Fatalf("err = %v (%T), want *runtime.Error", err, err)
	}
	if got := luaErr.Value.Str(); !strings.Contains(got, budgetPatternMsg) {
		t.Errorf("message = %q, want it to contain %q", got, budgetPatternMsg)
	}
}

func TestRepStringCeiling(t *testing.T) {
	// rep("a", 100) builds a 100-byte result: over a ceiling of 50 the
	// CheckStringBuild gate fires before the allocation. At the ceiling
	// (50) it passes; the default mode is unbounded.
	if got := nativeErr(t, runtime.Limits{MaxStringLen: 50}, RepNative,
		value.Str("a"), value.Int(100)); got != budgetStringMsg {
		t.Errorf("message = %q, want %q", got, budgetStringMsg)
	}
	nativeOK(t, runtime.Limits{MaxStringLen: 50}, RepNative, value.Str("a"), value.Int(50))
	nativeOK(t, runtime.Limits{}, RepNative, value.Str("a"), value.Int(1000))
}

func TestFormatStringCeiling(t *testing.T) {
	// The accumulated result gates at the push: a 30-byte %s result over
	// a ceiling of 20 fires; within it passes. (The width parse is bounded
	// to two digits — no padding bomb through the format string itself.)
	if got := nativeErr(t, runtime.Limits{MaxStringLen: 20}, FormatNative,
		value.Str("%s"), value.Str(strings.Repeat("x", 30))); got != budgetStringMsg {
		t.Errorf("message = %q, want %q", got, budgetStringMsg)
	}
	nativeOK(t, runtime.Limits{MaxStringLen: 30}, FormatNative,
		value.Str("%s"), value.Str(strings.Repeat("x", 30)))
}

func TestGsubBuilderCeiling(t *testing.T) {
	// Each replacement writes a 60-byte template into the builder: over a
	// ceiling of 50 the boundary gate fires at the first replacement. The
	// default mode is unbounded (180 bytes of 'r' for three matches).
	huge := strings.Repeat("r", 60)
	if got := nativeErr(t, runtime.Limits{MaxStringLen: 50}, GsubNative,
		value.Str("aaa"), value.Str("a"), value.Str(huge)); got != budgetStringMsg {
		t.Errorf("message = %q, want %q", got, budgetStringMsg)
	}
	nativeOK(t, runtime.Limits{}, GsubNative, value.Str("aaa"), value.Str("a"), value.Str(huge))
}
