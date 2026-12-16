package mathlib

// STD-004 unit tests for the xoshiro256** RNG (rand.go). Every expected value
// below was derived from the official Lua 5.4.9 FIRST (golden battery m06/m07
// in /tmp/std004, captured from ~/code/lua-ref on 2026-12-16; md5-verified),
// then encoded here; the engine was matched to them, never the reverse.
//
// The sequences are deterministic given an explicit seed, so they pin the whole
// engine: setseed's 16 discard rounds, nextrand's xoshiro256** scrambler, i2d's
// 53-bit float conversion, and project's Mersenne rejection sampling. The
// m06 "reseed(1,2); pcall(random,1,2,3); random() == the SECOND draw" case pins
// the verbatim fidelity point that nextrand runs BEFORE math.random's argument
// switch (a failed call still advances the state).
//
// RNG draws use a fresh bare State per call over a SHARED RanState (the
// closure-captured state in the real library), so the stream advances exactly
// as the official's userdata-backed state does.

import (
	"errors"
	"math"
	"strconv"
	"testing"

	"golua54/internal/runtime"
	"golua54/internal/value"
)

// rngCall runs an RNG native on a fresh bare state with the given arguments
// over the shared state, returning the n results it pushed (errors raw).
func rngCall(t *testing.T, fn func(*runtime.State, *RanState) (int, error),
	state *RanState, args ...value.Value) ([]value.Value, error) {
	t.Helper()
	L := runtime.NewState()
	if err := L.PushMany(args); err != nil {
		t.Fatal(err)
	}
	n, err := fn(L, state)
	if err != nil {
		return nil, err
	}
	if n < 0 || n > L.GetTop() {
		t.Fatalf("nresults = %d, top = %d", n, L.GetTop())
	}
	start := L.Top() - n
	out := make([]value.Value, n)
	for i := range out {
		out[i] = L.Get(start + i)
	}
	return out, nil
}

func drawRandom(t *testing.T, state *RanState, args ...value.Value) ([]value.Value, error) {
	t.Helper()
	return rngCall(t, mathRandom, state, args...)
}

func drawSeed(t *testing.T, state *RanState, args ...value.Value) ([]value.Value, error) {
	t.Helper()
	return rngCall(t, mathRandomseed, state, args...)
}

// wantLuaErr asserts err is the *runtime.Error carrying msg exactly (bare in
// the bare-state harness — no caller frame, so Where(1) is empty).
func wantLuaErr(t *testing.T, err error, msg string) {
	t.Helper()
	var e *runtime.Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v (%T), want *runtime.Error", err, err)
	}
	if got := e.Error(); got != msg {
		t.Errorf("message = %q, want %q", got, msg)
	}
}

// parseFloat pins a golden %.17g string to its exact float64 (17 significant
// digits round-trip a double exactly).
func parseFloat(t *testing.T, s string) float64 {
	t.Helper()
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		t.Fatalf("ParseFloat(%q): %v", s, err)
	}
	return f
}

// TestRandomFloatSequence pins m06's randomseed(1,2) + random() x20 stream.
func TestRandomFloatSequence(t *testing.T) {
	want := []string{
		"0.44949358084855551", "0.22576880156399304", "0.73957236111052194",
		"0.34305203708388043", "0.13902460297941366", "0.29598176925959574",
		"0.23904414453772493", "0.86152439143892912", "0.15093771077045737",
		"0.47736316512133592", "0.54745316494683349", "0.92806379514817061",
		"0.1887005587708398", "0.9111540096419698", "0.12913420933202036",
		"0.17382671278322592", "0.18813311663131693", "0.28457015401221664",
		"0.12023711622236777", "0.063009998407595247",
	}
	var state RanState
	setseed(&state, 1, 2)
	for i, w := range want {
		res, err := drawRandom(t, &state) // random() — no argument
		if err != nil {
			t.Fatalf("draw %d: %v", i, err)
		}
		if len(res) != 1 {
			t.Fatalf("draw %d: nresults = %d, want 1", i, len(res))
		}
		got := res[0]
		if got.Kind() != value.KindFloat {
			t.Fatalf("draw %d: kind = %v, want float", i, got.Kind())
		}
		if got.Float() != parseFloat(t, w) {
			t.Errorf("draw %d = %.17g, want %s", i, got.Float(), w)
		}
	}
}

// TestRandomFullRange pins m06's randomseed(42,123) + random(0) x10: the full
// 64-bit draw reinterpreted as a SIGNED integer (negatives appear).
func TestRandomFullRange(t *testing.T) {
	want := []int64{
		-4999991261075055418, 2383842051202148654, -3023019645121561838,
		-3164656911212184283, -6773183221715393354, -6366839480812213376,
		-5750407075098626677, 5625239385222658687, 865818234252467583,
		1540709085341565943,
	}
	var state RanState
	setseed(&state, 42, 123)
	for i, w := range want {
		res, err := drawRandom(t, &state, value.Int(0)) // random(0)
		if err != nil {
			t.Fatalf("draw %d: %v", i, err)
		}
		if res[0].Kind() != value.KindInt {
			t.Fatalf("draw %d: kind = %v, want integer", i, res[0].Kind())
		}
		if res[0].Int() != w {
			t.Errorf("draw %d = %d, want %d", i, res[0].Int(), w)
		}
	}
}

// TestRandomInterval pins m06's randomseed(42,123) interval draws: random(100),
// random(1,10), random(-5,3) (the negative-low span wraps in uint64), and
// random(1,6) over seed (5,6).
func TestRandomInterval(t *testing.T) {
	cases := []struct {
		name   string
		s1, s2 int64
		args   []value.Value
		want   []int64
	}{
		{"random(100)", 42, 123, []value.Value{value.Int(100)},
			[]int64{71, 47, 19, 38, 55, 1, 12, 82, 45, 83}},
		{"random(1,10)", 42, 123, []value.Value{value.Int(1), value.Int(10)},
			[]int64{7, 3, 6, 7, 1, 8, 2, 3, 6, 7}},
		{"random(-5,3)", 42, 123, []value.Value{value.Int(-5), value.Int(3)},
			[]int64{1, -3, 0, 1, -5, 2, -4, -3, 0, 1}},
		{"random(1,6) seed(5,6)", 5, 6, []value.Value{value.Int(1), value.Int(6)},
			[]int64{4, 4, 2, 3, 3}},
		{"random(0,0) seed(11,12)", 11, 12, []value.Value{value.Int(0), value.Int(0)},
			[]int64{0}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var state RanState
			setseed(&state, uint64(c.s1), uint64(c.s2))
			for i, w := range c.want {
				res, err := drawRandom(t, &state, c.args...)
				if err != nil {
					t.Fatalf("draw %d: %v", i, err)
				}
				if res[0].Int() != w {
					t.Errorf("draw %d = %d, want %d", i, res[0].Int(), w)
				}
			}
		})
	}
}

// TestRandomReseedReproducible pins m06: reseeding with the same integers
// reproduces the same first draw.
func TestRandomReseedReproducible(t *testing.T) {
	var state RanState
	setseed(&state, 7, 8)
	a, err := drawRandom(t, &state)
	if err != nil {
		t.Fatal(err)
	}
	setseed(&state, 7, 8)
	b, err := drawRandom(t, &state)
	if err != nil {
		t.Fatal(err)
	}
	if a[0].Float() != b[0].Float() {
		t.Errorf("reseed not reproducible: %.17g != %.17g", a[0].Float(), b[0].Float())
	}
}

// TestRandomExtremSeeds pins m06's randomseed(maxinteger, mininteger) and
// randomseed(0,0) full-range draws.
func TestRandomExtremSeeds(t *testing.T) {
	var state RanState
	// int64 variables so the uint64 conversion is a runtime two's-complement
	// bit-pattern reinterpretation (the official casts lua_Integer -> lua_Unsigned).
	s1, s2 := int64(math.MaxInt64), int64(math.MinInt64)
	setseed(&state, uint64(s1), uint64(s2))
	res, err := drawRandom(t, &state, value.Int(0))
	if err != nil {
		t.Fatal(err)
	}
	if res[0].Int() != -2791550165717155446 {
		t.Errorf("random(0) after seed(max,mininteger) = %d, want -2791550165717155446", res[0].Int())
	}

	setseed(&state, 0, 0)
	res, err = drawRandom(t, &state, value.Int(0))
	if err != nil {
		t.Fatal(err)
	}
	if res[0].Int() != 4554719557422691265 {
		t.Errorf("random(0) after seed(0,0) = %d, want 4554719557422691265", res[0].Int())
	}
}

// TestRandomConsumesBeforeSwitch pins m06's key fidelity point: the nextrand
// draw happens BEFORE math.random's argument switch, so the failed 3-argument
// call still advances the state — the next random() yields the SECOND draw.
func TestRandomConsumesBeforeSwitch(t *testing.T) {
	var state RanState
	setseed(&state, 1, 2)
	// random(1,2,3): wrong number of arguments, but the draw is consumed.
	_, err := drawRandom(t, &state, value.Int(1), value.Int(2), value.Int(3))
	wantLuaErr(t, err, "wrong number of arguments")
	// The next random() is the SECOND sequence value (not the first).
	res, err := drawRandom(t, &state)
	if err != nil {
		t.Fatal(err)
	}
	if res[0].Float() != parseFloat(t, "0.22576880156399304") {
		t.Errorf("after failed call, random() = %.17g, want the 2nd draw 0.22576880156399304", res[0].Float())
	}
}

// TestRandomseedReturns pins m06: randomseed returns the two seeds actually
// used (the second defaulting to 0 when missing or nil).
func TestRandomseedReturns(t *testing.T) {
	var state RanState
	cases := []struct {
		name   string
		args   []value.Value
		w1, w2 int64
	}{
		{"randomseed(1,2)", []value.Value{value.Int(1), value.Int(2)}, 1, 2},
		{"randomseed(5)", []value.Value{value.Int(5)}, 5, 0},
		{"randomseed(5,nil)", []value.Value{value.Int(5), value.Nil()}, 5, 0},
		{"randomseed(max,min)", []value.Value{value.Int(math.MaxInt64), value.Int(math.MinInt64)},
			math.MaxInt64, math.MinInt64},
		{"randomseed(0,0)", []value.Value{value.Int(0), value.Int(0)}, 0, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, err := drawSeed(t, &state, c.args...)
			if err != nil {
				t.Fatal(err)
			}
			if len(res) != 2 {
				t.Fatalf("nresults = %d, want 2", len(res))
			}
			if res[0].Int() != c.w1 || res[1].Int() != c.w2 {
				t.Errorf("seeds = %d, %d; want %d, %d", res[0].Int(), res[1].Int(), c.w1, c.w2)
			}
		})
	}
	// randomseed(5) then random(100) -> 75; randomseed(5,nil) then random(100) -> 75.
	setseed(&state, 5, 0)
	res, err := drawRandom(t, &state, value.Int(100))
	if err != nil {
		t.Fatal(err)
	}
	if res[0].Int() != 75 {
		t.Errorf("random(100) after seed(5,0) = %d, want 75", res[0].Int())
	}
}

// TestRandomErrors pins m07's RNG error shapes (bare-state: C-boundary name
// "math.random"/"math.randomseed", undecorated).
func TestRandomErrors(t *testing.T) {
	var state RanState
	setseed(&state, 1, 2)
	cases := []struct {
		name string
		fn   func(*runtime.State, *RanState) (int, error)
		args []value.Value
		msg  string
	}{
		{"random(1,2,3)", mathRandom, []value.Value{value.Int(1), value.Int(2), value.Int(3)},
			"wrong number of arguments"},
		{"random(-5)", mathRandom, []value.Value{value.Int(-5)},
			"bad argument #1 to 'math.random' (interval is empty)"},
		{"random(0,-1)", mathRandom, []value.Value{value.Int(0), value.Int(-1)},
			"bad argument #1 to 'math.random' (interval is empty)"},
		{"random(maxinteger+1)", mathRandom, []value.Value{value.Int(math.MinInt64)},
			"bad argument #1 to 'math.random' (interval is empty)"},
		{`random("x")`, mathRandom, []value.Value{value.Str("x")},
			"bad argument #1 to 'math.random' (number expected, got string)"},
		{"random(1.5)", mathRandom, []value.Value{value.Float(1.5)},
			"bad argument #1 to 'math.random' (number has no integer representation)"},
		{`random(1,"x")`, mathRandom, []value.Value{value.Int(1), value.Str("x")},
			"bad argument #2 to 'math.random' (number expected, got string)"},
		{"random(1,2.5)", mathRandom, []value.Value{value.Int(1), value.Float(2.5)},
			"bad argument #2 to 'math.random' (number has no integer representation)"},
		{`randomseed("x")`, mathRandomseed, []value.Value{value.Str("x")},
			"bad argument #1 to 'math.randomseed' (number expected, got string)"},
		{"randomseed(1.5)", mathRandomseed, []value.Value{value.Float(1.5)},
			"bad argument #1 to 'math.randomseed' (number has no integer representation)"},
		{"randomseed(1,2.5)", mathRandomseed, []value.Value{value.Int(1), value.Float(2.5)},
			"bad argument #2 to 'math.randomseed' (number has no integer representation)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := rngCall(t, c.fn, &state, c.args...)
			wantLuaErr(t, err, c.msg)
		})
	}
}

// TestRandomseedNilErrors pins the lua_isnone (missing-only) discriminator:
// randomseed(nil) is NOT the no-argument time-seed path — nil is a value, so
// checkinteger rejects it.
func TestRandomseedNilErrors(t *testing.T) {
	var state RanState
	_, err := drawSeed(t, &state, value.Nil())
	wantLuaErr(t, err, "bad argument #1 to 'math.randomseed' (number expected, got nil)")
}
