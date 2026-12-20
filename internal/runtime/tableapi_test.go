package runtime

// STD-003 runtime-side coverage: the seam boundary (unwired -> explicit
// ErrUnimplemented), the pseudo-index resolution (Ci().Func + idx, the
// official index2addr convention), and the ObjLen integer-conversion chain
// (luaL_len -> tointeger, lvm.h:62-64: F2Ieq + l_strton full-consumption
// string coercion — probes tb05 d3/d7). The metamethod behavior itself is
// covered in the vm package (api_table_test.go), where the real seams are
// wired.

import (
	"errors"
	"math"
	"testing"

	"github.com/huism/golua54/internal/value"
)

// pushNativeFrame builds the frame shape precallC creates for a native call
// (call.go:377-393): a CistC frame whose Func slot anchors the pseudo-index
// resolution. NewState leaves the base sentinel frame with top past its nil
// "function" slot (state.go:261-262), so the native's function slot is the
// next free one — the real caller has placed the function value there before
// precallC. The hooks never read the function slot itself.
func pushNativeFrame(t *testing.T, L *State) {
	t.Helper()
	funcIdx := L.Top()  // the next free slot
	L.Push(value.Nil()) // the frame's function slot placeholder
	L.PushFrame(&CallInfo{Func: funcIdx, Top: L.top + MinStack, Status: CistC})
}

func TestTableApiUnwired(t *testing.T) {
	// A runtime-only embedder (vm not linked) keeps the explicit boundary —
	// every seam method fails loudly instead of silently doing nothing
	// (CLAUDE.md §6; same contract as Precall's Lua-closure arm).
	L := NewState()
	pushNativeFrame(t, L)

	if _, err := L.GetIndexed(1, value.Int(1)); !errors.As(err, new(*ErrUnimplemented)) {
		t.Errorf("GetIndexed err = %v, want *ErrUnimplemented", err)
	}
	if err := L.SetIndexed(1, value.Int(1), value.Int(2)); !errors.As(err, new(*ErrUnimplemented)) {
		t.Errorf("SetIndexed err = %v, want *ErrUnimplemented", err)
	}
	if _, err := L.ObjLen(1); !errors.As(err, new(*ErrUnimplemented)) {
		t.Errorf("ObjLen err = %v, want *ErrUnimplemented", err)
	}
	if _, err := L.Compare(1, 2, CmpEq); !errors.As(err, new(*ErrUnimplemented)) {
		t.Errorf("Compare err = %v, want *ErrUnimplemented", err)
	}
}

func TestTableApiStubRouting(t *testing.T) {
	// The stubs record the ABSOLUTE slot they were handed: the methods
	// resolve the 1-based frame-relative pseudo-index against Ci().Func
	// (the official index2addr), and Compare resolves both operands.
	L := NewState()
	pushNativeFrame(t, L)
	L.Push(value.Str("obj")) // slot 1
	L.Push(value.Int(2))     // slot 2
	L.Push(value.Bool(true)) // slot 3

	var gotIdx, gotI1, gotI2, gotOp int
	var gotKey, gotVal value.Value

	savedGet, savedSet := tableGetHook, tableSetHook
	savedLen, savedCmp := tableLenHook, tableCompareHook
	t.Cleanup(func() {
		tableGetHook, tableSetHook = savedGet, savedSet
		tableLenHook, tableCompareHook = savedLen, savedCmp
	})

	tableGetHook = func(_ *State, objIdx int, key value.Value) (value.Value, error) {
		gotIdx, gotKey = objIdx, key
		return value.Int(-1), nil
	}
	tableSetHook = func(_ *State, objIdx int, key, val value.Value) error {
		gotIdx, gotKey, gotVal = objIdx, key, val
		return nil
	}
	tableLenHook = func(_ *State, objIdx int) (value.Value, error) {
		gotIdx = objIdx
		return value.Int(7), nil
	}
	tableCompareHook = func(_ *State, i1, i2, op int) (bool, error) {
		gotI1, gotI2, gotOp = i1, i2, op
		return true, nil
	}

	// The frame anchors at funcIdx (1 for a bare state); the objects sit at
	// funcIdx+1..funcIdx+3, so pseudo-index 1 resolves to absolute slot 2.
	if v, err := L.GetIndexed(1, value.Str("k")); err != nil || v != value.Int(-1) {
		t.Fatalf("GetIndexed = %v, %v", v, err)
	}
	if gotIdx != 2 || !value.Equal(gotKey, value.Str("k")) {
		t.Errorf("GetIndexed resolved slot %d key %v, want 2 / \"k\"", gotIdx, gotKey)
	}
	if err := L.SetIndexed(2, value.Int(9), value.Float(1.5)); err != nil {
		t.Fatalf("SetIndexed: %v", err)
	}
	if gotIdx != 3 || gotKey != value.Int(9) || gotVal != value.Float(1.5) {
		t.Errorf("SetIndexed resolved slot %d key %v val %v, want 3 / 9 / 1.5", gotIdx, gotKey, gotVal)
	}
	if n, err := L.ObjLen(1); err != nil || n != 7 {
		t.Fatalf("ObjLen = %d, %v", n, err)
	}
	if gotIdx != 2 {
		t.Errorf("ObjLen resolved slot %d, want 2", gotIdx)
	}
	if ok, err := L.Compare(1, 2, CmpLe); err != nil || !ok {
		t.Fatalf("Compare = %v, %v", ok, err)
	}
	if gotI1 != 2 || gotI2 != 3 || gotOp != CmpLe {
		t.Errorf("Compare resolved %d %d op %d, want 2 3 op %d", gotI1, gotI2, gotOp, CmpLe)
	}
}

func TestObjLenConversion(t *testing.T) {
	// luaL_len's integer conversion (lauxlib.h:899-908): the raw length
	// value goes through the tointeger chain — ints pass, floats need an
	// exact integral value (LUA_FLOORN2I = F2Ieq), strings coerce through
	// the full-consumption parse (l_strton, lvm.c:90-98) and recurse.
	// Failure raises the bare "object length is not an integer" (a C-frame
	// luaL_error carries no "src:line: " decoration, ldebug.c:856; probe
	// tb05 d3: __len returning 2.7 fails while 2.0 and "3" pass).
	cases := []struct {
		name    string
		ret     value.Value
		want    int64
		wantErr string
	}{
		{"int passes", value.Int(3), 3, ""},
		{"zero", value.Int(0), 0, ""},
		{"negative", value.Int(-2), -2, ""},
		{"integral float", value.Float(2.0), 2, ""},
		{"non-integral float", value.Float(2.7), 0, "object length is not an integer"},
		{"NaN float", value.Float(math.NaN()), 0, "object length is not an integer"},
		{"numeric string", value.Str("4"), 4, ""},
		{"integral float string", value.Str("5.0"), 5, ""},
		{"non-integral float string", value.Str("5.5"), 0, "object length is not an integer"},
		{"non-numeric string", value.Str("3x"), 0, "object length is not an integer"},
		{"partial numeric string", value.Str("42abc"), 0, "object length is not an integer"},
		{"empty string", value.Str(""), 0, "object length is not an integer"},
		{"bool", value.Bool(true), 0, "object length is not an integer"},
		{"nil", value.Nil(), 0, "object length is not an integer"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			L := NewState()
			pushNativeFrame(t, L)
			saved := tableLenHook
			t.Cleanup(func() { tableLenHook = saved })
			tableLenHook = func(_ *State, _ int) (value.Value, error) {
				return tc.ret, nil
			}
			got, err := L.ObjLen(1)
			if tc.wantErr != "" {
				var e *Error
				if !errors.As(err, &e) {
					t.Fatalf("err = %v (%T), want *Error", err, err)
				}
				if e.Error() != tc.wantErr {
					t.Errorf("message = %q, want bare %q", e.Error(), tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ObjLen: %v", err)
			}
			if got != tc.want {
				t.Errorf("ObjLen = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestObjLenHookErrorPassesThrough(t *testing.T) {
	// A metamethod failure inside the length hook (e.g. __len raising, or
	// "attempt to get length of a number value" from objlen's typeerror)
	// surfaces unchanged — ObjLen adds nothing on the error path.
	L := NewState()
	pushNativeFrame(t, L)
	sentinel := L.Raise(value.Str("tm boom"))
	saved := tableLenHook
	t.Cleanup(func() { tableLenHook = saved })
	tableLenHook = func(_ *State, _ int) (value.Value, error) {
		return value.Nil(), sentinel
	}
	if _, err := L.ObjLen(1); err != sentinel {
		t.Errorf("ObjLen err = %v, want the hook's error unchanged", err)
	}
}
