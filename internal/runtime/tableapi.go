package runtime

// STD-003: the C-API table-access seams (official lua_geti/lua_seti/lua_len/
// lua_compare — lapi.c:695-709/877-893/1300-1307/351-369). The metamethod
// machinery behind them (luaV_finishget/finishset, luaV_objlen,
// luaV_equalobj/lessthan/lessequal) lives in the VM package — the same
// package split as luaFramePrep/luaExecute/luaFinishOp — so the runtime
// declares the seams here and the vm package registers its implementations
// in its init (wire.go), once, at package init. An embedder that links
// internal/runtime without internal/vm keeps the explicit ErrUnimplemented
// boundary: the methods fail loudly instead of silently doing nothing
// (CLAUDE.md §6).
//
// Index convention: the methods take 1-based frame-relative pseudo-indices —
// the official lua_geti/lua_seti/lua_len/lua_compare convention (index2addr
// resolves them against L->ci->func, lapi.c) — and resolve them to absolute
// stack slots internally. The absolute-index primitives (Get/Set/Push/Top)
// keep the golua54 convention; the split mirrors the official layering (the
// C API speaks pseudo-indices, the internals speak StkId).
//
// Stack discipline: the official functions leave lua_geti's result on top
// (api_incr_top) and consume lua_seti's value from top (L->top.p--). The
// golua54 methods are value-level — they return the result and take the
// value as an argument — because the stack dance is internal to the C API;
// the observable effects (the value, the metamethod calls with their
// arguments, the error shapes) are identical. The reservations the VM-side
// implementations make land above the whole native frame window, exactly
// where the official pushes do (precallC's MinStack margin, ldo.c:542-561).

import (
	"github.com/huism/golua54/internal/value"
)

// Comparison operations for Compare (official LUA_OPEQ/LUA_OPLT/LUA_OPLE,
// lua.h:233-235).
const (
	CmpEq = iota
	CmpLt
	CmpLe
)

// tableGetHook resolves obj[key] through the __index chain (official
// lua_geti -> luaV_finishget, lapi.c:695-709). objIdx is the ABSOLUTE stack
// slot of the object (the runtime method resolves the pseudo-index); the
// hook returns the result value.
var tableGetHook func(L *State, objIdx int, key value.Value) (value.Value, error)

// tableSetHook stores obj[key] = val through the __newindex chain (official
// lua_seti -> luaV_finishset, lapi.c:877-893). objIdx is ABSOLUTE.
var tableSetHook func(L *State, objIdx int, key, val value.Value) error

// tableLenHook computes the metamethod-aware length (official lua_len ->
// luaV_objlen, lapi.c:1300-1307). objIdx is ABSOLUTE; the hook returns the
// RAW length value (the integer conversion is luaL_len's own layer —
// ObjLen below).
var tableLenHook func(L *State, objIdx int) (value.Value, error)

// tableCompareHook compares two values with metamethod dispatch (official
// lua_compare -> luaV_equalobj/lessthan/lessequal, lapi.c:351-369). i1/i2
// are ABSOLUTE stack slots; op is one of CmpEq/CmpLt/CmpLe.
var tableCompareHook func(L *State, i1, i2, op int) (bool, error)

// SetTableGet registers the metamethod-aware table get (official lua_geti).
// Called once by the vm package's init; tests may override it temporarily
// (package-internal assignments), same pattern as SetLuaFramePrep.
func SetTableGet(fn func(L *State, objIdx int, key value.Value) (value.Value, error)) {
	tableGetHook = fn
}

// SetTableSet registers the metamethod-aware table set (official lua_seti).
// Called once by the vm package's init; tests may override it temporarily.
func SetTableSet(fn func(L *State, objIdx int, key, val value.Value) error) {
	tableSetHook = fn
}

// SetTableLen registers the metamethod-aware length (official lua_len).
// Called once by the vm package's init; tests may override it temporarily.
func SetTableLen(fn func(L *State, objIdx int) (value.Value, error)) {
	tableLenHook = fn
}

// SetTableCompare registers the metamethod-aware comparison (official
// lua_compare). Called once by the vm package's init; tests may override it
// temporarily.
func SetTableCompare(fn func(L *State, i1, i2, op int) (bool, error)) {
	tableCompareHook = fn
}

// GetIndexed mirrors lua_geti (lapi.c:695-709): resolve obj[key] following
// the __index chain. idx is the 1-based frame-relative pseudo-index of the
// object; key is the RAW key value (the official setivalue(&aux, n) form —
// no key normalization happens here; luaV_finishget dispatches with it
// as-is). The official returns the result's type and leaves it on top;
// golua54 returns the value and restores top (file doc).
func (L *State) GetIndexed(idx int, key value.Value) (value.Value, error) {
	if tableGetHook == nil {
		return value.Nil(), &ErrUnimplemented{What: "metamethod-aware table get (VM not wired)"}
	}
	return tableGetHook(L, L.Ci().Func+idx, key)
}

// SetIndexed mirrors lua_seti (lapi.c:877-893): store obj[key] = val
// following the __newindex chain. The official pops the value from top;
// golua54 takes it as an argument (file doc).
func (L *State) SetIndexed(idx int, key, val value.Value) error {
	if tableSetHook == nil {
		return &ErrUnimplemented{What: "metamethod-aware table set (VM not wired)"}
	}
	return tableSetHook(L, L.Ci().Func+idx, key, val)
}

// ObjLen mirrors luaL_len (lauxlib.h:899-908): the metamethod-aware length
// (lua_len -> luaV_objlen) converted to an integer through the official
// tointeger chain — the tointeger macro (lvm.h:62-64) routes non-integers
// through luaV_tointeger with LUA_FLOORN2I = F2Ieq (lvm.h:35-36: floats
// need an exact integral value), and luaV_tointeger coerces strings through
// the full-consumption parse (l_strton, lvm.c:90-98) before the same
// conversion. A non-integral result raises the bare "object length is not
// an integer" — luaL_error from a C frame, so no "src:line: " decoration
// (luaG_runerror's isLua gate, ldebug.c:856; probe tb05: __len returning
// 2.7 fails while 2.0 and "3" pass).
func (L *State) ObjLen(idx int) (int64, error) {
	if tableLenHook == nil {
		return 0, &ErrUnimplemented{What: "metamethod-aware length (VM not wired)"}
	}
	v, err := tableLenHook(L, L.Ci().Func+idx)
	if err != nil {
		return 0, err
	}
	if n, ok := toIntegerLen(v); ok {
		return n, nil
	}
	return 0, L.Raise(L.NewString("object length is not an integer")) // GC-010
}

// toIntegerLen is the official tointeger conversion for the length result
// (lvm.h:62-64 -> luaV_tointeger, lvm.c:154-159): integers pass, floats
// need an exact integral value (F2Ieq), strings coerce through the
// full-consumption Str2Num and recurse (the official replaces obj with the
// parsed number, lvm.c:156-157); anything else fails.
func toIntegerLen(v value.Value) (int64, bool) {
	switch v.Kind() {
	case value.KindInt:
		return v.Int(), true
	case value.KindFloat:
		return v.ToInt(value.F2Ieq)
	case value.KindString:
		nv, ok := value.Str2Num(v.Str())
		if !ok {
			return 0, false
		}
		return toIntegerLen(nv)
	default:
		return 0, false
	}
}

// Compare mirrors lua_compare (lapi.c:351-369): OPEQ -> luaV_equalobj,
// OPLT -> luaV_lessthan, OPLE -> luaV_lessequal — "may call tag method"
// (the official's own comment): numbers and strings compare primitive
// (LTnum/l_strcmp), everything else dispatches __lt/__le through
// luaT_callorderTM. i1/i2 are 1-based frame-relative pseudo-indices.
func (L *State) Compare(i1, i2, op int) (bool, error) {
	if tableCompareHook == nil {
		return false, &ErrUnimplemented{What: "value comparison with metamethods (VM not wired)"}
	}
	return tableCompareHook(L, L.Ci().Func+i1, L.Ci().Func+i2, op)
}
