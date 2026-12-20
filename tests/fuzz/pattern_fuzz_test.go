package fuzz

// FuzzPattern drives the pattern engine through the real string-library
// surface (string.find/match/gmatch/gsub) with arbitrary pattern and
// subject bytes:
//
//   - no unrecovered panic (the fuzz framework fails the target on any);
//   - no unclassified failure: every operation is pcall-wrapped, so
//     DoString must return nil (the runner contract);
//   - every pcall failure message belongs to the pattern error
//     vocabulary — the constants block of internal/pattern/pattern.go
//     (the official lstrlib.c luaL_error sites) plus golua54's own
//     registered budget message ("pattern complexity budget
//     exhausted", SEC-002). An unregistered message is a lie or a
//     missing registration — the target fails loudly;
//   - determinism: the same (pattern, subject) pair yields the
//     identical digest in two fresh States.
//
// Safety: the matcher-step budget (PatternBudget) is wired so
// pathological backtracking shapes (quantifier chains) terminate as a
// classified error instead of spinning — the official's own bound is
// only the matchdepth recursion cap. Each library operation gets a
// fresh budget (the StepsLeft ceiling covers one operation: a find/
// gsub sweep or a whole gmatch iteration sequence).
//
// Message decoration: errors raised inside the generator's pcall
// closures carry the runtime "<chunk>:<line>: " decoration; no
// registered message contains ": ", so stripDecoration's LAST-occurrence
// split is robust against adversarial chunk content (probed both
// sides 2026-12-19: closure form decorates, direct C-function pcall
// does not — the generator uses closures for the count/length shaping,
// so decoration is expected and stripped).

import (
	"strings"
	"testing"

	"github.com/huism/golua54/lua"
)

// patternBudget bounds one matcher operation (SEC-002 PatternBudget):
// generous for legitimate matches on kilobyte-scale subjects, tight
// enough that quantifier-chain bombs die as a classified error.
const patternBudget = 50_000

func FuzzPattern(f *testing.F) {
	for _, sd := range patternSeeds() {
		f.Add(sd.pat, sd.subj)
	}
	f.Fuzz(func(t *testing.T, pat []byte, subj []byte) {
		src := patternScript(luaQuoted(pat), luaQuoted(subj))
		limits := lua.Limits{PatternBudget: patternBudget}
		libs := []string{"_G", "string", "table"}
		d1 := runStateScript(t, libs, &limits, src)
		d2 := runStateScript(t, libs, &limits, src)
		if d1 != d2 {
			t.Fatalf("nondeterministic pattern run:\n  %q\n  %q", preview([]byte(d1)), preview([]byte(d2)))
		}
		checkPatternDigest(t, d1)
	})
}

// checkPatternDigest asserts every pcall failure message in the digest
// belongs to the pattern error vocabulary.
func checkPatternDigest(t *testing.T, digest string) {
	t.Helper()
	for _, line := range strings.Split(digest, "\n") {
		var msg string
		for _, tag := range []string{"find-err", "match-err", "gmatch-err", "gsub-err"} {
			if rest, ok := strings.CutPrefix(line, tag+"\t"); ok {
				msg = rest
				break
			}
		}
		if msg == "" {
			continue
		}
		m := stripDecoration(msg)
		if !patternErrKnown(m) {
			t.Errorf("pattern error outside the registered vocabulary: %q (raw %q)\ndigest: %s",
				m, msg, preview([]byte(digest)))
		}
	}
}

// patternErrKnown reports membership in the pattern error vocabulary:
// the internal/pattern/pattern.go constants (official lstrlib.c
// luaL_error sites, format placeholders already rendered) plus the
// golua54-registered budget message.
func patternErrKnown(m string) bool {
	families := []string{
		"pattern too complex",
		"too many captures",
		"invalid pattern capture",
		"unfinished capture",
		"malformed pattern (ends with '%')",
		"malformed pattern (missing ']')",
		"malformed pattern (missing arguments to '%b')",
		"missing '[' after '%f' in pattern",
		"pattern complexity budget exhausted",
		"invalid capture index %", // rendered per index: "invalid capture index %N"
	}
	for _, fam := range families {
		if strings.HasPrefix(m, fam) {
			return true
		}
	}
	return false
}

// patternScript builds the four-operation probe script. Only integers,
// booleans, lengths and short messages reach print (captures are
// shaped through table.pack so no binary subject content pollutes the
// digest).
func patternScript(pat, subj string) string {
	return `local pat = "` + pat + `"
local subj = "` + subj + `"
do
  local ok, a, b, n = pcall(function()
    local r = table.pack(string.find(subj, pat))
    return r[1], r[2], r.n
  end)
  if ok then print("find", a, b, n) else print("find-err", a) end
end
do
  local ok, n, ty = pcall(function()
    local r = table.pack(string.match(subj, pat))
    return r.n, type(r[1])
  end)
  if ok then print("match", n, ty) else print("match-err", n) end
end
do
  local ok, c = pcall(function()
    local n = 0
    for _ in string.gmatch(subj, pat) do n = n + 1 end
    return n
  end)
  if ok then print("gmatch", c) else print("gmatch-err", c) end
end
do
  local ok, l, cnt = pcall(function()
    local r = table.pack(string.gsub(subj, pat, "X"))
    return #r[1], r[2]
  end)
  if ok then print("gsub", l, cnt) else print("gsub-err", l) end
end
`
}

// patternSeeds covers the matcher's grammar corners and the whole
// registered error vocabulary, plus the backtracking-bomb shape the
// budget exists for (probed vocabulary shapes against official 5.4.9
// and golua54 2026-12-19).
// patSeed is one (pattern, subject) corpus entry.
type patSeed struct{ pat, subj []byte }

func patternSeeds() []patSeed {
	return []patSeed{
		{[]byte("a"), []byte("abc")},
		{[]byte("%a"), []byte("abc")},
		{[]byte("."), []byte("abc")},
		{[]byte("^abc$"), []byte("abc")},
		{[]byte("(%d+)"), []byte("ab123cd45")},
		{[]byte("%d-%d"), []byte("a1-2b3")},
		{[]byte("[a-z]+"), []byte("hello world")},
		{[]byte("%%"), []byte("100% sure")},
		{[]byte("%f[abc]"), []byte(" xabc y")},
		{[]byte("%b()"), []byte("(nested) x")},
		{[]byte(""), []byte("")},
		{[]byte(""), []byte("abc")},
		{[]byte("a"), []byte("")},
		// malformed family
		{[]byte("%"), []byte("abc")},
		{[]byte("[z"), []byte("abc")},
		{[]byte("%b"), []byte("abc")},
		{[]byte("%f"), []byte("abc")},
		{[]byte("("), []byte("abc")},
		{[]byte("*"), []byte("abc")},
		{[]byte("+"), []byte("abc")},
		{[]byte("?"), []byte("abc")},
		{[]byte("]"), []byte("abc")},
		{[]byte("%["), []byte("abc")},
		{[]byte("[a-"), []byte("abc")},
		// capture edges
		{[]byte("()"), []byte("abc")},
		{[]byte("(())"), []byte("abc")},
		{[]byte("(" + strings.Repeat("()", 33) + ")"), []byte("abc")}, // too many captures
		{[]byte("%1"), []byte("abc")},
		// backtracking bomb -> budget (SEC-002 shape)
		{[]byte(strings.Repeat("%w*", 12) + "b"), []byte(strings.Repeat("a", 24))},
		{[]byte(strings.Repeat("(a?)*", 8)), []byte(strings.Repeat("a", 16))},
		// byte-string corners
		{[]byte("\x00"), []byte("a\x00b")},
		{[]byte("\xff"), []byte("\xff\xfe")},
		{[]byte("%x"), []byte("\xff")},
		{[]byte("[\x80-\xff]"), []byte("hi")},
	}
}
