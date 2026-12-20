package integration

import (
	"bytes"
	"errors"
	"testing"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/tests/harness"
)

// STD-007 A1 name-channel battery — the coroutine library (CLI-001 session's
// seam upgrade: internal/stdlib/coroutine/lauxlib.go mirrors the official
// argument-error chain, sharing the io/os/debug A1 resolver pattern).
//
// The official dual channel (lauxlib.c:176-205): luaL_argerror derives the
// function name from lua_getinfo(L, "n") — the A1 resolver seam answers
// that query from the C function's own frame — so a normal Lua call site
// reports the BARE field name ("bad argument #1 to 'resume'"), a local
// alias reports the alias ('r', luaF_getlocalname lfunc.c:283-292), a
// method call takes the arg-- / "calling '<name>' on bad self" arm, and a
// __name-carrying object renders through luaL_getmetafield's default arm
// ("got Weird"); a missing argument reads LUA_TNONE ("got no value"). The
// NULL arm takes the qualified package.loaded-scan fallback
// (pushglobalfuncname, lauxlib.c:79-100 — pinned at unit level in
// internal/stdlib/coroutine/library_test.go's Go-direct calls). The
// luaL_error decoration (lauxlib.c:235-243) carries Where(1): a Lua caller
// decorates "src:line: ", a C boundary (pcall) leaves it bare.
//
// Goldens: official Lua 5.4.9 captures (2026-12-19, /tmp/cli001
// cor_probe/cor_probe2/cor_probe3/cor4/cor5/cor8/cor9/cor10/cor13/cor16),
// each verified byte-identical against cmd/lua in the same session. The
// math/table local-alias probes (cor14/cor15) are the registered KI-028(2)
// deviation ("Phase 10 boundary": base/string/table/math/utf8 keep the
// Lua-frame→registered-name policy) — coroutine is NOT in that list and
// was upgraded to the full seam here.

func TestCoroutineNameChannel(t *testing.T) {
	tests := []struct {
		name    string
		chunk   string
		src     string
		wantErr string
	}{
		{
			// getco's luaL_argexpected chain (lcorolib.c:20-24 +
			// lauxlib.h:136): the bare field name from a top-level call.
			name:    "close-bare-field-name",
			chunk:   "cor_probe.lua",
			src:     "coroutine.close(1)\n",
			wantErr: "cor_probe.lua:1: bad argument #1 to 'close' (thread expected, got number)",
		},
		{
			// The local-alias arm: the resolver reports the alias name
			// (luaF_getlocalname), not the registered field.
			name:    "resume-local-alias",
			chunk:   "cor_probe2.lua",
			src:     "local r = coroutine.resume\nr(1)\n",
			wantErr: "cor_probe2.lua:2: bad argument #1 to 'r' (thread expected, got number)",
		},
		{
			// A table-field call resolves the bare field name (the
			// getobjname GETFIELD constant-key arm, ldebug.c).
			name:    "resume-field-call",
			chunk:   "cor_probe3.lua",
			src:     "local t = {}\nt.resume = coroutine.resume\nt.resume(1)\n",
			wantErr: "cor_probe3.lua:3: bad argument #1 to 'resume' (thread expected, got number)",
		},
		{
			// The method arm (lauxlib.c:183-188): arg-- drops self, and
			// self (a table) is the offending argument.
			name:    "resume-method-colon",
			chunk:   "cor9.lua",
			src:     "local t = {resume = coroutine.resume}\nt:resume(1)\n",
			wantErr: "cor9.lua:2: calling 'resume' on bad self (thread expected, got table)",
		},
		{
			// A missing argument reads LUA_TNONE (probe c10's shape).
			name:    "resume-missing-arg",
			chunk:   "cor10.lua",
			src:     "coroutine.resume()\n",
			wantErr: "cor10.lua:1: bad argument #1 to 'resume' (thread expected, got no value)",
		},
		{
			name:    "wrap-bare-field-name",
			chunk:   "cor4.lua",
			src:     "print(coroutine.wrap(42))\n",
			wantErr: "cor4.lua:1: bad argument #1 to 'wrap' (function expected, got number)",
		},
		{
			name:    "create-bare-field-name",
			chunk:   "cor5.lua",
			src:     "print(coroutine.create(42))\n",
			wantErr: "cor5.lua:1: bad argument #1 to 'create' (function expected, got number)",
		},
		{
			name:    "isyieldable-bare-field-name",
			chunk:   "cor8.lua",
			src:     "print(coroutine.isyieldable(42))\n",
			wantErr: "cor8.lua:1: bad argument #1 to 'isyieldable' (thread expected, got number)",
		},
		{
			// The __name arm (lauxlib.c:194-205): a table carrying
			// __name="Weird" renders the metatable name, not "table".
			name:    "name-metatable-arm",
			chunk:   "cor16.lua",
			src:     "coroutine.resume(setmetatable({}, {__name = \"Weird\"}))\n",
			wantErr: "cor16.lua:1: bad argument #1 to 'resume' (thread expected, got Weird)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			err := harness.Run(tt.chunk, tt.src, &out)
			if err == nil {
				t.Fatalf("script ran clean (out %q); want the argument error", out.String())
			}
			var lerr *runtime.Error
			if !errors.As(err, &lerr) {
				t.Fatalf("err = %v (%T), want a Lua-level *Error", err, err)
			}
			if got := lerr.Value.Str(); got != tt.wantErr {
				t.Errorf("error = %q\nwant %q", got, tt.wantErr)
			}
		})
	}
}

// TestCoroutineClosePcallBoundaryShape pins the luaL_error decoration's
// bare shape across a protection boundary: Where(1) from the C frame
// resolves the pcall boundary's own C frame (no line) — close's "cannot
// close a running coroutine" (lcorolib.c:187-188's default arm) carries no
// "src:line: " prefix (probe cor13; official capture the same day).
func TestCoroutineClosePcallBoundaryShape(t *testing.T) {
	var out bytes.Buffer
	src := "local co\n" +
		"co = coroutine.create(function()\n" +
		"  local ok, msg = pcall(coroutine.close, co)\n" +
		"  print(ok, msg)\n" +
		"end)\n" +
		"coroutine.resume(co)\n"
	if err := harness.Run("cor13.lua", src, &out); err != nil {
		t.Fatalf("harness.Run: %v", err)
	}
	if want := "false\tcannot close a running coroutine\n"; out.String() != want {
		t.Errorf("out = %q, want %q", out.String(), want)
	}
}
