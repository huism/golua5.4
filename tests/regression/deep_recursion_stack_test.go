//go:build !race

package regression

// KI-054 regression — parameterless deep recursion must surface the official
// catchable "stack overflow" (the slot-budget guard), never the Go runtime's
// goroutine stack fatal.
//
// Failure mode pinned (observed 2026-12-20, darwin/arm64, go1.27.4): the
// recursive VM consumes Go stack per Lua call level; a zero-argument frame
// costs 1 stack slot per level, so the MaxStack (1,000,000-slot) guard fires
// at ~1M levels — past the default 1 GB goroutine ceiling at the measured
// ~1.0–1.25 KB per level (probe: an 800K bail survived, the 1M bail died
// with "goroutine stack exceeds 1000000000-byte limit", rc=2 uncatchable).
// The official suite's errors.lua "testing stack overflow" section (the
// parameterless auxy recursion) hit exactly that fatal on this platform;
// linux/amd64's smaller per-level consumption kept the guard first there.
// The raised platform ceiling (platform.VMGoStackCeiling, applied by
// lua.NewState — stack.go) restores the guard-first order (ADR-0008:
// 超限产生官方错误消息「而非 Go 栈真实溢出」).
//
// Script shape mirrors the official test (parameterless auxy counting into
// C) with two deliberate differences: the bail at 1.2M levels sits past both
// the observed crash window and the ~1M guard depth, so the assertion is on
// the GUARD's message, not the bail; and the official's collectgarbage
// ("stop") wrapper is omitted — the golua54 GC survives the depth without it
// (probe d5/d6, 2026-12-20).
//
// Resource profile: ~1.15 GB of Go stack at the guard point on arm64
// (~0.7–1 GB on amd64) — the same order the official suite's errors.lua
// consumes on linux runners. The !race tag keeps the -race job off this
// profile (its inflated frames would exceed the ceiling); the mechanism is
// pinned everywhere by lua.TestNewStateRaisesGoStackCeiling, and the
// end-to-end official-suite gate (errors.lua) runs in the non-race
// conformance job.

import (
	"bytes"
	"strings"
	"testing"

	"github.com/huism/golua54/lua"
)

const deepNoArgScript = `
local C = 0
local function auxy()
  C = C + 1
  if C > 1200000 then error("bail") end
  auxy()
end
local ok, err = pcall(auxy)
if not ok and type(err) == "string" and string.find(err, "stack overflow", 1, true) then
  print("GUARD@" .. C)
else
  print("NOGUARD ok=" .. tostring(ok) .. " err=" .. tostring(err):sub(1, 60))
end
`

func TestDeepNoArgRecursionOverflowCatchable(t *testing.T) {
	var out bytes.Buffer
	s := lua.NewState(lua.WithStdout(&out))
	t.Cleanup(s.Close)
	if err := s.OpenLibs(); err != nil {
		t.Fatalf("OpenLibs: %v", err)
	}
	if err := s.DoString(deepNoArgScript); err != nil {
		t.Fatalf("script raised outside pcall: %v\noutput: %s", err, out.String())
	}
	got := strings.TrimSpace(out.String())
	if !strings.HasPrefix(got, "GUARD@") {
		t.Fatalf("deep parameterless recursion did not surface the catchable guard: %s\n(want GUARD@<depth>: the slot-budget guard fired before the 1.2M bail and before any Go stack ceiling)", got)
	}
}
