package value

import (
	"math"
	"testing"

	"github.com/huism/golua54/internal/platform"
)

func TestKindAndTypeName(t *testing.T) {
	cases := []struct {
		v    Value
		name string
	}{
		{Nil(), "nil"},
		{Bool(false), "boolean"},
		{Bool(true), "boolean"},
		{Int(0), "number"},
		{Float(0), "number"},
		{Str("x"), "string"},
		{Ref(&Object{t: KindFunction}), "function"},
		{Ref(&Object{t: KindUserdata}), "userdata"},
		{Ref(&Object{t: KindThread}), "thread"},
		{Ref(&Object{t: KindTable}), "table"},
	}
	for _, c := range cases {
		if got := c.v.TypeName(); got != c.name {
			t.Errorf("TypeName(%v) = %q, want %q", c.v.Kind(), got, c.name)
		}
	}
}

func TestIsTrueFalse(t *testing.T) {
	// Official: only nil and false are falsy.
	falsy := []Value{Nil(), Bool(false)}
	truthy := []Value{
		Bool(true), Int(0), Float(0), Str(""), Str("x"),
		Ref(&Object{t: KindTable}),
	}
	for _, v := range falsy {
		if v.IsTrue() {
			t.Errorf("%v: IsTrue() = true, want false", v.TypeName())
		}
		if !v.IsFalse() {
			t.Errorf("%v: IsFalse() = false, want true", v.TypeName())
		}
	}
	for _, v := range truthy {
		if !v.IsTrue() {
			t.Errorf("%v: IsTrue() = false, want true", v.TypeName())
		}
		if v.IsFalse() {
			t.Errorf("%v: IsFalse() = true, want false", v.TypeName())
		}
	}
}

func TestRawEqual(t *testing.T) {
	tbl := &Object{t: KindTable}
	tbl2 := &Object{t: KindTable}
	cases := []struct {
		name string
		a, b Value
		want bool
	}{
		{"nil=nil", Nil(), Nil(), true},
		{"nil~=false", Nil(), Bool(false), false},
		{"false=false", Bool(false), Bool(false), true},
		{"true=true", Bool(true), Bool(true), true},
		// Official encodes false/true as distinct variant tags:
		// false == true is false.
		{"false~=true", Bool(false), Bool(true), false},
		{"int", Int(42), Int(42), true},
		{"int~=", Int(42), Int(43), false},
		{"float", Float(1.5), Float(1.5), true},
		{"float NaN~=NaN", Float(math.NaN()), Float(math.NaN()), false},
		{"int==float exact", Int(1), Float(1), true},
		{"float==int exact", Float(1), Int(1), true},
		{"int~=float fractional", Int(1), Float(1.5), false},
		{"2^62 int==float", Int(1 << 62), Float(1 << 62), true},
		// 2^53+1 is not representable as a float; the float side rounds to
		// 2^53, so F2Ieq yields different integers -> not equal.
		{"2^53+1 ~= rounded float", Int(1<<53 + 1), Float(float64(int64(1<<53) + 1)), false},
		{"2^53+1 vs its float", Int(1<<53 + 1), Float(9007199254740992.0), false},
		{"int~=float out of int range", Int(5), Float(math.Inf(1)), false},
		{"int~=string", Int(1), Str("1"), false},
		{"string content", Str("abc"), Str("abc"), true},
		{"string content diff", Str("abc"), Str("abd"), false},
		// Strings with NUL bytes compare by content, not C-string prefix.
		{"string NUL", Str("a\x00b"), Str("a\x00b"), true},
		{"string NUL prefix", Str("a\x00b"), Str("a"), false},
		{"table identity", Ref(tbl), Ref(tbl), true},
		{"table distinct", Ref(tbl), Ref(tbl2), false},
		{"table~=string", Ref(tbl), Str("x"), false},
		{"float -0==0", Float(math.Copysign(0, -1)), Float(0), true},
	}
	for _, c := range cases {
		if got := Equal(c.a, c.b); got != c.want {
			t.Errorf("%s: Equal = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestToString(t *testing.T) {
	// Host printf NaN convention (platform.NaNPrintfHasSign): macOS strips
	// the sign at every conversion, so the sign-bit-set NaN renders "nan"
	// there (C probe 2026-12-20).
	negNaNWant := "-nan"
	if !platform.NaNPrintfHasSign {
		negNaNWant = "nan"
	}
	cases := []struct {
		v    Value
		want string
	}{
		{Nil(), "nil"},
		{Bool(true), "true"},
		{Bool(false), "false"},
		{Int(0), "0"},
		{Int(-9223372036854775808), "-9223372036854775808"},
		{Int(9223372036854775807), "9223372036854775807"},
		{Float(1), "1.0"},
		{Float(-1), "-1.0"},
		{Float(1.5), "1.5"},
		{Float(math.Copysign(0, -1)), "-0.0"},
		{Float(0), "0.0"},
		{Float(math.Inf(1)), "inf"},
		{Float(math.Inf(-1)), "-inf"},
		{Float(math.NaN()), "nan"},
		{Float(math.Copysign(math.NaN(), -1)), negNaNWant},
		{Str("hello"), "hello"},
		{Str(""), ""},
		{Str("a\x00b"), "a\x00b"},
	}
	for _, c := range cases {
		if got := ToString(c.v); got != c.want {
			t.Errorf("ToString(%s) = %q, want %q", c.v.TypeName(), got, c.want)
		}
	}
}

func TestStringObjectHash(t *testing.T) {
	o := &Object{t: KindString, s: "cache me"}
	h1 := o.Hash()
	if h1 == 0 {
		t.Fatal("Hash() = 0")
	}
	if h2 := o.Hash(); h2 != h1 {
		t.Fatalf("Hash() not stable: %d then %d", h1, h2)
	}
	// Equal content hashes equal (content-based hashing).
	a, b := Str("abc"), Str("abc")
	if a.Object().Hash() != b.Object().Hash() {
		t.Error("equal strings hash differently")
	}
	if a.Object().Hash() == Str("abd").Object().Hash() {
		t.Error("distinct strings collide (unlikely but checked)")
	}
}

func TestToStringPanicsOnReferenceKinds(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("ToString on reference kind did not panic")
		}
	}()
	ToString(Ref(&Object{t: KindTable}))
}

func TestArithmeticPanicsOnNonNumbers(t *testing.T) {
	// Precondition violations are internal bugs and must panic loudly.
	for _, fn := range []func(){
		func() { Add(Nil(), Int(1)) },
		func() { Sub(Int(1), Str("x")) },
		func() { Mul(Float(1), Bool(true)) },
		func() { Div(Int(1), Nil()) },
		func() { Pow(Str("2"), Int(2)) },
		func() { Unm(Nil()) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Error("arithmetic on non-number did not panic")
				}
			}()
			fn()
		}()
	}
}

func TestTypeNamesAndAccessors(t *testing.T) {
	// Official type names (luaT_objtypename) for every kind.
	names := map[Kind]string{
		KindNil: "nil", KindBool: "boolean", KindInt: "number",
		KindFloat: "number", KindString: "string", KindFunction: "function",
		KindUserdata: "userdata", KindThread: "thread", KindTable: "table",
	}
	for k, want := range names {
		if got := TypeName(k); got != want {
			t.Errorf("TypeName(%d) = %q, want %q", k, got, want)
		}
	}
	if got := TypeName(Kind(200)); got != "unknown" {
		t.Errorf("TypeName(out of range) = %q, want %q", got, "unknown")
	}
	if got := Str("x").TypeName(); got != "string" {
		t.Errorf("Str.TypeName = %q, want %q", got, "string")
	}
	// Object.String returns the content; accessors return their payloads.
	content := "he\x00llo"
	if got := Str(content).Object().String(); got != content {
		t.Errorf("Object.String = %q, want %q", got, content)
	}
	if !Nil().IsNil() || Bool(true).IsNil() {
		t.Error("IsNil mismatch")
	}
	if !Bool(false).IsBool() || Int(0).IsBool() {
		t.Error("IsBool mismatch")
	}
	if !Bool(true).Bool() || Bool(false).Bool() {
		t.Error("Bool payload mismatch")
	}
	if Int(-42).Int() != -42 {
		t.Error("Int payload mismatch")
	}
	if Str("abc").Str() != "abc" {
		t.Error("Str payload mismatch")
	}
	// Ref adopts the object's kind; reference equality is by pointer.
	fn := &Object{t: KindFunction, Payload: "native-stub"}
	v := Ref(fn)
	if v.Kind() != KindFunction || v.TypeName() != "function" {
		t.Errorf("Ref kind = %v, want KindFunction", v.Kind())
	}
	if v.Object() != fn {
		t.Error("Object accessor mismatch")
	}
	if !Equal(v, Ref(fn)) {
		t.Error("same-pointer references must be equal")
	}
	if Equal(v, Ref(&Object{t: KindFunction})) {
		t.Error("different-pointer references must not be equal")
	}
}

func TestNewRefObject(t *testing.T) {
	// NewRefObject allocates the reference object with the given kind and
	// payload; Ref adopts its kind, and the pointer is the identity.
	type payload struct{ x int }
	p := &payload{x: 7}
	obj := NewRefObject(KindTable, p)
	if obj.t != KindTable || obj.Payload != any(p) {
		t.Errorf("NewRefObject kind/payload = %v/%v, want KindTable/%v", obj.t, obj.Payload, p)
	}
	v := Ref(obj)
	if v.Kind() != KindTable || v.Object() != obj {
		t.Errorf("Ref(NewRefObject) = %v/%p, want KindTable/%p", v.Kind(), v.Object(), obj)
	}
	// Two calls allocate distinct objects: pointers stay valid identity
	// even for equal payloads (ADR-0002 one-object-per-Lua-object rule).
	if a, b := NewRefObject(KindUserdata, p), NewRefObject(KindUserdata, p); a == b {
		t.Error("NewRefObject must allocate a fresh object per call")
	}
}
