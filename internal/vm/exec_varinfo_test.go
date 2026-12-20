package vm

// VM-002 error-message end-to-end tests: the varinfo name-resolution
// machinery (ldebug.c) and the non-function metamethod dispatch battery
// (task row docs/TASKS.md VM-002).
//
// Goldens (official Lua 5.4.9, reference source read verbatim):
//   - varinfo (ldebug.c:735-745): getupvalname first (upvalue cell
//     match — pinned in exec_table_test.go's GETTABUP/SETTABUP cases),
//     then instack (ldebug.c:691-698: upward scan of [base, ci->top),
//     pointer identity), then getobjname (ldebug.c:600-618:
//     basicgetobjname + the table-access switch). formatvarinfo
//     (ldebug.c:720-726): " (kind 'name')", empty when kind == NULL.
//   - getobjname's switch (ldebug.c:604-617): GETTABUP -> kname(C) +
//     isEnv(isup=1) ("_ENV" upvalue -> "global"); GETTABLE -> rname(C) +
//     isEnv(0); GETI -> ("field", "integer index") hardcoded; GETFIELD
//     -> kname(C) + isEnv(0); SELF -> rkname + "method".
//   - rname (ldebug.c:551-556): the key register's name survives ONLY
//     when it is a constant — anything else (a local, an unnamed write)
//     becomes "?" (probe: local k; t[k] -> "(field '?')").
//   - isEnv (ldebug.c:578-593): the indexed table's name is checked
//     against "_ENV" -> "global", else "field".
//   - findsetreg (ldebug.c:436-478): scans [0, lastpc) with the MMMode
//     lastpc-- exclusion (the paired arithmetic instruction never wrote
//     its result) and the jmptarget filter (filterpc, ldebug.c:420-430:
//     a write inside a conditional region — skipped over by a JMP —
//     cannot be named). basicgetobjname (ldebug.c:494-527): local
//     declaration first (luaF_getlocalname counts ACTIVE locvars), else
//     the writer instruction: MOVE (b < a only), GETUPVAL, LOADK, LOADKX.
//   - kname (ldebug.c:482-492): a string constant is named
//     ("constant", content); anything else -> kind NULL (no suffix).
//   - currentpc = the erroring instruction index (golua54's SavedPc);
//     go-side instack uses object-pointer identity for reference kinds
//     and value equality for immediates (documented divergences: an
//     earlier equal slot may shadow the blamed one; NaN immediates never
//     match — the official pointer scan does). The table-access sites
//     (finishget/finishset/objlen) thread the blamed register instead
//     (varInfoReg — the official blames the caller's vRB(i)/s2v(RA(i))
//     pointer exactly, lvm.c:1282/1338; CONF-001 big.lua:47), so the scan
//     survives only at the arithmetic/concat/callerr/toInt sites,
//     probe-verified to parity against the official binary.
//   - tointerror (ldebug.c): "number" + varinfo(p2) + " has no integer
//     representation" — probe-verified: "number (local 't') has no
//     integer representation" (the number value itself is NOT printed).
//   - callerror event naming (funcnamefromcode, ldebug.c:620-680): the
//     metamethod name comes from the CURRENT INSTRUCTION, not from the
//     lookup that found the metamethod — probe-verified: LE falling back
//     to __lt reports "(metamethod 'le')". VM-007: every dead end (the
//     metamethod value itself being called through any opcode) now flows
//     through runtime.callError + this namer, so the instruction-event
//     naming is the only naming path left.
//
// Probe-verified callerror goldens: __add=5 -> "(metamethod 'add')",
// __len="s" -> "attempt to call a string value (metamethod 'len')",
// __unm=5 -> 'unm', __eq=5 -> 'eq', __lt=5 -> 'lt', LE fallback -> 'le',
// __name="widget" -> "attempt to call a widget value (metamethod 'add')".

import (
	"testing"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

func TestExecVarinfoE2E(t *testing.T) {
	t.Run("local variable name", func(t *testing.T) {
		tv, _ := newTable()
		k := []value.Value{}
		i0 := loadK(&k, 0, tv)           // pc0: R0 = table
		i1 := loadK(&k, 1, value.Int(1)) // pc1: R1 = 1
		p := execProtoK(4, k, i0, i1,
			bytecode.NewABC(bytecode.OpBand, 0, 0, 1, 0),        // pc2: fails
			bytecode.NewABC(bytecode.OpMmBin, 0, 1, tmsBand, 0), // pc3
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		p.LocVars = []bytecode.LocVar{{Name: "y", StartPc: 0, EndPc: 99}}
		wantLuaErr(t, runExecErr(t, runtime.NewState(), p, nil, 1),
			"[string \"\"]:-1: attempt to perform bitwise operation on a table value (local 'y')")
	})

	t.Run("constant name (and the MMMode exclusion)", func(t *testing.T) {
		// PHASE-4 BOUNDARY: golua54 has no string metatable yet (the
		// string library installs it — Phase 8); the official binary
		// reports "attempt to add a 'string' with a 'string'" (probe-
		// verified) via the string metatable's C arithmetic metamethods
		// (lstrlib.c:277-294, trymt/arith — which also coerce numeric
		// strings, "1"+1 == 2). golua54 falls through to opinterror
		// instead. The varinfo machinery is identical. findsetreg
		// excludes the paired ADD (MMMode lastpc--) and finds the LOADK
		// writer at pc0 instead.
		k := []value.Value{}
		i0 := loadK(&k, 0, value.Str("s")) // pc0
		i1 := loadK(&k, 1, value.Str("t")) // pc1
		p := execProtoK(4, k, i0, i1,
			bytecode.NewABC(bytecode.OpAdd, 0, 0, 1, 0),        // pc2: fails
			bytecode.NewABC(bytecode.OpMmBin, 0, 1, tmsAdd, 0), // pc3
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		wantLuaErr(t, runExecErr(t, runtime.NewState(), p, nil, 1),
			"[string \"\"]:-1: attempt to perform arithmetic on a string value (constant 's')")
	})

	t.Run("field name via GETFIELD", func(t *testing.T) {
		tv, _ := newTable() // empty: "x" misses -> R0 = nil
		k := []value.Value{value.Str("x")}
		i1 := loadK(&k, 1, tv)           // pc0
		i2 := loadK(&k, 2, value.Int(1)) // pc2
		p := execProtoK(4, k, i1,
			bytecode.NewABC(bytecode.OpGetfield, 0, 1, 0, 0), // pc1: R0 = nil
			i2, // pc2: R2 = 1
			bytecode.NewABC(bytecode.OpAdd, 2, 0, 2, 0),        // pc3: fails
			bytecode.NewABC(bytecode.OpMmBin, 0, 2, tmsAdd, 0), // pc4
			bytecode.NewABC(bytecode.OpReturn, 2, 2, 0, 0))
		wantLuaErr(t, runExecErr(t, runtime.NewState(), p, nil, 1),
			"[string \"\"]:-1: attempt to perform arithmetic on a nil value (field 'x')")
	})

	t.Run("integer index field name via GETI", func(t *testing.T) {
		tv, _ := newTable()
		k := []value.Value{}
		i1 := loadK(&k, 1, tv)           // pc0
		i2 := loadK(&k, 2, value.Int(1)) // pc2
		p := execProtoK(4, k, i1,
			bytecode.NewABC(bytecode.OpGeti, 0, 1, 3, 0), // pc1: R0 = nil
			i2, // pc2
			bytecode.NewABC(bytecode.OpAdd, 2, 0, 2, 0),        // pc3
			bytecode.NewABC(bytecode.OpMmBin, 0, 2, tmsAdd, 0), // pc4
			bytecode.NewABC(bytecode.OpReturn, 2, 2, 0, 0))
		wantLuaErr(t, runExecErr(t, runtime.NewState(), p, nil, 1),
			"[string \"\"]:-1: attempt to perform arithmetic on a nil value (field 'integer index')")
	})

	t.Run("question-mark field name for a local key register", func(t *testing.T) {
		// rname forces "?" when the key register's name is not a
		// constant — here the key is the local 'k' (probe-verified).
		tv, _ := newTable()
		k := []value.Value{}
		i0 := loadK(&k, 0, value.Str("x")) // pc0: R0 = key (local 'k')
		i1 := loadK(&k, 1, tv)             // pc1: R1 = table
		i3 := loadK(&k, 3, value.Int(1))   // pc3
		p := execProtoK(4, k, i0, i1,
			bytecode.NewABC(bytecode.OpGettable, 2, 1, 0, 0), // pc2: R2 = nil
			i3, // pc3: R3 = 1
			bytecode.NewABC(bytecode.OpAdd, 3, 2, 3, 0),        // pc4: fails
			bytecode.NewABC(bytecode.OpMmBin, 2, 3, tmsAdd, 0), // pc5
			bytecode.NewABC(bytecode.OpReturn, 3, 2, 0, 0))
		p.LocVars = []bytecode.LocVar{{Name: "k", StartPc: 0, EndPc: 99}}
		wantLuaErr(t, runExecErr(t, runtime.NewState(), p, nil, 1),
			"[string \"\"]:-1: attempt to perform arithmetic on a nil value (field '?')")
	})

	t.Run("constant field name via GETTABLE", func(t *testing.T) {
		// The compiler emits GETFIELD for literal string keys; a
		// hand-built GETTABLE over a LOADK'd string key still names the
		// field (rname keeps the constant name).
		tv, _ := newTable()
		k := []value.Value{}
		i2 := loadK(&k, 2, value.Str("x")) // pc0: R2 = "x"
		i1 := loadK(&k, 1, tv)             // pc1: R1 = table
		i3 := loadK(&k, 3, value.Int(1))   // pc3
		p := execProtoK(4, k, i2, i1,
			bytecode.NewABC(bytecode.OpGettable, 0, 1, 2, 0), // pc2: R0 = nil
			i3, // pc3: R3 = 1
			bytecode.NewABC(bytecode.OpAdd, 3, 0, 3, 0),        // pc4: fails
			bytecode.NewABC(bytecode.OpMmBin, 0, 3, tmsAdd, 0), // pc5
			bytecode.NewABC(bytecode.OpReturn, 3, 2, 0, 0))
		wantLuaErr(t, runExecErr(t, runtime.NewState(), p, nil, 1),
			"[string \"\"]:-1: attempt to perform arithmetic on a nil value (field 'x')")
	})

	t.Run("global name via the _ENV upvalue", func(t *testing.T) {
		// GETTABUP: kname(C) + isEnv(isup=1); the _ENV upvalue name maps
		// to "global" (probe: "(global 'undefined_x')").
		env, _ := newTable() // empty environment
		k := []value.Value{value.Str("undefined_x")}
		i1 := loadK(&k, 1, value.Int(1)) // pc1
		p := execProtoK(4, k,
			bytecode.NewABC(bytecode.OpGettabup, 0, 0, 0, 0), // pc0: R0 = nil
			i1, // pc1: R1 = 1
			bytecode.NewABC(bytecode.OpAdd, 2, 0, 1, 0),        // pc2: fails
			bytecode.NewABC(bytecode.OpMmBin, 0, 1, tmsAdd, 0), // pc3
			bytecode.NewABC(bytecode.OpReturn, 2, 2, 0, 0))
		p.Upvalues = []bytecode.Upvaldesc{{Name: "_ENV"}}
		ups := []*runtime.Upvalue{runtime.NewClosedUpvalue(env)}
		wantLuaErr(t, runExecErr(t, runtime.NewState(), p, ups, 1),
			"[string \"\"]:-1: attempt to perform arithmetic on a nil value (global 'undefined_x')")
	})

	t.Run("method name via SELF", func(t *testing.T) {
		// SELF's result feeds the arithmetic blame: rkname(C=0, k=1)
		// names the method constant -> "(method 'm')".
		inner, _ := newTable() // the "method" value (a table -> arithmetic blame)
		owner, otbl := newTable()
		if err := otbl.Set(value.Str("m"), inner); err != nil {
			t.Fatalf("seed: %v", err)
		}
		k := []value.Value{value.Str("m")}
		i2 := loadK(&k, 2, owner)        // pc0: R2 = owner
		i3 := loadK(&k, 3, value.Int(1)) // pc1: R3 = 1
		p := execProtoK(4, k, i2, i3,
			bytecode.NewABC(bytecode.OpSelf, 0, 2, 0, 1),       // pc2: R1=owner; R0=inner
			bytecode.NewABC(bytecode.OpAdd, 3, 0, 3, 0),        // pc3: fails
			bytecode.NewABC(bytecode.OpMmBin, 0, 3, tmsAdd, 0), // pc4
			bytecode.NewABC(bytecode.OpReturn, 3, 2, 0, 0))
		wantLuaErr(t, runExecErr(t, runtime.NewState(), p, nil, 1),
			"[string \"\"]:-1: attempt to perform arithmetic on a table value (method 'm')")
	})

	t.Run("NEWTABLE writes carry no name", func(t *testing.T) {
		k := []value.Value{}
		i1 := loadK(&k, 1, value.Int(1)) // pc2
		p := execProtoK(4, k,
			bytecode.NewABC(bytecode.OpNewtable, 0, 0, 0, 0), // pc0: R0 = {}
			bytecode.NewAx(bytecode.OpExtraarg, 0),           // pc1
			i1,                                               // pc2: R1 = 1
			bytecode.NewABC(bytecode.OpBand, 0, 0, 1, 0),        // pc3: fails
			bytecode.NewABC(bytecode.OpMmBin, 0, 1, tmsBand, 0), // pc4
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		wantLuaErr(t, runExecErr(t, runtime.NewState(), p, nil, 1),
			"[string \"\"]:-1: attempt to perform bitwise operation on a table value")
	})

	t.Run("LOADNIL writes carry no name", func(t *testing.T) {
		k := []value.Value{}
		i1 := loadK(&k, 1, value.Int(1)) // pc1
		p := execProtoK(4, k,
			bytecode.NewABC(bytecode.OpLoadnil, 0, 0, 0, 0), // pc0: R0 = nil
			i1, // pc1: R1 = 1
			bytecode.NewABC(bytecode.OpAdd, 2, 0, 1, 0),        // pc2: fails
			bytecode.NewABC(bytecode.OpMmBin, 0, 1, tmsAdd, 0), // pc3
			bytecode.NewABC(bytecode.OpReturn, 2, 2, 0, 0))
		wantLuaErr(t, runExecErr(t, runtime.NewState(), p, nil, 1),
			"[string \"\"]:-1: attempt to perform arithmetic on a nil value")
	})

	t.Run("tointerror names the local", func(t *testing.T) {
		// "number" + varinfo(p2) + " has no integer representation"
		// (probe-verified; the number value itself is not printed).
		k := []value.Value{}
		i0 := loadK(&k, 0, value.Float(5.5)) // pc0
		i1 := loadK(&k, 1, value.Int(1))     // pc1
		p := execProtoK(4, k, i0, i1,
			bytecode.NewABC(bytecode.OpBand, 0, 0, 1, 0),        // pc2: fails
			bytecode.NewABC(bytecode.OpMmBin, 0, 1, tmsBand, 0), // pc3
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		p.LocVars = []bytecode.LocVar{{Name: "t", StartPc: 0, EndPc: 99}}
		wantLuaErr(t, runExecErr(t, runtime.NewState(), p, nil, 1),
			"[string \"\"]:-1: number (local 't') has no integer representation")
	})

	t.Run("tointerror without a name", func(t *testing.T) {
		k := []value.Value{}
		i0 := loadK(&k, 0, value.Float(5.5))
		i1 := loadK(&k, 1, value.Int(1))
		p := execProtoK(4, k, i0, i1,
			bytecode.NewABC(bytecode.OpBand, 0, 0, 1, 0),
			bytecode.NewABC(bytecode.OpMmBin, 0, 1, tmsBand, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		wantLuaErr(t, runExecErr(t, runtime.NewState(), p, nil, 1),
			"[string \"\"]:-1: number has no integer representation")
	})

	t.Run("writes skipped by a jump get no name", func(t *testing.T) {
		// Same shape as "field name via GETFIELD" but a leading JMP
		// (sJ=2, landing at pc3) skips the GETFIELD: findsetreg's
		// jmptarget filter (filterpc) rejects the write, so the suffix
		// disappears and the bare message remains.
		tv, _ := newTable()
		k := []value.Value{value.Str("x")}
		i1 := loadK(&k, 1, tv)           // pc1 (skipped)
		i2 := loadK(&k, 2, value.Int(1)) // pc3
		p := execProtoK(4, k,
			bytecode.NewSJ(bytecode.OpJmp, 2), // pc0: lands at 3
			i1,                                // pc1: skipped
			bytecode.NewABC(bytecode.OpGetfield, 0, 1, 0, 0), // pc2: skipped
			i2, // pc3: R2 = 1
			bytecode.NewABC(bytecode.OpAdd, 2, 0, 2, 0),        // pc4: R0 is nil
			bytecode.NewABC(bytecode.OpMmBin, 0, 2, tmsAdd, 0), // pc5
			bytecode.NewABC(bytecode.OpReturn, 2, 2, 0, 0))
		wantLuaErr(t, runExecErr(t, runtime.NewState(), p, nil, 1),
			"[string \"\"]:-1: attempt to perform arithmetic on a nil value")
	})

	// --- blamed-register threading (CONF-001) --------------------------------
	// The table-access sites thread the blamed operand's register index
	// instead of scanning: the official luaV_finishget/finishset/objlen
	// raise on the CALLER'S pointer (GETTABLE/GETI/GETFIELD/SELF: vRB(i),
	// lvm.c:1282/1296/1310/1399; SET family: s2v(RA(i)), lvm.c:1338/1352/
	// 1366), and varinfo's instack (ldebug.c:690-698) resolves that exact
	// slot by pointer identity. golua54's varInfo value scan lets an
	// earlier equal-valued slot shadow the blamed one — probed against the
	// official binary: "local a = nil; local t = nil; t[1]" -> official
	// "(local 't')", scan "(local 'a')"; "p/q" SETTABLE shape -> official
	// "(local 'q')" (big.lua:47 is the suite-level instance).

	t.Run("index typeerror names the blamed register, not the first equal slot", func(t *testing.T) {
		k := []value.Value{}
		p := execProtoK(4, k,
			bytecode.NewABC(bytecode.OpLoadnil, 0, 1, 0, 0),  // pc0: R0 = nil (a)
			bytecode.NewABC(bytecode.OpLoadnil, 1, 1, 0, 0),  // pc1: R1 = nil (t)
			loadK(&k, 2, value.Int(1)),                       // pc2: R2 = 1 (key)
			bytecode.NewABC(bytecode.OpGettable, 3, 1, 2, 0), // pc3: R3 = R1[R2]
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		p.LocVars = []bytecode.LocVar{
			{Name: "a", StartPc: 0, EndPc: 99},
			{Name: "t", StartPc: 0, EndPc: 99},
		}
		wantLuaErr(t, runExecErr(t, runtime.NewState(), p, nil, 1),
			"[string \"\"]:-1: attempt to index a nil value (local 't')")
	})

	t.Run("set typeerror names the blamed register", func(t *testing.T) {
		k := []value.Value{}
		p := execProtoK(4, k,
			bytecode.NewABC(bytecode.OpLoadnil, 0, 1, 0, 0),  // pc0: R0 = nil (p)
			bytecode.NewABC(bytecode.OpLoadnil, 1, 1, 0, 0),  // pc1: R1 = nil (q)
			loadK(&k, 2, value.Int(1)),                       // pc2: R2 = 1 (key)
			loadK(&k, 3, value.Int(5)),                       // pc3: R3 = 5 (value)
			bytecode.NewABC(bytecode.OpSettable, 1, 2, 3, 0), // pc4: R1[R2] := R3
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		p.LocVars = []bytecode.LocVar{
			{Name: "p", StartPc: 0, EndPc: 99},
			{Name: "q", StartPc: 0, EndPc: 99},
		}
		wantLuaErr(t, runExecErr(t, runtime.NewState(), p, nil, 1),
			"[string \"\"]:-1: attempt to index a nil value (local 'q')")
	})

	t.Run("index chain typeerror is bare", func(t *testing.T) {
		// Chain positions (loop > 0) blame the luaT_gettmbyobj-returned
		// pointer — a metatable-array slot (ltm.c:83), never a frame slot
		// or upvalue cell — so the official message carries no suffix
		// (probe: setmetatable({}, {__index = 5})[1] -> "attempt to index
		// a number value").
		tv, tbl := newTable()
		setMT(t, tbl, "__index", value.Int(5))
		k := []value.Value{}
		p := execProtoK(4, k,
			loadK(&k, 0, tv),                                 // pc0: R0 = {__index = 5}
			loadK(&k, 1, value.Int(1)),                       // pc1: R1 = 1 (key)
			bytecode.NewABC(bytecode.OpGettable, 2, 0, 1, 0), // pc2: R2 = R0[R1]
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		wantLuaErr(t, runExecErr(t, runtime.NewState(), p, nil, 1),
			"[string \"\"]:-1: attempt to index a number value")
	})
}

func TestExecTmNonFunction(t *testing.T) {
	// The callbinTM family's metamethod-call policy (VM-007): the official
	// callTMres feeds the metamethod value into the call machinery, which
	// follows tryfuncTM (ldo.c): a function is EXECUTED; a non-function
	// without __call raises "attempt to call a X value (metamethod 'Y')"
	// (runtime.callError named by the funcnamefromcode mirror); a
	// non-function WITH __call chains onto it (the original value becomes
	// the metamethod's first argument, probe p09). The callerror event
	// names the CURRENT INSTRUCTION (probe: the LE fallback reports 'le',
	// not 'lt').
	addCase := func(t *testing.T, addVal value.Value) error {
		t.Helper()
		tv, tbl := newTable()
		setMT(t, tbl, "__add", addVal)
		k := []value.Value{}
		i0 := loadK(&k, 0, tv)
		i1 := loadK(&k, 1, value.Int(1))
		p := execProtoK(4, k, i0, i1,
			bytecode.NewABC(bytecode.OpAdd, 2, 0, 1, 0), // fails
			bytecode.NewABC(bytecode.OpMmBin, 0, 1, tmsAdd, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		return runExecErr(t, runtime.NewState(), p, nil, 1)
	}

	t.Run("MMBIN non-function __add (probe-verified)", func(t *testing.T) {
		wantLuaErr(t, addCase(t, value.Int(5)),
			"[string \"\"]:-1: attempt to call a number value (metamethod 'add')")
	})

	t.Run("__name renames the callerror type (probe-verified)", func(t *testing.T) {
		addVal, addTbl := newTable()
		setMT(t, addTbl, "__name", value.Str("widget"))
		wantLuaErr(t, addCase(t, addVal),
			"[string \"\"]:-1: attempt to call a widget value (metamethod 'add')")
	})

	t.Run("__call function chains onto the metamethod call (ldo.c:438)", func(t *testing.T) {
		// The non-function __add value is itself the thing being called: the
		// retry chain finds its __call and hands it the ORIGINAL value as the
		// first argument — __call(f, p1, p2) = (addVal, tv, 1) (probe p09).
		// The chain's result becomes the metamethod result: R0 = 42.
		var gotF, gotP1, gotP2 value.Value
		addVal, addTbl := newTable()
		setMTFn(t, addTbl, "__call", func(L *runtime.State) (int, error) {
			fIdx := L.Ci().Func
			gotF, gotP1, gotP2 = L.Get(fIdx+1), L.Get(fIdx+2), L.Get(fIdx+3)
			L.Push(value.Int(42))
			return 1, nil
		})
		tv, tbl := newTable()
		setMT(t, tbl, "__add", addVal)
		k := []value.Value{}
		i0 := loadK(&k, 0, tv)
		i1 := loadK(&k, 1, value.Int(1))
		p := execProtoK(4, k, i0, i1,
			bytecode.NewABC(bytecode.OpAdd, 2, 0, 1, 0), // fails: tv + 1
			bytecode.NewABC(bytecode.OpMmBin, 0, 1, tmsAdd, 0),
			bytecode.NewABC(bytecode.OpReturn, 2, 2, 0, 0)) // R2 = the TM result
		L := runtime.NewState()
		idx := runExec(t, L, p, nil, 1)
		wantInt(t, L, idx, 42)
		if !value.Equal(gotF, addVal) || !value.Equal(gotP1, tv) ||
			!value.Equal(gotP2, value.Int(1)) {
			t.Errorf("__call received (%v, %v, %v), want (f, p1, p2) (probe p09)",
				gotF, gotP1, gotP2)
		}
	})

	t.Run("__call non-function chains onto callerror", func(t *testing.T) {
		addVal, addTbl := newTable()
		setMT(t, addTbl, "__call", value.Int(7))
		wantLuaErr(t, addCase(t, addVal),
			"[string \"\"]:-1: attempt to call a number value (metamethod 'add')")
	})

	t.Run("cyclic __call hits the chain cap (runtime.maxCallChain)", func(t *testing.T) {
		// The official call machinery hangs on a cyclic __call (probes
		// p11/p11b: the official binary timed out — exit 124); golua54's
		// ResolveCallChain caps the walk at maxCallChain (call.go, KI-019)
		// and reports. newTable returns the same table as value + concrete
		// pointer, so __call = addVal closes the cycle.
		addVal, addTbl := newTable()
		setMT(t, addTbl, "__call", addVal)
		wantLuaErr(t, addCase(t, addVal),
			"[string \"\"]:-1: '__call' chain too long; possible loop")
	})

	t.Run("UNM non-function __unm (probe-verified)", func(t *testing.T) {
		tv, tbl := newTable()
		setMT(t, tbl, "__unm", value.Int(5))
		k := []value.Value{}
		i0 := loadK(&k, 0, tv)
		p := execProtoK(4, k, i0,
			bytecode.NewABC(bytecode.OpUnm, 0, 0, 0, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		wantLuaErr(t, runExecErr(t, runtime.NewState(), p, nil, 1),
			"[string \"\"]:-1: attempt to call a number value (metamethod 'unm')")
	})

	t.Run("LEN non-function __len (probe-verified)", func(t *testing.T) {
		tv, tbl := newTable()
		setMT(t, tbl, "__len", value.Str("s"))
		k := []value.Value{}
		i0 := loadK(&k, 0, tv)
		p := execProtoK(4, k, i0,
			bytecode.NewABC(bytecode.OpLen, 0, 0, 0, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		wantLuaErr(t, runExecErr(t, runtime.NewState(), p, nil, 1),
			"[string \"\"]:-1: attempt to call a string value (metamethod 'len')")
	})

	t.Run("EQ non-function __eq (probe-verified)", func(t *testing.T) {
		a1, at1 := newTable()
		setMT(t, at1, "__eq", value.Int(5))
		a2, _ := newTable() // distinct table: pointers differ
		wantLuaErr(t, runPreloadCondErr(t, eqCond(0, 1, 0), a1, a2),
			"[string \"\"]:-1: attempt to call a number value (metamethod 'eq')")
	})

	t.Run("EQ function __eq executes (equalobj, lvm.c:609-624)", func(t *testing.T) {
		// The metamethod receives (t1, t2) in lookup order; the condition is
		// !isfalse(result) (probe p05). k=1: docondjump's normal polarity
		// (taken <=> equalobj true, lvm.c:1107).
		var gotT1, gotT2 value.Value
		a1, at1 := newTable()
		setMTFn(t, at1, "__eq", func(L *runtime.State) (int, error) {
			fIdx := L.Ci().Func
			gotT1, gotT2 = L.Get(fIdx+1), L.Get(fIdx+2)
			L.Push(value.Bool(true))
			return 1, nil
		})
		a2, _ := newTable()
		runPreloadCond(t, eqCond(0, 1, 1), a1, a2, true)
		if !value.Equal(gotT1, a1) || !value.Equal(gotT2, a2) {
			t.Errorf("__eq received (%v, %v), want (t1, t2) (probe p05)", gotT1, gotT2)
		}
	})

	t.Run("LT non-function __lt (probe-verified)", func(t *testing.T) {
		a1, at1 := newTable()
		setMT(t, at1, "__lt", value.Int(5))
		a2, _ := newTable()
		wantLuaErr(t, runPreloadCondErr(t, orderCond(bytecode.OpLt, 0, 1, 0), a1, a2),
			"[string \"\"]:-1: attempt to call a number value (metamethod 'lt')")
	})

	t.Run("LE fallback to __lt names the instruction event (probe-verified)", func(t *testing.T) {
		// funcnamefromcode reads the CURRENT instruction (LE -> TM_LE),
		// so the fallback reports 'le' even though the metamethod found
		// is __lt (VM-007: this is the only naming path — runtime.callError
		// + the SavedPc namer).
		a1, at1 := newTable()
		setMT(t, at1, "__lt", value.Int(5))
		a2, _ := newTable()
		wantLuaErr(t, runPreloadCondErr(t, orderCond(bytecode.OpLe, 0, 1, 0), a1, a2),
			"[string \"\"]:-1: attempt to call a number value (metamethod 'le')")
	})
}

// TestCallExtraNamerMetamethodArms pins the funcnamefromcode mirror
// (callerr.go) DIRECTLY: a hand-built Lua frame whose SavedPc points at a
// crafted metamethod-site instruction. Every arm except the out-of-range
// MMBIN fall-through is also pinned end-to-end in this file; the direct
// call is the only way to observe the defensive branch — the exec handlers
// reject an out-of-range event as an illegal instruction before any
// metamethod call can run (exec_arith.go), so it is unreachable from
// bytecode. Goldens: the official suffix format " (kind 'name')"
// (formatvarinfo, ldebug.c) and the event's short name (getshrstr(tmname)
// + 2, ldebug.c:656).
func TestCallExtraNamerMetamethodArms(t *testing.T) {
	cases := []struct {
		name  string
		instr bytecode.Instruction
		want  string
	}{
		{"gettable names index", bytecode.NewABC(bytecode.OpGettable, 0, 0, 0, 0),
			" (metamethod 'index')"},
		{"self names index", bytecode.NewABC(bytecode.OpSelf, 0, 0, 0, 0),
			" (metamethod 'index')"},
		{"settable names newindex", bytecode.NewABC(bytecode.OpSettable, 0, 0, 0, 0),
			" (metamethod 'newindex')"},
		{"setfield names newindex", bytecode.NewABC(bytecode.OpSetfield, 0, 0, 0, 0),
			" (metamethod 'newindex')"},
		{"mmbin names the C event", bytecode.NewABC(bytecode.OpMmBin, 0, 1, tmsSub, 0),
			" (metamethod 'sub')"},
		{"mmbini names the C event", bytecode.NewABC(bytecode.OpMmBinI, 0, 0, tmsMul, 0),
			" (metamethod 'mul')"},
		{"mmbink names the C event", bytecode.NewABC(bytecode.OpMmBinK, 0, 1, tmsMod, 0),
			" (metamethod 'mod')"},
		{"unm", bytecode.NewABC(bytecode.OpUnm, 0, 0, 0, 0), " (metamethod 'unm')"},
		{"bnot", bytecode.NewABC(bytecode.OpBnot, 0, 0, 0, 0), " (metamethod 'bnot')"},
		{"len", bytecode.NewABC(bytecode.OpLen, 0, 0, 0, 0), " (metamethod 'len')"},
		{"concat", bytecode.NewABC(bytecode.OpConcat, 0, 2, 0, 0), " (metamethod 'concat')"},
		{"eq", bytecode.NewABC(bytecode.OpEq, 0, 1, 0, 1), " (metamethod 'eq')"},
		{"lti names lt", bytecode.NewABC(bytecode.OpLti, 0, 1, 0, 0), " (metamethod 'lt')"},
		{"lei names le", bytecode.NewABC(bytecode.OpLei, 0, 1, 0, 0), " (metamethod 'le')"},
		{"close", bytecode.NewABC(bytecode.OpClose, 0, 1, 0, 0), " (metamethod 'close')"},
		{"return names close", bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
			" (metamethod 'close')"},
		// Defensive divergence: an out-of-range event (hand-built only —
		// the official would index tmname[] out of bounds, UB) falls
		// through to the varinfo fallback, which resolves nothing for a
		// value no slot holds: the bare message.
		{"out-of-range mmbin falls through to varinfo",
			bytecode.NewABC(bytecode.OpMmBin, 0, 1, 300, 0), ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			k := []value.Value{}
			i0 := loadK(&k, 0, value.Int(1)) // pc0: R0 = 1 (no slot holds 7)
			p := execProtoK(2, k, i0, c.instr)
			L := runtime.NewState()
			idx := pushClosureWith(t, L, p, nil)
			ci, err := PrecallLua(L, idx, 1)
			if err != nil {
				t.Fatalf("PrecallLua: %v", err)
			}
			ci.SavedPc = 1 // stamp the metamethod-site instruction
			if got := callExtraNamer(L, ci, value.Int(7)); got != c.want {
				t.Errorf("namer = %q, want %q", got, c.want)
			}
		})
	}
}
