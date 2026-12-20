package integration

// GC-009 — the official suite's gc.lua:466-487 weak-table string-key battery
// (CONF-001 finding): an all-weak ("kv") table keyed by two fresh 4MB
// string.rep strings. The official marks every string key it reads
// (iscleared's string arm, lgc.c:186-193 — "strings are 'values', so are
// never removed"), so at the gc.lua:473 count measurement BOTH keys are
// alive (delta > 2^13 KB); after the explicit collectgarbage() the
// white-value entry ("bbb") is cleared and its key swept, while the marked
// key ("aaa") is retained — delta lands in (2^12, 2^13] KB.
//
// Pre-fix golua54 stored string keys by content only (TD-005(3)): the entry
// was never cleared, but the key objects went unmarked and the sweep
// reclaimed them — the first print reported false (only one 4MB string
// alive at the count measurement).
//
// Golden discipline (CLAUDE.md §6): captured FIRST from the official 5.4.9
// reference build (~/code/lua-ref, 2026-12-19, /tmp/gc009_battery.lua →
// "true true true"); pre-fix golua54 printed "false false true" (red
// evidence). The script asserts RELATIONS, not absolute KB (the TD-005(7)
// structural-estimate caliber makes absolute counts non-portable), and
// carries the explicit collectgarbage("incremental") prefix — the suite
// runs incremental (gc.lua:12) while the official CLI starts generational
// (lua.c:645-646; the gc008 discipline).

import (
	"bytes"
	"testing"

	"github.com/huism/golua54/tests/harness"
)

func TestWeakStringKeyBattery(t *testing.T) {
	probes := []struct {
		name   string
		src    string
		golden string
	}{
		{
			name: "wk01.lua",
			src: `-- GC-009 wk01: the gc.lua:466-487 battery as relations. Official 5.4.9
-- capture (2026-12-19): true true true. Pre-fix golua54: false false true.
collectgarbage("incremental")
collectgarbage(); collectgarbage()
local m = collectgarbage("count")
local a = setmetatable({}, {__mode = "kv"})
a[string.rep("a", 2^22)] = 25
a[string.rep("b", 2^22)] = {}
a[{}] = 14
-- both 4MB string keys must be alive at the count measurement
print(collectgarbage("count") > m + 2^13)
collectgarbage()
local c2 = collectgarbage("count")
-- the white-value entry ("bbb") was swept; the marked key ("aaa") retained
print(c2 <= m + 2^13 and c2 > m + 2^12)
local k = next(a)
print(type(k) == "string" and k:sub(1, 3) == "aaa" and #k == 2^22)`,
			golden: "true\ntrue\ntrue\n",
		},
	}
	for _, p := range probes {
		t.Run(p.name, func(t *testing.T) {
			var out bytes.Buffer
			if err := harness.Run(p.name, p.src, &out); err != nil {
				t.Fatalf("run %s: %v", p.name, err)
			}
			if got := out.String(); got != p.golden {
				t.Errorf("output mismatch for %s:\ngot:\n%q\nwant:\n%q", p.name, got, p.golden)
			}
		})
	}
}
