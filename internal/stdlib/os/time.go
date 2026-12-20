package oslib

// os_time / os_difftime mirror loslib.c:346-380. os_time's table form reads the
// nine fields through getfield/getboolfield (lua_tointegerx coercion: exact
// integral values plus numeric strings), fills a struct-tm equivalent, runs the
// mktime equivalent (Go's time.Date normalizes out-of-range fields exactly as
// mktime does), and writes the normalized fields BACK into the input table
// (setallfields, loslib.c:363) — probe o14 pins the mutation. os_difftime pushes
// the difference as a lua_Number (float), loslib.c:377.

import (
	"fmt"
	"math"
	"time"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// osTimeNative mirrors os_time (loslib.c:346-372).
func osTimeNative(L *runtime.State) (int, error) {
	v, ok := stackArg(L, 1)
	if !ok || v.IsNil() {
		// lua_isnoneornil(L, 1) -> time(NULL).
		return 1, L.Push(value.Int(time.Now().Unix()))
	}
	tbl, err := checkTable(L, 1, "os.time")
	if err != nil {
		return 0, err
	}

	// getfield reads (key, default, delta): year/month/day are required
	// (d < 0 -> "missing in date table"); hour defaults to 12, min/sec to 0
	// (loslib.c:354-359). The returned value is the tm field (res - delta).
	tmYear, err := getField(L, tbl, "year", -1, 1900)
	if err != nil {
		return 0, err
	}
	tmMon, err := getField(L, tbl, "month", -1, 1)
	if err != nil {
		return 0, err
	}
	tmMday, err := getField(L, tbl, "day", -1, 0)
	if err != nil {
		return 0, err
	}
	tmHour, err := getField(L, tbl, "hour", 12, 0)
	if err != nil {
		return 0, err
	}
	tmMin, err := getField(L, tbl, "min", 0, 0)
	if err != nil {
		return 0, err
	}
	tmSec, err := getField(L, tbl, "sec", 0, 0)
	if err != nil {
		return 0, err
	}
	// getboolfield: nil -> -1 (mktime resolves DST from the zone), else the
	// truth value. Go's time.Date resolves DST from the location and ignores any
	// isdst hint — a registered deviation in DST zones (no effect on a no-DST
	// host, where both sides agree).
	_ = getBoolField(L, tbl, "isdst")

	// Reconstruct the calendar fields from the tm values and run the mktime
	// equivalent in the local zone (mktime interprets struct tm as local time).
	// Go's time.Date normalizes out-of-range fields exactly as mktime does
	// (month 13 -> next January, probe o7/o14).
	t := time.Date(tmYear+1900, time.Month(tmMon+1), tmMday, tmHour, tmMin, tmSec, 0, time.Local)

	// setallfields: update the input table with the normalized values.
	if err := setAllFields(L, tbl, t); err != nil {
		return 0, err
	}

	// The official errors when mktime yields -1 (unrepresentable). Go's
	// time.Date normalizes rather than failing, and getfield's out-of-bound
	// check already confines the fields to the int32 tm range, so this arm is
	// unreachable for field input on a 64-bit time_t; kept as a guard.
	if !dateRepresentable(t) {
		return 0, raiseError(L, "time result cannot be represented in this installation")
	}
	return 1, L.Push(value.Int(t.Unix()))
}

// osDifftimeNative mirrors os_difftime (loslib.c:374-379): two l_checktime
// operands, the difference pushed as a lua_Number (float).
func osDifftimeNative(L *runtime.State) (int, error) {
	t1, err := checkInteger(L, 1, "os.difftime")
	if err != nil {
		return 0, err
	}
	t2, err := checkInteger(L, 2, "os.difftime")
	if err != nil {
		return 0, err
	}
	// difftime returns a double; compute in float to match C's arithmetic.
	return 1, L.Push(value.Float(float64(t1) - float64(t2)))
}

// getField mirrors getfield (loslib.c:254-273): read the field and coerce it
// with lua_tointegerx semantics (exact-integral floats + numeric strings), then
// apply the default / missing / not-an-integer arms and the delta arithmetic
// with the int32 out-of-bound check. The returned value is the tm field
// (res - delta); a nil field with d >= 0 returns d WITHOUT the delta (the
// official's default arm). The field errors are bare luaL_error (no arg
// decoration — probe o13: "field 'year' is not an integer").
func getField(L *runtime.State, tbl *table.Table, key string, d, delta int) (int, error) {
	v := tbl.Get(L.NewString(key))
	res, isnum := toIntegerX(v)
	if !isnum {
		if v.Kind() != value.KindNil {
			return 0, raiseError(L, fmt.Sprintf("field '%s' is not an integer", key))
		}
		if d < 0 {
			return 0, raiseError(L, fmt.Sprintf("field '%s' missing in date table", key))
		}
		return d, nil
	}
	// Out-of-bound check (struct tm fields are int): res - delta must fit.
	if res >= 0 {
		if res-int64(delta) > math.MaxInt32 {
			return 0, raiseError(L, fmt.Sprintf("field '%s' is out-of-bound", key))
		}
	} else if int64(math.MinInt32)+int64(delta) > res {
		return 0, raiseError(L, fmt.Sprintf("field '%s' is out-of-bound", key))
	}
	return int(res - int64(delta)), nil
}

// getBoolField mirrors getboolfield (loslib.c:249-253): a nil field reads -1
// (DST undefined), otherwise lua_toboolean (only false and nil are falsy — but
// nil is handled above, so any other value is truthy -> 1, false -> 0).
func getBoolField(L *runtime.State, tbl *table.Table, key string) int {
	v := tbl.Get(L.NewString(key))
	if v.Kind() == value.KindNil {
		return -1
	}
	if v.Kind() == value.KindBool && !v.Bool() {
		return 0
	}
	return 1
}

// toIntegerX mirrors lua_tointegerx (lapi.c:389 -> the tointeger macro,
// lvm.h:62 -> luaV_tointeger, lvm.c:154): integers pass, floats need an exact
// integral representation (LUA_FLOORN2I == F2Ieq), numeric strings coerce
// through the full-consumption Str2Num. ok is false for anything else.
func toIntegerX(v value.Value) (int64, bool) {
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
		return toIntegerX(nv)
	default:
		return 0, false
	}
}
