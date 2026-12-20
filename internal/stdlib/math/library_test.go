package mathlib

// STD-004 unit tests for the math library surface — the bare-state pattern of
// the base/string/table library tests (NewState + PushMany + direct native
// call; the frame geometry Ci().Func+arg matches the VM call site). Every
// expected value and message below was derived from the official Lua 5.4.9
// FIRST (golden battery m00-m05/m08/err1 in /tmp/std004, captured from
// ~/code/lua-ref on 2026-12-16; md5-verified), then encoded here; the
// implementation was matched to them, never the reverse.
//
// Bare-state name/error shapes: with no caller frame, Where(1) is empty, so
// funcName takes the package.loaded-scan fallback ("math.<name>") and libError
// stays bare — exactly the err1 (B) direct-C-boundary golden shapes and the
// pcall(math.X, ...) lines of m02-m05/m08. The decorated "err1.lua:N: " (A) and
// interror (C) shapes need a real Lua caller frame and are covered by the
// harness end-to-end / differential runs (commit C). The min/max ordererror
// ("attempt to compare ...") is raised inside the C function via the Compare
// seam, so it is undecorated in BOTH frame contexts (err1 lines 10/17) and the
// bare state reproduces it exactly.
//
// The min/max comparison seam (Compare) is wired by the vm package's init — the
// blank import below registers it, exactly as the real call path does.
//
// NaN-sign fidelity: the golden inputs for the 0/0 cases are the VM's runtime
// 0.0/0.0, which on x86-64 is -nan (verified: Go runtime 0.0/0.0 = -nan, and
// Floor/Ceil/Exp/Sqrt preserve a -nan operand while Abs normalizes it to +nan).
// The tests therefore feed -nan (vNegNaN) where the golden feeds 0/0, and the
// library's correction helpers (trigCorr/logCorr/log10Corr/fmodCorr/powCorr/
// coshCorr/atan2Corr) reproduce every golden sign; each correction is
// probe-verified in the package doc.

import (
	"math"
	stdruntime "runtime"
	"strings"
	"testing"

	_ "github.com/huism/golua54/internal/vm" // wires the Compare seam for min/max (init side effect)

	"github.com/huism/golua54/internal/platform"
	"github.com/huism/golua54/internal/runtime"
	luaTable "github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// hwNegNaN is the expected rendering sign of a hardware invalid-operation
// NaN on this host: two host factors combine — the architecture's NaN
// sign bit (x86's QNaN indefinite carries it; ARM's default NaN does not;
// IEEE 754 leaves the payload implementation-defined, not language-
// defined) AND the host printf's sign convention (glibc keeps the
// signbit's "-", macOS strips it — platform.NaNPrintfHasSign, C probe
// 2026-12-20; a GOARCH-only rule mispredicts darwin/amd64, where the
// hardware sets the sign but the printf strips it). Cases fed vNegNaN
// (explicit -nan bits) are host-independent; a case that manufactures the
// NaN from a hardware operation (sqrt(-1)) renders through both factors —
// an official build on the same host does the same. CI evidence 2026-12-20
// (run 50625138111): linux/amd64 "-nan", macos/arm64 "nan".
func hwNegNaN() string {
	z := 0.0
	// The hardware 0/0 NaN (x86: the sign-bit-set indefinite; arm64:
	// sign-clear) rendered through the host printf word channel —
	// platform.PrintfNaN (the glibc "-nan"/"nan" sign convention, macOS
	// stripped, the MSVC CRT "-nan(ind)" for the exact negative-indefinite
	// bits — the channel itself is pinned by the platform battery's
	// official captures, 2026-12-21).
	return platform.PrintfNaN(z / z)
}

// ---- harness helpers ----

// callRuns runs the native on a fresh bare state with the given arguments and
// returns the n results it pushed. Errors surface raw (Lua errors as
// *runtime.Error, Go-level failures as-is).
func callRuns(t *testing.T, fn runtime.NativeFunc, args ...value.Value) ([]value.Value, error) {
	t.Helper()
	L := runtime.NewState()
	if err := L.PushMany(args); err != nil {
		t.Fatal(err)
	}
	n, err := fn(L)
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

// wantLuaErr is shared with rand_test.go (same package).

// ---- golden input constructors (x86-64 / official-equivalent) ----

var (
	vInf     = value.Float(math.Inf(1))          // math.huge
	vNInf    = value.Float(math.Inf(-1))         // -math.huge
	vNegZero = value.Float(math.Copysign(0, -1)) // runtime -0.0
	vNegNaN  = value.Float(-math.NaN())          // the VM's 0.0/0.0 (x86: -nan)
	vPosNaN  = value.Float(math.NaN())           // explicit +nan
	vPi      = value.Float(math.Pi)
	vMaxInt  = value.Int(math.MaxInt64)
	vMinInt  = value.Int(math.MinInt64)
)

// renderVal renders one result the way Lua's print/tostring would: integers
// decimal, floats %.14g with the official inf/nan/.0 rule, strings bare, booleans
// true/false, nil "nil".
func renderVal(v value.Value) string {
	switch v.Kind() {
	case value.KindNil:
		return "nil"
	case value.KindBool:
		if v.Bool() {
			return "true"
		}
		return "false"
	case value.KindInt, value.KindFloat:
		return value.NumberToString(v)
	case value.KindString:
		return v.Str()
	default:
		return "<" + v.TypeName() + ">"
	}
}

// renderResults joins multiple returns the way print does (tab-separated).
func renderResults(vs []value.Value) string {
	parts := make([]string, len(vs))
	for i, v := range vs {
		parts[i] = renderVal(v)
	}
	return strings.Join(parts, "\t")
}

// hostNaN maps the golden tables' "-nan" tokens to the host's printf NaN
// convention (platform.NaNPrintfHasSign): macOS libc strips the sign at
// every conversion (C probe 2026-12-20), so a sign-bit-set NaN renders
// "nan" there. The internal caliber is unchanged — golua54's correction
// helpers still produce the glibc-shaped -nan; only the rendering differs.
func hostNaN(s string) string {
	if platform.NaNPrintfHasSign {
		return s
	}
	return strings.ReplaceAll(s, "-nan", "nan")
}

// Domain-error word expectations (host caliber — the MSVC CRT probe battery
// 2026-12-21, glibc 2026-12-18, the macOS strip 2026-12-20): the pow/log/
// trig families carry the glibc-caliber sign-bit-set base (rendered
// "-nan"); log10/asin/acos carry Go's unsigned native (rendered "nan");
// the Windows arm replaces every domain NaN with the MSVC negative
// indefinite (rendered "-nan(ind)"), and the fmod family splits (zero
// divisor / positive-infinite dividend unsigned "nan", negative-infinite
// dividend the indefinite).
func domainWord() string {
	if stdruntime.GOOS == "windows" {
		return "-nan(ind)"
	}
	return hostNaN("-nan")
}

func unsignedDomainWord() string {
	if stdruntime.GOOS == "windows" {
		return "-nan(ind)"
	}
	return "nan"
}

func fmodZeroWord() string {
	if stdruntime.GOOS == "windows" {
		return "nan"
	}
	return hostNaN("-nan")
}

// frexpInfExp is the frexp(±inf) golden: the mantissa "inf" everywhere, the
// non-finite exponent per platform.FrexpNonFiniteExponent (the MSVC CRT -1,
// glibc/Go 0 — probe 2026-12-21).
func frexpInfExp() string {
	if stdruntime.GOOS == "windows" {
		return "inf\t-1"
	}
	return "inf\t0"
}

// mathCase is a single native call with its golden rendered output.
type mathCase struct {
	name string
	fn   runtime.NativeFunc
	args []value.Value
	want string // rendered results (tab-joined)
}

func runCases(t *testing.T, cases []mathCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, err := callRuns(t, c.fn, c.args...)
			if err != nil {
				t.Fatalf("err = %v, want success", err)
			}
			want := hostNaN(c.want)
			if got := renderResults(res); got != want {
				t.Errorf("render = %q, want %q", got, want)
			}
		})
	}
}

// mathErrCase is a single native call expected to raise msg.
type mathErrCase struct {
	name string
	fn   runtime.NativeFunc
	args []value.Value
	msg  string
}

func runErrCases(t *testing.T, cases []mathErrCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := callRuns(t, c.fn, c.args...)
			wantLuaErr(t, err, c.msg)
		})
	}
}

// ---- m00: constants and registration shape ----

// allMathNames is the m00 registration list: 21 core + 2 RNG + 8 compat = 31.
var allMathNames = []string{
	"abs", "acos", "asin", "atan", "ceil", "cos", "deg", "exp", "tointeger",
	"floor", "fmod", "ult", "log", "max", "min", "modf", "rad", "sin", "sqrt", "tan", "type",
	"random", "randomseed",
	"atan2", "cosh", "sinh", "tanh", "pow", "frexp", "ldexp", "log10",
}

func TestNewLibShape(t *testing.T) {
	L := runtime.NewState()
	v, err := NewLib(L)
	if err != nil {
		t.Fatal(err)
	}
	tbl, ok := luaTable.AsTable(v)
	if !ok {
		t.Fatal("NewLib did not return a table")
	}
	// Constants (m00 lines 1-3).
	if got := renderVal(tbl.Get(value.Str("pi"))); got != "3.1415926535898" {
		t.Errorf("pi = %q, want %q", got, "3.1415926535898")
	}
	if got := renderVal(tbl.Get(value.Str("huge"))); got != "inf" {
		t.Errorf("huge = %q, want %q", got, "inf")
	}
	if got := renderVal(tbl.Get(value.Str("maxinteger"))); got != "9223372036854775807" {
		t.Errorf("maxinteger = %q", got)
	}
	if got := renderVal(tbl.Get(value.Str("mininteger"))); got != "-9223372036854775808" {
		t.Errorf("mininteger = %q", got)
	}
	// m00 line 4: type(integer/float/float) — the constant kinds.
	if k := tbl.Get(value.Str("maxinteger")).Kind(); k != value.KindInt {
		t.Errorf("maxinteger kind = %v, want integer", k)
	}
	if k := tbl.Get(value.Str("pi")).Kind(); k != value.KindFloat {
		t.Errorf("pi kind = %v, want float", k)
	}
	if k := tbl.Get(value.Str("huge")).Kind(); k != value.KindFloat {
		t.Errorf("huge kind = %v, want float", k)
	}
	// m00 line 14: math.pi == 3.141592653589793.
	if f := tbl.Get(value.Str("pi")).Float(); f != 3.141592653589793 {
		t.Errorf("pi = %.17g, want the double 3.141592653589793", f)
	}
	// m00 lines 6-13: all 31 names registered as functions, none missing.
	for _, n := range allMathNames {
		if f := tbl.Get(value.Str(n)); f.Kind() != value.KindFunction {
			t.Errorf("math.%s kind = %v, want function", n, f.Kind())
		}
	}
	if len(allMathNames) != 31 {
		t.Fatalf("name list length = %d, want 31", len(allMathNames))
	}
	// An unregistered name is nil.
	if g := tbl.Get(value.Str("bogus")); !g.IsNil() {
		t.Errorf("math.bogus = %v, want nil", renderVal(g))
	}
}

// ---- m01: abs/floor/ceil/tointeger/type ----

func TestAbsFloorCeilTointegerType(t *testing.T) {
	runCases(t, []mathCase{
		// abs (m01 lines 1-8)
		{"abs(-5)", MathAbsNative, []value.Value{value.Int(-5)}, "5"},
		{"abs(5)", MathAbsNative, []value.Value{value.Int(5)}, "5"},
		{"abs(0)", MathAbsNative, []value.Value{value.Int(0)}, "0"},
		{"abs(-0.0)", MathAbsNative, []value.Value{vNegZero}, "0.0"},
		{"type(abs(-0.0))", MathTypeNative, []value.Value{value.Float(math.Abs(0))}, "float"},
		{"abs(mininteger)", MathAbsNative, []value.Value{vMinInt}, "-9223372036854775808"},
		{"type(abs(mininteger))", MathTypeNative, []value.Value{vMinInt}, "integer"},
		{"abs(2.5)", MathAbsNative, []value.Value{value.Float(2.5)}, "2.5"},
		{"abs(-2.5)", MathAbsNative, []value.Value{value.Float(-2.5)}, "2.5"},
		{"abs(huge)", MathAbsNative, []value.Value{vInf}, "inf"},
		{"abs(-huge)", MathAbsNative, []value.Value{vNInf}, "inf"},
		{"abs(0/0)", MathAbsNative, []value.Value{vNegNaN}, "nan"}, // fabs normalizes -nan -> +nan
		{`abs("3")`, MathAbsNative, []value.Value{value.Str("3")}, "3.0"},
		{`abs("-2.5")`, MathAbsNative, []value.Value{value.Str("-2.5")}, "2.5"},
		// floor/ceil (m01 lines 8-20)
		{"floor(2.5)", MathFloorNative, []value.Value{value.Float(2.5)}, "2"},
		{"ceil(2.5)", MathCeilNative, []value.Value{value.Float(2.5)}, "3"},
		{"floor(-2.5)", MathFloorNative, []value.Value{value.Float(-2.5)}, "-3"},
		{"ceil(-2.5)", MathCeilNative, []value.Value{value.Float(-2.5)}, "-2"},
		{"floor(-0.0)", MathFloorNative, []value.Value{vNegZero}, "0"},
		{"type(floor(-0.0))", MathTypeNative, []value.Value{value.Int(0)}, "integer"},
		{"ceil(-0.5)", MathCeilNative, []value.Value{value.Float(-0.5)}, "0"},
		{"floor(3)", MathFloorNative, []value.Value{value.Int(3)}, "3"},
		{"ceil(3)", MathCeilNative, []value.Value{value.Int(3)}, "3"},
		{"floor(1e300)", MathFloorNative, []value.Value{value.Float(1e300)}, "1e+300"},
		{"ceil(-1e300)", MathCeilNative, []value.Value{value.Float(-1e300)}, "-1e+300"},
		{"floor(huge)", MathFloorNative, []value.Value{vInf}, "inf"},
		{"ceil(-huge)", MathCeilNative, []value.Value{vNInf}, "-inf"},
		{"floor(0/0)", MathFloorNative, []value.Value{vNegNaN}, "-nan"}, // Floor preserves -nan
		{`floor("2.5")`, MathFloorNative, []value.Value{value.Str("2.5")}, "2"},
		{`ceil("0x10")`, MathCeilNative, []value.Value{value.Str("0x10")}, "16"},
		{"floor(2^62)", MathFloorNative, []value.Value{value.Float(math.Pow(2, 62))}, "4611686018427387904"},
		// tointeger (m01 lines 21-24)
		{"tointeger(3)", MathTointegerNative, []value.Value{value.Int(3)}, "3"},
		{"tointeger(3.0)", MathTointegerNative, []value.Value{value.Float(3.0)}, "3"},
		{"tointeger(3.5)", MathTointegerNative, []value.Value{value.Float(3.5)}, "nil"},
		{`tointeger("10")`, MathTointegerNative, []value.Value{value.Str("10")}, "10"},
		{`tointeger("3.5")`, MathTointegerNative, []value.Value{value.Str("3.5")}, "nil"},
		{`tointeger("0x10")`, MathTointegerNative, []value.Value{value.Str("0x10")}, "16"},
		{"tointeger(true)", MathTointegerNative, []value.Value{value.Bool(true)}, "nil"},
		{"tointeger(nil)", MathTointegerNative, []value.Value{value.Nil()}, "nil"},
		{"tointeger(huge)", MathTointegerNative, []value.Value{vInf}, "nil"},
		{"tointeger(0/0)", MathTointegerNative, []value.Value{vNegNaN}, "nil"},
		{"tointeger(maxinteger)", MathTointegerNative, []value.Value{vMaxInt}, "9223372036854775807"},
		{"tointeger(2^62)", MathTointegerNative, []value.Value{value.Float(math.Pow(2, 62))}, "4611686018427387904"},
		{"tointeger(2^63)", MathTointegerNative, []value.Value{value.Float(math.Pow(2, 63))}, "nil"},
		{"tointeger(-2^63)", MathTointegerNative, []value.Value{value.Float(-math.Pow(2, 63))}, "-9223372036854775808"},
		// type (m01 lines 24-25)
		{"type(1)", MathTypeNative, []value.Value{value.Int(1)}, "integer"},
		{"type(1.0)", MathTypeNative, []value.Value{value.Float(1.0)}, "float"},
		{`type("x")`, MathTypeNative, []value.Value{value.Str("x")}, "nil"},
		{"type(true)", MathTypeNative, []value.Value{value.Bool(true)}, "nil"},
		{"type(nil)", MathTypeNative, []value.Value{value.Nil()}, "nil"},
	})
	// type(print) — a function value (m01 line 24).
	fn := runtime.WrapFunction(&runtime.Function{Native: func(*runtime.State) (int, error) { return 0, nil }})
	runCases(t, []mathCase{{"type(print)", MathTypeNative, []value.Value{fn}, "nil"}})
}

func TestM01Errors(t *testing.T) {
	runErrCases(t, []mathErrCase{
		// m01 line 25 / err1 line 3 (B shape, bare state).
		{"type()", MathTypeNative, nil, "bad argument #1 to 'math.type' (value expected)"},
	})
}

// ---- m02: fmod/modf ----

func TestFmodModf(t *testing.T) {
	runCases(t, []mathCase{
		// fmod integer path (m02 lines 1-3, 11-13)
		{"fmod(7,3)", MathFmodNative, []value.Value{value.Int(7), value.Int(3)}, "1"},
		{"fmod(-7,3)", MathFmodNative, []value.Value{value.Int(-7), value.Int(3)}, "-1"},
		{"fmod(7,-3)", MathFmodNative, []value.Value{value.Int(7), value.Int(-3)}, "1"},
		{"fmod(-7,-3)", MathFmodNative, []value.Value{value.Int(-7), value.Int(-3)}, "-1"},
		{"fmod(mininteger,-1)", MathFmodNative, []value.Value{vMinInt, value.Int(-1)}, "0"},
		{"fmod(maxinteger,-1)", MathFmodNative, []value.Value{vMaxInt, value.Int(-1)}, "0"},
		{"fmod(maxinteger,3)", MathFmodNative, []value.Value{vMaxInt, value.Int(3)}, "1"},
		{"fmod(mininteger,3)", MathFmodNative, []value.Value{vMinInt, value.Int(3)}, "-2"},
		{"fmod(0,5)", MathFmodNative, []value.Value{value.Int(0), value.Int(5)}, "0"},
		{"fmod(5,5)", MathFmodNative, []value.Value{value.Int(5), value.Int(5)}, "0"},
		// fmod float path (m02 lines 2, 4-10)
		{"type(fmod(7,3))", MathTypeNative, []value.Value{value.Int(1)}, "integer"},
		{"fmod(7.0,3)", MathFmodNative, []value.Value{value.Float(7.0), value.Int(3)}, "1.0"},
		{"fmod(5,0.0)", MathFmodNative, []value.Value{value.Int(5), value.Float(0)}, fmodZeroWord()},
		{"fmod(huge,2)", MathFmodNative, []value.Value{vInf, value.Int(2)}, fmodZeroWord()},
		{"fmod(2,huge)", MathFmodNative, []value.Value{value.Int(2), vInf}, "2.0"},
		{"fmod(0/0,2)", MathFmodNative, []value.Value{vNegNaN, value.Int(2)}, "-nan"},
		{"fmod(2,0/0)", MathFmodNative, []value.Value{value.Int(2), vNegNaN}, "-nan"},
		{"fmod(0/0,0/0)", MathFmodNative, []value.Value{vNegNaN, vNegNaN}, "-nan"},
		{`fmod("7.5",2)`, MathFmodNative, []value.Value{value.Str("7.5"), value.Int(2)}, "1.5"},
		{`fmod(7.5,"2")`, MathFmodNative, []value.Value{value.Float(7.5), value.Str("2")}, "1.5"},
		// modf (m02 lines 13-25)
		{"modf(2.5)", MathModfNative, []value.Value{value.Float(2.5)}, "2\t0.5"},
		{"modf(-2.5)", MathModfNative, []value.Value{value.Float(-2.5)}, "-2\t-0.5"},
		{"modf(2.0)", MathModfNative, []value.Value{value.Float(2.0)}, "2\t0.0"},
		{"modf(-0.0)", MathModfNative, []value.Value{vNegZero}, "0\t0.0"},
		{"modf(3)", MathModfNative, []value.Value{value.Int(3)}, "3\t0.0"},
		{"modf(huge)", MathModfNative, []value.Value{vInf}, "inf\t0.0"},
		{"modf(-huge)", MathModfNative, []value.Value{vNInf}, "-inf\t0.0"},
		{"modf(0/0)", MathModfNative, []value.Value{vNegNaN}, "-nan\t-nan"},
		{"modf(1e300)", MathModfNative, []value.Value{value.Float(1e300)}, "1e+300\t0.0"},
		{`modf("2.5")`, MathModfNative, []value.Value{value.Str("2.5")}, "2\t0.5"},
		{"modf(maxinteger)", MathModfNative, []value.Value{vMaxInt}, "9223372036854775807\t0.0"},
	})
	// type(modf(x)) composite cases (m02 lines 18, 23, 25).
	typeFirst := func(name string, fn runtime.NativeFunc, args []value.Value, want string) {
		t.Run(name, func(t *testing.T) {
			res, err := callRuns(t, fn, args...)
			if err != nil {
				t.Fatal(err)
			}
			tr, err := callRuns(t, MathTypeNative, res[0])
			if err != nil {
				t.Fatal(err)
			}
			if got := renderVal(tr[0]); got != want {
				t.Errorf("type(first) = %q, want %q", got, want)
			}
		})
	}
	typeFirst("type(modf(2.5))", MathModfNative, []value.Value{value.Float(2.5)}, "integer")
	typeFirst("type(modf(1e300))", MathModfNative, []value.Value{value.Float(1e300)}, "float")
	typeFirst("type(modf(maxinteger))", MathModfNative, []value.Value{vMaxInt}, "integer")
}

func TestM02Errors(t *testing.T) {
	runErrCases(t, []mathErrCase{
		{"fmod(5,0)", MathFmodNative, []value.Value{value.Int(5), value.Int(0)}, "bad argument #2 to 'math.fmod' (zero)"},
		{"fmod(0,0)", MathFmodNative, []value.Value{value.Int(0), value.Int(0)}, "bad argument #2 to 'math.fmod' (zero)"},
		{"fmod(-3,0)", MathFmodNative, []value.Value{value.Int(-3), value.Int(0)}, "bad argument #2 to 'math.fmod' (zero)"},
		// KI-052 (VM-010 probe, 2026-12-20): the zero-argument check-order
		// residual — the official's single-expression checks evaluate
		// right-to-left under gcc x86-64 ("#2" at the CLI); golua54 checks
		// sequentially (Go left-to-right) and pins its deterministic "#1"
		// shape here. One-or-more-argument shapes match both sides.
		{"fmod()", MathFmodNative, []value.Value{}, "bad argument #1 to 'math.fmod' (number expected, got no value)"},
	})
}

// ---- m03: min/max (non-metamethod) ----

func TestMinMax(t *testing.T) {
	runCases(t, []mathCase{
		{"min(3)", MathMinNative, []value.Value{value.Int(3)}, "3"},
		{"max(3)", MathMaxNative, []value.Value{value.Int(3)}, "3"},
		{"min(1,2,3,0,-1)", MathMinNative, []value.Value{value.Int(1), value.Int(2), value.Int(3), value.Int(0), value.Int(-1)}, "-1"},
		{"max(1,2,3,0,-1)", MathMaxNative, []value.Value{value.Int(1), value.Int(2), value.Int(3), value.Int(0), value.Int(-1)}, "3"},
		{"min(2,2)", MathMinNative, []value.Value{value.Int(2), value.Int(2)}, "2"},
		{"max(2,2)", MathMaxNative, []value.Value{value.Int(2), value.Int(2)}, "2"},
		{"min(2,2.0)", MathMinNative, []value.Value{value.Int(2), value.Float(2.0)}, "2"},
		{"max(2,2.0)", MathMaxNative, []value.Value{value.Int(2), value.Float(2.0)}, "2"},
		{"min(1.5,1)", MathMinNative, []value.Value{value.Float(1.5), value.Int(1)}, "1"},
		{"max(1.5,1)", MathMaxNative, []value.Value{value.Float(1.5), value.Int(1)}, "1.5"},
		{"min(1,1.5)", MathMinNative, []value.Value{value.Int(1), value.Float(1.5)}, "1"},
		// NaN is never selected (all comparisons with NaN are false).
		{"min(0/0,1)", MathMinNative, []value.Value{vNegNaN, value.Int(1)}, "-nan"},
		{"min(1,0/0)", MathMinNative, []value.Value{value.Int(1), vNegNaN}, "1"},
		{"max(0/0,1)", MathMaxNative, []value.Value{vNegNaN, value.Int(1)}, "-nan"},
		{"max(1,0/0)", MathMaxNative, []value.Value{value.Int(1), vNegNaN}, "1"},
		{"min(huge,-huge)", MathMinNative, []value.Value{vInf, vNInf}, "-inf"},
		{"max(huge,-huge)", MathMaxNative, []value.Value{vInf, vNInf}, "inf"},
		{"min(maxinteger,mininteger)", MathMinNative, []value.Value{vMaxInt, vMinInt}, "-9223372036854775808"},
		{"max(maxinteger,mininteger)", MathMaxNative, []value.Value{vMaxInt, vMinInt}, "9223372036854775807"},
		// Strings compare byte-wise (no metamethod).
		{`min("b","a")`, MathMinNative, []value.Value{value.Str("b"), value.Str("a")}, "a"},
		{`min("a","b")`, MathMinNative, []value.Value{value.Str("a"), value.Str("b")}, "a"},
		{`max("b","a")`, MathMaxNative, []value.Value{value.Str("b"), value.Str("a")}, "b"},
		{`max("a","b")`, MathMaxNative, []value.Value{value.Str("a"), value.Str("b")}, "b"},
		// A single nil argument is returned as-is (no comparison).
		{"min(nil)", MathMinNative, []value.Value{value.Nil()}, "nil"},
	})
}

func TestM03Errors(t *testing.T) {
	runErrCases(t, []mathErrCase{
		{"min()", MathMinNative, nil, "bad argument #1 to 'math.min' (value expected)"},
		{"max()", MathMaxNative, nil, "bad argument #1 to 'math.max' (value expected)"},
		// ordererror: raised inside the C function via the Compare seam, so it
		// is undecorated in both frame contexts (err1 lines 10/17).
		{"min(nil,1)", MathMinNative, []value.Value{value.Nil(), value.Int(1)}, "attempt to compare number with nil"},
		{"min(nil,nil)", MathMinNative, []value.Value{value.Nil(), value.Nil()}, "attempt to compare two nil values"},
		{`min("a",1)`, MathMinNative, []value.Value{value.Str("a"), value.Int(1)}, "attempt to compare number with string"},
		{`max("a",1)`, MathMaxNative, []value.Value{value.Str("a"), value.Int(1)}, "attempt to compare string with number"},
	})
}

// ---- m04: trig/sqrt/log/exp/deg/rad ----

func TestTrigSqrtLogExpDegRad(t *testing.T) {
	runCases(t, []mathCase{
		{"sin(0)", MathSinNative, []value.Value{value.Float(0)}, "0.0"},
		{"cos(0)", MathCosNative, []value.Value{value.Float(0)}, "1.0"},
		{"tan(0)", MathTanNative, []value.Value{value.Float(0)}, "0.0"},
		{"sin(pi/2)", MathSinNative, []value.Value{value.Float(math.Pi / 2)}, "1.0"},
		{"cos(pi)", MathCosNative, []value.Value{vPi}, "-1.0"},
		{"tan(pi/4)", MathTanNative, []value.Value{value.Float(math.Pi / 4)}, "1.0"},
		{"asin(1)", MathAsinNative, []value.Value{value.Int(1)}, "1.5707963267949"},
		{"acos(1)", MathAcosNative, []value.Value{value.Int(1)}, "0.0"},
		{"atan(1)", MathAtanNative, []value.Value{value.Int(1)}, "0.78539816339745"},
		{"atan(1,1)", MathAtanNative, []value.Value{value.Int(1), value.Int(1)}, "0.78539816339745"},
		{"asin(0)", MathAsinNative, []value.Value{value.Int(0)}, "0.0"},
		{"acos(0)", MathAcosNative, []value.Value{value.Int(0)}, "1.5707963267949"},
		{"atan(0)", MathAtanNative, []value.Value{value.Int(0)}, "0.0"},
		{"sqrt(4)", MathSqrtNative, []value.Value{value.Int(4)}, "2.0"},
		{"sqrt(2)", MathSqrtNative, []value.Value{value.Int(2)}, "1.4142135623731"},
		{"sqrt(0)", MathSqrtNative, []value.Value{value.Int(0)}, "0.0"},
		{"sqrt(-0.0)", MathSqrtNative, []value.Value{vNegZero}, "-0.0"},
		{"sqrt(-1)", MathSqrtNative, []value.Value{value.Int(-1)}, hwNegNaN()}, // hardware NaN: host sign
		{"sqrt(huge)", MathSqrtNative, []value.Value{vInf}, "inf"},
		{"sqrt(0/0)", MathSqrtNative, []value.Value{vNegNaN}, "-nan"},
		{"exp(0)", MathExpNative, []value.Value{value.Int(0)}, "1.0"},
		{"exp(1)", MathExpNative, []value.Value{value.Int(1)}, "2.718281828459"},
		{"exp(huge)", MathExpNative, []value.Value{vInf}, "inf"},
		{"exp(-huge)", MathExpNative, []value.Value{vNInf}, "0.0"},
		{"exp(0/0)", MathExpNative, []value.Value{vNegNaN}, "-nan"},
		{"log(1)", MathLogNative, []value.Value{value.Int(1)}, "0.0"},
		{"log(exp(1))", MathLogNative, []value.Value{value.Float(math.Exp(1))}, "1.0"},
		{"log(0)", MathLogNative, []value.Value{value.Int(0)}, "-inf"},
		{"log(-1)", MathLogNative, []value.Value{value.Int(-1)}, domainWord()},
		{"log(huge)", MathLogNative, []value.Value{vInf}, "inf"},
		{"log(0/0)", MathLogNative, []value.Value{vNegNaN}, "-nan"},
		{"log(1024,2)", MathLogNative, []value.Value{value.Int(1024), value.Int(2)}, "10.0"},
		{"log(8,2)", MathLogNative, []value.Value{value.Int(8), value.Int(2)}, "3.0"},
		{"log(1000,10)", MathLogNative, []value.Value{value.Int(1000), value.Int(10)}, "3.0"},
		{"log(100,10)", MathLogNative, []value.Value{value.Int(100), value.Int(10)}, "2.0"},
		{"log(pi)", MathLogNative, []value.Value{vPi}, "1.1447298858494"},
		{"log(8,nil)", MathLogNative, []value.Value{value.Int(8), value.Nil()}, "2.0794415416798"},
		{"deg(pi)", MathDegNative, []value.Value{vPi}, "180.0"},
		{"rad(180)", MathRadNative, []value.Value{value.Int(180)}, "3.1415926535898"},
		{"deg(1)", MathDegNative, []value.Value{value.Int(1)}, "57.295779513082"},
		{"rad(1)", MathRadNative, []value.Value{value.Int(1)}, "0.017453292519943"},
		{"deg(0/0)", MathDegNative, []value.Value{vNegNaN}, "-nan"}, // hardware mul propagates -nan
		{"rad(huge)", MathRadNative, []value.Value{vInf}, "inf"},
		{"sin(huge)", MathSinNative, []value.Value{vInf}, domainWord()},
		{"cos(huge)", MathCosNative, []value.Value{vInf}, domainWord()},
		{"tan(huge)", MathTanNative, []value.Value{vInf}, domainWord()},
		{"sin(0/0)", MathSinNative, []value.Value{vNegNaN}, "-nan"},
		{"asin(2)", MathAsinNative, []value.Value{value.Int(2)}, unsignedDomainWord()},
		{"acos(-2)", MathAcosNative, []value.Value{value.Int(-2)}, unsignedDomainWord()},
		{`sin("1")`, MathSinNative, []value.Value{value.Str("1")}, "0.8414709848079"},
		{`cos("0")`, MathCosNative, []value.Value{value.Str("0")}, "1.0"},
		{"deg(maxinteger)", MathDegNative, []value.Value{vMaxInt}, "5.2846029059076e+20"},
		{"rad(maxinteger)", MathRadNative, []value.Value{vMaxInt}, "1.6097821017949e+17"},
		{"atan(0,-1)", MathAtanNative, []value.Value{value.Int(0), value.Int(-1)}, "3.1415926535898"},
		{"atan(0,0)", MathAtanNative, []value.Value{value.Int(0), value.Int(0)}, "0.0"},
		{"atan(1,-1)", MathAtanNative, []value.Value{value.Int(1), value.Int(-1)}, "2.3561944901923"},
		{`sqrt("4")`, MathSqrtNative, []value.Value{value.Str("4")}, "2.0"},
		{"atan(1,nil)", MathAtanNative, []value.Value{value.Int(1), value.Nil()}, "0.78539816339745"},
	})
}

func TestM04Errors(t *testing.T) {
	runErrCases(t, []mathErrCase{
		{"sin()", MathSinNative, nil, "bad argument #1 to 'math.sin' (number expected, got no value)"},
	})
}

// ---- m05: ult ----

func TestUlt(t *testing.T) {
	runCases(t, []mathCase{
		{"ult(0,1)", MathUltNative, []value.Value{value.Int(0), value.Int(1)}, "true"},
		{"ult(1,0)", MathUltNative, []value.Value{value.Int(1), value.Int(0)}, "false"},
		{"ult(-1,0)", MathUltNative, []value.Value{value.Int(-1), value.Int(0)}, "false"},
		{"ult(0,-1)", MathUltNative, []value.Value{value.Int(0), value.Int(-1)}, "true"},
		{"ult(maxinteger,mininteger)", MathUltNative, []value.Value{vMaxInt, vMinInt}, "true"},
		{"ult(mininteger,maxinteger)", MathUltNative, []value.Value{vMinInt, vMaxInt}, "false"},
		{"ult(5,5)", MathUltNative, []value.Value{value.Int(5), value.Int(5)}, "false"},
		{"ult(-5,-10)", MathUltNative, []value.Value{value.Int(-5), value.Int(-10)}, "false"},
		{"ult(-10,-5)", MathUltNative, []value.Value{value.Int(-10), value.Int(-5)}, "true"},
		{`ult("3",4)`, MathUltNative, []value.Value{value.Str("3"), value.Int(4)}, "true"},
		{`ult(4,"3")`, MathUltNative, []value.Value{value.Int(4), value.Str("3")}, "false"},
		{"ult(maxinteger,maxinteger)", MathUltNative, []value.Value{vMaxInt, vMaxInt}, "false"},
		{"ult(mininteger,mininteger)", MathUltNative, []value.Value{vMinInt, vMinInt}, "false"},
	})
}

func TestM05Errors(t *testing.T) {
	runErrCases(t, []mathErrCase{
		{"ult(1.5,2)", MathUltNative, []value.Value{value.Float(1.5), value.Int(2)}, "bad argument #1 to 'math.ult' (number has no integer representation)"},
		{`ult("x",1)`, MathUltNative, []value.Value{value.Str("x"), value.Int(1)}, "bad argument #1 to 'math.ult' (number expected, got string)"},
		{"ult(1)", MathUltNative, []value.Value{value.Int(1)}, "bad argument #2 to 'math.ult' (number expected, got no value)"},
		{"ult()", MathUltNative, nil, "bad argument #1 to 'math.ult' (number expected, got no value)"},
		{`ult("1.5",1)`, MathUltNative, []value.Value{value.Str("1.5"), value.Int(1)}, "bad argument #1 to 'math.ult' (number has no integer representation)"},
	})
}

// ---- m08: compat functions ----

func TestCompat(t *testing.T) {
	runCases(t, []mathCase{
		{"pow(2,10)", MathPowNative, []value.Value{value.Int(2), value.Int(10)}, "1024.0"},
		{"pow(2,0.5)", MathPowNative, []value.Value{value.Int(2), value.Float(0.5)}, "1.4142135623731"},
		{"pow(-8,1/3)", MathPowNative, []value.Value{value.Int(-8), value.Float(1.0 / 3.0)}, domainWord()},
		{"pow(2,-1)", MathPowNative, []value.Value{value.Int(2), value.Int(-1)}, "0.5"},
		{"pow(-2,0.5)", MathPowNative, []value.Value{value.Int(-2), value.Float(0.5)}, domainWord()},
		{"pow(huge,2)", MathPowNative, []value.Value{vInf, value.Int(2)}, "inf"},
		{"pow(2,huge)", MathPowNative, []value.Value{value.Int(2), vInf}, "inf"},
		{"pow(0/0,2)", MathPowNative, []value.Value{vNegNaN, value.Int(2)}, "-nan"},
		{"cosh(0)", MathCoshNative, []value.Value{value.Int(0)}, "1.0"},
		{"sinh(0)", MathSinhNative, []value.Value{value.Int(0)}, "0.0"},
		{"tanh(0)", MathTanhNative, []value.Value{value.Int(0)}, "0.0"},
		{"cosh(huge)", MathCoshNative, []value.Value{vInf}, "inf"},
		{"sinh(huge)", MathSinhNative, []value.Value{vInf}, "inf"},
		{"tanh(huge)", MathTanhNative, []value.Value{vInf}, "1.0"},
		{"frexp(1)", MathFrexpNative, []value.Value{value.Int(1)}, "0.5\t1"},
		{"frexp(8)", MathFrexpNative, []value.Value{value.Int(8)}, "0.5\t4"},
		{"frexp(0.5)", MathFrexpNative, []value.Value{value.Float(0.5)}, "0.5\t0"},
		{"frexp(0)", MathFrexpNative, []value.Value{value.Int(0)}, "0.0\t0"},
		{"frexp(huge)", MathFrexpNative, []value.Value{vInf}, frexpInfExp()},
		{"ldexp(1,3)", MathLdexpNative, []value.Value{value.Int(1), value.Int(3)}, "8.0"},
		{"ldexp(1,-3)", MathLdexpNative, []value.Value{value.Int(1), value.Int(-3)}, "0.125"},
		{"ldexp(huge,1024)", MathLdexpNative, []value.Value{vInf, value.Int(1024)}, "inf"},
		{"log10(1000)", MathLog10Native, []value.Value{value.Int(1000)}, "3.0"},
		{"log10(0)", MathLog10Native, []value.Value{value.Int(0)}, "-inf"},
		{"log10(-1)", MathLog10Native, []value.Value{value.Int(-1)}, unsignedDomainWord()},
		{"log10(huge)", MathLog10Native, []value.Value{vInf}, "inf"},
		{"log10(0/0)", MathLog10Native, []value.Value{vNegNaN}, "-nan"},
		{"atan2(1,1)", MathAtanNative, []value.Value{value.Int(1), value.Int(1)}, "0.78539816339745"},
		{"atan2(0,0)", MathAtanNative, []value.Value{value.Int(0), value.Int(0)}, "0.0"},
		{"atan2(-1,-1)", MathAtanNative, []value.Value{value.Int(-1), value.Int(-1)}, "-2.3561944901923"},
	})
	// type(frexp(8)) — the mantissa is a float (m08 line 15).
	t.Run("type(frexp(8))", func(t *testing.T) {
		res, err := callRuns(t, MathFrexpNative, value.Int(8))
		if err != nil {
			t.Fatal(err)
		}
		tr, err := callRuns(t, MathTypeNative, res[0])
		if err != nil {
			t.Fatal(err)
		}
		if got := renderVal(tr[0]); got != "float" {
			t.Errorf("type(frexp(8) mantissa) = %q, want %q", got, "float")
		}
	})
}

func TestM08Errors(t *testing.T) {
	runErrCases(t, []mathErrCase{
		{"pow()", MathPowNative, nil, "bad argument #1 to 'math.pow' (number expected, got no value)"},
		{`frexp("x")`, MathFrexpNative, []value.Value{value.Str("x")}, "bad argument #1 to 'math.frexp' (number expected, got string)"},
	})
}

// ---- correction-helper NaN branches (probe-verified against the official) ----

// TestCorrections pins the NaN-propagation arms of the correction helpers that
// the m-battery does not exercise. Each was probed against the official 5.4.9
// binary (~/code/lua-ref): cosh(0/0)=-nan, atan2 propagates y then x, and
// sinh/tanh already match Go (no correction) with -nan propagating.
func TestCorrections(t *testing.T) {
	runCases(t, []mathCase{
		// coshCorr: NaN propagates the input sign (Go's Cosh normalizes -nan).
		{"cosh(0/0)", MathCoshNative, []value.Value{vNegNaN}, "-nan"},
		{"cosh(+nan)", MathCoshNative, []value.Value{vPosNaN}, "nan"},
		// atan2Corr: NaN propagates y first, then x (shared by atan/atan2).
		{"atan2(0/0,1)", MathAtanNative, []value.Value{vNegNaN, value.Int(1)}, "-nan"},
		{"atan2(1,0/0)", MathAtanNative, []value.Value{value.Int(1), vNegNaN}, "-nan"},
		{"atan2(+nan,1)", MathAtanNative, []value.Value{vPosNaN, value.Int(1)}, "nan"},
		{"atan2(1,+nan)", MathAtanNative, []value.Value{value.Int(1), vPosNaN}, "nan"},
		// sinh/tanh: Go matches the official; -nan propagates (no correction).
		{"sinh(0/0)", MathSinhNative, []value.Value{vNegNaN}, "-nan"},
		{"tanh(0/0)", MathTanhNative, []value.Value{vNegNaN}, "-nan"},
	})
}

// ---- missing-argument error arms (B shape, bare state) ----

// TestMissingArgErrors covers the checkNumber error branch of every single-
// and double-argument number native by calling it with no argument. The
// message follows the verified B shape (err1): "bad argument #1 to 'math.X'
// (number expected, got no value)".
func TestMissingArgErrors(t *testing.T) {
	numberNatives := []struct {
		name string
		fn   runtime.NativeFunc
	}{
		{"abs", MathAbsNative}, {"acos", MathAcosNative}, {"asin", MathAsinNative},
		{"atan", MathAtanNative}, {"ceil", MathCeilNative}, {"cos", MathCosNative},
		{"cosh", MathCoshNative}, {"deg", MathDegNative}, {"exp", MathExpNative},
		{"floor", MathFloorNative}, {"ldexp", MathLdexpNative}, {"log", MathLogNative},
		{"log10", MathLog10Native}, {"modf", MathModfNative}, {"rad", MathRadNative},
		{"sinh", MathSinhNative}, {"sqrt", MathSqrtNative}, {"tan", MathTanNative},
		{"tanh", MathTanhNative},
	}
	cases := make([]mathErrCase, 0, len(numberNatives))
	for _, n := range numberNatives {
		cases = append(cases, mathErrCase{
			name: n.name + "()",
			fn:   n.fn,
			msg:  "bad argument #1 to 'math." + n.name + "' (number expected, got no value)",
		})
	}
	runErrCases(t, cases)
}
