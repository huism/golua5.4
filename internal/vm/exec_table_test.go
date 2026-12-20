package vm

// VM-002 table opcode execution tests — GET family, NEWTABLE and the
// finishget/finishset chain machinery (task row docs/TASKS.md VM-002).
// The SET family and SELF live in exec_table_set_test.go.
//
// Goldens (official Lua 5.4.9, reference source read verbatim):
//   - opcode cases: lvm.c:1252-1401 (GETTABUP/GETTABLE/GETI/GETFIELD/
//     SETTABUP/SETTABLE/SETI/SETFIELD/NEWTABLE/SELF); fastget/fastgeti/
//     finishfastset semantics lvm.h:85-116 (fastget: a non-table t yields
//     slot=NULL and a miss; a table t yields the entry pointer, absent
//     entries count as empty).
//   - chain following: lvm.c:289-375 — finishget/finishset loop MAXTAGLOOP
//     (2000) times; a non-function metamethod chains (t = tm, then
//     fastget against it); a function metamethod is called; exhaustion
//     raises "'__index' chain too long; possible loop" /
//     "'__newindex' chain too long; possible loop"; the slot==NULL branch
//     (t not a table) raises typeerror(t, "index") — probe-verified:
//     __index=5 gives "attempt to index a number value", NOT a call error.
//   - key semantics: ltable.c normalization (integral floats become
//     integer keys; nil/NaN keys are rejected on write and simply miss on
//     read — probe: t[nil] reads nil); a nil VALUE write deletes the
//     entry (dead entry), matching the official nil-holding-entry rule.
//   - NEWTABLE (lvm.c:1359-1376): raises L->top to R[A]+1, consumes the
//     EXTRAARG word unconditionally (pc++), and pre-sizes via B/C
//     (+Ax*(MAXARG_C+1) when k). golua54 ignores the size hints (the
//     table package grows on demand — documented capacity-hint
//     approximation); the EXTRAARG word is still consumed and validated.
//
// METAMETHOD POLICY (VM-007): a FUNCTION metamethod EXECUTES — finishget
// runs callTMres(tm, t, key, res) under savestate, finishset runs
// callTM(tm, t, key, val) (its return value ignored). Non-function
// metamethod values chain through runtime.ResolveCallChain's tryfuncTM
// retry (ldo.c:438) and end in "attempt to call a X value (metamethod
// 'Y')" — pinned in exec_varinfo_test.go.
//
// PHASE-4 BOUNDARY (strings): golua54 has no string metatable yet (the
// string library installs it — Phase 8), so indexing a string reports
// "attempt to index a string value" where the official reaches the
// string library's __index. Divergent string cases are not pinned here.

import (
	"testing"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// wantTbl asserts a raw table entry: exact kind plus value.Equal content
// (Equal alone would not separate Int(7) from Float(7.0)).
func wantTbl(t *testing.T, tbl *table.Table, key, want value.Value) {
	t.Helper()
	got := tbl.Get(key)
	if got.Kind() != want.Kind() || !value.Equal(got, want) {
		t.Fatalf("table[%v] = %v (%v), want %v (%v)",
			key, got, got.Kind(), want, want.Kind())
	}
}

// tblXY is the standard fixture: a table holding "x" -> "y".
func tblXY(t *testing.T) (value.Value, *table.Table) {
	t.Helper()
	tv, tbl := newTable()
	if err := tbl.Set(value.Str("x"), value.Str("y")); err != nil {
		t.Fatalf("seed table: %v", err)
	}
	return tv, tbl
}

func TestExecNewTable(t *testing.T) {
	t.Run("creates an empty table", func(t *testing.T) {
		p := execProtoK(4, nil,
			bytecode.NewABC(bytecode.OpNewtable, 0, 0, 0, 0),
			bytecode.NewAx(bytecode.OpExtraarg, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		if tbl := wantTable(t, L, runExec(t, L, p, nil, 1)); tbl.Len() != 0 {
			t.Fatalf("new table Len = %d, want 0", tbl.Len())
		}
	})

	t.Run("raises top to R[A]+1 (RETURN B=0 returns it)", func(t *testing.T) {
		// Official (lvm.c:1372): L->top.p = ra + 1; RETURN with B=0
		// returns Top-ra results (lvm.c:1731-1734).
		p := execProtoK(4, nil,
			bytecode.NewABC(bytecode.OpNewtable, 0, 0, 0, 0),
			bytecode.NewAx(bytecode.OpExtraarg, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 0, 0, 0),
		)
		L := runtime.NewState()
		wantTable(t, L, runExec(t, L, p, nil, 1))
	})

	t.Run("size hints are ignored (capacity-hint approximation)", func(t *testing.T) {
		// k=1 + Ax=777 + B=3/C=5 pre-size the official table via
		// luaH_resize; golua54 ignores the hints but consumes Ax.
		p := execProtoK(4, nil,
			bytecode.NewABC(bytecode.OpNewtable, 0, 3, 5, 1),
			bytecode.NewAx(bytecode.OpExtraarg, 777),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		if tbl := wantTable(t, L, runExec(t, L, p, nil, 1)); tbl.Len() != 0 {
			t.Fatalf("hinted table Len = %d, want 0", tbl.Len())
		}
	})

	t.Run("A outside the frame window", func(t *testing.T) {
		p := execProtoK(4, nil,
			bytecode.NewABC(bytecode.OpNewtable, 4, 0, 0, 0),
			bytecode.NewAx(bytecode.OpExtraarg, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		err := runExecErr(t, L, p, nil, 1)
		wantIllegal(t, err, 0, "register A=4 outside frame window [0,4)")
	})

	t.Run("missing EXTRAARG word", func(t *testing.T) {
		// Mirrors the LOADKX boundary (exec_test.go): the following word
		// is mandatory (the official reads *pc unconditionally).
		p := execProtoK(4, nil,
			bytecode.NewABC(bytecode.OpNewtable, 0, 0, 0, 0),
		)
		L := runtime.NewState()
		err := runExecErr(t, L, p, nil, 1)
		wantIllegal(t, err, 0, "OP_NEWTABLE requires the following OP_EXTRAARG")
	})

	t.Run("wrong word after NEWTABLE", func(t *testing.T) {
		p := execProtoK(4, nil,
			bytecode.NewABC(bytecode.OpNewtable, 0, 0, 0, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		err := runExecErr(t, L, p, nil, 1)
		wantIllegal(t, err, 1, "expected OP_EXTRAARG after OP_NEWTABLE")
	})
}

func TestExecGetTable(t *testing.T) {
	// GETTABLE A B C: R[A] := R[B][R[C]] (lvm.c:1271-1288): an integer
	// key takes the fastgeti track, everything else fastget(luaH_get); a
	// hit stores directly, a miss falls into finishget.
	get := func(t *testing.T, tv, key value.Value, instr bytecode.Instruction) (int, *runtime.State) {
		t.Helper()
		k := []value.Value{}
		i0 := loadK(&k, 1, tv)
		i1 := loadK(&k, 2, key)
		p := execProtoK(4, k, i0, i1, instr,
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		L := runtime.NewState()
		return runExec(t, L, p, nil, 1), L
	}
	getErr := func(t *testing.T, tv, key value.Value, instr bytecode.Instruction) error {
		t.Helper()
		k := []value.Value{}
		i0 := loadK(&k, 1, tv)
		i1 := loadK(&k, 2, key)
		p := execProtoK(4, k, i0, i1, instr,
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		L := runtime.NewState()
		return runExecErr(t, L, p, nil, 1)
	}
	std := bytecode.NewABC(bytecode.OpGettable, 0, 1, 2, 0)

	t.Run("string key hit", func(t *testing.T) {
		tv, _ := tblXY(t)
		idx, L := get(t, tv, value.Str("x"), std)
		wantStr(t, L, idx, "y")
	})

	t.Run("integer key hit", func(t *testing.T) {
		tv, tbl := newTable()
		if err := tbl.Set(value.Int(1), value.Str("one")); err != nil {
			t.Fatalf("seed: %v", err)
		}
		idx, L := get(t, tv, value.Int(1), std)
		wantStr(t, L, idx, "one")
	})

	t.Run("integral float key normalizes to the integer entry", func(t *testing.T) {
		tv, tbl := newTable()
		if err := tbl.Set(value.Int(2), value.Str("two")); err != nil {
			t.Fatalf("seed: %v", err)
		}
		idx, L := get(t, tv, value.Float(2.0), std)
		wantStr(t, L, idx, "two")
	})

	t.Run("miss without metamethod yields nil", func(t *testing.T) {
		tv, _ := tblXY(t)
		idx, L := get(t, tv, value.Str("z"), std)
		wantNilValue(t, L, idx)
	})

	t.Run("nil key reads nil (probe: t[nil] is nil)", func(t *testing.T) {
		tv, _ := tblXY(t)
		idx, L := get(t, tv, value.Nil(), std)
		wantNilValue(t, L, idx)
	})

	t.Run("boolean key reads nil", func(t *testing.T) {
		tv, _ := tblXY(t)
		idx, L := get(t, tv, value.Bool(true), std)
		wantNilValue(t, L, idx)
	})

	t.Run("hit wins over the __index metamethod", func(t *testing.T) {
		tv, tbl := tblXY(t)
		setMTFn(t, tbl, "__index", func(L *runtime.State) (int, error) {
			t.Error("__index consulted on a raw hit")
			return 0, nil
		})
		idx, L := get(t, tv, value.Str("x"), std)
		wantStr(t, L, idx, "y")
	})

	t.Run("function __index executes (finishget, lvm.c:300-308)", func(t *testing.T) {
		// The TM receives the chain-position object t and the RAW key (probe
		// p03: same-as-base=true on every hop, raw keys incl. non-strings);
		// its single result lands in R[A] under a savestate (the official
		// Protect site, lvm.c:1282).
		var gotT, gotKey value.Value
		tv, tbl := tblXY(t)
		setMTFn(t, tbl, "__index", func(L *runtime.State) (int, error) {
			fIdx := L.Ci().Func // the metamethod's arguments sit above it
			gotT, gotKey = L.Get(fIdx+1), L.Get(fIdx+2)
			L.Push(value.Str("from-tm"))
			return 1, nil
		})
		idx, L := get(t, tv, value.Str("z"), std)
		wantStr(t, L, idx, "from-tm")
		if !value.Equal(gotT, tv) || !value.Equal(gotKey, value.Str("z")) {
			t.Errorf("__index received (%v, %v), want (t, key) (probe p03)", gotT, gotKey)
		}

		// Multiple results collapse to one (moveresults wanted=1, ldo.c:
		// 466-471; probe p03: the second result is dropped).
		tv2, tbl2 := newTable()
		setMTFn(t, tbl2, "__index", func(L *runtime.State) (int, error) {
			L.Push(value.Str("first"))
			L.Push(value.Str("second"))
			return 2, nil
		})
		idx2, L2 := get(t, tv2, value.Str("z"), std)
		wantStr(t, L2, idx2, "first")
	})

	t.Run("non-function __index chains (probe: __index=5)", func(t *testing.T) {
		// finishget: t=7 -> fastget misses and sets slot=NULL -> the
		// slot==NULL branch raises typeerror(7, "index").
		tv, tbl := tblXY(t)
		setMT(t, tbl, "__index", value.Int(7))
		wantLuaErr(t, getErr(t, tv, value.Str("z"), std),
			"[string \"\"]:-1: attempt to index a number value")
	})

	t.Run("__index nil counts as absent", func(t *testing.T) {
		tv, tbl := tblXY(t)
		setMT(t, tbl, "__index", value.Nil())
		idx, L := get(t, tv, value.Str("z"), std)
		wantNilValue(t, L, idx)
	})

	t.Run("non-table object raises the index typeerror", func(t *testing.T) {
		// finishget slot==NULL: gettmbyobj(5, TM_INDEX) -> none ->
		// typeerror(t, "index"). Preloaded registers carry no suffix
		// (LOADK of a number is not a nameable constant).
		wantLuaErr(t, getErr(t, value.Int(5), value.Str("x"), std),
			"[string \"\"]:-1: attempt to index a number value")
		wantLuaErr(t, getErr(t, value.Bool(false), value.Str("x"), std),
			"[string \"\"]:-1: attempt to index a boolean value")
		wantLuaErr(t, getErr(t, value.Nil(), value.Str("x"), std),
			"[string \"\"]:-1: attempt to index a nil value")
	})

	t.Run("register windows A/B/C", func(t *testing.T) {
		tv, _ := tblXY(t)
		k := []value.Value{}
		i0 := loadK(&k, 1, tv)
		i1 := loadK(&k, 2, value.Str("x"))
		cases := []struct {
			instr bytecode.Instruction
			want  string
		}{
			{bytecode.NewABC(bytecode.OpGettable, 4, 1, 2, 0), "register A=4 outside frame window [0,4)"},
			{bytecode.NewABC(bytecode.OpGettable, 0, 4, 2, 0), "register B=4 outside frame window [0,4)"},
			{bytecode.NewABC(bytecode.OpGettable, 0, 1, 4, 0), "register C=4 outside frame window [0,4)"},
		}
		for _, c := range cases {
			p := execProtoK(4, k, i0, i1, c.instr,
				bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
			L := runtime.NewState()
			wantIllegal(t, runExecErr(t, L, p, nil, 1), 2, c.want)
		}
	})
}

func TestExecGetI(t *testing.T) {
	// GETI A B C: R[A] := R[B][C] with C the RAW 0..255 integer key
	// (lvm.c:1290-1305); a miss synthesizes the integer key for
	// finishget. Negative keys cannot be encoded — the compiler uses
	// GETTABLE with a LOADK constant for them (t[-2] probe works via
	// that path, covered by TestExecGetTable's key cases).
	get := func(t *testing.T, tv value.Value, instr bytecode.Instruction) (int, *runtime.State) {
		t.Helper()
		k := []value.Value{}
		i0 := loadK(&k, 1, tv)
		p := execProtoK(4, k, i0, instr,
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		L := runtime.NewState()
		return runExec(t, L, p, nil, 1), L
	}
	getErr := func(t *testing.T, tv value.Value, instr bytecode.Instruction) error {
		t.Helper()
		k := []value.Value{}
		i0 := loadK(&k, 1, tv)
		p := execProtoK(4, k, i0, instr,
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		L := runtime.NewState()
		return runExecErr(t, L, p, nil, 1)
	}

	t.Run("integer key hit", func(t *testing.T) {
		tv, tbl := newTable()
		if err := tbl.Set(value.Int(1), value.Str("one")); err != nil {
			t.Fatalf("seed: %v", err)
		}
		idx, L := get(t, tv, bytecode.NewABC(bytecode.OpGeti, 0, 1, 1, 0))
		wantStr(t, L, idx, "one")
	})

	t.Run("key 0 hit (probe: t[0] works)", func(t *testing.T) {
		tv, tbl := newTable()
		if err := tbl.Set(value.Int(0), value.Int(7)); err != nil {
			t.Fatalf("seed: %v", err)
		}
		idx, L := get(t, tv, bytecode.NewABC(bytecode.OpGeti, 0, 1, 0, 0))
		wantInt(t, L, idx, 7)
	})

	t.Run("absent key yields nil", func(t *testing.T) {
		tv, _ := tblXY(t)
		idx, L := get(t, tv, bytecode.NewABC(bytecode.OpGeti, 0, 1, 0, 0))
		wantNilValue(t, L, idx)
	})

	t.Run("function __index executes (raw integer key)", func(t *testing.T) {
		// GETI synthesizes the raw integer key (setivalue(&key, c), lvm.c:
		// 1295) — the TM receives that exact Int (probe p03: raw keys).
		var gotKey value.Value
		tv, tbl := tblXY(t)
		setMTFn(t, tbl, "__index", func(L *runtime.State) (int, error) {
			gotKey = L.Get(L.Ci().Func + 2)
			L.Push(value.Int(99))
			return 1, nil
		})
		idx, L := get(t, tv, bytecode.NewABC(bytecode.OpGeti, 0, 1, 9, 0))
		wantInt(t, L, idx, 99)
		if !value.Equal(gotKey, value.Int(9)) {
			t.Errorf("__index key = %v (%v), want the raw integer 9", gotKey, gotKey.Kind())
		}
	})

	t.Run("non-table object raises the index typeerror", func(t *testing.T) {
		wantLuaErr(t, getErr(t, value.Int(5), bytecode.NewABC(bytecode.OpGeti, 0, 1, 1, 0)),
			"[string \"\"]:-1: attempt to index a number value")
	})

	t.Run("register windows A/B", func(t *testing.T) {
		tv, _ := tblXY(t)
		k := []value.Value{}
		i0 := loadK(&k, 1, tv)
		cases := []struct {
			instr bytecode.Instruction
			want  string
		}{
			{bytecode.NewABC(bytecode.OpGeti, 4, 1, 1, 0), "register A=4 outside frame window [0,4)"},
			{bytecode.NewABC(bytecode.OpGeti, 0, 4, 1, 0), "register B=4 outside frame window [0,4)"},
		}
		for _, c := range cases {
			p := execProtoK(4, k, i0, c.instr,
				bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
			L := runtime.NewState()
			wantIllegal(t, runExecErr(t, L, p, nil, 1), 1, c.want)
		}
	})
}

func TestExecGetField(t *testing.T) {
	// GETFIELD A B C: R[A] := R[B][K[C]] — K[C] must be a string
	// (lvm.c:1306-1318, tsvalue assert; the compiler only ever puts the
	// literal field name there).
	field := func(t *testing.T, tv value.Value, k []value.Value, c int) *bytecode.Proto {
		t.Helper()
		i0 := loadK(&k, 1, tv) // appends tv to k BEFORE execProtoK sees it
		p := execProtoK(4, k, i0,
			bytecode.NewABC(bytecode.OpGetfield, 0, 1, c, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		return p
	}
	runField := func(t *testing.T, p *bytecode.Proto) (int, *runtime.State) {
		t.Helper()
		L := runtime.NewState()
		return runExec(t, L, p, nil, 1), L
	}
	runFieldErr := func(t *testing.T, p *bytecode.Proto) error {
		t.Helper()
		L := runtime.NewState()
		return runExecErr(t, L, p, nil, 1)
	}

	t.Run("string constant key hit", func(t *testing.T) {
		tv, _ := tblXY(t)
		idx, L := runField(t, field(t, tv, []value.Value{value.Str("x")}, 0))
		wantStr(t, L, idx, "y")
	})

	t.Run("miss yields nil", func(t *testing.T) {
		tv, _ := tblXY(t)
		idx, L := runField(t, field(t, tv, []value.Value{value.Str("z")}, 0))
		wantNilValue(t, L, idx)
	})

	t.Run("function __index executes (string constant key)", func(t *testing.T) {
		var gotT, gotKey value.Value
		tv, tbl := tblXY(t)
		setMTFn(t, tbl, "__index", func(L *runtime.State) (int, error) {
			fIdx := L.Ci().Func
			gotT, gotKey = L.Get(fIdx+1), L.Get(fIdx+2)
			L.Push(value.Str("from-tm"))
			return 1, nil
		})
		idx, L := runField(t, field(t, tv, []value.Value{value.Str("z")}, 0))
		wantStr(t, L, idx, "from-tm")
		if !value.Equal(gotT, tv) || !value.Equal(gotKey, value.Str("z")) {
			t.Errorf("__index received (%v, %v), want (t, key) (probe p03)", gotT, gotKey)
		}
	})

	t.Run("constant index outside the pool", func(t *testing.T) {
		// Pool after the table load: {"x", tv} — C=3 is outside [0,2).
		// The fixture's GETFIELD sits at pc1 (the table load is pc0); the
		// suite-wide convention anchors structural errors at the offending
		// instruction's pc (cf. the window cases below and SETFIELD@2).
		tv, _ := tblXY(t)
		wantIllegal(t, runFieldErr(t, field(t, tv, []value.Value{value.Str("x")}, 3)),
			1, "constant index 3 outside constant pool [0,2)")
	})

	t.Run("constant key is not a string", func(t *testing.T) {
		tv, _ := tblXY(t)
		wantIllegal(t, runFieldErr(t, field(t, tv, []value.Value{value.Int(5)}, 0)),
			1, "constant index 0 is not a string")
	})

	t.Run("non-table object raises the index typeerror", func(t *testing.T) {
		wantLuaErr(t, runFieldErr(t, field(t, value.Int(5), []value.Value{value.Str("x")}, 0)),
			"[string \"\"]:-1: attempt to index a number value")
	})

	t.Run("register windows A/B", func(t *testing.T) {
		tv, _ := tblXY(t)
		k := []value.Value{value.Str("x")}
		i0 := loadK(&k, 1, tv) // k = {"x", tv}
		cases := []struct {
			instr bytecode.Instruction
			want  string
		}{
			{bytecode.NewABC(bytecode.OpGetfield, 4, 1, 0, 0), "register A=4 outside frame window [0,4)"},
			{bytecode.NewABC(bytecode.OpGetfield, 0, 4, 0, 0), "register B=4 outside frame window [0,4)"},
		}
		for _, c := range cases {
			p := execProtoK(4, k, i0, c.instr,
				bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
			L := runtime.NewState()
			wantIllegal(t, runExecErr(t, L, p, nil, 1), 1, c.want)
		}
	})
}

func TestExecGetTabup(t *testing.T) {
	// GETTABUP A B C: R[A] := UpValue[B][K[C]] — K[C] must be a string
	// (lvm.c:1258-1270). B is an upvalue index, checked against the
	// closure's upvalue set.
	pWith := func(t *testing.T, k []value.Value, instrs ...bytecode.Instruction) *bytecode.Proto {
		t.Helper()
		p := execProtoK(4, k, instrs...)
		p.Upvalues = []bytecode.Upvaldesc{{Name: "e"}}
		return p
	}
	runUp := func(t *testing.T, upval value.Value, p *bytecode.Proto) (int, *runtime.State) {
		t.Helper()
		L := runtime.NewState()
		ups := []*runtime.Upvalue{runtime.NewClosedUpvalue(upval)}
		return runExec(t, L, p, ups, 1), L
	}
	runUpErr := func(t *testing.T, upval value.Value, p *bytecode.Proto) error {
		t.Helper()
		L := runtime.NewState()
		ups := []*runtime.Upvalue{runtime.NewClosedUpvalue(upval)}
		return runExecErr(t, L, p, ups, 1)
	}
	std := bytecode.NewABC(bytecode.OpGettabup, 0, 0, 0, 0)
	ret := bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0)

	t.Run("upvalue table hit", func(t *testing.T) {
		tv, _ := tblXY(t)
		k := []value.Value{value.Str("x")}
		idx, L := runUp(t, tv, pWith(t, k, std, ret))
		wantStr(t, L, idx, "y")
	})

	t.Run("hit wins over the __index metamethod", func(t *testing.T) {
		tv, tbl := tblXY(t)
		setMTFn(t, tbl, "__index", func(L *runtime.State) (int, error) {
			t.Error("__index consulted on a raw hit")
			return 0, nil
		})
		k := []value.Value{value.Str("x")}
		idx, L := runUp(t, tv, pWith(t, k, std, ret))
		wantStr(t, L, idx, "y")
	})

	t.Run("miss without metamethod yields nil", func(t *testing.T) {
		tv, _ := tblXY(t)
		k := []value.Value{value.Str("z")}
		idx, L := runUp(t, tv, pWith(t, k, std, ret))
		wantNilValue(t, L, idx)
	})

	t.Run("function __index executes (upvalue object)", func(t *testing.T) {
		// GETTABUP operates directly on the upvalue object; finishget
		// passes it as t (probe p15: _ENV-metatable forms work the same).
		var gotT value.Value
		tv, tbl := tblXY(t)
		setMTFn(t, tbl, "__index", func(L *runtime.State) (int, error) {
			gotT = L.Get(L.Ci().Func + 1)
			L.Push(value.Str("from-tm"))
			return 1, nil
		})
		k := []value.Value{value.Str("z")}
		idx, L := runUp(t, tv, pWith(t, k, std, ret))
		wantStr(t, L, idx, "from-tm")
		if !value.Equal(gotT, tv) {
			t.Errorf("__index t = %v (%v), want the upvalue table", gotT, gotT.Kind())
		}
	})

	t.Run("non-table upvalue raises the index typeerror with the upvalue name", func(t *testing.T) {
		// finishget slot==NULL -> typeerror(5, "index"); varinfo ->
		// getupvalname matches the upvalue cell -> "(upvalue 'e')"
		// (probe-verified against the reference binary).
		k := []value.Value{value.Str("x")}
		wantLuaErr(t, runUpErr(t, value.Int(5), pWith(t, k, std, ret)),
			"[string \"\"]:-1: attempt to index a number value (upvalue 'e')")
	})

	t.Run("upvalue index outside the upvalue set", func(t *testing.T) {
		tv, _ := tblXY(t)
		k := []value.Value{value.Str("x")}
		p := pWith(t, k, bytecode.NewABC(bytecode.OpGettabup, 0, 1, 0, 0), ret)
		wantIllegal(t, runUpErr(t, tv, p), 0, "upvalue index 1 outside upvalue set [0,1)")
	})

	t.Run("constant key outside the pool / not a string", func(t *testing.T) {
		tv, _ := tblXY(t)
		k1 := []value.Value{value.Str("x")}
		wantIllegal(t, runUpErr(t, tv, pWith(t, k1,
			bytecode.NewABC(bytecode.OpGettabup, 0, 0, 3, 0), ret)),
			0, "constant index 3 outside constant pool [0,1)")
		k2 := []value.Value{value.Int(5)}
		wantIllegal(t, runUpErr(t, tv, pWith(t, k2,
			bytecode.NewABC(bytecode.OpGettabup, 0, 0, 0, 0), ret)),
			0, "constant index 0 is not a string")
	})

	t.Run("register window A", func(t *testing.T) {
		tv, _ := tblXY(t)
		k := []value.Value{value.Str("x")}
		wantIllegal(t, runUpErr(t, tv, pWith(t, k,
			bytecode.NewABC(bytecode.OpGettabup, 4, 0, 0, 0), ret)),
			0, "register A=4 outside frame window [0,4)")
	})
}

func TestExecTableChains(t *testing.T) {
	// finishget chain following (lvm.c:289-330): a non-function
	// metamethod becomes the new t and is fastget-ed against; the loop
	// ends after MAXTAGLOOP (2000) iterations.
	getX := func(t *testing.T, p *bytecode.Proto) (int, *runtime.State) {
		t.Helper()
		L := runtime.NewState()
		return runExec(t, L, p, nil, 1), L
	}
	getXErr := func(t *testing.T, p *bytecode.Proto) error {
		t.Helper()
		L := runtime.NewState()
		return runExecErr(t, L, p, nil, 1)
	}

	t.Run("__index chain reaches a table hit", func(t *testing.T) {
		tv, tbl := newTable()
		uu, utbl := newTable()
		if err := utbl.Set(value.Str("x"), value.Str("chain")); err != nil {
			t.Fatalf("seed: %v", err)
		}
		setMT(t, tbl, "__index", uu)
		k := []value.Value{}
		i0 := loadK(&k, 1, tv)
		i1 := loadK(&k, 2, value.Str("x"))
		p := execProtoK(4, k, i0, i1,
			bytecode.NewABC(bytecode.OpGettable, 0, 1, 2, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		idx, L := getX(t, p)
		wantStr(t, L, idx, "chain")
	})

	t.Run("__index chain follows through intermediate tables", func(t *testing.T) {
		tv, tbl := newTable()
		uu, utbl := newTable()
		vv, vtbl := newTable()
		if err := vtbl.Set(value.Str("x"), value.Str("deep")); err != nil {
			t.Fatalf("seed: %v", err)
		}
		setMT(t, utbl, "__index", vv)
		setMT(t, tbl, "__index", uu)
		k := []value.Value{}
		i0 := loadK(&k, 1, tv)
		i1 := loadK(&k, 2, value.Str("x"))
		p := execProtoK(4, k, i0, i1,
			bytecode.NewABC(bytecode.OpGettable, 0, 1, 2, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		idx, L := getX(t, p)
		wantStr(t, L, idx, "deep")
	})

	t.Run("chain ending at a non-table raises the index typeerror", func(t *testing.T) {
		// t.__index=u, u.__index=7, key absent everywhere: the chain
		// reaches 7, fastget sets slot=NULL, typeerror(7, "index").
		tv, tbl := newTable()
		uu, utbl := newTable()
		setMT(t, utbl, "__index", value.Int(7))
		setMT(t, tbl, "__index", uu)
		k := []value.Value{}
		i0 := loadK(&k, 1, tv)
		i1 := loadK(&k, 2, value.Str("x"))
		p := execProtoK(4, k, i0, i1,
			bytecode.NewABC(bytecode.OpGettable, 0, 1, 2, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		wantLuaErr(t, getXErr(t, p), "[string \"\"]:-1: attempt to index a number value")
	})

	t.Run("cyclic __index hits MAXTAGLOOP", func(t *testing.T) {
		tv, tbl := newTable()
		uu, utbl := newTable()
		setMT(t, utbl, "__index", tv)
		setMT(t, tbl, "__index", uu)
		k := []value.Value{}
		i0 := loadK(&k, 1, tv)
		i1 := loadK(&k, 2, value.Str("x"))
		p := execProtoK(4, k, i0, i1,
			bytecode.NewABC(bytecode.OpGettable, 0, 1, 2, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		wantLuaErr(t, getXErr(t, p), "[string \"\"]:-1: '__index' chain too long; possible loop")
	})

	t.Run("cyclic __newindex hits MAXTAGLOOP", func(t *testing.T) {
		tv, tbl := newTable()
		uu, utbl := newTable()
		setMT(t, utbl, "__newindex", tv)
		setMT(t, tbl, "__newindex", uu)
		k := []value.Value{}
		i0 := loadK(&k, 0, tv)
		i1 := loadK(&k, 1, value.Str("x"))
		i2 := loadK(&k, 2, value.Int(7))
		p := execProtoK(4, k, i0, i1, i2,
			bytecode.NewABC(bytecode.OpSettable, 0, 1, 2, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		wantLuaErr(t, getXErr(t, p), "[string \"\"]:-1: '__newindex' chain too long; possible loop")
	})
}
