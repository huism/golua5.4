package lua

import (
	"errors"
	"math"
	"testing"

	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// The Check* expectations below pin the official Lua 5.4.9 message bodies
// verbatim, captured by probe 2026-12-18 against the reference build
// (/tmp/apiconf/checkprobe.c; the missing-argument cases run the check on
// an empty stack with nargs = 0 — mini.c). The __name arm uses the
// setmetatable fixture the probe verified (the __name lives on the
// metatable, lauxlib.c:197's luaL_getmetafield caliber); the
// light-userdata arm cites lauxlib.c:199-201's special spelling.

func namedFixture(name string) Value {
	mt := table.New()
	if err := mt.Set(value.Str("__name"), Str(name).unwrap()); err != nil {
		panic(err)
	}
	t := table.New()
	t.SetMetatable(mt)
	return Value{v: value.Ref(value.NewRefObject(value.KindTable, t))}
}

func lightFixture() Value {
	return Value{v: value.Ref(value.NewRefObject(value.KindLightUserdata, "token"))}
}

func plainTableFixture() Value {
	return Value{v: value.Ref(value.NewRefObject(value.KindTable, table.New()))}
}

// TestCheckIntegerVocabulary pins every arm of the official luaL_checkinteger
// chain (lauxlib.c:447-454 → tointeger with l_strton → interrror on the
// non-integral number → tag_error otherwise). Bodies verbatim from the
// 2026-12-18 probe captures.
func TestCheckIntegerVocabulary(t *testing.T) {
	cases := []struct {
		name   string
		push   func(s *State)
		want   int64
		errMsg string
	}{
		{"missing", nil, 0, "number expected, got no value"},
		{"42", func(s *State) { mustPush(s, Int(42)) }, 42, ""},
		{"5.0", func(s *State) { mustPush(s, Float(5.0)) }, 5, ""},
		{"5.9", func(s *State) { mustPush(s, Float(5.9)) }, 0, "number has no integer representation"},
		{"-5.0", func(s *State) { mustPush(s, Float(-5.0)) }, -5, ""},
		{`"42"`, func(s *State) { mustPush(s, Str("42")) }, 42, ""},
		{`" 42 "`, func(s *State) { mustPush(s, Str(" 42 ")) }, 42, ""},
		{`"0x10"`, func(s *State) { mustPush(s, Str("0x10")) }, 16, ""},
		{`"42.5"`, func(s *State) { mustPush(s, Str("42.5")) }, 0, "number has no integer representation"},
		{`"abc"`, func(s *State) { mustPush(s, Str("abc")) }, 0, "number expected, got string"},
		{"true", func(s *State) { mustPush(s, Bool(true)) }, 0, "number expected, got boolean"},
		{"nil", func(s *State) { mustPush(s, Nil()) }, 0, "number expected, got nil"},
		{"table", func(s *State) { mustPush(s, plainTableFixture()) }, 0, "number expected, got table"},
		{"__name table", func(s *State) { mustPush(s, namedFixture("W")) }, 0, "number expected, got W"},
		{"light userdata", func(s *State) { mustPush(s, lightFixture()) }, 0, "number expected, got light userdata"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := NewState()
			defer s.Close()
			if c.push != nil {
				c.push(s)
			}
			got, err := s.CheckInteger(1)
			if c.errMsg == "" {
				if err != nil {
					t.Fatalf("CheckInteger(%v) error = %v, want %d", c.name, err, c.want)
				}
				if got != c.want {
					t.Fatalf("CheckInteger(%v) = %d, want %d", c.name, got, c.want)
				}
				return
			}
			if err == nil {
				t.Fatalf("CheckInteger(%v) = %d, want error %q", c.name, got, c.errMsg)
			}
			var typeErr *TypeError
			if !errors.As(err, &typeErr) {
				t.Fatalf("error type = %T, want *TypeError", err)
			}
			if typeErr.Msg != c.errMsg {
				t.Errorf("Msg = %q, want the official body %q", typeErr.Msg, c.errMsg)
			}
		})
	}
}

// TestCheckNumberVocabulary pins the official luaL_checknumber chain
// (lauxlib.c:385-391 → tonumber with l_strton → tag_error). Probe 2026-12-18.
func TestCheckNumberVocabulary(t *testing.T) {
	cases := []struct {
		name   string
		push   func(s *State)
		want   float64
		errMsg string
	}{
		{"missing", nil, 0, "number expected, got no value"},
		{"42", func(s *State) { mustPush(s, Int(42)) }, 42, ""},
		{"5.5", func(s *State) { mustPush(s, Float(5.5)) }, 5.5, ""},
		{`"42"`, func(s *State) { mustPush(s, Str("42")) }, 42, ""},
		{`"42.5"`, func(s *State) { mustPush(s, Str("42.5")) }, 42.5, ""},
		{`" 42 "`, func(s *State) { mustPush(s, Str(" 42 ")) }, 42, ""},
		{`"abc"`, func(s *State) { mustPush(s, Str("abc")) }, 0, "number expected, got string"},
		{"true", func(s *State) { mustPush(s, Bool(true)) }, 0, "number expected, got boolean"},
		{"nil", func(s *State) { mustPush(s, Nil()) }, 0, "number expected, got nil"},
		{"table", func(s *State) { mustPush(s, plainTableFixture()) }, 0, "number expected, got table"},
		{"__name table", func(s *State) { mustPush(s, namedFixture("W")) }, 0, "number expected, got W"},
		{"light userdata", func(s *State) { mustPush(s, lightFixture()) }, 0, "number expected, got light userdata"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := NewState()
			defer s.Close()
			if c.push != nil {
				c.push(s)
			}
			got, err := s.CheckNumber(1)
			if c.errMsg == "" {
				if err != nil {
					t.Fatalf("CheckNumber(%v) error = %v, want %v", c.name, err, c.want)
				}
				if got != c.want {
					t.Fatalf("CheckNumber(%v) = %v, want %v", c.name, got, c.want)
				}
				return
			}
			if err == nil {
				t.Fatalf("CheckNumber(%v) = %v, want error %q", c.name, got, c.errMsg)
			}
			var typeErr *TypeError
			if !errors.As(err, &typeErr) {
				t.Fatalf("error type = %T, want *TypeError", err)
			}
			if typeErr.Msg != c.errMsg {
				t.Errorf("Msg = %q, want the official body %q", typeErr.Msg, c.errMsg)
			}
		})
	}
}

// TestCheckStringVocabulary pins the official luaL_checkstring chain
// (lauxlib.c:405-410 → lua_tolstring → cvt2str = ttisnumber with the
// tostringbuff formatting → tag_error). Probe 2026-12-18.
func TestCheckStringVocabulary(t *testing.T) {
	cases := []struct {
		name   string
		push   func(s *State)
		want   string
		errMsg string
	}{
		{"missing", nil, "", "string expected, got no value"},
		{`"abc"`, func(s *State) { mustPush(s, Str("abc")) }, "abc", ""},
		{`""`, func(s *State) { mustPush(s, Str("")) }, "", ""},
		{"42", func(s *State) { mustPush(s, Int(42)) }, "42", ""},
		{"5.5", func(s *State) { mustPush(s, Float(5.5)) }, "5.5", ""},
		{"3.0", func(s *State) { mustPush(s, Float(3.0)) }, "3.0", ""},
		{"true", func(s *State) { mustPush(s, Bool(true)) }, "", "string expected, got boolean"},
		{"nil", func(s *State) { mustPush(s, Nil()) }, "", "string expected, got nil"},
		{"table", func(s *State) { mustPush(s, plainTableFixture()) }, "", "string expected, got table"},
		{"__name table", func(s *State) { mustPush(s, namedFixture("W")) }, "", "string expected, got W"},
		{"light userdata", func(s *State) { mustPush(s, lightFixture()) }, "", "string expected, got light userdata"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := NewState()
			defer s.Close()
			if c.push != nil {
				c.push(s)
			}
			got, err := s.CheckString(1)
			if c.errMsg == "" {
				if err != nil {
					t.Fatalf("CheckString(%v) error = %v, want %q", c.name, err, c.want)
				}
				if got != c.want {
					t.Fatalf("CheckString(%v) = %q, want %q", c.name, got, c.want)
				}
				return
			}
			if err == nil {
				t.Fatalf("CheckString(%v) = %q, want error %q", c.name, got, c.errMsg)
			}
			var typeErr *TypeError
			if !errors.As(err, &typeErr) {
				t.Fatalf("error type = %T, want *TypeError", err)
			}
			if typeErr.Msg != c.errMsg {
				t.Errorf("Msg = %q, want the official body %q", typeErr.Msg, c.errMsg)
			}
		})
	}
}

// TestCheckNegativeIndex pins that the Check* family addresses negative
// indices at the official caliber (index2stack's negative arm: count from
// the top) — the probe's in-C-frame chains verified index 1 = first
// argument; the public base-level negative arm is the same conversion.
func TestCheckNegativeIndex(t *testing.T) {
	s := NewState()
	defer s.Close()
	mustPush(s, Int(42))
	mustPush(s, Str("hi"))
	if got, err := s.CheckInteger(-2); err != nil || got != 42 {
		t.Errorf("CheckInteger(-2) = %d, %v; want 42, nil", got, err)
	}
	if got, err := s.CheckString(-1); err != nil || got != "hi" {
		t.Errorf("CheckString(-1) = %q, %v; want \"hi\", nil", got, err)
	}
	if got, err := s.CheckNumber(-2); err != nil || got != 42 {
		t.Errorf("CheckNumber(-2) = %v, %v; want 42, nil", got, err)
	}
	// Out of range: the official missing-argument body.
	_, err := s.CheckInteger(-3)
	var typeErr *TypeError
	if !errors.As(err, &typeErr) || typeErr.Msg != "number expected, got no value" {
		t.Errorf("CheckInteger(-3) over a size-2 stack = %v, want the no-value TypeError", err)
	}
	if typeErr != nil && typeErr.Index != -3 {
		t.Errorf("TypeError.Index = %d, want -3 (the host's index, echoed)", typeErr.Index)
	}
}

// TestTypeErrorShape pins the host-facing error shape: the official body
// verbatim behind golua54's index prefix (the official "bad argument #N to
// 'func'" wrapper has no C-function context to name at host level —
// ADR-0006 revision, doc.go).
func TestTypeErrorShape(t *testing.T) {
	s := NewState()
	defer s.Close()
	mustPush(s, Str("abc"))
	_, err := s.CheckInteger(1)
	if err == nil {
		t.Fatal("CheckInteger over \"abc\" must fail")
	}
	wantMsg := "lua: index 1: number expected, got string"
	if err.Error() != wantMsg {
		t.Errorf("Error() = %q, want %q", err.Error(), wantMsg)
	}
	var typeErr *TypeError
	if !errors.As(err, &typeErr) {
		t.Fatalf("error type = %T, want *TypeError", err)
	}
	if typeErr.Index != 1 || typeErr.Msg != "number expected, got string" {
		t.Errorf("fields = {%d, %q}", typeErr.Index, typeErr.Msg)
	}
}

// TestCheckNaNAndInfinity pins the boundary numerics: NaN carries no
// integer representation (interrror's number arm), and Inf converts under
// CheckNumber without coercion.
func TestCheckNaNAndInfinity(t *testing.T) {
	s := NewState()
	defer s.Close()
	mustPush(s, Float(math.NaN()))
	if _, err := s.CheckInteger(1); err == nil {
		t.Error("CheckInteger(NaN) must fail")
	} else {
		var typeErr *TypeError
		if !errors.As(err, &typeErr) || typeErr.Msg != "number has no integer representation" {
			t.Errorf("CheckInteger(NaN) = %v, want the interrror number body", err)
		}
	}
	if got, err := s.CheckNumber(1); err != nil || !math.IsNaN(got) {
		t.Errorf("CheckNumber(NaN) = %v, %v; want NaN, nil", got, err)
	}
	mustPush(s, Float(math.Inf(1)))
	if got, err := s.CheckNumber(2); err != nil || !math.IsInf(got, 1) {
		t.Errorf("CheckNumber(Inf) = %v, %v; want +Inf, nil", got, err)
	}
}

func mustPush(s *State, v Value) {
	if err := s.Push(v); err != nil {
		panic(err)
	}
}
