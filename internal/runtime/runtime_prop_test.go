package runtime

import (
	"errors"
	"fmt"
	"math/rand"
	"testing"

	"github.com/huism/golua54/internal/value"
)

// This file implements the RTB-005 property test: random Push/SetTop/Call/
// Raise sequences — half of them wrapped in real Pcall boundaries — run
// against a shadow model that predicts the exact top, frame count and
// nCcalls after every operation, plus the structural invariants the call
// machinery must maintain at all times. Every sequence runs twice and the
// transcripts must match exactly (determinism).

// shadowState predicts the observable state after each operation.
type shadowState struct {
	top     int
	frames  int
	nCCalls int
}

// opKind identifies the operation that produced a transcript entry.
type opKind int

const (
	opPush opKind = iota
	opSetTop
	opCallOk  // native pushing k results, nresults w
	opCallErr // native raising a Lua error (pushes nothing)
	opRaise   // L.Raise with a string value
)

func (k opKind) String() string {
	switch k {
	case opPush:
		return "push"
	case opSetTop:
		return "settop"
	case opCallOk:
		return "callok"
	case opCallErr:
		return "callerr"
	case opRaise:
		return "raise"
	}
	return "?"
}

// makeRet builds a native pushing k integer results and returning nres=k.
func makeRet(k int) NativeFunc {
	return func(L *State) (int, error) {
		for i := 0; i < k; i++ {
			if err := L.Push(value.Int(int64(i + 1))); err != nil {
				return 0, err
			}
		}
		return k, nil
	}
}

// makeRaiser builds a native raising the fixed Lua error "prop-err" without
// pushing anything (so the top is unchanged on the error path).
func makeRaiser() NativeFunc {
	return func(L *State) (int, error) {
		return 0, &Error{Value: value.Str("prop-err")}
	}
}

// adjustResults mirrors the moveresults top arithmetic for a native that
// produced nres results with nresults wanted:
//
//	wanted == 0        top = res (everything discarded)
//	wanted == 1        top = res + 1
//	wanted == MultRet  top = res + nres
//	default            top = res + wanted
func adjustResults(res, nres, wanted int) int {
	switch wanted {
	case 0:
		return res
	case 1:
		return res + 1
	case MultRet:
		return res + nres
	}
	return res + wanted
}

// errClass classifies an operation result for the transcript.
func errClass(err error) string {
	if err == nil {
		return "-"
	}
	var e *Error
	if errors.As(err, &e) {
		return "lua:" + e.Error()
	}
	var u *ErrUnimplemented
	if errors.As(err, &u) {
		return "unimpl"
	}
	return "other"
}

func TestRuntimePropertySequences(t *testing.T) {
	const seeds = 48
	const ops = 120
	for seed := int64(1); seed <= seeds; seed++ {
		want := runSequence(t, seed, ops)
		got := runSequence(t, seed, ops)
		if len(want) != len(got) {
			t.Fatalf("seed %d: transcript length %d != %d", seed, len(want), len(got))
		}
		for i := range want {
			if want[i] != got[i] {
				t.Fatalf("seed %d op %d nondeterministic:\n %q\n %q", seed, i, want[i], got[i])
			}
		}
	}
}

// runSequence executes one random sequence, verifying the shadow model and
// the structural invariants after every operation, and returns the
// transcript (one entry per operation).
func runSequence(t *testing.T, seed int64, nops int) []string {
	t.Helper()
	rng := rand.New(rand.NewSource(seed))
	L := NewState()
	sh := shadowState{top: L.Top(), frames: L.FrameCount(), nCCalls: L.NCCalls()}

	var transcript []string
	for i := 0; i < nops; i++ {
		kind := opKind(rng.Intn(5))
		protected := rng.Intn(2) == 0
		k := rng.Intn(4)                             // results produced by callOk
		w := []int{0, 1, 2, 3, MultRet}[rng.Intn(5)] // nresults for callOk
		n := rng.Intn(sh.top + 6)                    // SetTop target
		// Raw (unprotected) erroring calls are only generated while the
		// leaked count stays far from the C-budget; the threshold logic
		// itself is covered by the unit tests.
		if kind == opCallErr && !protected && sh.nCCalls >= 50 {
			protected = true
		}
		pre := sh

		// run applies op inside a real Pcall boundary when protected.
		run := func(op func() error) error {
			if protected {
				return L.Pcall(op)
			}
			return op()
		}

		var (
			err     error
			funcIdx = sh.top
		)
		switch kind {
		case opPush:
			err = run(func() error { return L.Push(value.Int(int64(i))) })
			if err == nil {
				sh.top++
			} else if protected {
				sh = pre
			}
		case opSetTop:
			err = run(func() error { return L.SetTop(n) })
			if err == nil {
				if n < 0 {
					n = 0
				}
				sh.top = n
			} else if protected {
				sh = pre
			}
		case opCallOk:
			err = run(func() error {
				if e := L.Push(WrapFunction(&Function{Native: makeRet(k)})); e != nil {
					return e
				}
				return L.Call(funcIdx, w)
			})
			if err == nil {
				sh.top = adjustResults(funcIdx, k, w)
			} else if protected {
				sh = pre
			}
		case opCallErr:
			// The erroring call leaks one frame and one C-call count
			// (official longjmp faithfulness) when unprotected; the
			// boundary restores everything when protected. The raiser
			// pushes nothing, but the function-value push itself leaves
			// top at funcIdx+1 on the error path (no poscall runs).
			err = run(func() error {
				if e := L.Push(WrapFunction(&Function{Native: makeRaiser()})); e != nil {
					return e
				}
				return L.Call(funcIdx, 0)
			})
			if err == nil {
				t.Fatalf("seed %d op %d: callErr returned nil error", seed, i)
			}
			if protected {
				sh = pre
			} else {
				sh.top = funcIdx + 1
				sh.frames++
				sh.nCCalls++
			}
		case opRaise:
			// Raise with no handler neither pushes nor leaks: state is
			// unchanged whether protected or not.
			err = run(func() error { return L.Raise(value.Str("raise-err")) })
			if err == nil {
				t.Fatalf("seed %d op %d: Raise returned nil", seed, i)
			}
			if protected {
				sh = pre
			}
		}

		// Exact shadow comparison.
		if got := L.Top(); got != sh.top {
			t.Fatalf("seed %d op %d (%s p=%v k=%d w=%d): top = %d, shadow %d (err %s)",
				seed, i, kind, protected, k, w, got, sh.top, errClass(err))
		}
		if got := L.FrameCount(); got != sh.frames {
			t.Fatalf("seed %d op %d (%s p=%v): frames = %d, shadow %d", seed, i, kind, protected, got, sh.frames)
		}
		if got := L.NCCalls(); got != sh.nCCalls {
			t.Fatalf("seed %d op %d (%s p=%v): nCCalls = %d, shadow %d", seed, i, kind, protected, got, sh.nCCalls)
		}
		checkInvariants(t, seed, L)

		// Error discipline: every failed operation surfaces a Lua error
		// value (the budget is never reached in these sequences).
		if err != nil {
			var e *Error
			if !errors.As(err, &e) {
				t.Fatalf("seed %d op %d (%s): err = %v (%T), want *Error", seed, i, kind, err, err)
			}
		}
		transcript = append(transcript, fmt.Sprintf(
			"%d %s p=%v k=%d w=%d n=%d -> top=%d frames=%d ncc=%d err=%s",
			i, kind, protected, k, w, n, sh.top, sh.frames, sh.nCCalls, errClass(err)))
	}
	return transcript
}

// checkInvariants verifies the structural invariants that must hold after
// every operation:
//
//   - 0 <= top <= len(stack)
//   - frames[0] is the untouched base sentinel (func 0, C frame)
//   - ci is always the last frame (the chain is a stack)
//   - frames[i].Prev == i-1 for every i >= 1
//   - every non-base frame's Top is above its Func slot, and Func addresses
//     a slot within the stack
func checkInvariants(t *testing.T, seed int64, L *State) {
	t.Helper()
	if L.Top() < 0 || L.Top() > len(L.stack) {
		t.Fatalf("seed %d: top %d out of [0, %d]", seed, L.Top(), len(L.stack))
	}
	base := L.Frame(0)
	if base.Func != 0 || !base.IsC() || base.Top != 1+MinStack {
		t.Fatalf("seed %d: base sentinel corrupted: %+v", seed, base)
	}
	if L.ci != len(L.frames)-1 {
		t.Fatalf("seed %d: ci %d != last frame %d", seed, L.ci, len(L.frames)-1)
	}
	for i := 1; i < len(L.frames); i++ {
		f := L.frames[i]
		if f.Prev != i-1 {
			t.Fatalf("seed %d: frame %d Prev = %d, want %d", seed, i, f.Prev, i-1)
		}
		if f.Top < f.Func+1 {
			t.Fatalf("seed %d: frame %d Top %d <= Func %d", seed, i, f.Top, f.Func)
		}
		if f.Func < 0 || f.Func >= len(L.stack) {
			t.Fatalf("seed %d: frame %d Func %d out of stack range", seed, i, f.Func)
		}
	}
	if L.NCCalls() < 0 {
		t.Fatalf("seed %d: negative nCcalls %d", seed, L.NCCalls())
	}
}
