package vm

// STD-003 VM-side coverage of the C-API seams (runtime/tableapi.go declares
// them; wire.go registers these implementations). The tests run under the
// package init's wiring, so L.GetIndexed/SetIndexed/ObjLen/Compare exercise
// the real metamethod machinery through the synthetic CistC ctx (apiCtx):
// bare C-frame error shapes (the varinfo isLua gate), CallNoYield metamethod
// calls, and top restoration around the value-level protocol.
//
// The error-message pins come from the official probes (tb02-tb06): the
// goldens captured the exact strings the official 5.4.9 produces for these
// paths; this file pins the same strings at unit level.

import (
	"errors"
	"testing"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// pushNativeFrame builds the frame shape precallC creates for a native call
// (call.go:377-393): a CistC frame whose Func slot anchors the pseudo-index
// resolution. NewState leaves the base sentinel frame with top past its nil
// "function" slot (state.go:261-262), so the native's function slot is the
// next free one — the real caller has placed the function value there before
// precallC. The seams read Ci().Func for pseudo-index resolution and
// Ci().IsLua() for the callTMres branch — both must see a C frame here, as
// they do under any native.
func pushNativeFrame(t *testing.T, L *runtime.State) {
	t.Helper()
	funcIdx := L.Top()  // the next free slot
	L.Push(value.Nil()) // the frame's function slot placeholder
	L.PushFrame(&runtime.CallInfo{Func: funcIdx, Top: L.Top() + runtime.MinStack, Status: runtime.CistC})
}

// wantLuaErrMsg asserts err is the *runtime.Error carrying msg, bare (a
// C-frame luaG_runerror adds no "src:line: " decoration, ldebug.c:856).
func wantLuaErrMsg(t *testing.T, err error, msg string) {
	t.Helper()
	var e *runtime.Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v (%T), want *runtime.Error", err, err)
	}
	if got := e.Error(); got != msg {
		t.Errorf("message = %q, want %q", got, msg)
	}
}

// tmNative builds a callable native that records its arguments and returns
// ret (the metamethod stub shape: __index/__newindex/__len/__lt/__eq).
func tmNative(ret value.Value, gotT, gotKey, gotVal *value.Value) *runtime.Function {
	return &runtime.Function{Native: func(L *runtime.State) (int, error) {
		if gotT != nil {
			*gotT = L.Get(L.Ci().Func + 1)
		}
		if gotKey != nil {
			*gotKey = L.Get(L.Ci().Func + 2)
		}
		if gotVal != nil {
			*gotVal = L.Get(L.Ci().Func + 3)
		}
		if err := L.Push(ret); err != nil {
			return 0, err
		}
		return 1, nil
	}}
}

func TestTableGetApi(t *testing.T) {
	t.Run("raw table hit", func(t *testing.T) {
		L := runtime.NewState()
		pushNativeFrame(t, L)
		tbl := table.New()
		if err := tbl.Set(value.Int(1), value.Int(10)); err != nil {
			t.Fatal(err)
		}
		L.Push(tbl.Wrap())
		top := L.Top()
		frames := L.FrameCount()
		v, err := L.GetIndexed(1, value.Int(1))
		if err != nil {
			t.Fatal(err)
		}
		if v != value.Int(10) {
			t.Errorf("GetIndexed = %v, want 10", v)
		}
		if L.Top() != top {
			t.Errorf("top = %d, want %d (reservation popped)", L.Top(), top)
		}
		if L.FrameCount() != frames {
			t.Errorf("FrameCount = %d, want %d (synthetic ctx is detached)", L.FrameCount(), frames)
		}
	})

	t.Run("raw miss yields nil", func(t *testing.T) {
		L := runtime.NewState()
		pushNativeFrame(t, L)
		L.Push(table.New().Wrap())
		v, err := L.GetIndexed(1, value.Int(1))
		if err != nil {
			t.Fatal(err)
		}
		if !v.IsNil() {
			t.Errorf("GetIndexed = %v, want nil", v)
		}
	})

	t.Run("string key misses integer key", func(t *testing.T) {
		// The official lua_geti dispatches the RAW integer key (setivalue,
		// lapi.c:703); golua54's table.Get normalizes the same way — the
		// string "1" is a distinct hash key.
		L := runtime.NewState()
		pushNativeFrame(t, L)
		tbl := table.New()
		tbl.Set(value.Int(1), value.Int(10))
		tbl.Set(value.Str("1"), value.Int(20))
		L.Push(tbl.Wrap())
		v, err := L.GetIndexed(1, value.Str("1"))
		if err != nil {
			t.Fatal(err)
		}
		if v != value.Int(20) {
			t.Errorf("GetIndexed(str \"1\") = %v, want 20", v)
		}
	})

	t.Run("non-table typeerror is bare", func(t *testing.T) {
		L := runtime.NewState()
		pushNativeFrame(t, L)
		L.Push(value.Int(42))
		_, err := L.GetIndexed(1, value.Int(1))
		wantLuaErrMsg(t, err, "attempt to index a number value")
	})

	t.Run("string without the library typeerrors", func(t *testing.T) {
		// No string library installed -> G(L)->mt[LUA_TSTRING] absent ->
		// the finishget slot==NULL branch (lvm.c:289-322).
		L := runtime.NewState()
		pushNativeFrame(t, L)
		L.Push(value.Str("hello"))
		_, err := L.GetIndexed(1, value.Int(1))
		wantLuaErrMsg(t, err, "attempt to index a string value")
	})

	t.Run("__index function receives t and the raw key", func(t *testing.T) {
		L := runtime.NewState()
		pushNativeFrame(t, L)
		var gotT, gotKey value.Value
		fn := tmNative(value.Int(42), &gotT, &gotKey, nil)
		tblVal := table.New()
		tblVal.SetMetatable(func() *table.Table {
			mt := table.New()
			mt.Set(value.Str("__index"), runtime.WrapFunction(fn))
			return mt
		}())
		L.Push(tblVal.Wrap())
		top := L.Top()
		v, err := L.GetIndexed(1, value.Int(7))
		if err != nil {
			t.Fatal(err)
		}
		if v != value.Int(42) {
			t.Errorf("GetIndexed = %v, want 42 (the metamethod's result)", v)
		}
		// The metamethod receives the chain-position object (probe p03) and
		// the raw key.
		if !value.Equal(gotT, tblVal.Wrap()) {
			t.Errorf("__index t = %v, want the object itself", gotT)
		}
		if gotKey != value.Int(7) {
			t.Errorf("__index key = %v, want 7", gotKey)
		}
		if L.Top() != top {
			t.Errorf("top = %d, want %d (TM pushes consumed)", L.Top(), top)
		}
	})

	t.Run("__index chain table", func(t *testing.T) {
		L := runtime.NewState()
		pushNativeFrame(t, L)
		chain := table.New()
		chain.Set(value.Str("k"), value.Int(5))
		mt := table.New()
		mt.Set(value.Str("__index"), chain.Wrap())
		tbl := table.New()
		tbl.SetMetatable(mt)
		L.Push(tbl.Wrap())
		v, err := L.GetIndexed(1, value.Str("k"))
		if err != nil {
			t.Fatal(err)
		}
		if v != value.Int(5) {
			t.Errorf("chain hit = %v, want 5", v)
		}
		// A chain-table MISS yields nil (the isTable=true branch: fastget
		// set the slot, no __index on the chain table -> setnilvalue).
		v, err = L.GetIndexed(1, value.Str("nope"))
		if err != nil {
			t.Fatal(err)
		}
		if !v.IsNil() {
			t.Errorf("chain miss = %v, want nil", v)
		}
	})
}

func TestTableSetApi(t *testing.T) {
	t.Run("raw store", func(t *testing.T) {
		L := runtime.NewState()
		pushNativeFrame(t, L)
		tbl := table.New()
		L.Push(tbl.Wrap())
		top := L.Top()
		if err := L.SetIndexed(1, value.Int(1), value.Int(10)); err != nil {
			t.Fatal(err)
		}
		if got := tbl.Get(value.Int(1)); got != value.Int(10) {
			t.Errorf("t[1] = %v, want 10", got)
		}
		if L.Top() != top {
			t.Errorf("top = %d, want %d", L.Top(), top)
		}
	})

	t.Run("__newindex function captures the write", func(t *testing.T) {
		// The tb02 shape: writes visible only through __newindex (the table
		// itself stays empty); the metamethod receives (t, key, val).
		L := runtime.NewState()
		pushNativeFrame(t, L)
		var gotT, gotKey, gotVal value.Value
		side := table.New()
		fn := tmNative(value.Nil(), &gotT, &gotKey, &gotVal)
		mt := table.New()
		mt.Set(value.Str("__newindex"), runtime.WrapFunction(fn))
		tbl := table.New()
		tbl.SetMetatable(mt)
		L.Push(tbl.Wrap())
		top := L.Top()
		if err := L.SetIndexed(1, value.Int(2), value.Str("X")); err != nil {
			t.Fatal(err)
		}
		if !value.Equal(gotT, tbl.Wrap()) {
			t.Errorf("__newindex t = %v, want the object itself", gotT)
		}
		if gotKey != value.Int(2) || !value.Equal(gotVal, value.Str("X")) {
			t.Errorf("__newindex key/val = %v/%v, want 2/\"X\"", gotKey, gotVal)
		}
		if !tbl.Get(value.Int(2)).IsNil() {
			t.Error("raw table must stay empty (the write went to the metamethod)")
		}
		_ = side
		if L.Top() != top {
			t.Errorf("top = %d, want %d (callTM's poscall consumed its slots)", L.Top(), top)
		}
	})

	t.Run("non-table typeerror", func(t *testing.T) {
		L := runtime.NewState()
		pushNativeFrame(t, L)
		L.Push(value.Int(42))
		err := L.SetIndexed(1, value.Int(1), value.Int(2))
		wantLuaErrMsg(t, err, "attempt to index a number value")
	})

	t.Run("nil key errors", func(t *testing.T) {
		// The raw store path surfaces the table package's key errors.
		L := runtime.NewState()
		pushNativeFrame(t, L)
		L.Push(table.New().Wrap())
		err := L.SetIndexed(1, value.Nil(), value.Int(1))
		if err == nil {
			t.Fatal("SetIndexed(nil key): nil error, want failure")
		}
	})
}

func TestObjLenApi(t *testing.T) {
	t.Run("plain table border length", func(t *testing.T) {
		L := runtime.NewState()
		pushNativeFrame(t, L)
		tbl := table.New()
		tbl.Set(value.Int(1), value.Int(10))
		tbl.Set(value.Int(2), value.Int(20))
		tbl.Set(value.Int(3), value.Int(30))
		L.Push(tbl.Wrap())
		n, err := L.ObjLen(1)
		if err != nil {
			t.Fatal(err)
		}
		if n != 3 {
			t.Errorf("ObjLen = %d, want 3", n)
		}
	})

	t.Run("border length of a holey sequence", func(t *testing.T) {
		// {[1]=3, [3]=1}: luaH_getn's border search (the tb06 pin: #t = 1).
		L := runtime.NewState()
		pushNativeFrame(t, L)
		tbl := table.New()
		tbl.Set(value.Int(1), value.Int(3))
		tbl.Set(value.Int(3), value.Int(1))
		L.Push(tbl.Wrap())
		n, err := L.ObjLen(1)
		if err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Errorf("ObjLen = %d, want 1 (the official border)", n)
		}
	})

	t.Run("__len function", func(t *testing.T) {
		L := runtime.NewState()
		pushNativeFrame(t, L)
		mt := table.New()
		mt.Set(value.Str("__len"), runtime.WrapFunction(tmNative(value.Int(3), nil, nil, nil)))
		tbl := table.New()
		tbl.SetMetatable(mt)
		L.Push(tbl.Wrap())
		n, err := L.ObjLen(1)
		if err != nil {
			t.Fatal(err)
		}
		if n != 3 {
			t.Errorf("ObjLen = %d, want 3", n)
		}
	})

	t.Run("string byte length", func(t *testing.T) {
		L := runtime.NewState()
		pushNativeFrame(t, L)
		L.Push(value.Str("hello"))
		n, err := L.ObjLen(1)
		if err != nil {
			t.Fatal(err)
		}
		if n != 5 {
			t.Errorf("ObjLen = %d, want 5", n)
		}
	})

	t.Run("non-integral __len result", func(t *testing.T) {
		// The tb05 d3 pin: F2Ieq rejects 2.7; the message is bare.
		L := runtime.NewState()
		pushNativeFrame(t, L)
		mt := table.New()
		mt.Set(value.Str("__len"), runtime.WrapFunction(tmNative(value.Float(2.7), nil, nil, nil)))
		tbl := table.New()
		tbl.SetMetatable(mt)
		L.Push(tbl.Wrap())
		_, err := L.ObjLen(1)
		wantLuaErrMsg(t, err, "object length is not an integer")
	})

	t.Run("number has no length", func(t *testing.T) {
		// The tb05 pin: bare — no varinfo suffix (the C-frame gate).
		L := runtime.NewState()
		pushNativeFrame(t, L)
		L.Push(value.Int(42))
		_, err := L.ObjLen(1)
		wantLuaErrMsg(t, err, "attempt to get length of a number value")
	})
}

func TestCompareApi(t *testing.T) {
	t.Run("primitive equality", func(t *testing.T) {
		L := runtime.NewState()
		pushNativeFrame(t, L)
		L.Push(value.Int(1)) // the first operand slot
		L.Push(value.Int(1)) // the second operand slot
		cases := []struct {
			a, b value.Value
			want bool
		}{
			{value.Int(1), value.Int(1), true},
			{value.Int(1), value.Int(2), false},
			{value.Int(1), value.Float(1.0), true}, // cross-variant numeric equality
			{value.Str("a"), value.Str("a"), true},
			{value.Nil(), value.Nil(), true},
			{value.Bool(false), value.Bool(false), true},
			{value.Int(1), value.Str("1"), false},
		}
		for i, tc := range cases {
			L.Set(2, tc.a)
			L.Set(3, tc.b)
			got, err := L.Compare(1, 2, runtime.CmpEq)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("case %d: compare(%v, %v) = %v, want %v", i, tc.a, tc.b, got, tc.want)
			}
		}
	})

	t.Run("table equality via identity and __eq", func(t *testing.T) {
		L := runtime.NewState()
		pushNativeFrame(t, L)
		same := table.New()
		other := table.New()
		L.Push(same.Wrap()) // first operand
		L.Push(same.Wrap()) // second operand: the same object
		got, err := L.Compare(1, 2, runtime.CmpEq)
		if err != nil || !got {
			t.Errorf("same object: %v, %v — want true", got, err)
		}
		L.Set(2, other.Wrap())
		got, err = L.Compare(1, 2, runtime.CmpEq)
		if err != nil || got {
			t.Errorf("distinct objects, no __eq: %v, %v — want false", got, err)
		}
		// __eq on t2's metatable is consulted (equalobj: t1's first, then
		// t2's — lvm.c:598-616).
		mt := table.New()
		mt.Set(value.Str("__eq"), runtime.WrapFunction(tmNative(value.Bool(true), nil, nil, nil)))
		other.SetMetatable(mt)
		got, err = L.Compare(1, 2, runtime.CmpEq)
		if err != nil || !got {
			t.Errorf("__eq true: %v, %v — want true", got, err)
		}
		mt2 := table.New()
		mt2.Set(value.Str("__eq"), runtime.WrapFunction(tmNative(value.Bool(false), nil, nil, nil)))
		other.SetMetatable(mt2)
		got, err = L.Compare(1, 2, runtime.CmpEq)
		if err != nil || got {
			t.Errorf("__eq false: %v, %v — want false", got, err)
		}
	})

	t.Run("primitive ordering", func(t *testing.T) {
		L := runtime.NewState()
		pushNativeFrame(t, L)
		L.Push(value.Int(0)) // first operand (overwritten per case)
		L.Push(value.Int(0)) // second operand (overwritten per case)
		type tc struct {
			a, b   value.Value
			op     int
			want   bool
			errMsg string
		}
		cases := []tc{
			{value.Int(1), value.Int(2), runtime.CmpLt, true, ""},
			{value.Int(2), value.Int(1), runtime.CmpLt, false, ""},
			{value.Int(1), value.Float(1.0), runtime.CmpLt, false, ""},
			{value.Str("a"), value.Str("b"), runtime.CmpLt, true, ""},
			{value.Str("b"), value.Str("a"), runtime.CmpLt, false, ""},
			{value.Int(1), value.Int(1), runtime.CmpLe, true, ""},
			{value.Int(2), value.Int(1), runtime.CmpLe, false, ""},
			{value.Str("a"), value.Str("a"), runtime.CmpLe, true, ""},
			{value.Int(1), value.Str("a"), runtime.CmpLt, false, "attempt to compare number with string"},
			{value.Str("a"), value.Int(1), runtime.CmpLt, false, "attempt to compare string with number"},
			{value.Int(1), value.Str("a"), runtime.CmpLe, false, "attempt to compare number with string"},
		}
		for i, c := range cases {
			L.Set(2, c.a)
			L.Set(3, c.b)
			got, err := L.Compare(1, 2, c.op)
			if c.errMsg != "" {
				wantLuaErrMsg(t, err, c.errMsg)
				continue
			}
			if err != nil {
				t.Fatalf("case %d: %v", i, err)
			}
			if got != c.want {
				t.Errorf("case %d: compare(%v, %v, op %d) = %v, want %v", i, c.a, c.b, c.op, got, c.want)
			}
		}
	})

	t.Run("__lt ordering with raw operands", func(t *testing.T) {
		// The tb06 t11 shape: the metamethod receives the RAW elements
		// (findBinTM: p1's metatable first, then p2's — ltm.c:137-145), so
		// a mixed object/number pair passes the number through untouched.
		L := runtime.NewState()
		pushNativeFrame(t, L)
		var gotA, gotB value.Value
		mt := table.New()
		mt.Set(value.Str("__lt"), runtime.WrapFunction(&runtime.Function{
			Native: func(L *runtime.State) (int, error) {
				gotA = L.Get(L.Ci().Func + 1)
				gotB = L.Get(L.Ci().Func + 2)
				// a < b only when both are the object with the smaller v.
				ta, _ := table.AsTable(gotA)
				tb, _ := table.AsTable(gotB)
				if ta == nil || tb == nil {
					return 1, L.Push(value.Bool(false))
				}
				less, err := value.Less(ta.Get(value.Str("v")), tb.Get(value.Str("v")))
				if err != nil {
					return 0, err
				}
				return 1, L.Push(value.Bool(less))
			},
		}))
		mk := func(v int64) value.Value {
			tbl := table.New()
			tbl.Set(value.Str("v"), value.Int(v))
			tbl.SetMetatable(mt)
			return tbl.Wrap()
		}
		L.Push(mk(2))        // first operand: the __lt carrier
		L.Push(value.Int(1)) // second operand: the raw number passes to __lt
		top := L.Top()
		got, err := L.Compare(1, 2, runtime.CmpLt)
		if err != nil {
			t.Fatal(err)
		}
		if got {
			t.Error("compare(mk(2), 1) = true, want false (2 is not < 1)")
		}
		if !value.Equal(gotB, value.Int(1)) {
			t.Errorf("__lt second operand = %v, want the raw 1", gotB)
		}
		if L.Top() != top {
			t.Errorf("top = %d, want %d", L.Top(), top)
		}
	})

	t.Run("__le falls back to __lt negated", func(t *testing.T) {
		// The LUA_COMPAT_LT_LE arm (ltm.c:210-213; probe p08): with only
		// __lt defined, 'a <= b' is '!(b < a)'.
		L := runtime.NewState()
		pushNativeFrame(t, L)
		mk := func(always bool) value.Value {
			mt := table.New()
			mt.Set(value.Str("__lt"), runtime.WrapFunction(tmNative(value.Bool(always), nil, nil, nil)))
			tbl := table.New()
			tbl.SetMetatable(mt)
			return tbl.Wrap()
		}
		L.Push(mk(false)) // first operand: __lt always false
		L.Push(mk(false)) // second operand (findBinTM consults p2's mt FIRST
		// in the __lt fallback — ltm.c:211 — so both sides carry the same
		// metamethod and the negation result is unambiguous).
		got, err := L.Compare(1, 2, runtime.CmpLe)
		if err != nil {
			t.Fatal(err)
		}
		if !got {
			t.Error("a <= b with __lt=false: got false, want true (!(false))")
		}
		L.Set(2, mk(true)) // __lt always true on both operands
		L.Set(3, mk(true))
		got, err = L.Compare(1, 2, runtime.CmpLe)
		if err != nil {
			t.Fatal(err)
		}
		if got {
			t.Error("a <= b with __lt=true: got true, want false (!(true))")
		}
	})

	t.Run("unknown op returns false", func(t *testing.T) {
		// The official release build's api_check is a no-op: 'i' stays 0
		// (lapi.c:354/365) — the unreachable arm matches that.
		L := runtime.NewState()
		pushNativeFrame(t, L)
		L.Push(value.Int(1))
		L.Push(value.Int(1))
		got, err := L.Compare(1, 2, 99)
		if err != nil || got {
			t.Errorf("Compare(op 99) = %v, %v — want false, nil", got, err)
		}
	})
}
