package runtime

import (
	"strconv"
	"testing"
)

// TestWhereDecisionTable verifies Where against the official lua_getstack
// walk (ldebug.c:163-176) + luaL_where decoration rule (lauxlib.c:220-227):
//
//   - level counts frames up from the current one (C frames included in
//     the walk);
//   - landing on the base sentinel or past it → not found → "";
//   - a C frame carries no line → "";
//   - a Lua frame decorates only when its current line > 0.
//
// Probe p38 anchors: level 1 from a C-invoked error resolves to the pcall
// C frame → bare "x"; level 3 reaches the main Lua chunk → "p38.lua:5: ";
// level 10 exceeds the stack → bare "deep".
func TestWhereDecisionTable(t *testing.T) {
	// Stack layout (indices): 0 base(C) | 1 C | 2 Lua(line 5) | 3 Lua(line 7)
	L := NewState()
	cIdx := pushNative(L, func(L *State) (int, error) { return 0, nil })
	L.PushFrame(&CallInfo{Func: cIdx, Top: L.Top() + MinStack, Status: CistC})
	pushLuaFrame(L, "=chunk.lua", 5, 0) // idx 2
	pushLuaFrame(L, "=chunk.lua", 7, 0) // idx 3, current

	tests := []struct {
		level int
		want  string
		why   string
	}{
		{0, "chunk.lua:7: ", "current frame is Lua with line 7"},
		{1, "chunk.lua:5: ", "one up: Lua frame line 5"},
		{2, "", "two up: C frame carries no line"},
		{3, "", "three up: base sentinel → not found"},
		{4, "", "four up: past the base → not found"},
		{10, "", "ten up: out of range (p38 M)"},
		{-1, "", "negative level is invalid (lua_getstack)"},
	}
	for _, tt := range tests {
		t.Run("level"+strconv.Itoa(tt.level), func(t *testing.T) {
			if got := L.Where(tt.level); got != tt.want {
				t.Errorf("Where(%d) = %q, want %q (%s)", tt.level, got, tt.want, tt.why)
			}
		})
	}
}

func TestWhereLuaFrameWithoutLine(t *testing.T) {
	// A Lua frame whose current instruction resolves to no line does not
	// decorate (currentline > 0 rule).
	L := NewState()
	pushLuaFrame(L, "=chunk.lua", 0, 0)
	if got := L.Where(0); got != "" {
		t.Errorf("Where(0) with line 0 = %q, want %q", got, "")
	}
	L2 := NewState()
	pushLuaFrame(L2, "=chunk.lua", -1, 0)
	if got := L2.Where(0); got != "" {
		t.Errorf("Where(0) with line -1 = %q, want %q", got, "")
	}
}

func TestWhereClosureWithoutProto(t *testing.T) {
	// A Lua frame whose function has no resolvable prototype (no closure /
	// no proto) yields no decoration — frameSourceLine reports !ok.
	L := NewState()
	fn := WrapFunction(&Function{Closure: &Closure{}}) // Proto == nil
	if err := L.Push(fn); err != nil {
		t.Fatal(err)
	}
	funcIdx := L.Top() - 1
	L.PushFrame(&CallInfo{Func: funcIdx, Top: L.Top() + MinStack})
	if got := L.Where(0); got != "" {
		t.Errorf("Where(0) without proto = %q, want %q", got, "")
	}
}

func TestWhereBaseOnly(t *testing.T) {
	// Fresh state: the only frame is the base sentinel.
	L := NewState()
	for _, level := range []int{0, 1, 5} {
		if got := L.Where(level); got != "" {
			t.Errorf("Where(%d) at base = %q, want %q", level, got, "")
		}
	}
}

func TestWhereNestedDecorationFormat(t *testing.T) {
	// Full "src:line: " format through addInfo/chunkID (p38 D shape).
	L := NewState()
	pushLuaFrame(L, "=p38.lua", 5, 0)
	want := "p38.lua:5: "
	if got := L.Where(0); got != want {
		t.Errorf("Where(0) = %q, want %q", got, want)
	}
}
