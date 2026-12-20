package debuglib

// The debug.traceback core (STD-009): the official luaL_traceback (lauxlib.c:
// 131-160) over its helpers — lastlevel (lauxlib.c:117-129, the binary-search
// frame count), pushglobalfuncname/findfield (lauxlib.c:79-116, the
// package.loaded qualified-name scan), and pushfuncname (lauxlib.c:118-129, the
// per-frame name rendering). The official builds the message through a
// luaL_Buffer; golua54 assembles the same string with a strings.Builder and
// pushes it once — the buffer is an implementation detail with no observable
// content.
//
// LEVELS1/LEVELS2 (lauxlib.c:43-44) bound the two visible segments when a
// traceback exceeds LEVELS1+LEVELS2 frames: the first LEVELS1, a "...(skipping
// N levels)" marker, then the last LEVELS2.

import (
	"fmt"
	"strings"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// levels1/levels2 mirror lauxlib.c:43-44.
const (
	levels1 = 10 // size of the first part of the stack
	levels2 = 11 // size of the second part of the stack
)

// loadedKey is the registry slot holding package.loaded (LUA_LOADED_TABLE,
// lauxlib.h:31) — the table pushglobalfuncname scans for a qualified name.
const loadedKey = "_LOADED"

// lastLevel mirrors lastlevel (lauxlib.c:117-129): the highest valid stack
// level, found by an exponential upper-bound probe then a binary search. It
// bounds the traceback's "...(skipping N levels)" computation.
func lastLevel(L1 *runtime.State) int {
	li, le := 1, 1
	for { // find an upper bound
		if _, ok := L1.GetStack(le); ok {
			li = le
			le *= 2
		} else {
			break
		}
	}
	for li < le { // do a binary search
		m := (li + le) / 2
		if _, ok := L1.GetStack(m); ok {
			li = m + 1
		} else {
			le = m
		}
	}
	return le - 1
}

// findField mirrors findfield (lauxlib.c:102-116): scan tbl (to depth levels)
// for a value raw-equal to target, returning the dotted qualified name (e.g.
// "debug.getinfo"). Only string keys are considered (the official's
// lua_type == LUA_TSTRING guard); the scan recurses into table values. table.Next
// is the lua_next mirror, so the iteration order is the official's (hash order —
// immaterial for a unique function). value.Equal is luaV_equalobj with no
// metamethods (lua_rawequal).
func findField(tbl *table.Table, target value.Value, depth int) (string, bool) {
	if depth <= 0 {
		return "", false // not found (ldebug.c level == 0 arm)
	}
	k := value.Nil() // start the 'next' loop
	for {
		nk, nv, more, err := tbl.Next(k)
		if err != nil || !more {
			break
		}
		if nk.IsString() { // ignore non-string keys
			if value.Equal(nv, target) { // found object?
				return nk.Str(), true
			}
			if sub, ok := table.AsTable(nv); ok { // try recursively
				if subname, ok := findField(sub, target, depth-1); ok {
					return nk.Str() + "." + subname, true
				}
			}
		}
		k = nk
	}
	return "", false // not found
}

// pushGlobalFuncName mirrors pushglobalfuncname (lauxlib.c:79-100): the
// function ar refers to (read from L1's frame — the traceback introspects L1),
// scanned against package.loaded for a qualified global name. The "_G." prefix
// is stripped (the official's name+3 arm). ok=false when the scan misses — the
// library is absent from package.loaded (the harness registers the std libs as
// globals without require), the same miss the official takes for a non-global.
func pushGlobalFuncName(L1 *runtime.State, ar *runtime.Debug) (string, bool) {
	if ar.I_ci == nil {
		return "", false
	}
	funcVal := L1.Get(ar.I_ci.Func)
	if _, ok := runtime.AsFunction(funcVal); !ok {
		return "", false
	}
	loaded, ok := table.AsTable(L1.Registry().Get(L1.NewString(loadedKey))) // GC-010
	if !ok {
		return "", false
	}
	name, found := findField(loaded, funcVal, 2)
	if !found {
		return "", false
	}
	if strings.HasPrefix(name, "_G.") { // name start with '_G.'?
		name = name[3:] // push name without prefix
	}
	return name, true
}

// pushFuncName mirrors pushfuncname (lauxlib.c:118-129): the per-frame name
// rendering appended after "src:line: in ". The arm order is the official's:
// a global qualified name first, then the code name (namewhat), then "main
// chunk", then "<file:line>" for a Lua function, then "?".
func pushFuncName(L1 *runtime.State, ar *runtime.Debug, b *strings.Builder) {
	if name, ok := pushGlobalFuncName(L1, ar); ok {
		fmt.Fprintf(b, "function '%s'", name)
	} else if ar.NameWhat != "" { // is there a name from code?
		fmt.Fprintf(b, "%s '%s'", ar.NameWhat, ar.Name)
	} else if strings.HasPrefix(ar.What, "m") { // main?
		b.WriteString("main chunk")
	} else if !strings.HasPrefix(ar.What, "C") { // for Lua functions, <file:line>
		fmt.Fprintf(b, "function <%s:%d>", ar.ShortSrc, ar.LineDefined)
	} else { // nothing left...
		b.WriteString("?")
	}
}

// buildTraceback mirrors luaL_traceback (lauxlib.c:131-160): the stack
// traceback string for L1 from `level` up, optionally prefixed by msg. The
// frames are read from L1 (GetStack/GetInfo) but the result is pushed on L.
// hasMsg distinguishes a NULL msg (the official's `if (msg)`) from an empty one.
func buildTraceback(L *runtime.State, L1 *runtime.State, msg string, hasMsg bool, level int) error {
	last := lastLevel(L1)
	limit2show := -1
	if last-level > levels1+levels2 { // too many levels?
		limit2show = levels1
	}
	var b strings.Builder
	if hasMsg {
		b.WriteString(msg)
		b.WriteByte('\n')
	}
	b.WriteString("stack traceback:")
	var ar runtime.Debug
	for {
		ci, ok := L1.GetStack(level)
		level++
		if !ok {
			break
		}
		ar.I_ci = ci
		if limit2show == 0 { // too many levels?
			limit2show--
			n := last - level - levels2 + 1 // number of levels to skip
			fmt.Fprintf(&b, "\n\t...\t(skipping %d levels)", n)
			level += n // and skip to last levels
		} else {
			limit2show--
			// lua_getinfo(L1, "Slnt", &ar): source, line, name, tailcall.
			if _, err := L1.GetInfo("Slnt", &ar); err != nil {
				return err
			}
			if ar.Currentline <= 0 {
				fmt.Fprintf(&b, "\n\t%s: in ", ar.ShortSrc)
			} else {
				fmt.Fprintf(&b, "\n\t%s:%d: in ", ar.ShortSrc, ar.Currentline)
			}
			pushFuncName(L1, &ar, &b)
			if ar.IsTailCall {
				b.WriteString("\n\t(...tail calls...)")
			}
		}
	}
	return L.Push(L.NewString(b.String())) // GC-010: the traceback message charges (the official pushfstring creation)
}

// TracebackString renders the frame-chain snapshot of L from `level` up —
// the debug.traceback caliber (level 0 = the innermost frame, the frame the
// chain is read from) with no message prefix. The Phase 10 host boundary
// (API-002) captures *lua.Error.Traceback with it at the error point,
// where the frame chain is still intact — the official equivalent is the
// luaL_traceback the CLI msghandler (lua.c:161-170) runs at the raise
// site, since the official errfunc channel fires there (luaG_errormsg).
// The intermediate result push is balanced before returning; an internal
// failure restores the stack and reports the error.
func TracebackString(L *runtime.State, level int) (string, error) {
	top := L.Top()
	if err := buildTraceback(L, L, "", false, level); err != nil {
		_ = L.SetTop(top) // a partially built traceback must not leak pushes
		return "", err
	}
	// The result sits at the absolute slot the push just filled (runtime
	// Get is absolute 0-based — state.go's raw slot read).
	v := L.Get(top)
	if err := L.SetTop(top); err != nil {
		return "", err
	}
	return v.Str(), nil
}
