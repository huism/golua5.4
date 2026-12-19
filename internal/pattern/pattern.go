// Package pattern implements the Lua 5.4 pattern-matching engine.
//
// It is a direct, function-by-function port of the pattern core of
// lstrlib.c from the official Lua 5.4.9 source: match, classEnd,
// matchClass, matchBracketClass, singleMatch, matchBalance, maxExpand,
// minExpand, startCapture, endCapture, matchCapture, checkCapture,
// captureToClose, getOneCapture, the push_captures helpers, nospecials,
// lmemfind, prepstate and reprepstate. The Go regexp package is
// deliberately NOT used: Lua patterns are a different language (no group
// quantifiers, different character classes, position captures, balanced
// matches, frontier patterns) and the observable behavior — including the
// exact error vocabulary — must match the official implementation.
//
// Error handling follows ADR-0008: pattern errors are recorded in
// MatchState.Err and propagated with sentinel returns (-1 standing for
// C's NULL); panics are never used for control flow. Callers check Err
// after Match returns and raise the Lua error at the library boundary.
//
// Byte semantics: Lua strings are binary-safe. C reads the zero
// terminator at src_end (matchBalance's opening character, the %f
// frontier's current character) and at p_end (dflt's suffix inspection);
// the byteAt/pAt accessors emulate those terminator reads so embedded NUL
// bytes behave as ordinary bytes everywhere else.
package pattern

import (
	"bytes"
	"fmt"
)

// MaxCaptures is LUA_MAXCAPTURES: the maximum number of simultaneously
// open captures in one pattern.
const MaxCaptures = 32

const (
	capUnfinished = -1  // C: CAP_UNFINISHED — capture opened, never closed
	capPosition   = -2  // C: CAP_POSITION — capture records a string position
	maxCCalls     = 200 // C: MAXCCALLS — recursion budget per match attempt
	fail          = -1  // sentinel standing for C's NULL pointer returns
)

// specials is C's SPECIALS: the characters that carry a special meaning
// in Lua patterns. A pattern free of all of them is searched literally
// (plain find).
const specials = "^$*+?.([%-"

// Pattern error messages, mirroring the luaL_error call sites of
// lstrlib.c (format placeholders already rendered).
const (
	errTooComplex        = "pattern too complex"
	errTooManyCaptures   = "too many captures"
	errInvalidPatternCap = "invalid pattern capture"
	errUnfinishedCapture = "unfinished capture"
	errEndsWithPercent   = "malformed pattern (ends with '%')"
	errMissingBracket    = "malformed pattern (missing ']')"
	errMissingBArgs      = "malformed pattern (missing arguments to '%b')"
	errMissingFrontier   = "missing '[' after '%f' in pattern"
	// errPatternBudget is golua54's own — the official has no step budget
	// (its only complexity bound is the matchdepth recursion cap) — and is
	// registered in docs/compatibility/security.md.
	errPatternBudget = "pattern complexity budget exhausted"
)

// capture is one entry of the capture stack (C: the capture[] array of
// MatchState). len holds a span length, capUnfinished or capPosition.
type capture struct {
	init int
	len  int
}

// MatchState mirrors the C MatchState struct of lstrlib.c. The exported
// fields document the port one-to-one and are the ones the string
// library drivers (find/match/gmatch/gsub) read; the capture stack stays
// internal — results are read through GetOneCapture and CaptureCount.
type MatchState struct {
	Src     []byte // subject string (C: the src_init..src_end window)
	Pattern []byte // pattern string
	SrcInit int    // C: src_init — first index of the subject
	SrcEnd  int    // C: src_end — one past the last subject byte
	PEnd    int    // C: p_end — one past the last pattern byte
	Depth   int    // C: matchdepth — remaining recursion budget
	// Err holds the first pattern error raised during a match attempt
	// (C: luaL_error unwinds the stack via longjmp; here the caller
	// inspects Err and stops). ReprepState clears it.
	Err string
	// StepsLeft is the SEC-002 matcher-step budget (Limits.PatternBudget,
	// wired by the string-library drivers): 0 = unlimited (the default);
	// positive = remaining steps; negative = the exhausted marker. When
	// the remaining count reaches zero the registered budget error is
	// recorded in Err and the marker goes negative (zero would read as
	// unlimited). ReprepState deliberately does NOT reset StepsLeft — the
	// budget covers the whole library operation: every retry attempt of a
	// find/gsub sweep and the whole iteration sequence of a gmatch
	// generator share one ceiling, while Err is cleared per attempt. See
	// step.
	StepsLeft int64
	level     int // C: level — number of open captures
	capture   [MaxCaptures]capture
}

// PrepState initializes the matcher for subject src and pattern pat
// (C: prepstate). The pattern end covers the full pattern; embedded NUL
// bytes are ordinary pattern characters (C: p_end = p + lp, full length).
func (ms *MatchState) PrepState(src, pat []byte) {
	ms.Src = src
	ms.SrcInit = 0
	ms.SrcEnd = len(src)
	ms.Pattern = pat
	ms.PEnd = len(pat)
}

// ReprepState resets the per-attempt state (C: reprepstate): fresh
// recursion budget, no open captures, no error. StepsLeft is NOT reset —
// the SEC-002 step budget covers the whole library operation (the driver
// sets it once; every attempt shares the ceiling).
func (ms *MatchState) ReprepState() {
	ms.Depth = maxCCalls
	ms.level = 0
	ms.Err = ""
}

// step consumes one matcher step against the SEC-002 step budget. The
// charge sites are the three work primitives: a Match attempt (entry), a
// singleMatch character comparison, and one matchBalance scan byte —
// everything else (captures, class ends, the pattern-item loop) is
// bounded by the static pattern size. When the remaining count reaches
// zero the registered budget error is recorded and the marker goes
// negative; the exhausted branch re-arms Err (ReprepState clears it per
// attempt, so a later attempt on an exhausted budget fails at its first
// step instead of matching). Callers check ms.Err after the step — the
// error is sticky, and every abort site of the engine already honors it.
func (ms *MatchState) step() {
	switch {
	case ms.StepsLeft == 0:
		return // unlimited (the default)
	case ms.StepsLeft < 0:
		ms.setErr(errPatternBudget) // exhausted marker: re-arm after ReprepState
		return
	}
	ms.StepsLeft--
	if ms.StepsLeft == 0 {
		ms.setErr(errPatternBudget)
		ms.StepsLeft = -1
	}
}

// byteAt returns the subject byte at i, or 0 when i is at or past SrcEnd.
// C reads the string's zero terminator at src_end (e.g. matchBalance's
// opening character and the %f frontier's current character).
func (ms *MatchState) byteAt(i int) byte {
	if i >= 0 && i < len(ms.Src) {
		return ms.Src[i]
	}
	return 0
}

// pAt returns the pattern byte at i, or 0 when i is at or past PEnd; it
// emulates C's reads of the pattern's zero terminator (the dflt suffix
// inspection, the '(' position-capture lookahead, the %f '[' check).
func (ms *MatchState) pAt(i int) byte {
	if i >= 0 && i < len(ms.Pattern) {
		return ms.Pattern[i]
	}
	return 0
}

// setErr records the first error of the attempt (C: luaL_error fires
// once and unwinds).
func (ms *MatchState) setErr(msg string) {
	if ms.Err == "" {
		ms.Err = msg
	}
}

// ---------------------------------------------------------------------
// ASCII character classes (C locale), mirroring the ctype functions used
// by match_class. See docs/KNOWN_ISSUES.md KI-011: the official engine is
// C-locale/ASCII-only; UTF-8 aware matching is not part of Lua 5.4.
// ---------------------------------------------------------------------

func isAlphaASCII(c byte) bool { return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') }
func isDigitASCII(c byte) bool { return c >= '0' && c <= '9' }
func isAlnumASCII(c byte) bool { return isAlphaASCII(c) || isDigitASCII(c) }
func isCntrlASCII(c byte) bool { return c < 0x20 || c == 0x7f }
func isGraphASCII(c byte) bool { return c > 0x20 && c < 0x7f }
func isUpperASCII(c byte) bool { return c >= 'A' && c <= 'Z' }
func isLowerASCII(c byte) bool { return c >= 'a' && c <= 'z' }
func isXDigitASCII(c byte) bool {
	return isDigitASCII(c) || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}
func isPunctASCII(c byte) bool { return isGraphASCII(c) && !isAlnumASCII(c) }

// isSpaceASCII mirrors the C locale isspace: ' ', \t, \n, \v, \f, \r.
func isSpaceASCII(c byte) bool {
	return c == ' ' || (c >= 0x09 && c <= 0x0d)
}

func toLowerASCII(c byte) byte {
	if isUpperASCII(c) {
		return c + ('a' - 'A')
	}
	return c
}

// matchClass implements C match_class: class letter (lowercase = positive,
// uppercase = negated; any other letter compares literally) against the
// subject byte c.
func matchClass(c, cl byte) bool {
	var res bool
	switch toLowerASCII(cl) {
	case 'a':
		res = isAlphaASCII(c)
	case 'c':
		res = isCntrlASCII(c)
	case 'd':
		res = isDigitASCII(c)
	case 'g':
		res = isGraphASCII(c)
	case 'l':
		res = isLowerASCII(c)
	case 'p':
		res = isPunctASCII(c)
	case 's':
		res = isSpaceASCII(c)
	case 'u':
		res = isUpperASCII(c)
	case 'w':
		res = isAlnumASCII(c)
	case 'x':
		res = isXDigitASCII(c)
	case 'z':
		res = c == 0 // deprecated option
	default:
		return cl == c
	}
	if isUpperASCII(cl) {
		return !res
	}
	return res
}

// matchBracketClass implements C matchbracketclass: does subject byte c
// match the bracket class [p..ec)? p points at the '[' and ec is one past
// the closing ']'.
func (ms *MatchState) matchBracketClass(c byte, p, ec int) bool {
	sig := true
	if ms.pAt(p+1) == '^' {
		sig = false
		p++ // skip the '^'
	}
	for p++; p < ec; p++ {
		switch {
		case ms.Pattern[p] == '%':
			p++
			if matchClass(c, ms.pAt(p)) {
				return sig
			}
		case ms.pAt(p+1) == '-' && p+2 < ec:
			lo, hi := ms.Pattern[p], ms.Pattern[p+2]
			p += 2
			if lo <= c && c <= hi {
				return sig
			}
		case ms.Pattern[p] == c:
			return sig
		}
	}
	return !sig
}

// singleMatch implements C singlematch: does the pattern item at p (span
// p..ep) match exactly one subject byte at s?
func (ms *MatchState) singleMatch(s, p, ep int) bool {
	if ms.Err != "" {
		return false // the budget fired: abort the scan (callers check Err)
	}
	if s >= ms.SrcEnd {
		return false
	}
	ms.step() // SEC-002: one character comparison = one step
	c := ms.byteAt(s)
	switch ms.Pattern[p] { // p < ep <= PEnd: direct index is safe
	case '.':
		return true
	case '%':
		return matchClass(c, ms.Pattern[p+1]) // escape char validated by classEnd
	case '[':
		return ms.matchBracketClass(c, p, ep-1)
	default:
		return ms.Pattern[p] == c
	}
}

// classEnd implements C classend: returns the index just past the pattern
// item starting at p (the item is a plain character, a % escape or a
// bracket class). Raises the malformed-pattern errors.
func (ms *MatchState) classEnd(p int) int {
	switch ms.pAt(p) {
	case '%': // L_ESC
		p++
		if p == ms.PEnd {
			ms.setErr(errEndsWithPercent)
			return fail
		}
		return p + 1
	case '[':
		p++
		if ms.pAt(p) == '^' {
			p++
		}
		for { // do { ... } while (*p != ']')
			if p == ms.PEnd {
				ms.setErr(errMissingBracket)
				return fail
			}
			c := ms.Pattern[p]
			p++
			if c == '%' && p < ms.PEnd {
				p++ // skip escapes (e.g. '%]')
			}
			if ms.pAt(p) == ']' {
				break
			}
		}
		return p + 1
	default:
		return p + 1
	}
}

// matchBalance implements C matchbalance: %b pair matching from pattern
// position p (the two delimiter characters). Returns the index just past
// the balanced span, or fail.
func (ms *MatchState) matchBalance(s, p int) int {
	if p >= ms.PEnd-1 {
		ms.setErr(errMissingBArgs)
		return fail
	}
	if ms.byteAt(s) != ms.Pattern[p] {
		return fail
	}
	b, e := ms.Pattern[p], ms.Pattern[p+1] // p+1 <= PEnd-1: guard above
	cont := 1
	for s++; s < ms.SrcEnd; s++ {
		if ms.Err != "" {
			return fail // the budget fired: abort the scan
		}
		ms.step() // SEC-002: one balanced-scan byte = one step
		c := ms.byteAt(s)
		if c == e {
			cont--
			if cont == 0 {
				return s + 1
			}
		} else if c == b {
			cont++
		}
	}
	return fail // string ends out of balance
}

// maxExpand implements C max_expand: greedy '*' expansion. The C version
// recurses through match() for the continuation; the recursion depth is
// what the matchdepth budget bounds ("pattern too complex").
func (ms *MatchState) maxExpand(s, p, ep int) int {
	i := 0 // counts maximum expand for item
	for ms.singleMatch(s+i, p, ep) {
		i++
	}
	// keeps trying to match with the maximum repetitions
	for ; i >= 0; i-- {
		res := ms.Match(s+i, ep+1)
		if res >= 0 {
			return res
		}
		if ms.Err != "" {
			return fail // error: abort like C's longjmp
		}
		// else didn't match; reduce 1 repetition to try again
	}
	return fail
}

// minExpand implements C min_expand: lazy '-' expansion.
func (ms *MatchState) minExpand(s, p, ep int) int {
	for {
		res := ms.Match(s, ep+1)
		if res >= 0 {
			return res
		}
		if ms.Err != "" {
			return fail
		}
		if ms.singleMatch(s, p, ep) {
			s++ // try with one more repetition
		} else {
			return fail
		}
	}
}

// checkCapture implements C check_capture: translate a backreference digit
// character into a capture index, validating it.
func (ms *MatchState) checkCapture(l int) (int, bool) {
	l = l - '1' // account for '\0' (whole match) as capture 0
	if l < 0 || l >= ms.level || ms.capture[l].len == capUnfinished {
		ms.setErr(fmt.Sprintf("invalid capture index %%%d", l+1))
		return 0, false
	}
	return l, true
}

// captureToClose implements C capture_to_close: find the most recent open
// capture.
func (ms *MatchState) captureToClose() (int, bool) {
	for l := ms.level - 1; l >= 0; l-- {
		if ms.capture[l].len == capUnfinished {
			return l, true
		}
	}
	ms.setErr(errInvalidPatternCap)
	return 0, false
}

// startCapture implements C start_capture: open a capture at s and
// continue matching the pattern at p. On plain failure the capture is
// undone (level--); on error the state is left for the caller to inspect
// (C unwinds without undoing).
func (ms *MatchState) startCapture(s, p, what int) int {
	level := ms.level
	if level >= MaxCaptures {
		ms.setErr(errTooManyCaptures)
		return fail
	}
	ms.capture[level].init = s
	ms.capture[level].len = what
	ms.level = level + 1
	res := ms.Match(s, p)
	if res < 0 && ms.Err == "" {
		ms.level-- // undo capture
	}
	return res
}

// endCapture implements C end_capture: close the most recent open capture
// at s and continue matching at p. On plain failure the capture is
// reopened (len = CAP_UNFINISHED).
func (ms *MatchState) endCapture(s, p int) int {
	l, ok := ms.captureToClose()
	if !ok {
		return fail
	}
	ms.capture[l].len = s - ms.capture[l].init // close capture
	res := ms.Match(s, p)
	if res < 0 && ms.Err == "" {
		ms.capture[l].len = capUnfinished // undo capture
	}
	return res
}

// matchCapture implements C match_capture: backreference %n — does the
// subject at s repeat capture n?
func (ms *MatchState) matchCapture(s, l int) int {
	l, ok := ms.checkCapture(l)
	if !ok {
		return fail
	}
	length := ms.capture[l].len
	// C compares the remaining length as size_t, so a CAP_POSITION
	// capture (len == -2) fails the check and never matches.
	if length >= 0 && ms.SrcEnd-s >= length &&
		bytes.Equal(ms.Src[ms.capture[l].init:ms.capture[l].init+length],
			ms.Src[s:s+length]) {
		return s + length
	}
	return fail
}

// matchDefault implements the dflt case of C match(): one pattern item
// plus its optional suffix. It returns the updated (s, p) and whether the
// caller should continue the loop (C: goto init) or finish (C: break).
func (ms *MatchState) matchDefault(s, p int) (int, int, bool) {
	ep := ms.classEnd(p) // points to optional suffix
	if ms.Err != "" {
		return s, p, false
	}
	if !ms.singleMatch(s, p, ep) {
		// does not match at least once?
		switch ms.pAt(ep) {
		case '*', '?', '-': // accept empty?
			return s, ep + 1, true // C: p = ep + 1; goto init;
		}
		return fail, p, false // '+' or no suffix: fail
	}
	switch ms.pAt(ep) { // handle optional suffix
	case '?': // optional
		if res := ms.Match(s+1, ep+1); res >= 0 {
			return res, p, false // C: s = res; break
		}
		if ms.Err != "" {
			return s, p, false
		}
		return s, ep + 1, true // else skip the optional char
	case '+': // 1 or more repetitions
		return ms.maxExpand(s+1, p, ep), p, false // s++ then max_expand
	case '*': // 0 or more repetitions
		return ms.maxExpand(s, p, ep), p, false
	case '-': // 0 or more repetitions (minimum)
		return ms.minExpand(s, p, ep), p, false
	default: // no suffix
		return s + 1, ep, true // C: s++; p = ep; goto init;
	}
}

// Match implements C match(): the heart of the pattern engine. It matches
// the pattern starting at pattern index p against the subject starting at
// subject index s and returns the index just past the match end, or -1 on
// failure (C's NULL). C's 'goto init' tail recursion becomes loop
// iteration; the recursions C performs (captures, expansions, the '?'
// greedy-first attempt) stay recursive and are bounded by Depth
// (maxCCalls), producing "pattern too complex" exactly as the official
// engine does.
func (ms *MatchState) Match(s, p int) int {
	if ms.Err != "" {
		return fail
	}
	if ms.Depth == 0 {
		ms.setErr(errTooComplex)
		return fail
	}
	ms.Depth--
	ms.step() // SEC-002: one match attempt = one step
	if ms.Err != "" {
		return fail
	}
	for {
		if p == ms.PEnd { // end of pattern?
			break
		}
		var cont bool
		switch ms.Pattern[p] {
		case '(': // start capture
			if ms.pAt(p+1) == ')' { // position capture?
				s = ms.startCapture(s, p+2, capPosition)
			} else {
				s = ms.startCapture(s, p+1, capUnfinished)
			}
			goto done // C: break out to the epilogue
		case ')': // end capture
			s = ms.endCapture(s, p+1)
			goto done
		case '$': // end of string anchor
			if p+1 != ms.PEnd {
				// '$' is not the last char: a literal, via dflt
				var ns, np int
				ns, np, cont = ms.matchDefault(s, p)
				s, p = ns, np
				if !cont {
					goto done
				}
				continue
			}
			if s != ms.SrcEnd {
				s = fail
			}
			goto done
		case '%': // L_ESC: escaped sequences
			switch ms.pAt(p + 1) {
			case 'b': // balanced string?
				s = ms.matchBalance(s, p+2)
				if s >= 0 {
					p += 4 // skip '%b' and the balanced span start
					continue
				}
				goto done
			case 'f': // frontier pattern
				p += 2
				if ms.pAt(p) != '[' {
					ms.setErr(errMissingFrontier)
					return fail // C: luaL_error unwinds
				}
				ep := ms.classEnd(p) // points to what is next
				if ms.Err != "" {
					return fail
				}
				var previous byte
				if s != ms.SrcInit {
					previous = ms.byteAt(s - 1)
				}
				if !ms.matchBracketClass(previous, p, ep-1) &&
					ms.matchBracketClass(ms.byteAt(s), p, ep-1) {
					p = ep
					continue
				}
				s = fail // match failed
				goto done
			default:
				if d := ms.pAt(p + 1); d >= '0' && d <= '9' { // %0-%9 backref
					s = ms.matchCapture(s, int(d))
					if s >= 0 {
						p += 2 // skip the '%' and the digit
						continue
					}
					goto done
				}
				// character class escape: fall through to dflt
				var ns, np int
				ns, np, cont = ms.matchDefault(s, p)
				s, p = ns, np
				if !cont {
					goto done
				}
				continue
			}
		default:
			var ns, np int
			ns, np, cont = ms.matchDefault(s, p)
			s, p = ns, np
			if !cont {
				goto done
			}
			continue
		}
	}
done:
	ms.Depth++
	if ms.Err != "" || s < 0 {
		return fail
	}
	return s
}

// GetOneCapture mirrors C get_onecapture + push_onecapture value
// semantics. i is the capture index; s..e is the whole match (used when
// i == 0 and there are no captures). For string captures it returns the
// span (init, length) inside the subject; for position captures
// (IsPosition) Value is the 1-based position ((init - SrcInit) + 1).
// Errors: "invalid capture index %d" for i beyond the capture count
// (i != 0) and "unfinished capture" for an open capture.
func (ms *MatchState) GetOneCapture(i, s, e int) (init, length int, isPosition bool, err string) {
	if i >= ms.level {
		if i != 0 {
			return 0, 0, false, fmt.Sprintf("invalid capture index %%%d", i+1)
		}
		return s, e - s, false, "" // whole match
	}
	capl := ms.capture[i].len
	init = ms.capture[i].init
	if capl == capUnfinished {
		return 0, 0, false, errUnfinishedCapture
	}
	if capl == capPosition {
		return (init - ms.SrcInit) + 1, 0, true, ""
	}
	return init, capl, false, ""
}

// CaptureCount mirrors the nlevels computation of C push_captures: with
// no open captures, a whole match (hasWhole) counts as one result;
// otherwise every open capture is a result. (C's luaL_checkstack "too
// many captures" cannot fire here: the count is bounded by MaxCaptures.)
func (ms *MatchState) CaptureCount(hasWhole bool) int {
	if ms.level == 0 && hasWhole {
		return 1
	}
	return ms.level
}

// NoSpecials implements C nospecials: reports whether the pattern
// contains none of the special characters, i.e. whether it can be
// searched literally. (C's NUL-segment continuation nets out to scanning
// every byte of the pattern; bytes.ContainsAny is equivalent.)
func NoSpecials(pat []byte) bool {
	return !bytes.ContainsAny(pat, specials)
}

// LMemFind implements C lmemfind: locate pat within src, returning the
// index of the first occurrence or -1. An empty pattern matches at index
// 0 ("empty strings are everywhere"); a pattern longer than src is not
// found. Equivalent to a plain substring search.
func LMemFind(src, pat []byte) int {
	if len(pat) == 0 {
		return 0
	}
	return bytes.Index(src, pat)
}
