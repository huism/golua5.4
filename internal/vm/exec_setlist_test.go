package vm

import (
	"testing"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// VM-003 OP_SETLIST tests (docs/TASKS.md VM-003 acceptance: call and
// table-mechanism tests; OP_SETLIST is the list-constructor store).
//
// Golden discipline: the streams mirror the official compiler's output —
// verified with luac -l on 2026-12-14 against the 5.4.9 reference
// (/tmp/probe_f2.lua: `local a = {1,2,3}` / `local b = {f()}` /
// `local c = {10,20,f(),40}`) — and the observables were produced by the
// official interpreter itself (probe_f2 `print(#a, #b, #c)` -> "3 0 4").
// Operand and pc derivations are cited from lvm.c:1853-1876 (OP_SETLIST)
// and ldo.c:459-504 (moveresults — it places the MULTRET results that
// SETLIST B=0 counts, and nil-pads a truncated callee).

func TestSetlistPlainTable(t *testing.T) {
	// probe_f2 `local a = {1, 2, 3}` verbatim shape (NEWTABLE 0 3 +
	// EXTRAARG; three LOADI; SETLIST A=0 B=3 C=0): last = C+n = 3, keys
	// 1..3 <- R1..R3. Golden #a = 3 (official run).
	proto := makeProto(0, 4, 0,
		bytecode.NewABC(bytecode.OpNewtable, 0, 0, 3, 0), // R0 = {} (hints ignored)
		bytecode.NewAx(bytecode.OpExtraarg, 0),
		bytecode.NewAsBx(bytecode.OpLoadi, 1, 1),        // R1 = 1
		bytecode.NewAsBx(bytecode.OpLoadi, 2, 2),        // R2 = 2
		bytecode.NewAsBx(bytecode.OpLoadi, 3, 3),        // R3 = 3
		bytecode.NewABC(bytecode.OpSetlist, 0, 3, 0, 0), // A=0 B=3 C=0
		bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),  // return R0
	)
	L := runtime.NewState()
	idx := runExec(t, L, proto, nil, 1)
	tbl := wantTable(t, L, idx) // R0 still holds the table (SETLIST writes through)
	for k := int64(1); k <= 3; k++ {
		if got := tbl.Get(value.Int(k)); got.Kind() != value.KindInt || got.Int() != k {
			t.Errorf("t[%d] = %v, want %d", k, got, k)
		}
	}
	if !tbl.Get(value.Int(4)).IsNil() {
		t.Errorf("t[4] = %v, want nil", tbl.Get(value.Int(4)))
	}
	if tbl.Len() != 3 {
		t.Errorf("#t = %d, want 3 (golden #a)", tbl.Len())
	}
}

func TestSetlistMultret(t *testing.T) {
	// probe_f2 `local b = {f()}`: NEWTABLE; MOVE f to the call slot;
	// CALL C=0 (all results); SETLIST B=0 counts the values from top
	// (lvm.c:1859-1860: n = top - ra - 1). moveresults (ldo.c:459-504)
	// places the results on the call slot and sets top past them, so the
	// count is exactly the callee's result count.
	t.Run("empty multret stays empty (golden #b = 0)", func(t *testing.T) {
		// probe_f2's f is `local function f() end` — no results. The
		// MultRet poscall with nres=0 leaves top = ci.Func (the generic
		// moveresults case), so n = 0 and nothing is stored.
		f := fnValue(func(L *runtime.State) (int, error) { return 0, nil })
		proto := makeProto(0, 4, 0,
			bytecode.NewABC(bytecode.OpNewtable, 0, 0, 0, 0), // R0 = {}
			bytecode.NewAx(bytecode.OpExtraarg, 0),
			bytecode.NewABC(bytecode.OpGetupval, 1, 0, 0, 0), // R1 = f
			bytecode.NewABC(bytecode.OpCall, 1, 1, 0, 0),     // f(), all results
			bytecode.NewABC(bytecode.OpSetlist, 0, 0, 0, 0),  // B=0: n = top-ra-1 = 0
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		idx := runExec(t, L, proto, []*runtime.Upvalue{
			runtime.NewClosedUpvalue(f),
		}, 1)
		tbl := wantTable(t, L, idx)
		if tbl.Len() != 0 {
			t.Errorf("#t = %d, want 0 (golden #b)", tbl.Len())
		}
		if !tbl.Get(value.Int(1)).IsNil() {
			t.Errorf("t[1] = %v, want nil", tbl.Get(value.Int(1)))
		}
	})

	t.Run("multret moves all results", func(t *testing.T) {
		// The same shape with a 3-result native: results land on R1..R3
		// (the call slot), top = R4; SETLIST B=0 counts n = 3 and stores
		// keys 1..3. (The callee slot is overwritten by its own results —
		// moveresults copies forward onto ci.Func, ldo.c:497-499.)
		f := fnValue(func(L *runtime.State) (int, error) {
			L.Push(value.Int(7))
			L.Push(value.Int(8))
			L.Push(value.Int(9))
			return 3, nil
		})
		proto := makeProto(0, 4, 0,
			bytecode.NewABC(bytecode.OpNewtable, 0, 0, 0, 0), // R0 = {}
			bytecode.NewAx(bytecode.OpExtraarg, 0),
			bytecode.NewABC(bytecode.OpGetupval, 1, 0, 0, 0), // R1 = f
			bytecode.NewABC(bytecode.OpCall, 1, 1, 0, 0),     // f(), all results
			bytecode.NewABC(bytecode.OpSetlist, 0, 0, 0, 0),  // n = 3 from top
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		idx := runExec(t, L, proto, []*runtime.Upvalue{
			runtime.NewClosedUpvalue(f),
		}, 1)
		tbl := wantTable(t, L, idx)
		for j, want := range []int64{7, 8, 9} {
			if got := tbl.Get(value.Int(int64(j + 1))); got.Int() != want {
				t.Errorf("t[%d] = %v, want %d", j+1, got, want)
			}
		}
		if tbl.Len() != 3 {
			t.Errorf("#t = %d, want 3", tbl.Len())
		}
	})
}

func TestSetlistHole(t *testing.T) {
	// probe_f2 `local c = {10, 20, f(), 40}` verbatim shape: the callee
	// result is truncated to one register (CALL C=2), f returns nothing,
	// so moveresults' wanted==1 branch nil-pads (ldo.c:469-473) and key 3
	// becomes an array hole. Golden #c = 4 (official run): the array part
	// ends on a live slot (key 4), so luaH_getn's case (3) returns the
	// real size — the manual only requires t[n] live and t[n+1] absent.
	f := fnValue(func(L *runtime.State) (int, error) { return 0, nil })
	proto := makeProto(0, 5, 0,
		bytecode.NewABC(bytecode.OpNewtable, 0, 0, 4, 0), // R0 = {}
		bytecode.NewAx(bytecode.OpExtraarg, 0),
		bytecode.NewAsBx(bytecode.OpLoadi, 1, 10),        // R1 = 10
		bytecode.NewAsBx(bytecode.OpLoadi, 2, 20),        // R2 = 20
		bytecode.NewABC(bytecode.OpGetupval, 3, 0, 0, 0), // R3 = f
		bytecode.NewABC(bytecode.OpCall, 3, 1, 2, 0),     // f() -> 1 result (nil)
		bytecode.NewAsBx(bytecode.OpLoadi, 4, 40),        // R4 = 40
		bytecode.NewABC(bytecode.OpSetlist, 0, 4, 0, 0),  // A=0 B=4 C=0
		bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
	)
	L := runtime.NewState()
	idx := runExec(t, L, proto, []*runtime.Upvalue{
		runtime.NewClosedUpvalue(f),
	}, 1)
	tbl := wantTable(t, L, idx)
	for k, want := range map[int64]int64{1: 10, 2: 20, 4: 40} {
		if got := tbl.Get(value.Int(k)); got.Int() != want {
			t.Errorf("t[%d] = %v, want %d", k, got, want)
		}
	}
	if !tbl.Get(value.Int(3)).IsNil() {
		t.Errorf("t[3] = %v, want nil (the hole)", tbl.Get(value.Int(3)))
	}
	if tbl.Len() != 4 {
		t.Errorf("#t = %d, want 4 (golden #c)", tbl.Len())
	}
}

func TestSetlistK1Extraarg(t *testing.T) {
	// k=1 (lvm.c:1864-1867): last += GETARG_Ax(*pc) * (MAXARG_C+1) and
	// the following OP_EXTRAARG word is consumed (official pc++). C=0,
	// B=1, Ax=1 -> last = 0 + 1 + 256 = 257: the single value lands on
	// key 257 and the array grows to exactly 257 (luaH_resizearray).
	// #t = 257: luaH_getn case (3) — the hint equals the real size and
	// its slot is live, key 258 is absent, so the border is the size
	// itself (the state is hand-built; the compiler reaches it only with
	// >255 list items, where the same chunked SETLISTs run).
	proto := makeProto(0, 2, 0,
		bytecode.NewABC(bytecode.OpNewtable, 0, 0, 0, 0), // R0 = {}
		bytecode.NewAx(bytecode.OpExtraarg, 0),
		bytecode.NewAsBx(bytecode.OpLoadi, 1, 5),        // R1 = 5
		bytecode.NewABC(bytecode.OpSetlist, 0, 1, 0, 1), // A=0 B=1 C=0 k=1
		bytecode.NewAx(bytecode.OpExtraarg, 1),          // last += 256
		bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),  // runs: x.next skipped the word
	)
	L := runtime.NewState()
	idx := runExec(t, L, proto, nil, 1)
	tbl := wantTable(t, L, idx)
	if got := tbl.Get(value.Int(257)); got.Int() != 5 {
		t.Errorf("t[257] = %v, want 5", got)
	}
	if !tbl.Get(value.Int(1)).IsNil() {
		t.Errorf("t[1] = %v, want nil", tbl.Get(value.Int(1)))
	}
	if tbl.Len() != 257 {
		t.Errorf("#t = %d, want 257 (luaH_getn case (3))", tbl.Len())
	}
}

func TestSetlistNotEnoughMemory(t *testing.T) {
	// Ax pushes last past maxArrayCap (2^24): the official
	// luaH_resizearray -> luaM_reallocvector beyond MAXASIZE -> luaM_error
	// ("not enough memory", lobject.h/lmem.c); golua54's SetList reports
	// the same and the VM raises it as a Lua error value (rawSet pattern,
	// exec_table.go). Hand-built: the compiler never emits it (a literal
	// with >2^24 items cannot be written).
	proto := makeProto(0, 2, 0,
		bytecode.NewABC(bytecode.OpNewtable, 0, 0, 0, 0), // R0 = {}
		bytecode.NewAx(bytecode.OpExtraarg, 0),
		bytecode.NewAsBx(bytecode.OpLoadi, 1, 5),        // R1 = 5
		bytecode.NewABC(bytecode.OpSetlist, 0, 1, 0, 1), // k=1
		bytecode.NewAx(bytecode.OpExtraarg, 1<<17),      // last = 1 + 2^25 > 2^24
		bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
	)
	L := runtime.NewState()
	err := runExecErr(t, L, proto, nil, 1)
	wantLuaErr(t, err, "[string \"\"]:-1: not enough memory")
}

func TestSetlistOperandViolations(t *testing.T) {
	// Hand-built violations of the compiler invariants (the official
	// release build trusts RA(i) is a table and the operands fit —
	// lua_assert only): each is a reported *ErrIllegalInstruction at the
	// offending pc (package doc boundary policy).
	t.Run("operand is not a table", func(t *testing.T) {
		proto := makeProto(0, 2, 0,
			bytecode.NewAsBx(bytecode.OpLoadi, 0, 5),        // R0 = 5
			bytecode.NewABC(bytecode.OpSetlist, 0, 1, 1, 0), // hvalue(s2v(ra)) on an int
		)
		L := runtime.NewState()
		err := runExecErr(t, L, proto, nil, 1)
		wantIllegal(t, err, 1, "OP_SETLIST operand R[A] is not a table")
	})

	t.Run("A outside the frame window", func(t *testing.T) {
		proto := makeProto(0, 3, 0,
			bytecode.NewABC(bytecode.OpSetlist, 4, 1, 0, 0), // A=4 >= fsize=3
		)
		L := runtime.NewState()
		err := runExecErr(t, L, proto, nil, 1)
		wantIllegal(t, err, 0, "register A=4 outside frame window [0,3)")
	})

	t.Run("B>0 values exceed top", func(t *testing.T) {
		// B=3 claims three values but the frame window ends at R1: the
		// official would read R2..R3 past the frame (lua_assert only).
		proto := makeProto(0, 2, 0,
			bytecode.NewABC(bytecode.OpNewtable, 0, 0, 0, 0), // R0 = {}
			bytecode.NewAx(bytecode.OpExtraarg, 0),
			bytecode.NewABC(bytecode.OpSetlist, 0, 3, 0, 0), // ra+3 = 3 > ci.Top offset 2
		)
		L := runtime.NewState()
		err := runExecErr(t, L, proto, nil, 1)
		wantIllegal(t, err, 2, "list values exceed top")
	})

	t.Run("B=0 with ra above top", func(t *testing.T) {
		// top = base (no arguments were placed): n = top - ra - 1 < 0.
		// The official would compute a negative count and silently store
		// nothing past the table (unsigned wrap); golua54 reports.
		tblVal, _ := newTable()
		proto := makeProto(0, 5, 0,
			bytecode.NewABC(bytecode.OpGetupval, 4, 0, 0, 0), // R4 = table
			bytecode.NewABC(bytecode.OpSetlist, 4, 0, 0, 0),  // B=0: n < 0
		)
		L := runtime.NewState()
		err := runExecErr(t, L, proto,
			[]*runtime.Upvalue{runtime.NewClosedUpvalue(tblVal)}, 1)
		wantIllegal(t, err, 1, "negative list count (ra above top)")
	})
}

func TestSetlistExtraargBoundaries(t *testing.T) {
	// The k=1 EXTRAARG word is mandatory (the official reads *pc
	// unconditionally, lvm.c:1865): a missing or wrong word is reported at
	// the pc of the word that should have been the EXTRAARG.
	t.Run("missing EXTRAARG word", func(t *testing.T) {
		proto := makeProto(0, 2, 0,
			bytecode.NewABC(bytecode.OpNewtable, 0, 0, 0, 0), // pc=0
			bytecode.NewAx(bytecode.OpExtraarg, 0),           // pc=1
			bytecode.NewAsBx(bytecode.OpLoadi, 1, 5),         // pc=2
			bytecode.NewABC(bytecode.OpSetlist, 0, 1, 0, 1),  // pc=3: k=1, no word after
		)
		L := runtime.NewState()
		err := runExecErr(t, L, proto, nil, 1)
		wantIllegal(t, err, 3, "OP_SETLIST k=1 requires the following OP_EXTRAARG")
	})

	t.Run("wrong word after SETLIST", func(t *testing.T) {
		proto := makeProto(0, 2, 0,
			bytecode.NewABC(bytecode.OpNewtable, 0, 0, 0, 0), // pc=0
			bytecode.NewAx(bytecode.OpExtraarg, 0),           // pc=1
			bytecode.NewAsBx(bytecode.OpLoadi, 1, 5),         // pc=2
			bytecode.NewABC(bytecode.OpSetlist, 0, 1, 0, 1),  // pc=3: k=1
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),   // pc=4: not EXTRAARG
		)
		L := runtime.NewState()
		err := runExecErr(t, L, proto, nil, 1)
		wantIllegal(t, err, 4, "expected OP_EXTRAARG after OP_SETLIST")
	})
}
