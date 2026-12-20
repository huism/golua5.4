package integration

// Regression: a reader that RAISES from inside its Lua frame must leave the
// stack, frame chain, and C-call count balanced, so load still returns its two
// results (nil, errObj) and pcall sees exactly three (true, nil, errObj).
//
// The defect (fixed in internal/loader.LoadReader): the reader call runs via
// CallNoYield, and a raise from the reader's Lua frame leaks four fields — the
// failed frame stays on L.frames with L.ci pointing at it (vm.PrecallLua
// PushFrame, nothing pops it on the error path), L.top keeps the frame's
// register window, and the nyci-marked nCCalls increment leaks (ccall's longjmp
// rule). LoadReader catches the error and converts it to a return value BEFORE
// any outer protection boundary runs, so nothing normalized it: loadAux then
// pushed (nil, errObj) onto the polluted stack and precallC's Poscall read a
// stale ci, so pcall(load, <raising reader>) returned corrupted EXTRA results
// (select("#") == 5 instead of 3). The official catches the reader raise at
// luaD_protectedparser (ldo.c:1009-1052), which restores exactly those fields;
// golua54 now mirrors that by running each reader call inside a Pcall boundary.
//
// Expectations trace to the official Lua 5.4.9 reference build (captured live,
// exit 0 on every case):
//
//	local ok, a, b = pcall(load, function() error("late", 0) end)  -> true nil late
//	select("#", pcall(load, <raising reader>))                     -> 3
//	local ok, a, e = pcall(load, function() error({42}, 0) end)    -> true nil <table>
//	print(type(e), e[1])                                           -> table 42
//	counter reader ("return 42" then error)                        -> true nil late, called 2x

import (
	"bytes"
	"testing"

	"github.com/huism/golua54/tests/harness"
)

func TestStd006ReaderRaiseStackBalance(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			// The p31 probe shape: a string error object. pcall must return
			// exactly (true, nil, "late") — three results, not the corrupted
			// five the stack leak produced.
			name: "string-error",
			src: `local ok, a, b = pcall(load, function() error("late", 0) end)
print(ok, a, b, select("#", pcall(load, function() error("late", 0) end)))`,
			want: "true\tnil\tlate\t3\n",
		},
		{
			// A non-string error object passes through unchanged (error() accepts
			// any value). pcall still returns exactly three results; the object
			// is the third (a == nil, e == the table).
			name: "table-error-object",
			src: `local ok, a, e = pcall(load, function() error({42}, 0) end)
print(ok, a == nil, type(e), e[1])`,
			want: "true\ttrue\ttable\t42\n",
		},
		{
			// A counter reader that yields one valid chunk then raises: both the
			// official parser and golua54's drain call the reader exactly twice
			// (chunk + the raising pull) and load fails with the raised object.
			// (A TERMINATING reader — the registered drain-then-parse deviation
			// only diverges on a never-nil reader after a parse error.)
			name: "chunk-then-raise",
			src: `local n = 0
local ok, a, b = pcall(load, function()
  n = n + 1
  if n == 1 then return "return 42" end
  error("late", 0)
end)
print(ok, a, b, n)`,
			want: "true\tnil\tlate\t2\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var out bytes.Buffer
			if err := harness.Run("reader_raise", c.src, &out); err != nil {
				t.Fatalf("harness error: %v (out=%q)", err, out.String())
			}
			if got := out.String(); got != c.want {
				t.Errorf("stdout = %q, want %q", got, c.want)
			}
		})
	}
}
