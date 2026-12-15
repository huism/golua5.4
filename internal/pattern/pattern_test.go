package pattern

import (
	"strings"
	"testing"
)

// capOut is one extracted capture result (mirroring what push_onecapture
// puts on the Lua stack: a string span or a position integer).
type capOut struct {
	text  string
	pos   int // 1-based position for position captures
	isPos bool
}

// runMatch mirrors one attempt of the str_find_aux/str_match_aux driver:
// prepare state, match from index `from`, then extract results the way
// push_captures does (the whole match counts as one result when no
// captures are open). It returns the match end (-1 on failure), the
// pattern error ("" when none) and the captures.
func runMatch(subject, pat string, from int) (end int, errMsg string, caps []capOut) {
	var ms MatchState
	ms.PrepState([]byte(subject), []byte(pat))
	ms.ReprepState()
	end = ms.Match(from, 0)
	if ms.Err != "" {
		return fail, ms.Err, nil
	}
	if end < 0 {
		return fail, "", nil
	}
	n := ms.CaptureCount(true)
	for i := range n {
		init, l, isPos, err := ms.GetOneCapture(i, from, end)
		if err != "" {
			return fail, err, nil
		}
		if isPos {
			caps = append(caps, capOut{pos: init, isPos: true})
		} else {
			caps = append(caps, capOut{text: subject[init : init+l]})
		}
	}
	return end, "", caps
}

func equalCaps(got, want []capOut) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// TestMatchGolden pins the matcher against the official Lua 5.4.9
// behavior captured in the STD-002 golden battery (tests/testdata or
// /tmp/std002 t05/t06 probes; the reference binary is the source of
// truth). Each case's expectations were derived from the official
// implementation's output, not from this port.
func TestMatchGolden(t *testing.T) {
	tests := []struct {
		name     string
		subject  string
		pat      string
		from     int
		wantEnd  int
		wantErr  string
		wantCaps []capOut
	}{
		// --- captures -------------------------------------------------
		{"two-captures", "hello #42 end", "(%w+) #(%d+)", 0, 9, "",
			[]capOut{{text: "hello"}, {text: "42"}}},
		{"four-captures", "from=1, to=20", "(%w+)=(%d+), (%w+)=(%d+)", 0, 13, "",
			[]capOut{{text: "from"}, {text: "1"}, {text: "to"}, {text: "20"}}},
		{"three-captures", "hello", "(h)(el)(lo)", 0, 5, "",
			[]capOut{{text: "h"}, {text: "el"}, {text: "lo"}}},
		{"position-capture", "hello", "()l", 2, 3, "",
			[]capOut{{pos: 3, isPos: true}}},
		{"capture-and-position", "hello", "(.)()", 0, 1, "",
			[]capOut{{text: "h"}, {pos: 2, isPos: true}}},
		{"star-greedy", "aaaa", "(a*)", 0, 4, "", []capOut{{text: "aaaa"}}},
		{"lazy-newline", "The quick\nbrown", "(.-)\n", 0, 10, "",
			[]capOut{{text: "The quick"}}},
		{"quoted-lazy", "'quoted'", "'(.-)'", 0, 8, "", []capOut{{text: "quoted"}}},
		{"alpha-digits", "check123", "%a(%d+)", 4, 8, "", []capOut{{text: "123"}}},
		{"interleaved-classes", "a1b2c3", "(%a)(%d)(%a)(%d)", 0, 4, "",
			[]capOut{{text: "a"}, {text: "1"}, {text: "b"}, {text: "2"}}},
		{"upper-then-lower", "Word 123", "(%u%l+)", 0, 4, "", []capOut{{text: "Word"}}},
		{"simple-capture", "abc", "(a)", 0, 1, "", []capOut{{text: "a"}}},
		{"backref-repeat", "xxz", "(.)%1", 0, 2, "", []capOut{{text: "x"}}},
		{"backref-nul", "a\000a", "(.)\000%1", 0, 3, "", []capOut{{text: "a"}}},
		// --- balanced and frontier ------------------------------------
		{"balanced-parens", "(nested (parens))", "%b()", 0, 17, "",
			[]capOut{{text: "(nested (parens))"}}},
		{"balanced-first-span", "The (first span) of text", "%b()", 4, 16, "",
			[]capOut{{text: "(first span)"}}},
		{"balanced-braces", "{a}b{c}", "%b{}", 0, 3, "",
			[]capOut{{text: "{a}"}}},
		{"balanced-mismatch", "{a}b{c}", "%b<>", 0, -1, "", nil},
		{"frontier-word", "THE error (THE 3rd one)", "%f[%u]%a+", 0, 3, "",
			[]capOut{{text: "THE"}}},
		{"frontier-with-init", "the THE", "%f[%u]%a+", 4, 7, "",
			[]capOut{{text: "THE"}}},
		// --- plain and no-match ---------------------------------------
		{"literal-word", "hello world", "world", 6, 11, "",
			[]capOut{{text: "world"}}},
		{"dollar-anchor", "hello world", "world$", 6, 11, "",
			[]capOut{{text: "world"}}},
		{"dot-dollar", "x", ".$", 0, 1, "", []capOut{{text: "x"}}},
		{"no-match-space-hash", "hello world", "hello (#d+)", 0, -1, "", nil},
		{"lower-class-fail", "PRINT", "%l+", 0, -1, "", nil},
		{"backref-fail", "abcabc", "(a+)b%1", 0, -1, "", nil},
		{"backref-nomatch", "xyz", "(.)%1", 0, -1, "", nil},
		{"no-group-quantifiers", "aaab", "(a+)+b", 0, -1, "", nil},
		{"neg-class-fail", "abc", "[^abc]+", 0, -1, "", nil},
		{"neg-class-prefix", "hello", "[^l]+", 0, 2, "", []capOut{{text: "he"}}},
		{"multi-range-fail", "hello", "[a-cx-z]+", 0, -1, "", nil},
		// --- character classes ----------------------------------------
		{"neg-digits", "abc123", "%D+", 0, 3, "", []capOut{{text: "abc"}}},
		{"word-class", "aZ9_", "%w", 0, 1, "", []capOut{{text: "a"}}},
		{"space-class", "a b", "%s", 1, 2, "", []capOut{{text: " "}}},
		{"cntrl-class", "a\tb", "%c", 1, 2, "", []capOut{{text: "\t"}}},
		{"punct-class", "a,b", "%p", 1, 2, "", []capOut{{text: ","}}},
		{"bracket-list", "Aa1 ", "[Aa1 ]", 0, 1, "", []capOut{{text: "A"}}},
		{"bracket-single-range", "hello", "[l-l]+", 2, 4, "",
			[]capOut{{text: "ll"}}},
		{"class-neg-alpha-pos", "ABC", "%a+", 0, 3, "",
			[]capOut{{text: "ABC"}}},
		{"class-neg-alpha", "abc123", "%A+", 3, 6, "",
			[]capOut{{text: "123"}}},
		{"class-neg-alpha-nomatch", "abc", "%A+", 0, -1, "", nil},
		{"class-neg-lower", "Hello", "%L+", 0, 1, "",
			[]capOut{{text: "H"}}},
		{"class-neg-alpha-fail", "ABC", "%A+", 0, -1, "", nil},
		{"xdigit-class", "Zz09af", "%x+", 2, 6, "",
			[]capOut{{text: "09af"}}},
		{"graph-class", "a b!", "%g+", 0, 1, "", []capOut{{text: "a"}}},
		{"literal-percent-escape", "a%b", "%%", 1, 2, "", []capOut{{text: "%"}}},
		// --- binary safety: embedded NULs and high bytes ---------------
		{"high-byte-dot-escape", "\233\233", ".\233", 0, 2, "",
			[]capOut{{text: "\233\233"}}},
		{"high-byte-class-fail", "\233", "%a", 0, -1, "", nil},
		{"high-byte-range", "\233", "[\200-\250]", 0, 1, "",
			[]capOut{{text: "\233"}}},
		{"nul-captures", "a\000b", "(.)\000(.)", 0, 3, "",
			[]capOut{{text: "a"}, {text: "b"}}},
		{"nul-z-class", "x\000y", "%z", 1, 2, "", []capOut{{text: "\000"}}},
		{"nul-literal-pattern", "a\000b", "a\000b", 0, 3, "",
			[]capOut{{text: "a\000b"}}},
		{"dot-matches-nul", "a\000b", ".\000.", 0, 3, "",
			[]capOut{{text: "a\000b"}}},
		// --- dollar anchor at end of subject --------------------------
		{"dollar-at-src-end", "hello", "$", 5, 5, "", []capOut{{text: ""}}},
		{"dollar-mid-fail", "hello", "$", 0, -1, "", nil},
		// --- adjacent star groups (backtracking shape) ------------------
		{"stars-no-target", "aaa", "a*a*z", 0, -1, "", nil},
		{"stars-adjacent", "aaz", "a*a*z", 0, 3, "",
			[]capOut{{text: "aaz"}}},
		// empty '*' repetitions are tail recursion: 250 items, no depth
		// error, match found at the 'z' (golden t05 line 65).
		{"stars-empty-tail", "xyz", strings.Repeat("a*", 250) + "z", 2, 3, "",
			[]capOut{{text: "z"}}},
		{"stars-empty-tail-from-0", "xyz", strings.Repeat("a*", 250) + "z", 0, -1, "", nil},
		// --- error vocabulary ------------------------------------------
		{"err-ends-with-percent", "abc", "%", 0, -1,
			"malformed pattern (ends with '%')", nil},
		{"err-missing-bracket", "abc", "[abc", 0, -1,
			"malformed pattern (missing ']')", nil},
		{"err-capture-index-9", "abc", "%9", 0, -1,
			"invalid capture index %9", nil},
		{"err-capture-index-0", "abc", "%0", 0, -1,
			"invalid capture index %0", nil},
		{"err-capture-index-1", "abc", "%1", 0, -1,
			"invalid capture index %1", nil},
		{"err-capture-index-2", "abc", "(a)b%2", 0, -1,
			"invalid capture index %2", nil},
		{"err-invalid-pattern-capture", "abc", ")(", 0, -1,
			"invalid pattern capture", nil},
		{"err-invalid-pattern-capture-2", "abc", "a)(", 0, -1,
			"invalid pattern capture", nil},
		{"err-b-missing-args", "abc", "%b", 0, -1,
			"malformed pattern (missing arguments to '%b')", nil},
		{"err-frontier-no-bracket", "abc", "%f", 0, -1,
			"missing '[' after '%f' in pattern", nil},
		{"err-frontier-open-class", "abc", "%f[", 0, -1,
			"malformed pattern (missing ']')", nil},
		// A successful match with an unclosed capture errors when the
		// results are extracted (golden t05 lines 49-51, 57).
		{"err-unfinished-capture", "abc", "(a", 0, -1,
			"unfinished capture", nil},
		{"err-unfinished-percent-paren", "a)b", "(%)", 1, -1,
			"unfinished capture", nil},
		{"err-unfinished-percent-paren-ab", "a)b", "(a%)b", 0, -1,
			"unfinished capture", nil},
		{"percent-paren-no-match", "abc", "(%)", 0, -1, "", nil},
		// --- capture and recursion limits --------------------------------
		// 33 nested "(.)" on a 3-char subject: the 4th open fails on the
		// exhausted subject and everything unwinds — plain nil, no error
		// (golden t05 line 58).
		{"captures-33-short-subject", "abc", strings.Repeat("(.)", 33), 0, -1, "", nil},
		{"too-many-captures", strings.Repeat("a", 40), strings.Repeat("(.)", 33), 0, -1,
			"too many captures", nil},
		// '?' recursion consumes depth: 199 nested optional items stay
		// within the 200-call budget; 200 exhaust it (golden t05 line 60,
		// boundary probes against the official binary).
		{"depth-budget-199", strings.Repeat("a", 199), strings.Repeat("a?", 199), 0, 199, "",
			[]capOut{{text: strings.Repeat("a", 199)}}},
		{"depth-budget-200", strings.Repeat("a", 200), strings.Repeat("a?", 200), 0, -1,
			"pattern too complex", nil},
		// '*' over real characters recurses through max_expand and hits
		// the budget (golden t05 line 66); over a subject without the
		// repeated character every repetition is an empty tail match and
		// costs no depth (golden t05 line 65).
		{"depth-budget-stars", strings.Repeat("a", 250), strings.Repeat("a*", 250) + "z", 0, -1,
			"pattern too complex", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			end, errMsg, caps := runMatch(tt.subject, tt.pat, tt.from)
			if errMsg != tt.wantErr {
				t.Errorf("error = %q, want %q", errMsg, tt.wantErr)
			}
			if errMsg == "" && end != tt.wantEnd {
				t.Errorf("end = %d, want %d", end, tt.wantEnd)
			}
			if errMsg == "" && !equalCaps(caps, tt.wantCaps) {
				t.Errorf("captures = %+v, want %+v", caps, tt.wantCaps)
			}
		})
	}
}

func TestNoSpecials(t *testing.T) {
	tests := []struct {
		pat  string
		want bool
	}{
		{"abc", true},
		{"", true},
		{"a)b", true},    // ')' is not special
		{"a\000b", true}, // NUL is not special
		{"a.b", false},
		{"^x", false},
		{"x$", false},
		{"x*", false},
		{"x+", false},
		{"x-", false},
		{"x?", false},
		{"(x)", false},
		{"[x]", false},
		{"%d", false},
		{"%-", false},
	}
	for _, tt := range tests {
		if got := NoSpecials([]byte(tt.pat)); got != tt.want {
			t.Errorf("NoSpecials(%q) = %v, want %v", tt.pat, got, tt.want)
		}
	}
}

func TestLMemFind(t *testing.T) {
	tests := []struct {
		src, pat string
		want     int
	}{
		{"hello", "ll", 2},
		{"hello", "o", 4},
		{"hello", "hello", 0},
		{"abc", "", 0},          // empty patterns are everywhere
		{"", "", 0},             //
		{"ab", "abc", -1},       // pattern longer than subject
		{"hello", "z", -1},      //
		{"a\000b", "\000", 1},   // binary safe
		{"\233\233", "\233", 0}, // high bytes
	}
	for _, tt := range tests {
		if got := LMemFind([]byte(tt.src), []byte(tt.pat)); got != tt.want {
			t.Errorf("LMemFind(%q, %q) = %d, want %d", tt.src, tt.pat, got, tt.want)
		}
	}
}

func TestCaptureCount(t *testing.T) {
	var ms MatchState
	ms.PrepState([]byte("abc"), []byte("(a)(b)"))
	ms.ReprepState()
	// No captures yet, no whole match: zero results.
	if got := ms.CaptureCount(false); got != 0 {
		t.Errorf("CaptureCount(false) before match = %d, want 0", got)
	}
	end := ms.Match(0, 0)
	if end != 2 || ms.Err != "" {
		t.Fatalf("Match = %d, err = %q; want 2, no error", end, ms.Err)
	}
	if got := ms.CaptureCount(true); got != 2 {
		t.Errorf("CaptureCount(true) after match = %d, want 2", got)
	}
	// A failed match leaves the level untouched for the caller to ignore.
	ms.PrepState([]byte("abc"), []byte("z"))
	ms.ReprepState()
	if got := ms.Match(0, 0); got != -1 {
		t.Errorf("Match on no-match pattern = %d, want -1", got)
	}
	if got := ms.CaptureCount(false); got != 0 {
		t.Errorf("CaptureCount(false) after no-match = %d, want 0", got)
	}
	if got := ms.CaptureCount(true); got != 1 {
		t.Errorf("CaptureCount(true) after no-match = %d, want 1", got)
	}
}

func TestMatchStateReuse(t *testing.T) {
	var ms MatchState
	// First attempt: "(a)" matches and leaves one closed capture.
	ms.PrepState([]byte("abc"), []byte("(a)"))
	ms.ReprepState()
	if end := ms.Match(0, 0); end != 1 || ms.Err != "" {
		t.Fatalf("first Match = %d, err = %q; want 1, no error", end, ms.Err)
	}
	if ms.level != 1 {
		t.Errorf("level after (a) = %d, want 1", ms.level)
	}
	// Second attempt on different data: state must be completely fresh.
	ms.PrepState([]byte("xyz"), []byte("%"))
	ms.ReprepState()
	if ms.level != 0 || ms.Err != "" {
		t.Errorf("state not reset: level = %d, err = %q", ms.level, ms.Err)
	}
	if ms.Match(0, 0) != -1 || ms.Err != errEndsWithPercent {
		t.Errorf("Match(%%) err = %q, want %q", ms.Err, errEndsWithPercent)
	}
	// ReprepState clears the error for the next attempt.
	ms.ReprepState()
	if ms.Err != "" {
		t.Errorf("Err after ReprepState = %q, want empty", ms.Err)
	}
	ms.PrepState([]byte("hello"), []byte("l"))
	ms.ReprepState()
	if end := ms.Match(2, 0); end != 3 || ms.Err != "" {
		t.Errorf("Match = %d, err = %q; want 3, no error", end, ms.Err)
	}
}

func TestPositionCaptureValue(t *testing.T) {
	// Position captures report (init - SrcInit) + 1; with a non-zero
	// subject start (the driver passes absolute indices) the value stays
	// relative to the whole string, exactly as C computes it.
	var ms MatchState
	ms.PrepState([]byte("hello"), []byte("()l"))
	ms.ReprepState()
	end := ms.Match(2, 0)
	if end != 3 || ms.Err != "" {
		t.Fatalf("Match = %d, err = %q; want 3, no error", end, ms.Err)
	}
	init, _, isPos, err := ms.GetOneCapture(0, 2, end)
	if err != "" || !isPos || init != 3 {
		t.Errorf("GetOneCapture(0) = (%d, isPos=%v, err=%q); want (3, true, \"\")",
			init, isPos, err)
	}
}

func TestMatchClassNegation(t *testing.T) {
	// Uppercase class letters negate the ASCII ctype result (C:
	// islower(cl) ? res : !res); any other letter compares literally.
	if !matchClass('a', 'a') || matchClass('a', 'A') {
		t.Error("class 'a': expected alpha acceptance")
	}
	if matchClass('1', 'a') || !matchClass('1', 'A') {
		t.Error("class 'A': expected non-alpha acceptance of digits")
	}
	if !matchClass(' ', 's') || matchClass('x', 's') {
		t.Error("class 's' mismatch")
	}
	if !matchClass(0, 'z') || matchClass(1, 'z') {
		t.Error("class 'z' mismatch")
	}
	if !matchClass('%', '%') || matchClass('%', 'x') {
		t.Error("literal class letter mismatch")
	}
	if !matchClass('\n', 'c') || !matchClass(0x7f, 'c') {
		t.Error("class 'c' mismatch")
	}
}
