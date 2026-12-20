package platform

// PrintfNaN word-channel pins — the host C printf's NaN word renderings,
// official captures per arm:
//
//   - windows: the MSVC-built official reference, probe ps10 (2026-12-21)
//     — the full bit table below (%f/%g/tostring agree; %G/%A uppercase
//     the whole word, the caller's business).
//   - darwin: the C probe 2026-12-20 — macOS libc strips the sign at
//     every conversion and adds no word suffixes.
//   - linux (and the glibc-caliber best-effort arm): the reference host's
//     captures (2026-12-18/19) — the signbit's "-" only.

import (
	"math"
	stdruntime "runtime"
	"testing"
)

func TestPrintfNaN(t *testing.T) {
	const (
		negIndef = 0xFFF8000000000000 // the negative QNaN indefinite
		posIndef = 0x7FF8000000000000 // the positive QNaN indefinite
		snanP    = 0x7FF0000000000001 // signaling, sign clear
		snanN    = 0xFFF0000000000001 // signaling, sign set
		qnanP    = 0x7FF8000000000001 // quiet with payload, sign clear
		qnanN    = 0xFFF8000000000001 // quiet with payload, sign set
	)
	type want struct {
		name  string
		bits  uint64
		token string
	}
	var cases []want
	switch stdruntime.GOOS {
	case "windows":
		// The MSVC CRT (probe ps10, official capture): the exact negative-
		// indefinite bits take "(ind)"; signaling NaNs take "(snan)"; every
		// other QNaN is plain. A positive indefinite renders "nan" — the
		// suffix is the negative-indefinite case only.
		cases = []want{
			{"negative-indefinite", negIndef, "-nan(ind)"},
			{"positive-indefinite", posIndef, "nan"},
			{"sNaN-positive", snanP, "nan(snan)"},
			{"sNaN-negative", snanN, "-nan(snan)"},
			{"QNaN-payload-positive", qnanP, "nan"},
			{"QNaN-payload-negative", qnanN, "-nan"},
		}
	case "darwin":
		// macOS libc: the sign stripped at every conversion, no suffixes
		// (C probe 2026-12-20).
		cases = []want{
			{"negative-indefinite", negIndef, "nan"},
			{"positive-indefinite", posIndef, "nan"},
			{"sNaN-positive", snanP, "nan"},
			{"sNaN-negative", snanN, "nan"},
			{"QNaN-payload-positive", qnanP, "nan"},
			{"QNaN-payload-negative", qnanN, "nan"},
		}
	default:
		// glibc caliber (the linux arm and the best-effort other arm): the
		// signbit's "-" only, no suffixes (reference captures
		// 2026-12-18/19).
		cases = []want{
			{"negative-indefinite", negIndef, "-nan"},
			{"positive-indefinite", posIndef, "nan"},
			{"sNaN-positive", snanP, "nan"},
			{"sNaN-negative", snanN, "-nan"},
			{"QNaN-payload-positive", qnanP, "nan"},
			{"QNaN-payload-negative", qnanN, "-nan"},
		}
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := PrintfNaN(math.Float64frombits(c.bits))
			if got != c.token {
				t.Errorf("PrintfNaN(%016x) = %q, want %q", c.bits, got, c.token)
			}
		})
	}
}

// TestDomainNaN pins the domain-caliber channel against the probe
// batteries: the MSVC arm (2026-12-21) replaces every domain NaN with the
// negative indefinite; the glibc arm passes the common path's
// reference-host caliber through.
func TestDomainNaN(t *testing.T) {
	negIndef := math.Float64frombits(0xFFF8000000000000)
	negNaN := math.Copysign(math.NaN(), -1)
	posInf := math.Inf(1)
	// Non-NaN results pass through unchanged on every host.
	if got := DomainNaN(posInf); got != posInf {
		t.Errorf("DomainNaN(+inf) = %v, want +inf", got)
	}
	if got := DomainNaN(2.5); got != 2.5 {
		t.Errorf("DomainNaN(2.5) = %v, want 2.5", got)
	}
	if got := DomainNaN(math.Copysign(0, -1)); !math.Signbit(got) {
		t.Errorf("DomainNaN(-0.0) lost the sign: %v", got)
	}
	switch stdruntime.GOOS {
	case "windows":
		// The MSVC CRT's negative indefinite for every domain NaN.
		if got := DomainNaN(negNaN); math.Float64bits(got) != math.Float64bits(negIndef) {
			t.Errorf("DomainNaN(negNaN) = %016x, want the negative indefinite", math.Float64bits(got))
		}
		if got := DomainNaN(math.NaN()); math.Float64bits(got) != math.Float64bits(negIndef) {
			t.Errorf("DomainNaN(nan) = %016x, want the negative indefinite", math.Float64bits(got))
		}
	default:
		// The glibc caliber: the common path's value passes through.
		if got := DomainNaN(negNaN); math.Float64bits(got) != math.Float64bits(negNaN) {
			t.Errorf("DomainNaN(negNaN) = %016x, want the sign-bit-set NaN", math.Float64bits(got))
		}
		if got := DomainNaN(math.NaN()); math.Float64bits(got) != math.Float64bits(math.NaN()) {
			t.Errorf("DomainNaN(nan) = %016x, want the unsigned NaN", math.Float64bits(got))
		}
	}
}

// TestFmodDomainNaN pins the fmod domain family's host caliber: the MSVC
// arm splits by the dividend's sign (zero divisor / positive-infinite →
// the unsigned default, negative-infinite → the negative indefinite;
// probe 2026-12-21: fmod(5,0)/fmod(0,0)/fmod(-3,0)/fmod(huge,2) all
// "nan", fmod(-huge,2) "-nan(ind)"), the glibc arm answers the
// sign-bit-set NaN for the whole family (probe 2026-12-18).
func TestFmodDomainNaN(t *testing.T) {
	negNaN := math.Copysign(math.NaN(), -1)
	negIndef := math.Float64frombits(0xFFF8000000000000)
	unsigned := math.NaN()
	pinf, ninf := math.Inf(1), math.Inf(-1)
	switch stdruntime.GOOS {
	case "windows":
		for _, tc := range []struct {
			name string
			x, y float64
			want float64
		}{
			{"fmod(5,0)", 5, 0, unsigned},
			{"fmod(0,0)", 0, 0, unsigned},
			{"fmod(-3,0)", -3, 0, unsigned},
			{"fmod(+inf,2)", pinf, 2, unsigned},
			{"fmod(-inf,2)", ninf, 2, negIndef},
		} {
			if got := FmodDomainNaN(tc.x, tc.y); math.Float64bits(got) != math.Float64bits(tc.want) {
				t.Errorf("%s = %016x, want %016x", tc.name, math.Float64bits(got), math.Float64bits(tc.want))
			}
		}
	default:
		for _, tc := range []struct {
			name string
			x, y float64
		}{
			{"fmod(5,0)", 5, 0},
			{"fmod(0,0)", 0, 0},
			{"fmod(-3,0)", -3, 0},
			{"fmod(+inf,2)", pinf, 2},
			{"fmod(-inf,2)", ninf, 2},
		} {
			if got := FmodDomainNaN(tc.x, tc.y); math.Float64bits(got) != math.Float64bits(negNaN) {
				t.Errorf("%s = %016x, want the sign-bit-set NaN", tc.name, math.Float64bits(got))
			}
		}
	}
}

// TestFrexpNonFiniteExponent pins the non-finite frexp exponent caliber:
// the MSVC CRT answers -1 for the whole non-finite family (±inf, NaN —
// probe 2026-12-21), glibc the Go native 0.
func TestFrexpNonFiniteExponent(t *testing.T) {
	want := 0
	if stdruntime.GOOS == "windows" {
		want = -1
	}
	if got := FrexpNonFiniteExponent(); got != want {
		t.Errorf("FrexpNonFiniteExponent() = %d, want %d", got, want)
	}
}
