// Package table implements the Lua 5.4 table library (ltablib.c) as a
// function-by-function port: concat, insert, pack, unpack, remove, move,
// sort (STD-003; the quicksort engine lives in sort.go).
//
// NOTE: docs/TASKS.md registered this task as "ltablelib.c"; the official
// file is ltablib.c (verified against lua-5.4.9-src, the file header and
// the tab_funcs[] registration). The correction travels with the STD-003
// evidence.
//
// Metamethod access goes through the STD-003 C-API seams (runtime/
// tableapi.go — GetIndexed/SetIndexed/ObjLen/Compare, official lua_geti/
// lua_seti/lua_len/lua_compare). The natives read arguments through the
// frame-relative pseudo-index convention (Ci().Func+arg) and never perform
// the official stack dance themselves: the seams own the reservation/pop
// internals (vm/api_table.go), so the value-level protocol here matches the
// official observable effects (metamethod calls, error shapes, top
// restoration) one for one.
//
// Error decoration follows the official two-channel rule (ADR-0008):
//
//   - libError mirrors luaL_error (lauxlib.c:235-243): luaL_where(L, 1) +
//     message + lua_error. This library's bare-message errors ("wrong number
//     of arguments to 'insert'", "too many results to unpack", "invalid
//     value (%s) at index %d in table for 'concat'", "invalid order function
//     for sorting") are luaL_error sites: from a Lua caller they carry the
//     "file:line: " prefix, from a C caller (pcall-direct) they stay bare —
//     the goldens pin both shapes (tb01-tb05 bare; the decorated shapes
//     arrive with the harness runs).
//   - argError/typeError mirror luaL_argerror/luaL_typeerror
//     (lauxlib.c:176-205). The STD-007 seam (L.ArgName) resolves the name:
//     a Lua caller yields the call-site name (equal to the registered name
//     for direct calls), the method kind drives the official arg--
//     adjustment (VM-010 closed the KI-028(1)(2) arms — n05/n06 battery);
//     the NULL arm takes funcName: "table."+registered (the
//     package.loaded-scan fallback shape the goldens pin: "bad argument #1
//     to 'table.insert' (table expected, got number)").
//
// Registered deviations / convergence notes:
//
//   - checktab's duck branch fires for NON-TABLES only (the official's
//     structure: the LUA_TTABLE arm returns before any metatable
//     inspection) — a table with a partial metatable passes directly
//     (probes tb02 d2 / tb03 d2).
//   - __name is unreachable for this library's error types: luaL_typeerror
//     consults the object's __name metafield, but the table library only
//     ever typeerrors nil/boolean/number/string/function/thread/userdata
//     values, and golua54 userdata carries no per-object metatable — the
//     official's setmetatable-on-userdata __name path has no expression
//     here (documented gap, same family as the string library's).
//   - Stale-slot reads beyond top: the official index2addr reads whatever a
//     pseudo-index past top finds (the stack is reused across calls); the
//     probes (popt/pstale) show optional-argument defaults behave as
//     none/nil regardless. stackArg renders a missing argument as
//     LUA_TNONE ("no value" / default), reproducing every pinned behavior;
//     golua54's zeroed stack makes the question moot (convergence note).
//   - tpack is a value-based port: the official rotates the result table
//     through lua_insert(1) and fills with lua_seti; a fresh table carries
//     no metatable, so the metamethod-aware seti degenerates to the raw
//     store and the two are observationally identical. The result table
//     joins the GC group at birth (L.JoinTable — the official
//     lua_createtable chains every table from birth; OP_NEWTABLE's pattern).
//     The stored children arrive already chained from the caller's context,
//     and the fresh table is not weak, so the store-time registration seam
//     (RegisterTableStore — weak-table dead-key coloring) does not apply.
//   - l_randomizePivot substitutes the wall clock (time.Now): clock() is
//     libc and unavailable without cgo; the observable class is identical
//     (a non-reproducible uint32 re-randomizing pivot choice, consulted
//     only for imbalanced partitions of arrays larger than RANLIMIT) —
//     see sort.go's randomizePivot.
package table

import (
	"fmt"
	"math"
	"strings"

	"github.com/huism/golua54/internal/runtime"
	luaTable "github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// ---- lauxlib.c mirrors (error construction) ----

// libError mirrors luaL_error (lauxlib.c:235-243): the where(1) "file:line: "
// prefix from the immediate caller frame plus the message, raised as the Lua
// error value. A C or absent caller frame yields the bare message (the
// goldens' pcall-direct shapes).
func libError(L *runtime.State, format string, args ...any) error {
	msg := fmt.Sprintf(format, args...)
	return L.Raise(L.NewString(L.Where(1) + msg))
}

// funcName is the NULL-arm name fallback (argError consults the STD-007
// resolver first — see the package doc): a present-but-unnamed Lua caller
// frame (the funcnamefromcode chain failed — the KI-028(6) residual
// topology) traces to the bare registered name; anything else (C frame,
// pcall boundary, bare state) takes the package.loaded-scan fallback shape
// "table.<name>".
func funcName(L *runtime.State, registered string) string {
	if L.Where(1) != "" {
		return registered
	}
	return "table." + registered
}

// argError mirrors luaL_argerror (lauxlib.c:176-191) with the full name
// channel: the STD-007 seam (L.ArgName) resolves the caller-frame name —
// the "method" kind drives the official arg-- adjustment ("do not count
// 'self'", lauxlib.c:181-186) and an adjusted index of 0 becomes the
// distinct "calling '<name>' on bad self" message; the NULL arm (a C-frame
// caller chain, a tail call) takes the package.loaded-scan fallback
// (funcName). Raised through libError (the official where(1) decoration).
func argError(L *runtime.State, arg int, fname, extra string) error {
	name, kind := L.ArgName()
	if kind == "method" {
		arg-- // "do not count 'self'" (lauxlib.c:182)
		if arg == 0 {
			return libError(L, "calling '%s' on bad self (%s)", name, extra)
		}
	}
	if name == "" {
		name = funcName(L, fname)
	}
	return libError(L, "bad argument #%d to '%s' (%s)", arg, name, extra)
}

// typeError mirrors luaL_typeerror (lauxlib.c:194-205): the "%s expected,
// got %s" body inside the argerror shape. A missing argument reads "no
// value" (lua_typename(LUA_TNONE)).
func typeError(L *runtime.State, arg int, fname, want, got string) error {
	return argError(L, arg, fname, want+" expected, got "+got)
}

// stackArg reads argument #arg (1-based, frame-relative) and reports whether
// it exists. A missing argument is the official LUA_TNONE: callers render it
// as "no value" rather than reading a stale slot (package doc).
func stackArg(L *runtime.State, arg int) (value.Value, bool) {
	if arg > L.GetTop() {
		return value.Nil(), false
	}
	return L.Get(L.Ci().Func + arg), true
}

// ---- lauxlib.c mirrors (argument checks) ----

// checkString mirrors luaL_checklstring (lauxlib.c:405-409 -> lua_tolstring
// + tag_error LUA_TSTRING): strings pass; numbers convert through
// value.NumberToString and REPLACE the stack slot (the official lua_tolstring
// pollutes the number into a string — unobservable from Lua here, ported for
// fidelity); anything else is "string expected, got X".
func checkString(L *runtime.State, arg int, fname string) (string, error) {
	v, ok := stackArg(L, arg)
	if !ok {
		return "", typeError(L, arg, fname, "string", "no value")
	}
	switch v.Kind() {
	case value.KindString:
		return v.Str(), nil
	case value.KindInt, value.KindFloat:
		s := value.NumberToString(v)
		L.Set(L.Ci().Func+arg, L.NewString(s)) // lua_tolstring slot replacement
		return s, nil
	default:
		// The official tag_error -> luaL_typeerror channel is __name-aware
		// (lauxlib.c:194-205; CONF-001/B2).
		return "", typeError(L, arg, fname, "string", runtime.TypeArgName(L, v))
	}
}

// optString mirrors luaL_optlstring (lauxlib.c:412-420): a missing or nil
// argument takes the default; otherwise checkString.
func optString(L *runtime.State, arg int, def, fname string) (string, error) {
	v, ok := stackArg(L, arg)
	if !ok || v.IsNil() {
		return def, nil
	}
	return checkString(L, arg, fname)
}

// checkInteger mirrors luaL_checkinteger (lauxlib.c:445-451 -> interror):
// integers pass, floats need an exact integral value ("number has no integer
// representation"), numeric strings coerce through the full-consumption
// Str2Num (probed: table.remove(t, "2") works), anything else is "number
// expected, got X".
func checkInteger(L *runtime.State, arg int, fname string) (int64, error) {
	v, ok := stackArg(L, arg)
	if !ok {
		return 0, typeError(L, arg, fname, "number", "no value")
	}
	return checkIntegerVal(L, arg, fname, v)
}

func checkIntegerVal(L *runtime.State, arg int, fname string, v value.Value) (int64, error) {
	switch v.Kind() {
	case value.KindInt:
		return v.Int(), nil
	case value.KindFloat:
		if i, ok := v.ToInt(value.F2Ieq); ok {
			return i, nil
		}
		return 0, argError(L, arg, fname, "number has no integer representation")
	case value.KindString:
		nv, ok := value.Str2Num(v.Str())
		if !ok {
			return 0, typeError(L, arg, fname, "number", "string")
		}
		return checkIntegerVal(L, arg, fname, nv)
	default:
		return 0, typeError(L, arg, fname, "number", v.TypeName())
	}
}

// optInteger mirrors luaL_optinteger (lauxlib.c:455-458): a missing or nil
// argument takes the default; otherwise checkInteger.
func optInteger(L *runtime.State, arg int, def int64, fname string) (int64, error) {
	v, ok := stackArg(L, arg)
	if !ok || v.IsNil() {
		return def, nil
	}
	return checkInteger(L, arg, fname)
}

// ---- ltablib.c table-mimicry helpers ----

// Operations that an object must define to mimic a table (the official
// ltablib.c:22-25 capability bits).
const (
	tabR  = 1 // read  (__index)
	tabW  = 2 // write (__newindex)
	tabL  = 4 // length (__len)
	tabRW = tabR | tabW
)

// metatableFor is the official lua_getmetatable's resolution (lapi.c:903-928)
// as checktab sees it: a table carries its own metatable slot; a string
// resolves through the string type's default metatable (G(L)->mt[LUA_TSTRING]
// — installed by the string library's createmetatable, lstrlib.c:1851-1862);
// everything else yields nil. golua54 userdata carries no per-object
// metatable, so the official's per-userdata arm has no expression here
// (package doc).
func metatableFor(L *runtime.State, v value.Value) *luaTable.Table {
	switch v.Kind() {
	case value.KindTable:
		if tbl, ok := luaTable.AsTable(v); ok {
			return tbl.Metatable()
		}
	case value.KindString:
		return L.StringMetatable()
	}
	return nil
}

// checktab is the official checktab (ltablib.c:44-58): the object either IS
// a table (the official returns before inspecting any metatable — a table
// with a partial metatable passes directly) or carries a metatable with
// every metamethod the operation needs. The official's checkfield probes the
// metatable with lua_rawget (no __index chain on the metatable itself);
// any missing capability aborts into luaL_checktype's forced error ("table
// expected, got X"). fname is the registered function name for the error
// path — the official derives it from the frame, golua54 threads it (see
// funcName).
func checktab(L *runtime.State, arg, what int, fname string) error {
	v, ok := stackArg(L, arg)
	if !ok {
		// LUA_TNONE: lua_typename renders "no value" (the golden's
		// insert() shape — probe tb02), and lua_getmetatable on a past-top
		// slot finds nothing (the stale-slot probes pin the defaults).
		return typeError(L, arg, fname, "table", "no value")
	}
	if v.Kind() == value.KindTable {
		return nil // the official's first arm: tables pass directly
	}
	mt := metatableFor(L, v)
	if mt == nil {
		return typeError(L, arg, fname, "table", v.TypeName())
	}
	// The official's short-circuit chain: (!(what & TAB_R) || checkfield(...))
	// && ... — each failed checkfield aborts into the same forced error.
	if what&tabR != 0 && mt.Get(L.NewString("__index")).IsNil() {
		return typeError(L, arg, fname, "table", v.TypeName())
	}
	if what&tabW != 0 && mt.Get(L.NewString("__newindex")).IsNil() {
		return typeError(L, arg, fname, "table", v.TypeName())
	}
	if what&tabL != 0 && mt.Get(L.NewString("__len")).IsNil() {
		return typeError(L, arg, fname, "table", v.TypeName())
	}
	return nil
}

// auxGetn is the official macro (ltablib.c:33): checktab for the required
// capabilities PLUS TAB_L, then luaL_len — the metamethod-aware length
// through the ObjLen seam (F2Ieq integer conversion; the bare "object
// length is not an integer" on failure). The TAB_L OR is the macro's own:
// every length-reading function requires __len on non-table objects, so a
// string carrying the official STRING metatable (__index present, __len
// absent — probe auxprobe2 against lua 5.4.9) is rejected by all four with
// "table expected, got <type>" instead of reaching the length call.
func auxGetn(L *runtime.State, arg, what int, fname string) (int64, error) {
	if err := checktab(L, arg, what|tabL, fname); err != nil {
		return 0, err
	}
	return L.ObjLen(arg)
}

// intopAdd is luaL_intop(+, a, b) (lauxlib.h:161): the addition wraps
// modulo 2^64 — the official relies on the wraparound for the "first empty
// element" bound (an insert into a table of length MAXINTEGER yields e ==
// MININTEGER, and the unsigned bound checks still classify correctly).
func intopAdd(a, b int64) int64 { return int64(uint64(a) + uint64(b)) }

// ---- ltablib.c natives ----

// ConcatNative is tconcat (ltablib.c:157-172): the interval [i, last) joins
// every element with sep, then the last element when the interval is
// non-empty (i == last). addfield's element check is lua_isstring — string
// OR number (cvt2str, lvm.h:16-19: numbers convert through lua_tolstring);
// anything else raises the bare "invalid value (%s) at index %d in table
// for 'concat'" with the official lua_typename of the element (probes tb01:
// boolean/table/function/nil shapes, index %d, including index 0 and indices
// past #t).
func ConcatNative(L *runtime.State) (int, error) {
	const fname = "concat"
	last, err := auxGetn(L, 1, tabR, fname)
	if err != nil {
		return 0, err
	}
	sep, err := optString(L, 2, "", fname)
	if err != nil {
		return 0, err
	}
	i, err := optInteger(L, 3, 1, fname)
	if err != nil {
		return 0, err
	}
	last, err = optInteger(L, 4, last, fname)
	if err != nil {
		return 0, err
	}
	var b strings.Builder
	addfield := func(i int64) error {
		v, err := L.GetIndexed(1, value.Int(i))
		if err != nil {
			return err
		}
		var s string
		switch {
		case v.IsString():
			s = v.Str()
		case v.IsNumber():
			s = value.NumberToString(v) // lua_tolstring conversion
		default:
			return libError(L, "invalid value (%s) at index %d in table for 'concat'",
				v.TypeName(), i)
		}
		b.WriteString(s)
		return nil
	}
	for ; i < last; i++ {
		if err := addfield(i); err != nil {
			return 0, err
		}
		b.WriteString(sep)
	}
	if i == last { // add last value (if interval was not empty)
		if err := addfield(last); err != nil {
			return 0, err
		}
	}
	if err := L.Push(L.NewString(b.String())); err != nil { // luaL_pushresult
		return 0, err
	}
	return 1, nil
}

// InsertNative is tinsert (ltablib.c:61-92): the 2-arg form appends at the
// first empty element e = #t + 1 (unsigned wrap — intopAdd); the 3-arg form
// checks pos in [1, e] through the official's unsigned comparison and shifts
// [pos, e) up one slot at a time. The bound is [#t+1] — a 3-arg insert at
// #t+1 appends (probe tb02: insert(t, 4, "x") on a 3-element table
// succeeds; pos 0/-1 wrap past the bound). Any other arity raises the BARE
// "wrong number of arguments to 'insert'" (luaL_error from the native). The
// final value is the top of the stack — the last argument (the official's
// lua_seti consumes it).
func InsertNative(L *runtime.State) (int, error) {
	const fname = "insert"
	e, err := auxGetn(L, 1, tabRW, fname)
	if err != nil {
		return 0, err
	}
	e = intopAdd(e, 1) // first empty element
	var pos int64
	switch L.GetTop() {
	case 2: // called with only 2 arguments: append
		pos = e
	case 3:
		pos, err = checkInteger(L, 2, fname)
		if err != nil {
			return 0, err
		}
		// check whether 'pos' is in [1, e]: (Unsigned)pos - 1 < (Unsigned)e
		if uint64(pos)-1 >= uint64(e) {
			return 0, argError(L, 2, fname, "position out of bounds")
		}
		for i := e; i > pos; i-- { // move up elements
			v, err := L.GetIndexed(1, value.Int(i-1))
			if err != nil {
				return 0, err
			}
			if err := L.SetIndexed(1, value.Int(i), v); err != nil {
				return 0, err
			}
		}
	default:
		return 0, libError(L, "wrong number of arguments to 'insert'")
	}
	// lua_seti(L, 1, pos): the value at top — the last argument. Reaching
	// here means the arity was 2 or 3 (the default arm rejected the rest),
	// so the slot exists.
	v := L.Get(L.Ci().Func + L.GetTop())
	if err := L.SetIndexed(1, value.Int(pos), v); err != nil {
		return 0, err
	}
	return 0, nil
}

// RemoveNative is tremove (ltablib.c:95-110): pos defaults to #t (append
// semantics); an explicit pos is validated in [1, #t+1] through the
// official's unsigned comparison (pos == #t+1 is allowed and returns nil —
// probe tb03). The element at pos is the result; the tail shifts down; the
// final slot takes a NIL write through the metamethod-aware seti — a duck's
// __newindex observes it (probe tb03: side[2] is the STRING "nil", the
// tostring of the nil the metamethod received). Exactly one result.
func RemoveNative(L *runtime.State) (int, error) {
	const fname = "remove"
	size, err := auxGetn(L, 1, tabRW, fname)
	if err != nil {
		return 0, err
	}
	pos, err := optInteger(L, 2, size, fname)
	if err != nil {
		return 0, err
	}
	if pos != size { // validate 'pos' if given: (Unsigned)pos - 1 <= (Unsigned)size
		if uint64(pos)-1 > uint64(size) {
			return 0, argError(L, 2, fname, "position out of bounds")
		}
	}
	res, err := L.GetIndexed(1, value.Int(pos)) // result = t[pos]
	if err != nil {
		return 0, err
	}
	// The official loop MUTATES pos (it ends at size), so the final nil
	// write clears the vacated LAST slot — not the removed one (a unit
	// test caught the divergence: t={1,2,3} remove(t,2) must leave
	// {1,3}, not {1,nil,3}).
	for ; pos < size; pos++ { // shift the tail down
		v, err := L.GetIndexed(1, value.Int(pos+1))
		if err != nil {
			return 0, err
		}
		if err := L.SetIndexed(1, value.Int(pos), v); err != nil {
			return 0, err
		}
	}
	if err := L.SetIndexed(1, value.Int(pos), value.Nil()); err != nil { // remove entry t[pos]
		return 0, err
	}
	if err := L.Push(res); err != nil {
		return 0, err
	}
	return 1, nil
}

// MoveNative is tmove (ltablib.c:118-152): copies (1[f], ..., 1[e]) into
// (tt[t], tt[t+1], ...). The destination tt is argument 5 unless it is
// missing or nil (then 1 — probe tb04: an explicit nil destination is the
// same table). Forward copy whenever the destination does not sit behind
// the source in the same table — t > e, t <= f, or a DIFFERENT table (the
// lua_compare OPEQ arm short-circuits: identity is consulted only when
// tt != 1, and an __eq-true destination forces the reverse copy — probe
// tb04); reverse otherwise (the overlapping probes pin both directions).
// The two argchecks reproduce the official's overflow guards ("too many
// elements to move" #3, "destination wrap around" #4) with the C's wrapping
// comparison semantics; boundary values pass (t == MAX-n+1 allowed; f <= 0
// with e < MAX+f allowed — negative indices read nil elements). The
// destination table is the single result.
func MoveNative(L *runtime.State) (int, error) {
	const fname = "move"
	f, err := checkInteger(L, 2, fname)
	if err != nil {
		return 0, err
	}
	e, err := checkInteger(L, 3, fname)
	if err != nil {
		return 0, err
	}
	t, err := checkInteger(L, 4, fname)
	if err != nil {
		return 0, err
	}
	tt := 1 // destination table
	if v, ok := stackArg(L, 5); ok && !v.IsNil() {
		tt = 5
	}
	if err := checktab(L, 1, tabR, fname); err != nil {
		return 0, err
	}
	if err := checktab(L, tt, tabW, fname); err != nil {
		return 0, err
	}
	if e >= f { // otherwise, nothing to move
		// f > 0 || e < LUA_MAXINTEGER + f — the C sum wraps; Go's int64
		// addition reproduces it exactly (MaxInt64+f overflows only for
		// f > 0, which the first clause short-circuits).
		if !(f > 0 || e < math.MaxInt64+f) {
			return 0, argError(L, 3, fname, "too many elements to move")
		}
		n := e - f + 1 // number of elements to move (the checks bound it)
		// t <= LUA_MAXINTEGER - n + 1
		if !(t <= math.MaxInt64-n+1) {
			return 0, argError(L, 4, fname, "destination wrap around")
		}
		forward := t > e || t <= f
		if !forward && tt != 1 {
			// A different destination that compares equal (the __eq duck)
			// counts as overlapping -> reverse copy (probe tb04).
			eq, err := L.Compare(1, tt, runtime.CmpEq)
			if err != nil {
				return 0, err
			}
			forward = !eq
		}
		copyOne := func(src, dst int64) error {
			v, err := L.GetIndexed(1, value.Int(src))
			if err != nil {
				return err
			}
			return L.SetIndexed(tt, value.Int(dst), v)
		}
		if forward { // copy in increasing order (better for rehashing)
			for i := int64(0); i < n; i++ {
				if err := copyOne(f+i, t+i); err != nil {
					return 0, err
				}
			}
		} else { // overlapping ranges in the same table: reverse
			for i := n - 1; i >= 0; i-- {
				if err := copyOne(f+i, t+i); err != nil {
					return 0, err
				}
			}
		}
	}
	dest := L.Get(L.Ci().Func + tt) // return destination table
	if err := L.Push(dest); err != nil {
		return 0, err
	}
	return 1, nil
}

// PackNative is tpack (ltablib.c:181-192): a fresh table holding the
// arguments at 1..n plus the count at "n". The official rotates the new
// table through lua_insert(1) and fills with lua_seti; the value-based port
// below is observationally identical — a fresh table carries no metatable,
// so the metamethod-aware seti degenerates to the raw store (package doc).
// A nil argument is counted but its key vanishes (the nil store removes the
// absent key — probe tb05: pack(1, nil, 3) pairs over "1,3,n"). The result
// table joins the GC group at birth (L.JoinTable — the official
// lua_createtable chains every table from birth; OP_NEWTABLE's pattern).
func PackNative(L *runtime.State) (int, error) {
	n := L.GetTop() // number of elements to pack
	tbl := luaTable.New()
	L.JoinTable(tbl) // GC-001 design D: born into a Lua context
	for i := n; i >= 1; i-- {
		v := L.Get(L.Ci().Func + i)
		if err := tbl.Set(value.Int(int64(i)), v); err != nil {
			return 0, err
		}
	}
	if err := tbl.Set(L.NewString("n"), value.Int(int64(n))); err != nil { // t.n = number of elements
		return 0, err
	}
	if err := L.Push(tbl.Wrap()); err != nil {
		return 0, err
	}
	return 1, nil
}

// UnpackNative is tunpack (ltablib.c:195-212): i defaults to 1; e defaults
// to the metamethod-aware length — the default expression (luaL_len) runs
// ONLY when argument 3 is missing or nil (the luaL_opt expansion), so
// unpack(42, 5, 1) returns 0 without ever taking the length (the i > e arm
// precedes any length error). An empty range (i > e) returns zero results.
// The count n = (Unsigned)e - i wraps by design: a negative i yields extra
// leading nils (probes — unpack(t, 0) on #t=3 gives FOUR values, unpack(t,
// -1) gives FIVE, unpack(t, -2) gives SIX). n >= INT_MAX or a stack that
// cannot hold the results raises the BARE "too many results to unpack".
// There is no checktab: any object with a length works (a string unpacks
// through its byte length and the __index chain; a number raises the objlen
// typeerror "attempt to get length of a number value", bare).
func UnpackNative(L *runtime.State) (int, error) {
	const fname = "unpack"
	i, err := optInteger(L, 2, 1, fname)
	if err != nil {
		return 0, err
	}
	var e int64
	if v, ok := stackArg(L, 3); ok && !v.IsNil() {
		e, err = checkInteger(L, 3, fname)
		if err != nil {
			return 0, err
		}
	} else {
		e, err = L.ObjLen(1) // luaL_opt's default arm: luaL_len(L, 1)
		if err != nil {
			return 0, err
		}
	}
	if i > e { // empty range
		return 0, nil
	}
	n := uint64(e) - uint64(i) // number of elements minus 1 (avoid overflows)
	if n >= 0x7fffffff {       // (unsigned int)INT_MAX
		return 0, libError(L, "too many results to unpack")
	}
	n++
	if err := L.CheckStack(int(n)); err != nil { // !lua_checkstack(++n)
		return 0, libError(L, "too many results to unpack")
	}
	for ; i < e; i++ { // push arg[i..e - 1] (to avoid overflows)
		v, err := L.GetIndexed(1, value.Int(i))
		if err != nil {
			return 0, err
		}
		if err := L.Push(v); err != nil {
			return 0, err
		}
	}
	v, err := L.GetIndexed(1, value.Int(e)) // push last element
	if err != nil {
		return 0, err
	}
	if err := L.Push(v); err != nil {
		return 0, err
	}
	return int(n), nil
}

// ---- luaopen_table (ltablib.c:404-415) ----

// tabFuncs is the official tab_funcs[] registration table (ltablib.c:404-412)
// in official order — concat, insert, pack, unpack, remove, move, sort (NOT
// alphabetical).
var tabFuncs = []struct {
	name string
	fn   runtime.NativeFunc
}{
	{"concat", ConcatNative},
	{"insert", InsertNative},
	{"pack", PackNative},
	{"unpack", UnpackNative},
	{"remove", RemoveNative},
	{"move", MoveNative},
	{"sort", SortNative},
}

// NewLib mirrors luaopen_table (ltablib.c:414-415): luaL_newlib builds the
// library table and registers the functions. The natives are state-free —
// checktab resolves the string type's metatable through L.StringMetatable()
// at call time. The State parameter is the GC-010 charge channel: the
// registration keys go through L.NewString (the official lua_pushstring
// bills on intern miss, lauxlib.c:344-352).
func NewLib(L *runtime.State) (value.Value, error) {
	tbl := luaTable.New()
	for _, r := range tabFuncs {
		if err := tbl.Set(L.NewString(r.name),
			runtime.WrapFunction(&runtime.Function{Native: r.fn})); err != nil {
			return value.Nil(), err
		}
	}
	return tbl.Wrap(), nil
}
