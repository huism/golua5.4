package compiler

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/lexer"
	"github.com/huism/golua54/internal/parser"
	"github.com/huism/golua54/internal/value"
)

// CMP-003 unit tests.
//
// Expected values are derived from the official sources (lparser.c/lcode.c/
// ldebug.h/lopcodes.h — see the per-file citations in the implementation)
// and cross-checked against official `luac -l -l` probe output (records in
// docs/PROGRESS.md); the byte-exact gate against the official disassembly
// lives in tests/differential/compiler_diff_test.go. Observations go
// through the CMP-002 disassembler (bytecode.DisassembleString) and the
// bytecode instruction accessors.

// fmtWord renders a raw instruction word for test diagnostics: mnemonic +
// raw hex (Instruction is a uint32 alias with no String method; the full
// operand listing is the disassembler's job).
func fmtWord(i bytecode.Instruction) string {
	return fmt.Sprintf("%s(%#x)", i.Opcode(), uint32(i))
}

// newTestFunc opens a child function prototype on a fresh compiler, the
// way the official body does (new_fs.f->linedefined = line; open_func),
// and keeps emissions on the function's first line.
func newTestFunc(t *testing.T, linedefined int) (*Compiler, *FuncState, *bytecode.Proto) {
	t.Helper()
	c := New("@t.lua")
	p := &bytecode.Proto{SourceName: "@t.lua", Linedefined: linedefined}
	fs := c.openFunc(p, &BlockCnt{})
	c.line = linedefined
	if linedefined == 0 {
		c.line = 1 // main-chunk convention: luaX_setinput seeds lastline = 1
	}
	return c, fs, p
}

// compileMainSource runs the full front end (lexer → parser → compiler)
// and returns the main-chunk prototype.
func compileMainSource(t *testing.T, src string) (*bytecode.Proto, error) {
	t.Helper()
	block, err := parser.Parse(lexer.NewString(src))
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	c := New("@t.lua")
	return c.CompileMain(block)
}

// ---------------------------------------------------------------------------
// Main chunk (official mainfunc, lparser.c:1925-1944)
// ---------------------------------------------------------------------------

func TestCompileMainEmptyGolden(t *testing.T) {
	p, err := compileMainSource(t, "")
	if err != nil {
		t.Fatalf("CompileMain: %v", err)
	}
	// Golden: official `luac -l -l` on an empty file (probe 2026-12-13),
	// with the host address replaced by the deterministic proto identity
	// and the chunk name from the test compiler's source.
	want := "\n" +
		"main <t.lua:0,0> (2 instructions)\n" +
		"0+ params, 2 slots, 1 upvalue, 0 locals, 0 constants, 0 functions\n" +
		"\t1\t[1]\tVARARGPREP\t0\n" +
		"\t2\t[1]\tRETURN   \t0 1 1\t; 0 out\n" +
		"constants (0) for <t.lua:0,0>:\n" +
		"locals (0) for <t.lua:0,0>:\n" +
		"upvalues (1) for <t.lua:0,0>:\n" +
		"\t0\t_ENV\t1\t0\n"
	if got := bytecode.DisassembleString(p); got != want {
		t.Errorf("disassembly mismatch:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

func TestCompileMainSkeleton(t *testing.T) {
	p, err := compileMainSource(t, "-- only a comment\n\n")
	if err != nil {
		t.Fatalf("CompileMain: %v", err)
	}
	if p.SourceName != "@t.lua" {
		t.Errorf("SourceName = %q", p.SourceName)
	}
	if p.Linedefined != 0 || p.Lastlinedefined != 0 {
		t.Errorf("main linedefined = %d,%d; want 0,0", p.Linedefined, p.Lastlinedefined)
	}
	if p.IsVararg != 1 || p.NumParams != 0 {
		t.Errorf("main vararg/params = %d/%d; want 1/0", p.IsVararg, p.NumParams)
	}
	if p.MaxStacksize != 2 {
		t.Errorf("MaxStacksize = %d; want 2 (registers 0/1 always valid)", p.MaxStacksize)
	}
	// Code: VARARGPREP A=0 (setvararg), then the final RETURN0 promoted to
	// RETURN by luaK_finish (is_vararg → C = numparams+1 = 1).
	want := []bytecode.Instruction{
		bytecode.NewABC(bytecode.OpVarargprep, 0, 0, 0, 0),
		bytecode.NewABC(bytecode.OpReturn, 0, 1, 1, 0),
	}
	if len(p.Code) != len(want) {
		t.Fatalf("len(Code) = %d; want %d", len(p.Code), len(want))
	}
	for i := range want {
		if p.Code[i] != want[i] {
			t.Errorf("Code[%d] = %s; want %s", i, fmtWord(p.Code[i]), fmtWord(want[i]))
		}
	}
	// Line info: both instructions on line 1 (probe: comments/blank files
	// also list [1] — the official lastline stays 1 without tokens).
	if len(p.LineInfo) != 2 || p.LineInfo[0] != 1 || p.LineInfo[1] != 0 {
		t.Errorf("LineInfo = %v; want [1 0]", p.LineInfo)
	}
	if len(p.AbsLineInfo) != 0 {
		t.Errorf("AbsLineInfo = %v; want empty", p.AbsLineInfo)
	}
	// _ENV upvalue (mainfunc: instack=1, idx=0, kind=VDKREG, name "_ENV").
	if len(p.Upvalues) != 1 {
		t.Fatalf("len(Upvalues) = %d; want 1", len(p.Upvalues))
	}
	env := p.Upvalues[0]
	if env.Name != "_ENV" || !env.InStack || env.Idx != 0 || env.Kind != VdkReg {
		t.Errorf("_ENV upvalue = %+v", env)
	}
	if len(p.K) != 0 || len(p.P) != 0 || len(p.LocVars) != 0 {
		t.Errorf("K/P/LocVars not empty: %d/%d/%d", len(p.K), len(p.P), len(p.LocVars))
	}
}

func TestCompileMainRemainingBoundaries(t *testing.T) {
	// CMP-005 wired statement code generation, CMP-006 wired function
	// bodies (funcstat/localfunc/function expressions, upvalue capture),
	// CMP-007 wired goto/label, and CMP-008 wired <close> code generation
	// (checktoclose + OP_TBC emission, lparser.c:1719-1767) — those
	// boundaries are gone; the byte-exact listing gates live in
	// tests/differential and TestFuncCodegenGolden/TestGotoLabelCodegen-
	// Golden/TestCloseCodegenGolden. The constructs still out of scope
	// must keep failing loudly with the official wording, never a fake
	// success (CLAUDE.md §6/§10).
	implemented := []string{
		"x = 1",                    // CMP-005
		"function f() end",         // CMP-006 funcstat
		"local function f() end",   // CMP-006 localfunc
		"local f = function() end", // CMP-006 function expression
		"local x = 1\nlocal function f() return x end",        // CMP-006 upvalue capture
		"goto skip\n::skip::\n",                               // CMP-007 goto/label
		"::skip::\nlocal x = 1\n",                             // CMP-007 label
		"local x <close> = 1",                                 // CMP-008 checktoclose
		"do local x <close> = 1 end",                          // CMP-008 block CLOSE
		"local function f() local x <close> = 1 return x end", // CMP-008 k=1 return
	}
	for _, src := range implemented {
		if _, err := compileMainSource(t, src); err != nil {
			t.Errorf("CompileMain(%q) = %v; want success", src, err)
		}
	}
	// As of CMP-008 no compiler-side Phase 5 boundary remains: every
	// syntactically accepted construct compiles. <close> EXECUTION
	// (OP_TBC / OP_CLOSE / RETURN k=1 runtime semantics) is the VM-008
	// boundary (tracked by internal/vm boundary tests), not a compiler
	// one. The guard loop below stays in place so any future regression
	// to a fake success or wrong-wording error keeps failing loudly.
	boundaries := []struct {
		name, src, want string
	}{}
	for _, b := range boundaries {
		t.Run(b.name, func(t *testing.T) {
			_, err := compileMainSource(t, b.src)
			if err == nil {
				t.Fatalf("CompileMain(%q) = nil error; want %q", b.src, b.want)
			}
			ce, ok := err.(*Error)
			if !ok {
				t.Fatalf("error type %T; want *compiler.Error", err)
			}
			if ce.Msg != b.want {
				t.Errorf("Msg = %q; want %q", ce.Msg, b.want)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Register allocation (official lcode.c:467-543 + lparser.c reglevel)
// ---------------------------------------------------------------------------

func TestRegisterAllocationTrace(t *testing.T) {
	c, fs, p := newTestFunc(t, 0)
	type step struct {
		desc         string
		run          func()
		wantFreereg  int
		wantMaxStack int
	}
	steps := []step{
		{"initial", nil, 0, 2}, // open_func seeds maxstacksize = 2
		{"reserve 2 (fits in 2)", func() { c.reserveregs(fs, 2) }, 2, 2},
		{"reserve 3 (grows to 5)", func() { c.reserveregs(fs, 3) }, 5, 5},
		{"reserve 1 (grows to 6)", func() { c.reserveregs(fs, 1) }, 6, 6},
		{"free 5", func() { c.freeReg(fs, 5) }, 5, 6},
		{"free 4 then 3 (r1>r2)", func() { c.freeRegs(fs, 4, 3) }, 3, 6},
		{"free 3 then 2 (r1<r2)", func() { c.freeRegs(fs, 2, 3) }, 1, 6},
	}
	for _, s := range steps {
		if s.run != nil {
			s.run()
		}
		if fs.freereg != s.wantFreereg || p.MaxStacksize != s.wantMaxStack {
			t.Errorf("%s: freereg/maxstacksize = %d/%d; want %d/%d",
				s.desc, fs.freereg, p.MaxStacksize, s.wantFreereg, s.wantMaxStack)
		}
	}
	// freeReg below the local level is a no-op (official freereg guard).
	c.newLocalVar("a")
	c.adjustLocalVars(1) // a occupies R0; nvarStack = 1
	c.freeReg(fs, 0)     // 0 < nvarStack(1) → ignored
	if fs.freereg != 1 {
		t.Errorf("freeReg(0) below nvarStack changed freereg to %d; want 1", fs.freereg)
	}
}

func TestRegisterLimitMaxRegs(t *testing.T) {
	t.Run("boundary 254 then overflow", func(t *testing.T) {
		c, fs, p := newTestFunc(t, 0)
		c.reserveregs(fs, 254)
		if c.err != nil || fs.freereg != 254 || p.MaxStacksize != 254 {
			t.Fatalf("reserve 254: err=%v freereg=%d mss=%d", c.err, fs.freereg, p.MaxStacksize)
		}
		c.reserveregs(fs, 1) // newstack 255 >= MAXREGS
		if c.err == nil || c.err.Error() != "1: function or expression needs too many registers" {
			t.Errorf("err = %v; want the official MAXREGS message", c.err)
		}
		if p.MaxStacksize != 254 {
			t.Errorf("MaxStacksize grew to %d after the failed reserve; want 254", p.MaxStacksize)
		}
	})
	t.Run("direct 255 fails", func(t *testing.T) {
		c, fs, _ := newTestFunc(t, 0)
		c.reserveregs(fs, 255) // newstack 255 >= MAXREGS
		if c.err == nil {
			t.Fatal("reserveregs(255) succeeded; want MAXREGS error")
		}
	})
}

func TestRegLevelSkipsConstFolded(t *testing.T) {
	// Official reglevel (lparser.c:229-237) skips RDKCTC variables — they
	// occupy no register. Mirrors the localstat CTC flow: adjustlocalvars
	// excludes the last variable, then nactvar++ counts it.
	c, fs, _ := newTestFunc(t, 0)
	va := c.newLocalVar("a")
	vb := c.newLocalVar("b")
	fs.localVar(vb).Kind = RdkCtc
	c.adjustLocalVars(1) // only 'a' gets a register + debug info
	fs.nactvar++         // official: "but count it" (lparser.c:1759)
	if got := fs.localVar(va); got.Ridx != 0 {
		t.Errorf("a.Ridx = %d; want 0", got.Ridx)
	}
	if fs.nvarStack() != 1 {
		t.Errorf("nvarStack = %d; want 1 (CTC 'b' skipped)", fs.nvarStack())
	}
	if fs.regLevel(1) != 1 {
		t.Errorf("regLevel(1) = %d; want 1", fs.regLevel(1))
	}
	// A CTC on top scans down to the topmost register variable.
	c.adjustLocalVars(0)
	vc := c.newLocalVar("c")
	fs.localVar(vc).Kind = RdkCtc
	fs.nactvar++
	if fs.nvarStack() != 1 {
		t.Errorf("nvarStack with trailing CTC = %d; want 1", fs.nvarStack())
	}
}

func TestLocalAndUpvalueLimits(t *testing.T) {
	t.Run("MAXVARS main form", func(t *testing.T) {
		c, _, _ := newTestFunc(t, 0)
		for i := range 200 {
			if c.newLocalVar("x") < 0 {
				t.Fatalf("newLocalVar failed at %d before the limit", i)
			}
		}
		c.newLocalVar("x") // 201st
		if c.err == nil ||
			c.err.Error() != "1: too many local variables (limit is 200) in main function" {
			t.Errorf("err = %v; want the official MAXVARS message", c.err)
		}
	})
	t.Run("MAXVARS function form", func(t *testing.T) {
		c, _, _ := newTestFunc(t, 5)
		for range 200 {
			c.newLocalVar("x")
		}
		c.newLocalVar("x")
		want := "5: too many local variables (limit is 200) in function at line 5"
		if c.err == nil || c.err.Error() != want {
			t.Errorf("err = %v; want %q", c.err, want)
		}
	})
	t.Run("MAXUPVAL", func(t *testing.T) {
		c, fs, _ := newTestFunc(t, 3)
		for i := range 255 {
			if c.allocUpvalue(fs) == nil {
				t.Fatalf("allocUpvalue failed at %d before the limit", i)
			}
		}
		c.allocUpvalue(fs) // 256th
		want := "3: too many upvalues (limit is 255) in function at line 3"
		if c.err == nil || c.err.Error() != want {
			t.Errorf("err = %v; want %q", c.err, want)
		}
	})
}

// ---------------------------------------------------------------------------
// Constant pool (official lcode.c:544-691)
// ---------------------------------------------------------------------------

func TestConstantDedup(t *testing.T) {
	c, fs, p := newTestFunc(t, 0)
	// Strings dedup on content (official interned-pointer equality).
	if k0, k1 := c.stringK(fs, "s"), c.stringK(fs, "s"); k0 != k1 || k0 != 0 {
		t.Errorf("string dedup: %d/%d; want 0/0", k0, k1)
	}
	// Integers dedup (official probe dedup.lua: pool[0] = I 0).
	if k := c.intK(fs, 0); k != 1 {
		t.Errorf("intK(0) = %d; want 1", k)
	}
	if k := c.intK(fs, 0); k != 1 {
		t.Errorf("intK(0) repeat = %d; want 1", k)
	}
	// Integral float: alternative key keeps it apart from integers.
	f := c.numberK(fs, 1048576.0) // 2^20 → key 2^20 + 2^-32 (non-integral)
	if f != 2 {
		t.Errorf("numberK(1048576.0) = %d; want 2", f)
	}
	if k := c.numberK(fs, 1048576.0); k != f {
		t.Errorf("numberK repeat = %d; want %d", k, f)
	}
	if k := c.intK(fs, 1048576); k != 3 {
		t.Errorf("intK(1048576) = %d; want 3 (separate from the float)", k)
	}
	// Non-integral float.
	nf := c.numberK(fs, 2.5)
	if nf != 4 || c.numberK(fs, 2.5) != nf {
		t.Errorf("numberK(2.5) = %d/%d; want 4/4", nf, c.numberK(fs, 2.5))
	}
	// Booleans and nil.
	bt := c.boolT(fs)
	if bt != 5 || c.boolT(fs) != bt {
		t.Errorf("boolT = %d; want 5 deduped", bt)
	}
	bf := c.boolF(fs)
	if bf != 6 || c.boolF(fs) != bf {
		t.Errorf("boolF = %d; want 6 deduped", bf)
	}
	nk := c.nilK(fs)
	if nk != 7 || c.nilK(fs) != nk {
		t.Errorf("nilK = %d; want 7 deduped", nk)
	}
	// Pool contents and order.
	want := []value.Value{
		value.Str("s"), value.Int(0), value.Float(1048576.0),
		value.Int(1048576), value.Float(2.5),
		value.Bool(true), value.Bool(false), value.Nil(),
	}
	if len(p.K) != len(want) {
		t.Fatalf("pool size = %d; want %d", len(p.K), len(want))
	}
	for i, w := range want {
		if p.K[i].Kind() != w.Kind() {
			t.Errorf("K[%d] kind = %v; want %v", i, p.K[i].Kind(), w.Kind())
			continue
		}
		if !rawEqual(p.K[i], w) {
			t.Errorf("K[%d] = %v; want %v", i, p.K[i], w)
		}
	}
}

func TestConstantStaleAcrossFunctions(t *testing.T) {
	// Official probe stale.lua (2026-12-13): the scanner table is shared by
	// all functions, so a nested function's cached index goes stale for the
	// parent; addk's tag+value revalidation appends a fresh entry instead
	// of reusing the wrong one. Official pools: main [S "s", S "u",
	// S "print"], nested [S "u"].
	c := New("@stale.lua")
	main := &bytecode.Proto{SourceName: "@stale.lua"}
	mfs := c.openFunc(main, &BlockCnt{})
	c.line = 1
	ks := c.stringK(mfs, "s") // main.K[0]; kmap["s"] = 0

	child := c.addProto()
	child.Linedefined = 2
	child.Lastlinedefined = 4
	ffs := c.openFunc(child, &BlockCnt{})
	c.line = 2
	ku := c.stringK(ffs, "u") // child.K[0]; kmap["u"] = 0
	c.closeFunc()

	c.line = 1
	ku2 := c.stringK(mfs, "u") // stale hit 0: main.K[0] is "s" → new entry
	kp := c.stringK(mfs, "print")
	if ks != 0 || ku != 0 || ku2 != 1 || kp != 2 {
		t.Errorf("indices = %d/%d/%d/%d; want 0/0/1/2", ks, ku, ku2, kp)
	}
	if len(main.K) != 3 || main.K[0].Str() != "s" || main.K[1].Str() != "u" || main.K[2].Str() != "print" {
		t.Errorf("main pool = %v; want [s u print]", main.K)
	}
	if len(child.K) != 1 || child.K[0].Str() != "u" {
		t.Errorf("child pool = %v; want [u]", child.K)
	}
}

func TestCodeKEncoding(t *testing.T) {
	c, fs, p := newTestFunc(t, 0)
	// k <= MAXARG_Bx → LOADK.
	pc1 := c.codeK(fs, 0, bytecode.MaxArgBx)
	if want := bytecode.NewABx(bytecode.OpLoadk, 0, bytecode.MaxArgBx); p.Code[pc1] != want {
		t.Errorf("codeK(%d) = %s; want %s", bytecode.MaxArgBx, fmtWord(p.Code[pc1]), fmtWord(want))
	}
	// k > MAXARG_Bx → LOADKX + EXTRAARG (lopcodes.h Notes).
	pc2 := c.codeK(fs, 1, bytecode.MaxArgBx+1)
	if want := bytecode.NewABx(bytecode.OpLoadkx, 1, 0); p.Code[pc2] != want {
		t.Errorf("LOADKX word = %s; want %s", fmtWord(p.Code[pc2]), fmtWord(want))
	}
	if want := bytecode.NewAx(bytecode.OpExtraarg, bytecode.MaxArgBx+1); p.Code[pc2+1] != want {
		t.Errorf("EXTRAARG word = %s; want %s", fmtWord(p.Code[pc2+1]), fmtWord(want))
	}
}

func TestLoadIntLoadFloatSelection(t *testing.T) {
	c, fs, p := newTestFunc(t, 0)
	c.loadInt(fs, 0, 3)           // fitsBx → LOADI
	c.loadInt(fs, 1, 65536)       // fitsBx upper bound → LOADI
	c.loadInt(fs, 2, -65535)      // fitsBx lower bound → LOADI
	c.loadInt(fs, 3, 65537)       // pool I 65537
	c.loadInt(fs, 4, -65536)      // pool I -65536
	c.loadFloat(fs, 5, 0.0)       // integral + fitsBx → LOADF
	c.loadFloat(fs, 6, 2.5)       // pool F 2.5
	c.loadFloat(fs, 7, 65536.0)   // integral + fitsBx → LOADF
	c.loadFloat(fs, 8, 1048576.0) // integral, not fitsBx → pool F
	want := []bytecode.Instruction{
		bytecode.NewAsBx(bytecode.OpLoadi, 0, 3),
		bytecode.NewAsBx(bytecode.OpLoadi, 1, 65536),
		bytecode.NewAsBx(bytecode.OpLoadi, 2, -65535),
		bytecode.NewABx(bytecode.OpLoadk, 3, 0),
		bytecode.NewABx(bytecode.OpLoadk, 4, 1),
		bytecode.NewAsBx(bytecode.OpLoadf, 5, 0),
		bytecode.NewABx(bytecode.OpLoadk, 6, 2),
		bytecode.NewAsBx(bytecode.OpLoadf, 7, 65536),
		bytecode.NewABx(bytecode.OpLoadk, 8, 3),
	}
	if len(p.Code) != len(want) {
		t.Fatalf("len(Code) = %d; want %d", len(p.Code), len(want))
	}
	for i := range want {
		if p.Code[i] != want[i] {
			t.Errorf("Code[%d] = %s; want %s", i, fmtWord(p.Code[i]), fmtWord(want[i]))
		}
	}
	// Pool: [I 65537, I -65536, F 2.5, F 1048576.0].
	if len(p.K) != 4 {
		t.Fatalf("pool size = %d; want 4", len(p.K))
	}
	for i, w := range []value.Value{value.Int(65537), value.Int(-65536), value.Float(2.5), value.Float(1048576.0)} {
		if p.K[i].Kind() != w.Kind() || !rawEqual(p.K[i], w) {
			t.Errorf("K[%d] = %v; want %v", i, p.K[i], w)
		}
	}
}

func TestFitsBounds(t *testing.T) {
	for _, tc := range []struct {
		name string
		got  bool
		want bool
	}{
		{"fitsBx(-65535)", fitsBx(-65535), true},
		{"fitsBx(65536)", fitsBx(65536), true},
		{"fitsBx(-65536)", fitsBx(-65536), false},
		{"fitsBx(65537)", fitsBx(65537), false},
		{"fitsC(-127)", fitsC(-127), true},
		{"fitsC(128)", fitsC(128), true},
		{"fitsC(129)", fitsC(129), false},
		{"fitsC(-128)", fitsC(-128), false},
	} {
		if tc.got != tc.want {
			t.Errorf("%s = %v; want %v", tc.name, tc.got, tc.want)
		}
	}
}

// ---------------------------------------------------------------------------
// Jump backpatching (official lcode.c:155-315)
// ---------------------------------------------------------------------------

func TestJumpPatchLists(t *testing.T) {
	c, fs, p := newTestFunc(t, 0)
	j1 := c.jump(fs) // pc0
	j2 := c.jump(fs) // pc1
	if j1 != 0 || j2 != 1 {
		t.Fatalf("jump positions = %d/%d; want 0/1", j1, j2)
	}
	if p.Code[0].SJ() != noJump || fs.getJump(0) != noJump {
		t.Errorf("unresolved jump: SJ=%d getJump=%d; want %d", p.Code[0].SJ(), fs.getJump(0), noJump)
	}
	// concat links j1's tail onto j2.
	c.concat(fs, &j1, j2)
	if got := fs.getJump(0); got != 1 {
		t.Errorf("getJump(0) after concat = %d; want 1", got)
	}
	// concat with NO_JUMP is a no-op; concat into an empty list adopts it.
	empty := noJump
	c.concat(fs, &empty, noJump)
	if empty != noJump {
		t.Errorf("concat(noJump) changed the list head to %d", empty)
	}
	c.concat(fs, &empty, j2)
	if empty != j2 {
		t.Errorf("concat into empty list = %d; want %d", empty, j2)
	}
	// Filler + patchToHere resolves both list nodes to the mark.
	c.codeABC(fs, bytecode.OpMove, 2, 1, 0) // pc2
	c.codeABC(fs, bytecode.OpMove, 3, 2, 0) // pc3
	target := fs.getLabel()
	if target != 4 || fs.lasttarget != 4 {
		t.Errorf("getLabel = %d (lasttarget %d); want 4", target, fs.lasttarget)
	}
	c.patchToHere(fs, j1)
	if got := fs.getJump(0); got != 4 {
		t.Errorf("getJump(0) after patchToHere = %d; want 4", got)
	}
	if got := fs.getJump(1); got != 4 {
		t.Errorf("getJump(1) after patchToHere = %d; want 4", got)
	}
	if want := 4 - (0 + 1); p.Code[0].SJ() != want {
		t.Errorf("Code[0].SJ = %d; want %d", p.Code[0].SJ(), want)
	}
	if want := 4 - (1 + 1); p.Code[1].SJ() != want {
		t.Errorf("Code[1].SJ = %d; want %d", p.Code[1].SJ(), want)
	}
	// fixJump round-trip at the sJ upper bound.
	j3 := c.jump(fs) // pc4
	c.fixJump(fs, j3, j3+1+(bytecode.MaxArgSJ-bytecode.OffsetSJ))
	if got := fs.getJump(j3); got != j3+1+(bytecode.MaxArgSJ-bytecode.OffsetSJ) {
		t.Errorf("getJump at upper bound = %d; want %d", got, j3+1+(bytecode.MaxArgSJ-bytecode.OffsetSJ))
	}
}

func TestFixJumpRangeError(t *testing.T) {
	t.Run("positive overflow", func(t *testing.T) {
		c, fs, _ := newTestFunc(t, 0)
		j := c.jump(fs) // pc0
		c.fixJump(fs, j, 1+(bytecode.MaxArgSJ-bytecode.OffsetSJ)+1)
		if c.err == nil || c.err.Error() != "1: control structure too long" {
			t.Errorf("err = %v; want the official message", c.err)
		}
	})
	t.Run("negative underflow", func(t *testing.T) {
		c, fs, _ := newTestFunc(t, 0)
		j := c.jump(fs)
		c.fixJump(fs, j, 1-bytecode.OffsetSJ-1) // offset -16777216
		if c.err == nil || !strings.Contains(c.err.Error(), "control structure too long") {
			t.Errorf("err = %v; want the official message", c.err)
		}
	})
	t.Run("exact bounds ok", func(t *testing.T) {
		c, fs, _ := newTestFunc(t, 0)
		j := c.jump(fs)
		c.fixJump(fs, j, 1+(bytecode.MaxArgSJ-bytecode.OffsetSJ))
		c.fixJump(fs, j, 1-bytecode.OffsetSJ)
		if c.err != nil {
			t.Errorf("boundary fixes failed: %v", c.err)
		}
	})
}

func TestPatchTestReg(t *testing.T) {
	c, fs, p := newTestFunc(t, 0)
	// TESTSET control demoted to TEST (reg == NO_REG).
	c.codeABCk(fs, bytecode.OpTestset, 1, 2, 0, 1) // pc0
	j := c.jump(fs)                                // pc1
	if c.patchTestReg(fs, j, noReg) != 1 {
		t.Fatal("patchTestReg on TESTSET returned 0")
	}
	if want := bytecode.NewABC(bytecode.OpTest, 2, 0, 0, 1); p.Code[0] != want {
		t.Errorf("demoted control = %s; want %s", fmtWord(p.Code[0]), fmtWord(want))
	}
	// TESTSET promoted: value lands in R[reg].
	c.codeABCk(fs, bytecode.OpTestset, 1, 2, 0, 1) // pc2
	j2 := c.jump(fs)                               // pc3
	if c.patchTestReg(fs, j2, 5) != 1 {
		t.Fatal("patchTestReg returned 0")
	}
	if want := bytecode.NewABC(bytecode.OpTestset, 5, 2, 0, 1); p.Code[2] != want {
		t.Errorf("promoted control = %s; want %s", fmtWord(p.Code[2]), fmtWord(want))
	}
	// reg == B → demote (the register already holds the value).
	c.codeABCk(fs, bytecode.OpTestset, 1, 2, 0, 1) // pc4
	j3 := c.jump(fs)                               // pc5
	if c.patchTestReg(fs, j3, 2) != 1 {
		t.Fatal("patchTestReg returned 0")
	}
	if want := bytecode.NewABC(bytecode.OpTest, 2, 0, 0, 1); p.Code[4] != want {
		t.Errorf("control = %s; want %s", fmtWord(p.Code[4]), fmtWord(want))
	}
	// LT control → 0, instruction untouched.
	c.codeABCk(fs, bytecode.OpLt, 1, 2, 0, 0) // pc6
	j4 := c.jump(fs)                          // pc7
	if c.patchTestReg(fs, j4, 3) != 0 {
		t.Error("patchTestReg on LT returned 1; want 0")
	}
	if p.Code[6].Opcode() != bytecode.OpLt {
		t.Error("LT control was modified")
	}
	// Bare JMP control (no preceding test) → 0.
	j5 := c.jump(fs) // pc8
	if c.patchTestReg(fs, j5, 1) != 0 {
		t.Error("patchTestReg on bare JMP returned 1; want 0")
	}
}

func TestRemoveValuesAndPatchListAux(t *testing.T) {
	t.Run("removeValues demotes the whole chain", func(t *testing.T) {
		c, fs, p := newTestFunc(t, 0)
		c.codeABCk(fs, bytecode.OpTestset, 1, 0, 0, 1) // pc0
		ja := c.jump(fs)                               // pc1
		c.codeABCk(fs, bytecode.OpTestset, 2, 0, 0, 0) // pc2
		jb := c.jump(fs)                               // pc3
		c.concat(fs, &ja, jb)
		c.removeValues(fs, ja)
		if p.Code[0].Opcode() != bytecode.OpTest || p.Code[2].Opcode() != bytecode.OpTest {
			t.Errorf("controls = %s / %s; want TEST", fmtWord(p.Code[0]), fmtWord(p.Code[2]))
		}
		if p.Code[1].Opcode() != bytecode.OpJmp || p.Code[3].Opcode() != bytecode.OpJmp {
			t.Error("jumps were modified")
		}
	})
	t.Run("patchListAux splits value/default targets", func(t *testing.T) {
		c, fs, p := newTestFunc(t, 0)
		c.codeABCk(fs, bytecode.OpTestset, 1, 0, 0, 1) // pc0
		ja := c.jump(fs)                               // pc1
		c.codeABCk(fs, bytecode.OpLt, 2, 3, 0, 0)      // pc2
		jb := c.jump(fs)                               // pc3
		c.concat(fs, &ja, jb)
		c.patchListAux(fs, ja, 10, 4, 20)
		if want := bytecode.NewABC(bytecode.OpTestset, 4, 0, 0, 1); p.Code[0] != want {
			t.Errorf("TESTSET control = %s; want %s", fmtWord(p.Code[0]), fmtWord(want))
		}
		if got := fs.getJump(ja); got != 10 {
			t.Errorf("value-test jump target = %d; want 10", got)
		}
		if p.Code[2].Opcode() != bytecode.OpLt {
			t.Error("LT control was modified")
		}
		if got := fs.getJump(jb); got != 20 {
			t.Errorf("default jump target = %d; want 20", got)
		}
	})
}

// ---------------------------------------------------------------------------
// Line info (official lcode.c:317-381 + ldebug.h)
// ---------------------------------------------------------------------------

func TestLineInfoEmission(t *testing.T) {
	c, fs, p := newTestFunc(t, 5) // previousline = 5
	c.line = 5
	c.codeABC(fs, bytecode.OpMove, 0, 1, 0) // delta 0
	c.line = 6
	c.codeABC(fs, bytecode.OpMove, 0, 1, 0) // delta 1
	c.line = 200
	c.codeABC(fs, bytecode.OpMove, 0, 1, 0) // delta 194 → absolute anchor
	c.line = 201
	c.codeABC(fs, bytecode.OpMove, 0, 1, 0) // delta 1 relative again
	c.line = 100
	c.codeABC(fs, bytecode.OpMove, 0, 1, 0) // delta -101 → relative (|d| < 128)
	want := []int8{0, 1, bytecode.AbslineInfoSentinel, 1, -101}
	if len(p.LineInfo) != len(want) {
		t.Fatalf("LineInfo = %v; want %v", p.LineInfo, want)
	}
	for i := range want {
		if p.LineInfo[i] != want[i] {
			t.Errorf("LineInfo[%d] = %d; want %d", i, p.LineInfo[i], want[i])
		}
	}
	if len(p.AbsLineInfo) != 1 || p.AbsLineInfo[0].Pc != 2 || p.AbsLineInfo[0].Line != 200 {
		t.Errorf("AbsLineInfo = %v; want [{2 200}]", p.AbsLineInfo)
	}
	if fs.previousline != 100 {
		t.Errorf("previousline = %d; want 100", fs.previousline)
	}
	// Every instruction resolves to its source line through Proto.LineAt
	// (the CMP-001 luaG_getfuncline equivalent walking compiler output).
	for pc, wantLine := range map[int]int{0: 5, 1: 6, 2: 200, 3: 201, 4: 100} {
		if got := p.LineAt(pc); got != wantLine {
			t.Errorf("LineAt(%d) = %d; want %d", pc, got, wantLine)
		}
	}
}

func TestLineInfoMaxIwthabsAnchor(t *testing.T) {
	// After MAXIWTHABS (128) instructions the line info must turn
	// absolute even when the line never changes (official savelineinfo).
	c, fs, p := newTestFunc(t, 10)
	c.line = 10
	for range 129 {
		c.codeABC(fs, bytecode.OpMove, 0, 1, 0)
	}
	if len(p.AbsLineInfo) != 1 || p.AbsLineInfo[0].Pc != 128 || p.AbsLineInfo[0].Line != 10 {
		t.Fatalf("AbsLineInfo = %v; want [{128 10}]", p.AbsLineInfo)
	}
	if p.LineInfo[128] != bytecode.AbslineInfoSentinel {
		t.Errorf("LineInfo[128] = %d; want the sentinel", p.LineInfo[128])
	}
	for i := range 128 {
		if p.LineInfo[i] != 0 {
			t.Fatalf("LineInfo[%d] = %d; want 0", i, p.LineInfo[i])
		}
	}
	if got := p.LineAt(128); got != 10 {
		t.Errorf("LineAt(128) = %d; want 10", got)
	}
}

func TestRemoveLastInstruction(t *testing.T) {
	t.Run("relative rollback", func(t *testing.T) {
		c, fs, p := newTestFunc(t, 5)
		c.line = 7
		c.codeABC(fs, bytecode.OpMove, 0, 1, 0) // delta 2
		c.removeLastInstruction()
		if len(p.Code) != 0 || len(p.LineInfo) != 0 {
			t.Fatalf("code/lineinfo not truncated: %d/%d", len(p.Code), len(p.LineInfo))
		}
		if fs.previousline != 5 {
			t.Errorf("previousline = %d; want 5 (rolled back)", fs.previousline)
		}
		c.line = 8
		c.codeABC(fs, bytecode.OpMove, 0, 1, 0) // delta 3 from the rolled-back line
		if len(p.LineInfo) != 1 || p.LineInfo[0] != 3 {
			t.Errorf("LineInfo = %v; want [3]", p.LineInfo)
		}
	})
	t.Run("absolute pops anchor and forces the next", func(t *testing.T) {
		c, fs, p := newTestFunc(t, 1)
		c.line = 300
		c.codeABC(fs, bytecode.OpMove, 0, 1, 0) // delta 299 → absolute
		if len(p.AbsLineInfo) != 1 {
			t.Fatalf("AbsLineInfo = %v; want one anchor", p.AbsLineInfo)
		}
		c.removeLastInstruction()
		if len(p.AbsLineInfo) != 0 {
			t.Errorf("AbsLineInfo = %v; want empty (popped)", p.AbsLineInfo)
		}
		if fs.iwthabs != maxIwthabs+1 {
			t.Errorf("iwthabs = %d; want %d (force next absolute)", fs.iwthabs, maxIwthabs+1)
		}
		c.line = 301
		c.codeABC(fs, bytecode.OpMove, 0, 1, 0) // small delta, still absolute
		if len(p.AbsLineInfo) != 1 || p.AbsLineInfo[0].Line != 301 {
			t.Errorf("AbsLineInfo = %v; want [{0 301}]", p.AbsLineInfo)
		}
	})
}

// ---------------------------------------------------------------------------
// luaK_finish post-pass (official lcode.c:1830-1885)
// ---------------------------------------------------------------------------

func TestLuaKFinishReturns(t *testing.T) {
	t.Run("vararg promotion and C field", func(t *testing.T) {
		c, fs, p := newTestFunc(t, 3)
		p.NumParams = 2
		c.setVararg(fs, 2)                          // pc0 VARARGPREP A=2
		c.ret(fs, 0, 0)                             // pc1 RETURN0
		c.ret(fs, 1, 1)                             // pc2 RETURN1
		c.ret(fs, 3, 2)                             // pc3 RETURN
		c.codeABC(fs, bytecode.OpTailcall, 0, 1, 0) // pc4 TAILCALL
		c.closeFunc()                               // pc5 final RETURN0 + finish
		want := []bytecode.Instruction{
			bytecode.NewABC(bytecode.OpVarargprep, 2, 0, 0, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 1, 3, 0), // RETURN0→RETURN, C=numparams+1
			bytecode.NewABC(bytecode.OpReturn, 1, 2, 3, 0), // RETURN1→RETURN
			bytecode.NewABC(bytecode.OpReturn, 3, 3, 3, 0), // RETURN C=numparams+1
			bytecode.NewABC(bytecode.OpTailcall, 0, 1, 3, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 1, 3, 0), // final, A=nvarStack=0
		}
		if len(p.Code) != len(want) {
			t.Fatalf("len(Code) = %d; want %d", len(p.Code), len(want))
		}
		for i := range want {
			if p.Code[i] != want[i] {
				t.Errorf("Code[%d] = %s; want %s", i, fmtWord(p.Code[i]), fmtWord(want[i]))
			}
		}
	})
	t.Run("needclose sets k", func(t *testing.T) {
		c, fs, p := newTestFunc(t, 3)
		fs.needclose = true
		c.ret(fs, 0, 0)                             // pc0 RETURN0
		c.codeABC(fs, bytecode.OpTailcall, 1, 2, 0) // pc1 TAILCALL
		c.closeFunc()                               // pc2 final RETURN0
		want := []bytecode.Instruction{
			bytecode.NewABC(bytecode.OpReturn, 0, 1, 0, 1), // promoted, k=1, C stays 0
			bytecode.NewABC(bytecode.OpTailcall, 1, 2, 0, 1),
			bytecode.NewABC(bytecode.OpReturn, 0, 1, 0, 1),
		}
		for i := range want {
			if p.Code[i] != want[i] {
				t.Errorf("Code[%d] = %s; want %s", i, fmtWord(p.Code[i]), fmtWord(want[i]))
			}
		}
	})
	t.Run("plain function keeps RETURN0", func(t *testing.T) {
		c, fs, p := newTestFunc(t, 3)
		c.ret(fs, 2, 0)
		c.closeFunc()
		if p.Code[0].Opcode() != bytecode.OpReturn0 {
			t.Errorf("Code[0] = %s; want RETURN0 (no promotion)", fmtWord(p.Code[0]))
		}
		if p.Code[1].Opcode() != bytecode.OpReturn0 {
			t.Errorf("final Code[1] = %s; want RETURN0", fmtWord(p.Code[1]))
		}
	})
}

func TestLuaKFinishJmpChains(t *testing.T) {
	c, fs, p := newTestFunc(t, 3)
	c.codeABC(fs, bytecode.OpMove, 0, 1, 0)    // pc0 filler
	j0 := c.codeSJ(fs, noJump)                 // pc1 JMP → pc3
	c.codeABC(fs, bytecode.OpMove, 0, 1, 0)    // pc2 filler
	j1 := c.codeSJ(fs, noJump)                 // pc3 JMP → pc4
	c.codeABC(fs, bytecode.OpLoadnil, 0, 0, 0) // pc4 target
	c.fixJump(fs, j0, 3)                       // sJ = 1
	c.fixJump(fs, j1, 4)                       // sJ = 0
	c.luaKFinish(fs)
	// finaltarget resolves the chain: pc1 must jump straight to pc4.
	if got := fs.getJump(j0); got != 4 {
		t.Errorf("chain head target = %d; want 4", got)
	}
	if want := 4 - (j0 + 1); p.Code[j0].SJ() != want {
		t.Errorf("chain head SJ = %d; want %d", p.Code[j0].SJ(), want)
	}
	if p.Code[j1].SJ() != 0 {
		t.Errorf("chain middle SJ = %d; want 0", p.Code[j1].SJ())
	}
}

func TestFinalTargetHopCap(t *testing.T) {
	// The official bound: 100 hops "avoid infinite loops" (lcode.c:1832).
	c, fs, _ := newTestFunc(t, 3)
	for range 150 {
		c.codeSJ(fs, noJump)
	}
	for i := range 149 {
		c.fixJump(fs, i, i+1) // chain JMP_i → JMP_{i+1}
	}
	c.luaKFinish(fs)
	// 100 hops from pc0 lands on pc100, which is still a JMP: the head is
	// re-aimed there (the official behavior for pathological chains).
	if got := fs.getJump(0); got != 100 {
		t.Errorf("capped chain target = %d; want 100", got)
	}
}

// ---------------------------------------------------------------------------
// Proto tree, blocks, locvars (official lparser.c)
// ---------------------------------------------------------------------------

func TestProtoTree(t *testing.T) {
	c := New("@t.lua")
	main := &bytecode.Proto{SourceName: "@t.lua"}
	c.openFunc(main, &BlockCnt{})

	ch0 := c.addProto()
	ch0.Linedefined, ch0.Lastlinedefined = 2, 4
	c.line = 2
	f0 := c.openFunc(ch0, &BlockCnt{})
	c.codeABC(f0, bytecode.OpMove, 0, 1, 0)
	c.closeFunc()

	ch1 := c.addProto()
	ch1.Linedefined, ch1.Lastlinedefined = 6, 8
	c.line = 6
	c.openFunc(ch1, &BlockCnt{})
	c.closeFunc()

	if len(main.P) != 2 || main.P[0] != ch0 || main.P[1] != ch1 {
		t.Fatalf("proto tree = %v", main.P)
	}
	if c.fs.f != main {
		t.Error("current FuncState did not return to main")
	}
	if len(ch0.Code) != 2 { // MOVE + final RETURN0
		t.Errorf("ch0 code len = %d; want 2", len(ch0.Code))
	}
	if len(ch1.Code) != 1 { // final RETURN0 only
		t.Errorf("ch1 code len = %d; want 1", len(ch1.Code))
	}
}

func TestLocVars(t *testing.T) {
	c, fs, p := newTestFunc(t, 0)
	va := c.newLocalVar("a")
	vb := c.newLocalVar("b")
	c.adjustLocalVars(2) // registers + debug info at pc 0
	if len(p.LocVars) != 2 {
		t.Fatalf("LocVars = %v; want 2 entries", p.LocVars)
	}
	for i, name := range []string{"a", "b"} {
		lv := p.LocVars[i]
		if lv.Name != name || lv.StartPc != 0 || lv.EndPc != 0 {
			t.Errorf("LocVars[%d] = %+v; want {%s 0 0}", i, lv, name)
		}
	}
	if fs.localVar(va).Ridx != 0 || fs.localVar(vb).Ridx != 1 {
		t.Errorf("Ridx = %d/%d; want 0/1", fs.localVar(va).Ridx, fs.localVar(vb).Ridx)
	}
	c.codeABC(fs, bytecode.OpMove, 0, 1, 0) // pc0
	fs.removeVars(0)                        // endpc = current pc = 1
	if p.LocVars[0].EndPc != 1 || p.LocVars[1].EndPc != 1 {
		t.Errorf("EndPc = %d/%d; want 1/1", p.LocVars[0].EndPc, p.LocVars[1].EndPc)
	}
	if fs.nactvar != 0 {
		t.Errorf("nactvar = %d; want 0", fs.nactvar)
	}
}

func TestLocVarsSkipConstFolded(t *testing.T) {
	// RDKCTC variables carry no debug info (official localdebuginfo).
	c, fs, p := newTestFunc(t, 0)
	c.newLocalVar("c")
	fs.localVar(0).Kind = RdkCtc
	c.adjustLocalVars(0) // excluded from scoping
	fs.nactvar++         // "but count it"
	if fs.localDebugInfo(0) != nil {
		t.Error("CTC variable has debug info; want nil")
	}
	fs.removeVars(0) // must skip the CTC entry without touching LocVars
	if len(p.LocVars) != 0 {
		t.Errorf("LocVars = %v; want empty", p.LocVars)
	}
	if fs.nactvar != 0 {
		t.Errorf("nactvar = %d; want 0", fs.nactvar)
	}
}

func TestLeaveBlockCloseAndBoundaries(t *testing.T) {
	t.Run("upvalue block emits CLOSE", func(t *testing.T) {
		c, fs, p := newTestFunc(t, 0)
		outer := fs.bl
		inner := &BlockCnt{}
		fs.enterBlock(inner, false)
		inner.Upval = true // as CMP-006 would set for captured locals
		c.leaveBlock()
		if want := bytecode.NewABC(bytecode.OpClose, 0, 0, 0, 0); p.Code[0] != want {
			t.Errorf("CLOSE word = %s; want %s", fmtWord(p.Code[0]), fmtWord(want))
		}
		if fs.bl != outer {
			t.Error("block chain not popped")
		}
		if fs.freereg != 0 {
			t.Errorf("freereg = %d; want 0 (reset to stklevel)", fs.freereg)
		}
	})
	t.Run("loop block resolves pending breaks", func(t *testing.T) {
		c, fs, _ := newTestFunc(t, 0)
		outer := fs.bl
		loop := &BlockCnt{}
		fs.enterBlock(loop, true)
		jp := c.jump(fs) // a pending 'break' JMP (breakstat records one)
		c.newGotoEntry("break", 3, jp)
		c.leaveBlock() // IsLoop -> createlabel("break") solves the goto
		if c.err != nil {
			t.Fatalf("err = %v; want nil", c.err)
		}
		if fs.bl != outer {
			t.Error("block chain not popped")
		}
		if len(c.gts) != 0 {
			t.Errorf("pending gotos not consumed: %d; want 0", len(c.gts))
		}
		// The break JMP now targets the pc where the loop block's break
		// label was created (createlabel marks getlabel() after the last
		// instruction of the block).
		if got := fs.getJump(jp); got != 1 {
			t.Errorf("break target = %d; want 1 (label pc)", got)
		}
		// The synthetic "break" label is truncated with the block
		// (labels list back to bl.FirstLabel).
		if len(c.labels) != 0 {
			t.Errorf("labels not truncated: %v; want empty", c.labels)
		}
	})
	t.Run("outermost block reports undefined gotos", func(t *testing.T) {
		c, fs, _ := newTestFunc(t, 0)
		jp := c.jump(fs)
		c.newGotoEntry("skip", 7, jp) // no label anywhere resolves it
		c.leaveBlock()                // outermost block -> undefgoto
		if c.err == nil || !strings.Contains(c.err.Error(), "no visible label 'skip' for <goto> at line 7") {
			t.Errorf("err = %v; want the undefgoto error", c.err)
		}
	})
	t.Run("break outside a loop is reported", func(t *testing.T) {
		c, fs, _ := newTestFunc(t, 0)
		jp := c.jump(fs)
		c.newGotoEntry("break", 4, jp) // never inside a loop block
		c.leaveBlock()
		if c.err == nil || !strings.Contains(c.err.Error(), "break outside loop at line 4") {
			t.Errorf("err = %v; want the break-outside-loop error", c.err)
		}
	})
}

// ---------------------------------------------------------------------------
// LOADNIL merge (official luaK_nil, lcode.c:132-153)
// ---------------------------------------------------------------------------

func TestLoadNilMerge(t *testing.T) {
	c, fs, p := newTestFunc(t, 0)
	c.loadNil(fs, 0, 1) // LOADNIL 0 0 (R0..R0)
	c.loadNil(fs, 1, 1) // merges: 'local a; local b' single opcode
	if len(p.Code) != 1 {
		t.Fatalf("len(Code) = %d; want 1 (merged)", len(p.Code))
	}
	if want := bytecode.NewABC(bytecode.OpLoadnil, 0, 1, 0, 0); p.Code[0] != want {
		t.Errorf("merged LOADNIL = %s; want %s", fmtWord(p.Code[0]), fmtWord(want))
	}
	// Disjoint range: no merge.
	c.loadNil(fs, 3, 1)
	if len(p.Code) != 2 {
		t.Fatalf("len(Code) = %d; want 2", len(p.Code))
	}
	if want := bytecode.NewABC(bytecode.OpLoadnil, 3, 0, 0, 0); p.Code[1] != want {
		t.Errorf("second LOADNIL = %s; want %s", fmtWord(p.Code[1]), fmtWord(want))
	}
	// A jump target between the instructions disables the merge
	// (previousinstruction guard).
	c2, fs2, p2 := newTestFunc(t, 0)
	c2.loadNil(fs2, 0, 1) // pc0
	fs2.getLabel()        // lasttarget = 1
	c2.loadNil(fs2, 1, 1) // must NOT merge with pc0
	if len(p2.Code) != 2 {
		t.Fatalf("len(Code) = %d; want 2 (target between)", len(p2.Code))
	}
	if want := bytecode.NewABC(bytecode.OpLoadnil, 1, 0, 0, 0); p2.Code[1] != want {
		t.Errorf("guarded LOADNIL = %s; want %s", fmtWord(p2.Code[1]), fmtWord(want))
	}
}

// ---------------------------------------------------------------------------
// Emitter golden through the disassembler
// ---------------------------------------------------------------------------

func TestEmitterGolden(t *testing.T) {
	// A synthetic child prototype exercising the CMP-003 emitters. Every
	// line is hand-derived from the official luac.c format rules (the
	// %-9s mnemonic field, the operand lists, the LOADK/LOADNIL/JMP/RETURN
	// comments — verified byte-exact in CMP-002) and from the official
	// emission semantics cited per instruction.
	c, fs, p := newTestFunc(t, 3)
	p.NumParams = 1
	p.Lastlinedefined = 9
	c.setVararg(fs, 1)         // VARARGPREP A=1
	c.loadInt(fs, 0, 42)       // LOADI 0 42
	ks := c.stringK(fs, "msg") // K[0]
	c.codeK(fs, 1, ks)         // LOADK 1 0 ; "msg"
	c.loadFloat(fs, 2, 2.5)    // K[1]; LOADK 2 1 ; 2.5
	c.loadNil(fs, 3, 1)        // LOADNIL 3 0 ; 1 out
	j := c.jump(fs)            // JMP (unresolved)
	c.codeABC(fs, bytecode.OpMove, 4, 3, 0)
	target := fs.getLabel()
	c.patchToHere(fs, j) // JMP → target
	c.closeFunc()        // final RETURN0 → RETURN (vararg, C=numparams+1)

	want := "\n" +
		"function <t.lua:3,9> (8 instructions)\n" +
		"1+ param, 2 slots, 0 upvalues, 0 locals, 2 constants, 0 functions\n" +
		"\t1\t[3]\tVARARGPREP\t1\n" +
		"\t2\t[3]\tLOADI    \t0 42\n" +
		"\t3\t[3]\tLOADK    \t1 0\t; \"msg\"\n" +
		"\t4\t[3]\tLOADK    \t2 1\t; 2.5\n" +
		"\t5\t[3]\tLOADNIL  \t3 0\t; 1 out\n" +
		"\t6\t[3]\tJMP      \t1\t; to 8\n" +
		"\t7\t[3]\tMOVE     \t4 3\n" +
		"\t8\t[3]\tRETURN   \t0 1 2\t; 0 out\n" +
		"constants (2) for <t.lua:3,9>:\n" +
		"\t0\tS\t\"msg\"\n" +
		"\t1\tF\t2.5\n" +
		"locals (0) for <t.lua:3,9>:\n" +
		"upvalues (0) for <t.lua:3,9>:\n"
	if got := bytecode.DisassembleString(p); got != want {
		t.Errorf("disassembly mismatch:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
	if target != 7 {
		t.Errorf("patch target = %d; want 7", target)
	}
}

// ---------------------------------------------------------------------------
// Error discipline
// ---------------------------------------------------------------------------

func TestErrorDiscipline(t *testing.T) {
	t.Run("first error wins", func(t *testing.T) {
		c, _, _ := newTestFunc(t, 0)
		c.fail("first")
		c.fail("second")
		if c.err.Error() != "1: first" {
			t.Errorf("err = %v; want the first error", c.err)
		}
	})
	t.Run("emitters are no-ops after error", func(t *testing.T) {
		c, fs, p := newTestFunc(t, 0)
		c.fail("boom")
		if pc := c.codeABC(fs, bytecode.OpMove, 0, 1, 0); pc != -1 {
			t.Errorf("code returned %d; want -1", pc)
		}
		if pc := c.jump(fs); pc != -1 {
			t.Errorf("jump returned %d; want -1", pc)
		}
		if k := c.stringK(fs, "s"); k != -1 {
			t.Errorf("stringK returned %d; want -1", k)
		}
		if k := c.intK(fs, 7); k != -1 {
			t.Errorf("intK returned %d; want -1", k)
		}
		if v := c.newLocalVar("x"); v != -1 {
			t.Errorf("newLocalVar returned %d; want -1", v)
		}
		if u := c.allocUpvalue(fs); u != nil {
			t.Errorf("allocUpvalue returned %v; want nil", u)
		}
		if len(p.Code) != 0 || len(p.K) != 0 {
			t.Error("emitters mutated the proto after the error")
		}
	})
	t.Run("NaN constant fails loudly", func(t *testing.T) {
		// Unreachable from source (the lexer produces no NaN literals and
		// constfolding refuses NaN results); the official luaH_newkey
		// raises "table index is NaN" — mirrored here.
		c, fs, p := newTestFunc(t, 0)
		k := c.numberK(fs, math.NaN())
		if k != -1 {
			t.Errorf("numberK(NaN) = %d; want -1", k)
		}
		if c.err == nil || !strings.Contains(c.err.Error(), "table index is NaN") {
			t.Errorf("err = %v; want the official message", c.err)
		}
		if len(p.K) != 0 {
			t.Error("NaN entry appended to the pool")
		}
	})
	t.Run("zero float alternative key", func(t *testing.T) {
		// numberK(0.0): the official key is q = 2^-52 (ik == 0 branch).
		c, fs, _ := newTestFunc(t, 0)
		k := c.numberK(fs, 0.0)
		if k != 0 || len(fs.f.K) != 1 {
			t.Fatalf("numberK(0.0) = %d, pool = %v", k, fs.f.K)
		}
		if fs.f.K[0].Kind() != value.KindFloat || fs.f.K[0].Float() != 0.0 {
			t.Errorf("pool[0] = %v; want float 0.0", fs.f.K[0])
		}
		// The stored value stays the original 0.0 (positive or negative).
		// -0.0: FltToInt succeeds (ik == 0) → the same alternative key q;
		// addk's tag+value check reuses the +0.0 entry because rawEqual
		// treats -0.0 == +0.0 (matches C).
		if k2 := c.numberK(fs, math.Copysign(0.0, -1)); k2 != 0 {
			t.Errorf("numberK(-0.0) = %d; want 0 (reused)", k2)
		}
	})
}
