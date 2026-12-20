package lua

import (
	"math"
	"testing"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// TestValueTypes pins the Type mapping and the official lua_typename
// strings (luaT_typenames_, ltm.h:69; TypeNone renders "no value" per
// luaL_typename, lauxlib.c:203).
func TestValueTypes(t *testing.T) {
	cases := []struct {
		v    Value
		typ  Type
		name string
	}{
		{Nil(), TypeNil, "nil"},
		{Bool(true), TypeBoolean, "boolean"},
		{Int(42), TypeNumber, "number"},
		{Float(5.5), TypeNumber, "number"},
		{Str("hi"), TypeString, "string"},
		{Value{v: value.Ref(value.NewRefObject(value.KindTable, newFixtureTable()))}, TypeTable, "table"},
		{Value{v: runtime.WrapFunction(&runtime.Function{})}, TypeFunction, "function"},
		{Value{v: value.Ref(value.NewRefObject(value.KindUserdata, "full"))}, TypeUserData, "userdata"},
		{Value{v: value.Ref(value.NewRefObject(value.KindLightUserdata, "light"))}, TypeLightUserData, "userdata"},
	}
	for _, c := range cases {
		if got := c.v.Type(); got != c.typ {
			t.Errorf("%v.Type() = %v, want %v", c.v.TypeName(), got, c.typ)
		}
		if got := c.v.TypeName(); got != c.name {
			t.Errorf("TypeName() = %q, want %q", got, c.name)
		}
	}
	// The official numbering (lua.h): TypeNone is -1, LUA_TTHREAD is 8.
	if TypeNone != -1 || TypeThread != 8 {
		t.Errorf("official numbering broken: TypeNone = %d, TypeThread = %d", TypeNone, TypeThread)
	}
	if got := TypeNone.TypeName(); got != "no value" {
		t.Errorf("TypeNone.TypeName() = %q, want \"no value\"", got)
	}
}

// TestValueIsFamilies pins the official is-family calibers exactly: the
// tag-equality macros (lua.h:384-391) and the lapi.c coercing functions
// (lua_isnumber/lua_isstring/lua_isuserdata count the coercion arms).
func TestValueIsFamilies(t *testing.T) {
	tbl := Value{v: value.Ref(value.NewRefObject(value.KindTable, newFixtureTable()))}
	light := Value{v: value.Ref(value.NewRefObject(value.KindLightUserdata, "light"))}
	full := Value{v: value.Ref(value.NewRefObject(value.KindUserdata, "full"))}
	fn := Value{v: runtime.WrapFunction(&runtime.Function{})}

	cases := []struct {
		name string
		v    Value
		// The official answers, one per is-family.
		isNil, isBool, isInt, isNum, isStr, isTable, isFunc, isUser, isThread bool
	}{
		{"nil", Nil(), true, false, false, false, false, false, false, false, false},
		{"true", Bool(true), false, true, false, false, false, false, false, false, false},
		{"42", Int(42), false, false, true, true, true, false, false, false, false},
		{"5.5", Float(5.5), false, false, false, true, true, false, false, false, false},
		{`"42"`, Str("42"), false, false, false, true, true, false, false, false, false},
		{`"abc"`, Str("abc"), false, false, false, false, true, false, false, false, false},
		{`""`, Str(""), false, false, false, false, true, false, false, false, false},
		{"table", tbl, false, false, false, false, false, true, false, false, false},
		{"function", fn, false, false, false, false, false, false, true, false, false},
		{"full userdata", full, false, false, false, false, false, false, false, true, false},
		{"light userdata", light, false, false, false, false, false, false, false, true, false},
	}
	for _, c := range cases {
		checks := []struct {
			name string
			got  bool
			want bool
		}{
			{"IsNil", c.v.IsNil(), c.isNil},
			{"IsBoolean", c.v.IsBoolean(), c.isBool},
			{"IsInteger", c.v.IsInteger(), c.isInt},
			{"IsNumber", c.v.IsNumber(), c.isNum},
			{"IsString", c.v.IsString(), c.isStr},
			{"IsTable", c.v.IsTable(), c.isTable},
			{"IsFunction", c.v.IsFunction(), c.isFunc},
			{"IsUserData", c.v.IsUserData(), c.isUser},
			{"IsThread", c.v.IsThread(), c.isThread},
		}
		for _, ck := range checks {
			if ck.got != ck.want {
				t.Errorf("%s: %s() = %v, want %v (official caliber)", c.name, ck.name, ck.got, ck.want)
			}
		}
	}
}

// TestValueBool pins lua_toboolean's caliber (lapi.c: !l_isfalse): only
// nil and false are false — 0 and "" are true.
func TestValueBool(t *testing.T) {
	cases := []struct {
		v    Value
		want bool
	}{
		{Nil(), false},
		{Bool(false), false},
		{Bool(true), true},
		{Int(0), true},
		{Float(0), true},
		{Str(""), true},
		{Str("false"), true},
	}
	for _, c := range cases {
		if got := c.v.Bool(); got != c.want {
			t.Errorf("%v.Bool() = %v, want %v", c.v.TypeName(), got, c.want)
		}
		if got := c.v.IsFalse(); got == c.want {
			t.Errorf("%v.IsFalse() = %v, want != Bool()", c.v.TypeName(), got)
		}
		if got := c.v.IsTrue(); got != c.want {
			t.Errorf("%v.IsTrue() = %v, want %v", c.v.TypeName(), got, c.want)
		}
	}
}

// TestValueAccessors pins the official lua_to* conversion chains: the
// coercion arms (lvm.h's tonumber/tointeger macros with l_strton) and the
// official failure defaults (lua_tointeger/lua_tonumber -> 0,
// lua_tostring -> NULL rendered as "").
func TestValueAccessors(t *testing.T) {
	t.Run("Int", func(t *testing.T) {
		cases := []struct {
			v    Value
			want int64
		}{
			{Int(42), 42},
			{Int(-7), -7},
			{Float(5.0), 5}, // exactly integral converts (F2Ieq, lvm.h:31-36)
			{Float(-3.0), -3},
			{Float(5.9), 0},   // no integer representation -> 0 (lua_tointeger default)
			{Str("42"), 42},   // l_strton coercion arm
			{Str(" 42"), 42},  // surrounding spaces (probe 2026-12-18: tonumber(" 42") = 42)
			{Str("42 "), 42},  // probe 2026-12-18: tonumber("42 ") = 42
			{Str("0x10"), 16}, // base-0 numerals (l_strton's hex arm)
			{Str("42.5"), 0},  // coerces to a float without integer representation
			{Str("abc"), 0},
			{Str(""), 0},
			{Bool(true), 0},
			{Nil(), 0},
		}
		for _, c := range cases {
			if got := c.v.Int(); got != c.want {
				t.Errorf("%v.Int() = %d, want %d", c.v.TypeName(), got, c.want)
			}
		}
	})

	t.Run("Float", func(t *testing.T) {
		cases := []struct {
			v    Value
			want float64
		}{
			{Int(42), 42},
			{Float(5.5), 5.5},
			{Str("42"), 42},
			{Str("42.5"), 42.5},
			{Str("  0x10  "), 16}, // probe 2026-12-18: tonumber("  0x10  ") = 16
			{Str("42.5 "), 42.5},  // probe 2026-12-18: tonumber("42.5 ") = 42.5
			{Str("abc"), 0},
			{Bool(true), 0},
			{Nil(), 0},
		}
		for _, c := range cases {
			if got := c.v.Float(); got != c.want {
				t.Errorf("%v.Float() = %v, want %v", c.v.TypeName(), got, c.want)
			}
		}
	})

	t.Run("Str", func(t *testing.T) {
		cases := []struct {
			v    Value
			want string
		}{
			{Str("hi"), "hi"},
			{Str(""), ""},
			{Int(42), "42"}, // tostringbuff: integers decimal
			{Int(-7), "-7"},
			{Float(5.5), "5.5"},                    // %.14g
			{Float(3.0), "3.0"},                    // the ".0" suffix rule (all-digit mantissa)
			{Float(1.0 / 3.0), "0.33333333333333"}, // %.14g truncation
			{Bool(true), ""},                       // the official NULL arm
			{Nil(), ""},
		}
		for _, c := range cases {
			if got := c.v.Str(); got != c.want {
				t.Errorf("%v.Str() = %q, want %q", c.v.TypeName(), got, c.want)
			}
		}
	})
}

// TestValueNumericEdges pins the boundary behavior of the conversion
// chains: NaN/Inf never convert to integers, float formatting follows
// the official tostringbuff rules, and int64 round-trips exactly.
func TestValueNumericEdges(t *testing.T) {
	nan := Float(math.NaN())
	if got := nan.Int(); got != 0 {
		t.Errorf("NaN.Int() = %d, want 0", got)
	}
	if got := nan.Str(); got != "nan" {
		t.Errorf("NaN.Str() = %q, want \"nan\" (the official tostringbuff rendering)", got)
	}
	if !nan.IsNumber() {
		t.Error("NaN must still be a number (the official tag caliber)")
	}
	inf := Float(math.Inf(1))
	if got := inf.Int(); got != 0 {
		t.Errorf("Inf.Int() = %d, want 0 (out of the int64 range)", got)
	}
	if got := inf.Str(); got != "inf" {
		t.Errorf("Inf.Str() = %q, want \"inf\"", got)
	}
	if got := Float(math.Inf(-1)).Str(); got != "-inf" {
		t.Errorf("-Inf.Str() = %q, want \"-inf\"", got)
	}
	if got := Float(math.Inf(1)).Float(); !math.IsInf(got, 1) {
		t.Errorf("Inf.Float() = %v, want +Inf", got)
	}
	if got := Float(1e300).Int(); got != 0 {
		t.Errorf("1e300.Int() = %d, want 0 (out of the int64 range)", got)
	}
	for _, i := range []int64{math.MinInt64, math.MinInt64 + 1, -1, 0, 1, math.MaxInt64 - 1, math.MaxInt64} {
		if got := Int(i).Int(); got != i {
			t.Errorf("Int(%d).Int() = %d, want round-trip", i, got)
		}
		if got := Int(i).Float(); got != float64(i) {
			t.Errorf("Int(%d).Float() = %v, want %v", i, got, float64(i))
		}
	}
	// An integral float beyond the int64 range fails F2Ieq's range check.
	if got := Float(1e18).Int(); got != int64(1e18) {
		t.Errorf("Float(1e18).Int() = %d, want %d (within int64 range)", got, int64(1e18))
	}
}

// TestValueNulStrings pins the TString caliber: string content is raw
// bytes; embedded NUL bytes survive the round-trip (lstring.c).
func TestValueNulStrings(t *testing.T) {
	s := Str("a\x00b")
	if got := s.Str(); got != "a\x00b" {
		t.Errorf("NUL string round-trip = %q, want %q", got, "a\x00b")
	}
	if got := s.Type(); got != TypeString {
		t.Errorf("NUL string Type = %v, want TypeString", got)
	}
	if !s.IsString() {
		t.Error("NUL string must be a string")
	}
}

func newFixtureTable() *table.Table { return table.New() }
