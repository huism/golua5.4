package bytecode

import (
	"testing"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// Compile-time wiring: bytecode.Proto is the runtime's ProtoInfo
// implementation (the error-decoration data source for real Lua frames).
var _ runtime.ProtoInfo = (*Proto)(nil)

func TestProtoInfoInterface(t *testing.T) {
	p := &Proto{
		SourceName:      "@chunk.lua",
		Linedefined:     2,
		Lastlinedefined: 9,
		Code:            make([]Instruction, 4),
		LineInfo:        []int8{1, 0, 2, -1},
	}
	var info runtime.ProtoInfo = p
	if got := info.Source(); got != "@chunk.lua" {
		t.Errorf("Source = %q, want %q", got, "@chunk.lua")
	}
	// Lines: pc0 = 2+1 = 3, pc1 = 3, pc2 = 5, pc3 = 4.
	for pc, want := range map[int]int{0: 3, 1: 3, 2: 5, 3: 4} {
		if got := info.LineAt(pc); got != want {
			t.Errorf("LineAt(%d) = %d, want %d", pc, got, want)
		}
	}
}

func TestLineAtNoLineInfo(t *testing.T) {
	// Official: lineinfo == NULL (stripped debug) → -1, even when
	// linedefined is set.
	p := &Proto{Code: make([]Instruction, 3), Linedefined: 5}
	if got := p.LineAt(0); got != -1 {
		t.Errorf("LineAt without lineinfo = %d, want -1", got)
	}
}

func TestLineAtDeltasOnly(t *testing.T) {
	// No anchors: baseline = Linedefined, walk accumulates deltas.
	p := &Proto{
		Code:        make([]Instruction, 5),
		Linedefined: 1,
		LineInfo:    []int8{2, 1, 0, -1, 5},
	}
	want := []int{3, 4, 4, 3, 8}
	for pc, w := range want {
		if got := p.LineAt(pc); got != w {
			t.Errorf("LineAt(%d) = %d, want %d", pc, got, w)
		}
	}
}

func TestLineAtAnchors(t *testing.T) {
	// Anchor at pc=2 (line 50): lookups at/below the anchor walk deltas
	// from Linedefined; at/above it use the anchor line. The sentinel at
	// the anchor position is never walked over for well-formed input.
	p := &Proto{
		Code:        make([]Instruction, 5),
		Linedefined: 10,
		LineInfo:    []int8{1, 2, AbslineInfoSentinel, -3, 4},
		AbsLineInfo: []AbsLineInfo{{Pc: 2, Line: 50}},
	}
	want := []int{11, 13, 50, 47, 51}
	for pc, w := range want {
		if got := p.LineAt(pc); got != w {
			t.Errorf("LineAt(%d) = %d, want %d", pc, got, w)
		}
	}
}

func TestLineAtAnchorDensity(t *testing.T) {
	// MAXIWTHABS (128) anchor pattern, as the official compiler places
	// them: anchors at 0/128/256/384, lines 1000+7i, +1 delta elsewhere.
	// Binary search over the anchors must agree with the official
	// estimate-and-walk baseline (getbaseline, ldebug.c:63-78).
	const n = 500
	p := &Proto{
		Code:        make([]Instruction, n),
		Linedefined: 1000,
		LineInfo:    make([]int8, n),
		AbsLineInfo: make([]AbsLineInfo, 4),
	}
	for i := range p.LineInfo {
		p.LineInfo[i] = 1
	}
	for i, pc := range []int{0, 128, 256, 384} {
		p.AbsLineInfo[i] = AbsLineInfo{Pc: pc, Line: 1000 + 7*i}
		p.LineInfo[pc] = AbslineInfoSentinel
	}
	want := map[int]int{
		0: 1000, 1: 1001, 127: 1127, 128: 1007, 129: 1008,
		255: 1134, 256: 1014, 383: 1141, 384: 1021, 499: 1136,
	}
	for pc, w := range want {
		if got := p.LineAt(pc); got != w {
			t.Errorf("LineAt(%d) = %d, want %d", pc, got, w)
		}
	}
	// Full-walk cross-check for every pc (O(n) reference computation).
	for pc := 0; pc < n; pc++ {
		basePc, baseline := -1, 1000
		for _, a := range p.AbsLineInfo {
			if a.Pc <= pc {
				basePc, baseline = a.Pc, a.Line
			}
		}
		for i := basePc + 1; i <= pc; i++ {
			if p.LineInfo[i] != AbslineInfoSentinel {
				baseline += int(p.LineInfo[i])
			}
		}
		if got := p.LineAt(pc); got != baseline {
			t.Fatalf("LineAt(%d) = %d, full-walk reference %d", pc, got, baseline)
		}
	}
}

func TestLineAtOutOfRange(t *testing.T) {
	p := &Proto{
		Code:        make([]Instruction, 3),
		Linedefined: 1,
		LineInfo:    []int8{1, 1, 1},
	}
	for _, pc := range []int{-1, -100, 3, 4, 1000} {
		if got := p.LineAt(pc); got != -1 {
			t.Errorf("LineAt(%d) = %d, want -1", pc, got)
		}
	}
}

func TestLineAtMalformedSafety(t *testing.T) {
	// Sentinel mid-walk without an anchor (malformed input): the
	// official release build would add -128 (assert compiled out);
	// golua54 skips it — no panic, no garbage.
	p := &Proto{
		Code:        make([]Instruction, 3),
		Linedefined: 0,
		LineInfo:    []int8{1, AbslineInfoSentinel, 3},
	}
	if got := p.LineAt(2); got != 4 {
		t.Errorf("LineAt with mid-walk sentinel = %d, want 4 (0+1+0+3)", got)
	}
	// LineInfo shorter than Code: the walk stops at the array end.
	q := &Proto{
		Code:        make([]Instruction, 5),
		Linedefined: 10,
		LineInfo:    []int8{1, 2},
	}
	if got := q.LineAt(3); got != 13 {
		t.Errorf("LineAt with short lineinfo = %d, want 13", got)
	}
	// LineInfo longer than Code: pc is bounded by Code.
	r := &Proto{
		Code:        make([]Instruction, 2),
		Linedefined: 0,
		LineInfo:    []int8{1, 1, 1, 1},
	}
	if got := r.LineAt(2); got != -1 {
		t.Errorf("LineAt beyond code with long lineinfo = %d, want -1", got)
	}
}

func TestProtoConstants(t *testing.T) {
	// The constant pool carries value.Value directly.
	k := []value.Value{
		value.Int(42), value.Str("s"), value.Float(2.5),
		value.Bool(true), value.Nil(),
	}
	p := &Proto{K: k}
	for i, want := range k {
		if got := p.K[i]; !value.Equal(got, want) {
			t.Errorf("K[%d] = %v, want %v", i, got, want)
		}
	}
}

func TestProtoNestedAndMetadata(t *testing.T) {
	// A main proto with a nested function proto: the tree the compiler
	// emits (official Proto **p) and the metadata fields the runtime
	// decoration and debug API consume.
	nested := &Proto{
		SourceName:      "@main.lua",
		NumParams:       1,
		IsVararg:        1,
		MaxStacksize:    4,
		Linedefined:     3,
		Lastlinedefined: 5,
		Code:            make([]Instruction, 2),
		Upvalues: []Upvaldesc{
			{Name: "x", InStack: true, Idx: 0, Kind: 0},
		},
		LocVars: []LocVar{{Name: "x", StartPc: 0, EndPc: 2}},
	}
	main := &Proto{
		SourceName:      "@main.lua",
		Code:            make([]Instruction, 6),
		P:               []*Proto{nested},
		Linedefined:     1,
		Lastlinedefined: 9,
	}
	if main.P[0] != nested || nested.NumParams != 1 || nested.IsVararg != 1 {
		t.Error("nested proto metadata lost")
	}
	if nested.Upvalues[0].Name != "x" || !nested.Upvalues[0].InStack || nested.Upvalues[0].Idx != 0 {
		t.Error("upvalue descriptor lost")
	}
	if nested.LocVars[0].StartPc != 0 || nested.LocVars[0].EndPc != 2 {
		t.Error("local var descriptor lost")
	}
	if nested.Source() != "@main.lua" {
		t.Error("Source mismatch")
	}
}
