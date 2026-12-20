package vm

// VM-002 table opcode execution tests — SET family and SELF (task row
// docs/TASKS.md VM-002). The GET family, NEWTABLE and the chain machinery
// live in exec_table_test.go; the shared fixtures (wantTbl/tblXY) too.
//
// Goldens (official Lua 5.4.9, reference source read verbatim):
//   - opcode cases: lvm.c:1319-1358 (SETTABUP/SETTABLE/SETI/SETFIELD) and
//     lvm.c:1385-1397 (SELF). A fastget HIT stores raw through
//     luaV_finishfastset (setobj2t) — probe-verified: an existing key is
//     overwritten even when __newindex is installed; a miss falls into
//     finishset (lvm.c:333-375).
//   - finishset: slot!=NULL (table) -> fasttm(TM_NEWINDEX); absent -> raw
//     set through luaH_finishset (key errors surface from the table
//     package: "table index is nil"/"table index is NaN"); a function
//     metamethod is called (Phase 5 boundary); a non-function metamethod
//     CHAINS (t = tm; a hit in the chain table stores raw into its entry);
//     the slot==NULL branch (t not a table) raises typeerror(t, "index") —
//     probe-verified: the message says "index", not "newindex".
//   - SELF copies R[B] into R[A+1] FIRST (setobj2s(ra+1, rb)), then reads
//     the key (lvm.c:1390-1396); the key is RKC — k=1 reads K[C] (string),
//     k=0 reads R[C] (the compiler only emits SELF with a constant string
//     key; golua54 requires a string in the register form too).
//
// VM-007: function metamethods EXECUTE (callTM/callTMres under savestate);
// the execution pins live alongside the raw-dispatch pins below.

import (
	"math"
	"testing"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

func TestExecSetTable(t *testing.T) {
	// SETTABLE A B C k: R[A][R[B]] := RK(C) (lvm.c:1325-1337); k=0 takes
	// the value from R[C], k=1 from K[C]. Integer keys take the fastgeti
	// track, everything else fastget(luaH_get).
	setRun := func(t *testing.T, tv, key, val value.Value, instr bytecode.Instruction) (int, *runtime.State) {
		t.Helper()
		k := []value.Value{}
		i0 := loadK(&k, 0, tv)
		i1 := loadK(&k, 1, key)
		i2 := loadK(&k, 2, val)
		p := execProtoK(4, k, i0, i1, i2, instr,
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		L := runtime.NewState()
		return runExec(t, L, p, nil, 1), L
	}
	setRunErr := func(t *testing.T, tv, key, val value.Value, instr bytecode.Instruction) error {
		t.Helper()
		k := []value.Value{}
		i0 := loadK(&k, 0, tv)
		i1 := loadK(&k, 1, key)
		i2 := loadK(&k, 2, val)
		p := execProtoK(4, k, i0, i1, i2, instr,
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		L := runtime.NewState()
		return runExecErr(t, L, p, nil, 1)
	}
	std := bytecode.NewABC(bytecode.OpSettable, 0, 1, 2, 0)

	t.Run("insert", func(t *testing.T) {
		tv, tbl := newTable()
		idx, L := setRun(t, tv, value.Str("x"), value.Str("y"), std)
		wantTable(t, L, idx) // R0 still holds the table
		wantTbl(t, tbl, value.Str("x"), value.Str("y"))
	})

	t.Run("overwrite on hit is raw even with __newindex (probe)", func(t *testing.T) {
		tv, tbl := tblXY(t) // "x" -> "y"
		called := false
		setMTFn(t, tbl, "__newindex", func(L *runtime.State) (int, error) {
			called = true
			return 0, nil
		})
		setRun(t, tv, value.Str("x"), value.Str("z"), std)
		if called {
			t.Fatal("__newindex consulted on a raw-overwrite hit")
		}
		wantTbl(t, tbl, value.Str("x"), value.Str("z"))
	})

	t.Run("nil key raises the official table error", func(t *testing.T) {
		// finishset raw path -> the table package rejects the nil key
		// (luaH_newkey -> luaG_runerror "table index is nil").
		tv, _ := newTable()
		wantLuaErr(t, setRunErr(t, tv, value.Nil(), value.Int(7), std),
			"[string \"\"]:-1: table index is nil")
	})

	t.Run("NaN key raises the official table error", func(t *testing.T) {
		tv, _ := newTable()
		wantLuaErr(t, setRunErr(t, tv, value.Float(math.NaN()), value.Int(7), std),
			"[string \"\"]:-1: table index is NaN")
	})

	t.Run("integral float key stores at the integer slot", func(t *testing.T) {
		tv, tbl := newTable()
		setRun(t, tv, value.Float(2.0), value.Int(7), std)
		wantTbl(t, tbl, value.Int(2), value.Int(7))
	})

	t.Run("nil value deletes the entry", func(t *testing.T) {
		tv, tbl := tblXY(t) // "x" -> "y"
		setRun(t, tv, value.Str("x"), value.Nil(), std)
		if got := tbl.Get(value.Str("x")); got.Kind() != value.KindNil {
			t.Fatalf("table[\"x\"] = %v (%v), want nil (dead entry)", got, got.Kind())
		}
	})

	t.Run("non-table object raises the index typeerror", func(t *testing.T) {
		// finishset slot==NULL -> gettmbyobj(5, TM_NEWINDEX) -> none ->
		// typeerror(5, "index") — probe-verified the message says
		// "index", not "newindex".
		wantLuaErr(t, setRunErr(t, value.Int(5), value.Str("x"), value.Int(7), std),
			"[string \"\"]:-1: attempt to index a number value")
	})

	t.Run("function __newindex executes (finishset, lvm.c:354-360)", func(t *testing.T) {
		// The TM receives (t, key, val) with t the chain-position object
		// (probe p04: same-t=true); its return value is IGNORED (callTM
		// wants zero results — luaT_callTM, ltm.c:103-116) and the raw
		// store does NOT happen: the TM owns the write.
		var gotT, gotKey, gotVal value.Value
		tv, tbl := newTable()
		setMTFn(t, tbl, "__newindex", func(L *runtime.State) (int, error) {
			fIdx := L.Ci().Func // the metamethod's arguments sit above it
			gotT, gotKey, gotVal = L.Get(fIdx+1), L.Get(fIdx+2), L.Get(fIdx+3)
			return 0, nil
		})
		idx, L := setRun(t, tv, value.Str("x"), value.Int(7), std)
		wantTable(t, L, idx) // R0 still holds the table
		if !value.Equal(gotT, tv) || !value.Equal(gotKey, value.Str("x")) ||
			!value.Equal(gotVal, value.Int(7)) {
			t.Errorf("__newindex received (%v, %v, %v), want (t, key, val) (probe p04)",
				gotT, gotKey, gotVal)
		}
		if got := tbl.Get(value.Str("x")); !got.IsNil() {
			t.Errorf("table[\"x\"] = %v, want nil (the TM owns the write)", got)
		}
	})

	t.Run("non-function __newindex chains (probe: __newindex=7)", func(t *testing.T) {
		tv, tbl := newTable()
		setMT(t, tbl, "__newindex", value.Int(7))
		wantLuaErr(t, setRunErr(t, tv, value.Str("x"), value.Int(7), std),
			"[string \"\"]:-1: attempt to index a number value")
	})

	t.Run("__newindex table chain sets through", func(t *testing.T) {
		tv, tbl := newTable()
		uu, utbl := newTable()
		setMT(t, tbl, "__newindex", uu)
		setRun(t, tv, value.Str("x"), value.Int(7), std)
		wantTbl(t, utbl, value.Str("x"), value.Int(7))
	})

	t.Run("__newindex chain hit stores raw into the chain table", func(t *testing.T) {
		tv, tbl := newTable()
		uu, utbl := newTable()
		if err := utbl.Set(value.Str("x"), value.Str("old")); err != nil {
			t.Fatalf("seed: %v", err)
		}
		setMT(t, tbl, "__newindex", uu)
		setRun(t, tv, value.Str("x"), value.Str("new"), std)
		wantTbl(t, utbl, value.Str("x"), value.Str("new"))
	})

	t.Run("RK value from the constant pool (k=1)", func(t *testing.T) {
		tv, tbl := newTable()
		k := []value.Value{value.Int(7)}
		i0 := loadK(&k, 0, tv)             // k = {Int(7), tv}
		i1 := loadK(&k, 1, value.Str("x")) // k = {Int(7), tv, "x"}
		p := execProtoK(4, k, i0, i1,
			bytecode.NewABC(bytecode.OpSettable, 0, 1, 0, 1), // value = K[0]
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		L := runtime.NewState()
		runExec(t, L, p, nil, 1)
		wantTbl(t, tbl, value.Str("x"), value.Int(7))
	})

	t.Run("register windows A/B/C", func(t *testing.T) {
		tv, _ := tblXY(t)
		k := []value.Value{}
		i0 := loadK(&k, 0, tv)
		i1 := loadK(&k, 1, value.Str("x"))
		i2 := loadK(&k, 2, value.Int(7))
		cases := []struct {
			instr bytecode.Instruction
			want  string
		}{
			{bytecode.NewABC(bytecode.OpSettable, 4, 1, 2, 0), "register A=4 outside frame window [0,4)"},
			{bytecode.NewABC(bytecode.OpSettable, 0, 4, 2, 0), "register B=4 outside frame window [0,4)"},
			{bytecode.NewABC(bytecode.OpSettable, 0, 1, 4, 0), "register C=4 outside frame window [0,4)"},
		}
		for _, c := range cases {
			p := execProtoK(4, k, i0, i1, i2, c.instr,
				bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
			L := runtime.NewState()
			wantIllegal(t, runExecErr(t, L, p, nil, 1), 3, c.want)
		}
	})
}

func TestExecSetI(t *testing.T) {
	// SETI A B C k: R[A][B] := RK(C) with B the RAW 0..255 integer key
	// (lvm.c:1338-1352); a miss synthesizes the integer key.
	setRun := func(t *testing.T, tv, val value.Value, instr bytecode.Instruction) {
		t.Helper()
		k := []value.Value{}
		i0 := loadK(&k, 0, tv)
		i1 := loadK(&k, 1, val)
		p := execProtoK(4, k, i0, i1, instr,
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		L := runtime.NewState()
		runExec(t, L, p, nil, 1)
	}
	setRunErr := func(t *testing.T, tv, val value.Value, instr bytecode.Instruction) error {
		t.Helper()
		k := []value.Value{}
		i0 := loadK(&k, 0, tv)
		i1 := loadK(&k, 1, val)
		p := execProtoK(4, k, i0, i1, instr,
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		L := runtime.NewState()
		return runExecErr(t, L, p, nil, 1)
	}

	t.Run("insert at integer key 1", func(t *testing.T) {
		tv, tbl := newTable()
		setRun(t, tv, value.Str("one"), bytecode.NewABC(bytecode.OpSeti, 0, 1, 1, 0))
		wantTbl(t, tbl, value.Int(1), value.Str("one"))
	})

	t.Run("key 0 insert (probe: t[0] works)", func(t *testing.T) {
		tv, tbl := newTable()
		setRun(t, tv, value.Int(7), bytecode.NewABC(bytecode.OpSeti, 0, 0, 1, 0))
		wantTbl(t, tbl, value.Int(0), value.Int(7))
	})

	t.Run("overwrite on hit is raw even with __newindex", func(t *testing.T) {
		tv, tbl := newTable()
		if err := tbl.Set(value.Int(1), value.Str("old")); err != nil {
			t.Fatalf("seed: %v", err)
		}
		called := false
		setMTFn(t, tbl, "__newindex", func(L *runtime.State) (int, error) {
			called = true
			return 0, nil
		})
		setRun(t, tv, value.Str("new"), bytecode.NewABC(bytecode.OpSeti, 0, 1, 1, 0))
		if called {
			t.Fatal("__newindex consulted on a raw-overwrite hit")
		}
		wantTbl(t, tbl, value.Int(1), value.Str("new"))
	})

	t.Run("function __newindex executes (raw integer key)", func(t *testing.T) {
		// SETI synthesizes the raw key (setivalue(&key, c), lvm.c:1351).
		var gotKey, gotVal value.Value
		tv, tbl := newTable()
		setMTFn(t, tbl, "__newindex", func(L *runtime.State) (int, error) {
			fIdx := L.Ci().Func
			gotKey, gotVal = L.Get(fIdx+2), L.Get(fIdx+3)
			return 0, nil
		})
		setRun(t, tv, value.Int(7), bytecode.NewABC(bytecode.OpSeti, 0, 9, 1, 0))
		if !value.Equal(gotKey, value.Int(9)) || !value.Equal(gotVal, value.Int(7)) {
			t.Errorf("__newindex received key=%v val=%v, want (9, 7)", gotKey, gotVal)
		}
		if got := tbl.Get(value.Int(9)); !got.IsNil() {
			t.Errorf("table[9] = %v, want nil (the TM owns the write)", got)
		}
	})

	t.Run("non-table object raises the index typeerror", func(t *testing.T) {
		wantLuaErr(t, setRunErr(t, value.Int(5), value.Int(7),
			bytecode.NewABC(bytecode.OpSeti, 0, 1, 1, 0)),
			"[string \"\"]:-1: attempt to index a number value")
	})

	t.Run("RK value from the constant pool (k=1)", func(t *testing.T) {
		tv, tbl := newTable()
		k := []value.Value{value.Str("seven")}
		i0 := loadK(&k, 0, tv) // k = {"seven", tv}
		p := execProtoK(4, k, i0,
			bytecode.NewABC(bytecode.OpSeti, 0, 1, 0, 1), // key=1, value=K[0]
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		L := runtime.NewState()
		runExec(t, L, p, nil, 1)
		wantTbl(t, tbl, value.Int(1), value.Str("seven"))
	})

	t.Run("register window A", func(t *testing.T) {
		tv, _ := tblXY(t)
		k := []value.Value{}
		i0 := loadK(&k, 0, tv)
		i1 := loadK(&k, 1, value.Int(7))
		p := execProtoK(4, k, i0, i1,
			bytecode.NewABC(bytecode.OpSeti, 4, 1, 1, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		L := runtime.NewState()
		wantIllegal(t, runExecErr(t, L, p, nil, 1), 2,
			"register A=4 outside frame window [0,4)")
	})
}

func TestExecSetField(t *testing.T) {
	// SETFIELD A B C k: R[A][K[B]] := RK(C) — K[B] must be a string
	// (tsvalue assert; the compiler only puts the literal field name
	// there). The value is RK(C): these cases use k=0 (R[1]).
	setRun := func(t *testing.T, tv, val value.Value, k []value.Value, b int) {
		t.Helper()
		i0 := loadK(&k, 0, tv)  // k grows: [..., tv]
		i1 := loadK(&k, 1, val) // k grows: [..., tv, val]
		p := execProtoK(4, k, i0, i1,
			bytecode.NewABC(bytecode.OpSetfield, 0, b, 1, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		L := runtime.NewState()
		runExec(t, L, p, nil, 1)
	}
	setRunErr := func(t *testing.T, tv, val value.Value, k []value.Value, instr bytecode.Instruction) error {
		t.Helper()
		i0 := loadK(&k, 0, tv)
		i1 := loadK(&k, 1, val)
		p := execProtoK(4, k, i0, i1, instr,
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		L := runtime.NewState()
		return runExecErr(t, L, p, nil, 1)
	}

	t.Run("insert with constant string key", func(t *testing.T) {
		tv, tbl := newTable()
		setRun(t, tv, value.Str("y"), []value.Value{value.Str("x")}, 0)
		wantTbl(t, tbl, value.Str("x"), value.Str("y"))
	})

	t.Run("overwrite on hit is raw even with __newindex", func(t *testing.T) {
		tv, tbl := tblXY(t) // "x" -> "y"
		called := false
		setMTFn(t, tbl, "__newindex", func(L *runtime.State) (int, error) {
			called = true
			return 0, nil
		})
		setRun(t, tv, value.Str("z"), []value.Value{value.Str("x")}, 0)
		if called {
			t.Fatal("__newindex consulted on a raw-overwrite hit")
		}
		wantTbl(t, tbl, value.Str("x"), value.Str("z"))
	})

	t.Run("function __newindex executes (constant string key)", func(t *testing.T) {
		var gotKey, gotVal value.Value
		tv, tbl := newTable()
		setMTFn(t, tbl, "__newindex", func(L *runtime.State) (int, error) {
			fIdx := L.Ci().Func
			gotKey, gotVal = L.Get(fIdx+2), L.Get(fIdx+3)
			return 0, nil
		})
		setRun(t, tv, value.Int(7), []value.Value{value.Str("x")}, 0)
		if !value.Equal(gotKey, value.Str("x")) || !value.Equal(gotVal, value.Int(7)) {
			t.Errorf("__newindex received key=%v val=%v, want (\"x\", 7)", gotKey, gotVal)
		}
		if got := tbl.Get(value.Str("x")); !got.IsNil() {
			t.Errorf("table[\"x\"] = %v, want nil (the TM owns the write)", got)
		}
	})

	t.Run("non-table object raises the index typeerror", func(t *testing.T) {
		wantLuaErr(t, setRunErr(t, value.Int(5), value.Int(7),
			[]value.Value{value.Str("x")},
			bytecode.NewABC(bytecode.OpSetfield, 0, 0, 1, 0)),
			"[string \"\"]:-1: attempt to index a number value")
	})

	t.Run("constant key is not a string", func(t *testing.T) {
		tv, _ := tblXY(t)
		wantIllegal(t, setRunErr(t, tv, value.Int(7), []value.Value{value.Int(5)},
			bytecode.NewABC(bytecode.OpSetfield, 0, 0, 1, 0)),
			2, "constant index 0 is not a string")
	})

	t.Run("constant key outside the pool", func(t *testing.T) {
		// Pool after the two loads: {"x", tv, Int(7)} — B=4 is outside.
		tv, _ := tblXY(t)
		wantIllegal(t, setRunErr(t, tv, value.Int(7), []value.Value{value.Str("x")},
			bytecode.NewABC(bytecode.OpSetfield, 0, 4, 1, 0)),
			2, "constant index 4 outside constant pool [0,3)")
	})

	t.Run("register window A", func(t *testing.T) {
		tv, _ := tblXY(t)
		wantIllegal(t, setRunErr(t, tv, value.Int(7), []value.Value{value.Str("x")},
			bytecode.NewABC(bytecode.OpSetfield, 4, 0, 1, 0)),
			2, "register A=4 outside frame window [0,4)")
	})
}

func TestExecSetTabup(t *testing.T) {
	// SETTABUP A B C k: UpValue[A][K[B]] := RK(C) — A is the upvalue
	// index, K[B] must be a string (lvm.c:1319-1324).
	pWith := func(t *testing.T, k []value.Value, instrs ...bytecode.Instruction) *bytecode.Proto {
		t.Helper()
		p := execProtoK(4, k, instrs...)
		p.Upvalues = []bytecode.Upvaldesc{{Name: "e"}}
		return p
	}
	runUp := func(t *testing.T, upval value.Value, p *bytecode.Proto) {
		t.Helper()
		L := runtime.NewState()
		ups := []*runtime.Upvalue{runtime.NewClosedUpvalue(upval)}
		runExec(t, L, p, ups, 1)
	}
	runUpErr := func(t *testing.T, upval value.Value, p *bytecode.Proto) error {
		t.Helper()
		L := runtime.NewState()
		ups := []*runtime.Upvalue{runtime.NewClosedUpvalue(upval)}
		return runExecErr(t, L, p, ups, 1)
	}
	ret := bytecode.NewABC(bytecode.OpReturn, 0, 1, 0, 0)
	// Upval[0][K[0]] := K[1]: the fixtures grow the pool with the new value
	// (loadK's discarded instruction proves no register load is meant), so
	// the RK value reads the constant (k=1), not R[1].
	std := bytecode.NewABC(bytecode.OpSettabup, 0, 0, 1, 1)

	t.Run("insert into the upvalue table", func(t *testing.T) {
		tv, tbl := newTable()
		k := []value.Value{value.Str("x")}
		loadK(&k, 1, value.Str("y")) // k = {"x", "y"}
		runUp(t, tv, pWith(t, k, std, ret))
		wantTbl(t, tbl, value.Str("x"), value.Str("y"))
	})

	t.Run("overwrite on hit is raw even with __newindex", func(t *testing.T) {
		tv, tbl := tblXY(t) // "x" -> "y"
		called := false
		setMTFn(t, tbl, "__newindex", func(L *runtime.State) (int, error) {
			called = true
			return 0, nil
		})
		k := []value.Value{value.Str("x")}
		loadK(&k, 1, value.Str("z"))
		runUp(t, tv, pWith(t, k, std, ret))
		if called {
			t.Fatal("__newindex consulted on a raw-overwrite hit")
		}
		wantTbl(t, tbl, value.Str("x"), value.Str("z"))
	})

	t.Run("function __newindex executes (upvalue object)", func(t *testing.T) {
		var gotT, gotKey, gotVal value.Value
		tv, tbl := newTable()
		setMTFn(t, tbl, "__newindex", func(L *runtime.State) (int, error) {
			fIdx := L.Ci().Func
			gotT, gotKey, gotVal = L.Get(fIdx+1), L.Get(fIdx+2), L.Get(fIdx+3)
			return 0, nil
		})
		k := []value.Value{value.Str("x")}
		loadK(&k, 1, value.Int(7))
		runUp(t, tv, pWith(t, k, std, ret))
		if !value.Equal(gotT, tv) || !value.Equal(gotKey, value.Str("x")) ||
			!value.Equal(gotVal, value.Int(7)) {
			t.Errorf("__newindex received (%v, %v, %v), want (t, \"x\", 7)",
				gotT, gotKey, gotVal)
		}
		if got := tbl.Get(value.Str("x")); !got.IsNil() {
			t.Errorf("table[\"x\"] = %v, want nil (the TM owns the write)", got)
		}
	})

	t.Run("non-table upvalue raises the index typeerror with the upvalue name", func(t *testing.T) {
		// finishset slot==NULL -> gettmbyobj(5, TM_NEWINDEX) -> none ->
		// typeerror(5, "index"); varinfo -> getupvalname -> "(upvalue 'e')".
		k := []value.Value{value.Str("x")}
		loadK(&k, 1, value.Int(7))
		wantLuaErr(t, runUpErr(t, value.Int(5), pWith(t, k, std, ret)),
			"[string \"\"]:-1: attempt to index a number value (upvalue 'e')")
	})

	t.Run("upvalue index outside the upvalue set", func(t *testing.T) {
		tv, _ := tblXY(t)
		k := []value.Value{value.Str("x")}
		loadK(&k, 1, value.Int(7))
		p := pWith(t, k, bytecode.NewABC(bytecode.OpSettabup, 1, 0, 1, 0), ret)
		wantIllegal(t, runUpErr(t, tv, p), 0,
			"upvalue index 1 outside upvalue set [0,1)")
	})

	t.Run("constant key outside the pool / not a string", func(t *testing.T) {
		tv, _ := tblXY(t)
		k1 := []value.Value{value.Str("x")}
		loadK(&k1, 1, value.Int(7)) // k1 = {"x", Int(7)}
		p1 := pWith(t, k1, bytecode.NewABC(bytecode.OpSettabup, 0, 3, 1, 0), ret)
		wantIllegal(t, runUpErr(t, tv, p1), 0,
			"constant index 3 outside constant pool [0,2)")
		k2 := []value.Value{value.Int(5)}
		loadK(&k2, 1, value.Int(7)) // k2 = {Int(5), Int(7)}
		p2 := pWith(t, k2, bytecode.NewABC(bytecode.OpSettabup, 0, 0, 1, 0), ret)
		wantIllegal(t, runUpErr(t, tv, p2), 0, "constant index 0 is not a string")
	})
}

func TestExecSelf(t *testing.T) {
	// SELF A B C k: R[A+1] := R[B]; R[A] := R[B][RK(C)] (lvm.c:1385-1397)
	// — the self copy happens FIRST, then the key read. These cases load
	// the table into R2 and the key into R3 (SELF 0 2 3).
	selfRun := func(t *testing.T, tv, key value.Value, instr bytecode.Instruction) (int, *runtime.State) {
		t.Helper()
		k := []value.Value{}
		i2 := loadK(&k, 2, tv)
		i3 := loadK(&k, 3, key)
		p := execProtoK(4, k, i2, i3, instr,
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		L := runtime.NewState()
		return runExec(t, L, p, nil, 1), L
	}
	selfRunErr := func(t *testing.T, tv, key value.Value, instr bytecode.Instruction) error {
		t.Helper()
		k := []value.Value{}
		i2 := loadK(&k, 2, tv)
		i3 := loadK(&k, 3, key)
		p := execProtoK(4, k, i2, i3, instr,
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		L := runtime.NewState()
		return runExecErr(t, L, p, nil, 1)
	}
	std := bytecode.NewABC(bytecode.OpSelf, 0, 2, 3, 0)

	t.Run("copies self and reads the method", func(t *testing.T) {
		tv, tbl := tblXY(t) // "x" -> "y"
		idx, L := selfRun(t, tv, value.Str("x"), std)
		wantStr(t, L, idx, "y") // R0 = t.x
		if got := wantTable(t, L, baseOf(idx)+1); got != tbl {
			t.Fatal("self copy R[A+1] is not the same table object")
		}
	})

	t.Run("miss yields a nil method, self copy intact", func(t *testing.T) {
		tv, tbl := tblXY(t)
		idx, L := selfRun(t, tv, value.Str("z"), std)
		wantNilValue(t, L, idx)
		if got := wantTable(t, L, baseOf(idx)+1); got != tbl {
			t.Fatal("self copy R[A+1] is not the same table object")
		}
	})

	t.Run("function __index executes (self copy intact)", func(t *testing.T) {
		// SELF copies R[B] into R[A+1] BEFORE the lookup (lvm.c:1394); the
		// TM receives the object and the raw key, its result lands in R[A].
		var gotT, gotKey value.Value
		tv, tbl := tblXY(t)
		setMTFn(t, tbl, "__index", func(L *runtime.State) (int, error) {
			fIdx := L.Ci().Func
			gotT, gotKey = L.Get(fIdx+1), L.Get(fIdx+2)
			L.Push(value.Str("method"))
			return 1, nil
		})
		idx, L := selfRun(t, tv, value.Str("z"), std)
		wantStr(t, L, idx, "method")
		if !value.Equal(gotT, tv) || !value.Equal(gotKey, value.Str("z")) {
			t.Errorf("__index received (%v, %v), want (t, key) (probe p03)", gotT, gotKey)
		}
		if got := wantTable(t, L, baseOf(idx)+1); got != tbl {
			t.Fatal("self copy R[A+1] is not the same table object")
		}
	})

	t.Run("non-table object raises the index typeerror", func(t *testing.T) {
		wantLuaErr(t, selfRunErr(t, value.Int(5), value.Str("x"), std),
			"[string \"\"]:-1: attempt to index a number value")
	})

	t.Run("constant key form (k=1)", func(t *testing.T) {
		tv, _ := tblXY(t)
		k := []value.Value{value.Str("x")}
		i2 := loadK(&k, 2, tv) // k = {"x", tv}
		p := execProtoK(4, k, i2,
			bytecode.NewABC(bytecode.OpSelf, 0, 2, 0, 1), // key = K[0]
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		L := runtime.NewState()
		idx := runExec(t, L, p, nil, 1)
		wantStr(t, L, idx, "y")
	})

	t.Run("register key must be a string", func(t *testing.T) {
		tv, _ := tblXY(t)
		k := []value.Value{}
		i2 := loadK(&k, 2, tv)
		i3 := loadK(&k, 3, value.Int(5))
		p := execProtoK(4, k, i2, i3,
			bytecode.NewABC(bytecode.OpSelf, 0, 2, 3, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		L := runtime.NewState()
		wantIllegal(t, runExecErr(t, L, p, nil, 1), 2, "register C=3 is not a string")
	})

	t.Run("A and A+1 register windows", func(t *testing.T) {
		tv, _ := tblXY(t)
		k := []value.Value{}
		i2 := loadK(&k, 2, tv)
		i3 := loadK(&k, 3, value.Str("x"))
		cases := []struct {
			instr bytecode.Instruction
			want  string
		}{
			{bytecode.NewABC(bytecode.OpSelf, 4, 2, 3, 0), "register A=4 outside frame window [0,4)"},
			{bytecode.NewABC(bytecode.OpSelf, 3, 2, 3, 0), "register A+1=4 outside frame window [0,4)"},
		}
		for _, c := range cases {
			p := execProtoK(4, k, i2, i3, c.instr,
				bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
			L := runtime.NewState()
			wantIllegal(t, runExecErr(t, L, p, nil, 1), 2, c.want)
		}
	})
}
