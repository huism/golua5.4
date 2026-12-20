package differential

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/value"
)

// refLua returns the official Lua 5.4.9 interpreter binary, skipping the
// test when the reference build is absent (same discipline as refLuac).
// The Windows arm runs since the conversion mirror landed (2026-12-21):
// the battery folds the official's CRT text-mode CRLF stdio through
// normalizeEOL (hostadapt_test.go) before the line comparison, and the
// tonumber hex-overflow family's Windows value-caliber divergence is
// excluded from BOTH sides' corpus (windowsHostDivergence's registered
// note).
func refLua(t *testing.T) string {
	t.Helper()
	path := refBin("lua")
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		t.Skipf("official Lua 5.4.9 reference (lua) not found at %q; "+
			"build it with scripts/setup-reference.sh (see docs/compatibility/upstream.md)", path)
	}
	if err := exec.Command(path, "-v").Run(); err != nil {
		t.Skipf("reference lua at %q not executable: %v", path, err)
	}
	return path
}

// windowsHostDivergence lists the corpus expressions whose Windows
// rendering diverges at the value level between the reference hosts —
// registered deviations (docs/KNOWN_ISSUES.md). The Windows battery
// excludes these lines from BOTH sides' corpus (the official script and
// the golua54 evaluator alike — the line-index alignment holds):
//
//   - the tonumber hex-float overflow family: the MSVC CRT's strtod
//     overflows the hex exponent accumulator off-spec — "0x1p2147483648"
//     answers 0.0 and "0x1p9223372036854775808" 1.0 (probe 2026-12-21),
//     while glibc and golua54's Go strconv follow C99 (±inf — the
//     official POSIX prints inf). The CRT artifact is not mirrored.
//
// The fmod/mod and pow domain families are NOT listed: the host-caliber
// channels (platform.FmodDomainNaN / DomainNaN) make golua54 answer the
// MSVC official exactly (probe 2026-12-21).
var windowsHostDivergence = map[string]bool{
	`tonumber("0x1p2147483648")`:           true,
	`tonumber("0x1p9223372036854775808")`:  true,
	`tonumber("-0x1p9223372036854775808")`: true,
}

// TestValueDifferential compares golua54's value primitives (internal/value)
// against the official Lua 5.4.9 interpreter over testdata/scripts/value_diff/
// exprs.txt:
//
//   - plain expression lines are wrapped in print(...) and run by the
//     official interpreter; golua54 evaluates the same expression with the
//     value primitives via a strict test-local evaluator and compares the
//     tostring rendering line by line;
//   - lines prefixed with '!' are error cases: the official run must fail
//     and its message (the part after "<prog>:1: ") must equal the
//     primitive's *value.OpError message.
//
// Scope boundary: the value layer covers number/string semantics, raw
// equality, ordering, arithmetic (incl. integer wrap and luaV_idiv/luaV_mod
// special cases), bitwise/shift ops, number parsing/formatting and F2I
// conversions. String-to-number coercion in arithmetic ("10" + 5) is a
// stdlib string-metatable feature (lstrlib.c) and metamethod resolution is
// a runtime feature; neither is exercised here.
func TestValueDifferential(t *testing.T) {
	lua := refLua(t)
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata",
		"scripts", "value_diff", "exprs.txt"))
	if err != nil {
		t.Fatalf("read corpus: %v", err)
	}
	var exprs, errExprs []string
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "!") {
			errExprs = append(errExprs, strings.TrimSpace(line[1:]))
			continue
		}
		if runtime.GOOS == "windows" && windowsHostDivergence[line] {
			continue // the registered Windows value-caliber divergence — see the map's note
		}
		exprs = append(exprs, line)
	}
	if len(exprs) == 0 {
		t.Fatal("no expression cases in corpus")
	}

	// Pass 1: all expressions in one script; official stdout must align.
	dir := t.TempDir()
	script := filepath.Join(dir, "exprs.lua")
	var buf bytes.Buffer
	for _, e := range exprs {
		fmt.Fprintf(&buf, "print(%s)\n", e)
	}
	if err := os.WriteFile(script, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write script: %v", err)
	}
	cmd := exec.Command(lua, script)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("official run failed (corpus expression errored?): %v\n%s", err, stderr.String())
	}
	// The official's stdout rides the CRT text-mode stream (CRLF on
	// Windows — hostadapt_test.go); fold the endings before the line
	// comparison so both hosts' goldens stay comparable.
	lines := strings.Split(strings.TrimRight(normalizeEOL(stdout.String()), "\n"), "\n")
	if len(lines) != len(exprs) {
		t.Fatalf("official produced %d lines for %d expressions:\n%s",
			len(lines), len(exprs), stdout.String())
	}
	for i, expr := range exprs {
		got, err := evalValueExpr(expr)
		if err != nil {
			t.Errorf("expr %q: golua54 evaluator error: %v", expr, err)
			continue
		}
		if want := lines[i]; value.ToString(got) != want {
			t.Errorf("expr %q: got %q, want %q", expr, value.ToString(got), want)
		}
	}

	// Pass 2: error cases individually; compare official messages.
	for _, expr := range errExprs {
		errScript := filepath.Join(dir, "err.lua")
		if err := os.WriteFile(errScript, []byte("print("+expr+")\n"), 0o644); err != nil {
			t.Fatalf("write error script: %v", err)
		}
		cmd := exec.Command(lua, errScript)
		var errOut bytes.Buffer
		cmd.Stderr = &errOut
		runErr := cmd.Run()
		if runErr == nil {
			t.Errorf("error expr %q: official unexpectedly succeeded", expr)
			continue
		}
		want := extractLuaErrMsg(errOut.String())
		if want == "" {
			t.Errorf("error expr %q: cannot extract official message from %q", expr, errOut.String())
			continue
		}
		_, gotErr := evalValueExpr(expr)
		if gotErr == nil {
			t.Errorf("error expr %q: golua54 unexpectedly succeeded (official: %q)", expr, want)
			continue
		}
		if got := gotErr.Error(); got != want {
			t.Errorf("error expr %q: message = %q, want %q", expr, got, want)
		}
	}
}

// extractLuaErrMsg pulls the message out of the official interpreter's
// error output: "<prog>:<line>: <message>\nstack traceback: ...". The
// Windows stderr rides the CRT text-mode stream (CRLF — hostadapt_test.go);
// fold the endings so the extracted message stays host-caliber-neutral.
func extractLuaErrMsg(stderr string) string {
	first, _, _ := strings.Cut(normalizeEOL(stderr), "\n")
	// The chunk name is a path; find the ":<line>: " separator after it.
	for i := 0; i < len(first); i++ {
		if first[i] == ':' {
			rest := first[i+1:]
			// rest is "<line>: <msg>"
			line, msg, ok := strings.Cut(rest, ": ")
			if ok && isAllDigits(line) {
				return msg
			}
		}
	}
	return ""
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// ---------------------------------------------------------------------------
// Test-local expression evaluator for the corpus. It implements the official
// operator precedence (Lua 5.4 manual §3.4.8) over the value primitives and
// rejects anything outside the corpus grammar, so a corpus typo fails loudly
// instead of silently passing.
// ---------------------------------------------------------------------------

type exprEval struct {
	s   string
	pos int
}

func evalValueExpr(src string) (value.Value, error) {
	e := &exprEval{s: src}
	e.skipSpace()
	v, err := e.parseCmp()
	if err != nil {
		return value.Nil(), err
	}
	e.skipSpace()
	if e.pos != len(e.s) {
		return value.Nil(), fmt.Errorf("trailing input %q", e.s[e.pos:])
	}
	return v, nil
}

func (e *exprEval) skipSpace() {
	for e.pos < len(e.s) && (e.s[e.pos] == ' ' || e.s[e.pos] == '\t') {
		e.pos++
	}
}

// parseCmp: bitor [cmpop bitor] — comparisons are non-associative.
func (e *exprEval) parseCmp() (value.Value, error) {
	left, err := e.parseBitor()
	if err != nil {
		return value.Nil(), err
	}
	e.skipSpace()
	op := e.peekCmpOp()
	if op == "" {
		return left, nil
	}
	e.pos += len(op)
	right, err := e.parseBitor()
	if err != nil {
		return value.Nil(), err
	}
	switch op {
	case "<":
		lt, err := value.Less(left, right)
		return value.Bool(lt), err
	case "<=":
		le, err := value.LessEqual(left, right)
		return value.Bool(le), err
	case ">":
		// Official compiles a > b as b < a (operand swap).
		lt, err := value.Less(right, left)
		return value.Bool(lt), err
	case ">=":
		le, err := value.LessEqual(right, left)
		return value.Bool(le), err
	case "==":
		return value.Bool(value.Equal(left, right)), nil
	case "~=":
		return value.Bool(!value.Equal(left, right)), nil
	}
	return value.Nil(), fmt.Errorf("unknown cmp op %q", op)
}

func (e *exprEval) peekCmpOp() string {
	if e.pos >= len(e.s) {
		return ""
	}
	switch e.s[e.pos] {
	case '<':
		if e.pos+1 < len(e.s) && e.s[e.pos+1] == '=' {
			return "<="
		}
		return "<"
	case '>':
		if e.pos+1 < len(e.s) && e.s[e.pos+1] == '=' {
			return ">="
		}
		return ">"
	case '=':
		if e.pos+1 < len(e.s) && e.s[e.pos+1] == '=' {
			return "=="
		}
		return ""
	case '~':
		if e.pos+1 < len(e.s) && e.s[e.pos+1] == '=' {
			return "~="
		}
		return ""
	}
	return ""
}

func (e *exprEval) parseBitor() (value.Value, error) {
	left, err := e.parseBitxor()
	if err != nil {
		return value.Nil(), err
	}
	for {
		e.skipSpace()
		if e.pos >= len(e.s) || e.s[e.pos] != '|' {
			return left, nil
		}
		e.pos++
		right, err := e.parseBitxor()
		if err != nil {
			return value.Nil(), err
		}
		left, err = value.Bor(left, right)
		if err != nil {
			return value.Nil(), err
		}
	}
}

func (e *exprEval) parseBitxor() (value.Value, error) {
	left, err := e.parseBitand()
	if err != nil {
		return value.Nil(), err
	}
	for {
		e.skipSpace()
		// '~' is binary xor unless followed by '=' (that's ~=, handled
		// at the comparison level).
		if e.pos >= len(e.s) || e.s[e.pos] != '~' ||
			(e.pos+1 < len(e.s) && e.s[e.pos+1] == '=') {
			return left, nil
		}
		e.pos++
		right, err := e.parseBitand()
		if err != nil {
			return value.Nil(), err
		}
		left, err = value.Bxor(left, right)
		if err != nil {
			return value.Nil(), err
		}
	}
}

func (e *exprEval) parseBitand() (value.Value, error) {
	left, err := e.parseShift()
	if err != nil {
		return value.Nil(), err
	}
	for {
		e.skipSpace()
		if e.pos >= len(e.s) || e.s[e.pos] != '&' {
			return left, nil
		}
		e.pos++
		right, err := e.parseShift()
		if err != nil {
			return value.Nil(), err
		}
		left, err = value.Band(left, right)
		if err != nil {
			return value.Nil(), err
		}
	}
}

func (e *exprEval) parseShift() (value.Value, error) {
	left, err := e.parseAdd()
	if err != nil {
		return value.Nil(), err
	}
	for {
		e.skipSpace()
		if e.pos+1 >= len(e.s) || (e.s[e.pos] != '<' && e.s[e.pos] != '>') ||
			e.s[e.pos+1] != e.s[e.pos] {
			return left, nil
		}
		op := e.s[e.pos : e.pos+2]
		e.pos += 2
		right, err := e.parseAdd()
		if err != nil {
			return value.Nil(), err
		}
		if op == "<<" {
			left, err = value.Shl(left, right)
		} else {
			left, err = value.Shr(left, right)
		}
		if err != nil {
			return value.Nil(), err
		}
	}
}

func (e *exprEval) parseAdd() (value.Value, error) {
	left, err := e.parseMul()
	if err != nil {
		return value.Nil(), err
	}
	for {
		e.skipSpace()
		if e.pos >= len(e.s) || (e.s[e.pos] != '+' && e.s[e.pos] != '-') {
			return left, nil
		}
		op := e.s[e.pos]
		e.pos++
		right, err := e.parseMul()
		if err != nil {
			return value.Nil(), err
		}
		if op == '+' {
			left = value.Add(left, right)
		} else {
			left = value.Sub(left, right)
		}
	}
}

func (e *exprEval) parseMul() (value.Value, error) {
	left, err := e.parseUnary()
	if err != nil {
		return value.Nil(), err
	}
	for {
		e.skipSpace()
		if e.pos >= len(e.s) {
			return left, nil
		}
		c := e.s[e.pos]
		if c != '*' && c != '/' && c != '%' {
			return left, nil
		}
		if c == '/' && e.pos+1 < len(e.s) && e.s[e.pos+1] == '/' {
			e.pos += 2
			right, err := e.parseUnary()
			if err != nil {
				return value.Nil(), err
			}
			left, err = value.IDiv(left, right)
			if err != nil {
				return value.Nil(), err
			}
			continue
		}
		e.pos++
		right, err := e.parseUnary()
		if err != nil {
			return value.Nil(), err
		}
		switch c {
		case '*':
			left = value.Mul(left, right)
		case '/':
			left = value.Div(left, right)
		case '%':
			left, err = value.Mod(left, right)
			if err != nil {
				return value.Nil(), err
			}
		}
	}
}

// parseUnary: '-' / '~' unary, else the power level. Official precedence
// puts ^ above unary (-2^2 is -(2^2)), while the right operand of ^ may be
// unary (2^-1), so unary parses through parsePow and parsePow's right side
// parses unary.
func (e *exprEval) parseUnary() (value.Value, error) {
	e.skipSpace()
	if e.pos < len(e.s) && (e.s[e.pos] == '-' || e.s[e.pos] == '~') {
		op := e.s[e.pos]
		e.pos++
		v, err := e.parseUnary()
		if err != nil {
			return value.Nil(), err
		}
		if op == '-' {
			return value.Unm(v), nil
		}
		return value.Bnot(v)
	}
	return e.parsePow()
}

func (e *exprEval) parsePow() (value.Value, error) {
	left, err := e.parsePrimary()
	if err != nil {
		return value.Nil(), err
	}
	e.skipSpace()
	if e.pos < len(e.s) && e.s[e.pos] == '^' {
		e.pos++
		right, err := e.parseUnary() // right-assoc, unary allowed
		if err != nil {
			return value.Nil(), err
		}
		return value.Pow(left, right), nil
	}
	return left, nil
}

func (e *exprEval) parsePrimary() (value.Value, error) {
	e.skipSpace()
	if e.pos >= len(e.s) {
		return value.Nil(), fmt.Errorf("unexpected end of expression")
	}
	c := e.s[e.pos]
	switch {
	case c == '(':
		e.pos++
		v, err := e.parseCmp()
		if err != nil {
			return value.Nil(), err
		}
		e.skipSpace()
		if e.pos >= len(e.s) || e.s[e.pos] != ')' {
			return value.Nil(), fmt.Errorf("missing ')'")
		}
		e.pos++
		return v, nil
	case c == '"' || c == '\'':
		return value.Str(e.scanString()), nil
	case isDigitByte(c) || (c == '.' && e.pos+1 < len(e.s) && isDigitByte(e.s[e.pos+1])):
		lit := e.scanNumber()
		v, ok := value.Str2Num(lit)
		if !ok {
			return value.Nil(), fmt.Errorf("bad number literal %q", lit)
		}
		return v, nil
	case strings.HasPrefix(e.s[e.pos:], "tonumber("):
		e.pos += len("tonumber(")
		e.skipSpace()
		if e.pos >= len(e.s) || (e.s[e.pos] != '"' && e.s[e.pos] != '\'') {
			return value.Nil(), fmt.Errorf("tonumber() expects a string literal")
		}
		s := e.scanString()
		e.skipSpace()
		if e.pos >= len(e.s) || e.s[e.pos] != ')' {
			return value.Nil(), fmt.Errorf("missing ')' after tonumber argument")
		}
		e.pos++
		v, _ := value.Str2Num(s) // invalid numerals yield nil officially
		return v, nil
	case e.peekKeyword("nil"):
		e.pos += len("nil")
		return value.Nil(), nil
	case e.peekKeyword("true"):
		e.pos += len("true")
		return value.Bool(true), nil
	case e.peekKeyword("false"):
		e.pos += len("false")
		return value.Bool(false), nil
	}
	return value.Nil(), fmt.Errorf("unexpected character %q at %d", c, e.pos)
}

// peekKeyword reports whether the input at the cursor starts with kw
// followed by a non-identifier character (so "nil" does not match inside
// "nilotm" and friends).
func (e *exprEval) peekKeyword(kw string) bool {
	if !strings.HasPrefix(e.s[e.pos:], kw) {
		return false
	}
	rest := e.s[e.pos+len(kw):]
	return rest == "" || !isIdentChar(rest[0])
}

func isIdentChar(c byte) bool {
	return c == '_' || isDigitByte(c) ||
		(c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// scanString reads a quoted string literal with the official escape set
// (\\ \" \' \a \b \f \v \n \r \t, decimal \ddd up to 3 digits, \xXX, \z).
func (e *exprEval) scanString() string {
	quote := e.s[e.pos]
	e.pos++
	var sb strings.Builder
	for e.pos < len(e.s) && e.s[e.pos] != quote {
		c := e.s[e.pos]
		if c != '\\' {
			sb.WriteByte(c)
			e.pos++
			continue
		}
		e.pos++
		if e.pos >= len(e.s) {
			break
		}
		switch esc := e.s[e.pos]; esc {
		case 'a':
			sb.WriteByte(7)
		case 'b':
			sb.WriteByte(8)
		case 'f':
			sb.WriteByte(12)
		case 'v':
			sb.WriteByte(11)
		case 'n':
			sb.WriteByte('\n')
		case 'r':
			sb.WriteByte('\r')
		case 't':
			sb.WriteByte('\t')
		case '\\':
			sb.WriteByte('\\')
		case '"':
			sb.WriteByte('"')
		case '\'':
			sb.WriteByte('\'')
		case 'x':
			e.pos++
			v := 0
			for n := 0; n < 2 && e.pos < len(e.s) && isHexDigitByte(e.s[e.pos]); n++ {
				v = v*16 + hexDigitVal(e.s[e.pos])
				e.pos++
			}
			sb.WriteByte(byte(v))
			continue // \x consumed its digits; skip the pos++ below
		case 'z':
			e.pos++
			for e.pos < len(e.s) && (e.s[e.pos] == ' ' || e.s[e.pos] == '\t' ||
				e.s[e.pos] == '\n' || e.s[e.pos] == '\r') {
				e.pos++
			}
			continue
		default:
			if esc >= '0' && esc <= '9' {
				v := 0
				for n := 0; n < 3 && e.pos < len(e.s) &&
					e.s[e.pos] >= '0' && e.s[e.pos] <= '9'; n++ {
					v = v*10 + int(e.s[e.pos]-'0')
					e.pos++
				}
				sb.WriteByte(byte(v))
				continue
			}
			// Unknown escape: keep it verbatim (corpus control).
			sb.WriteByte('\\')
			sb.WriteByte(esc)
		}
		e.pos++
	}
	if e.pos < len(e.s) {
		e.pos++ // closing quote
	}
	return sb.String()
}

// scanNumber reads a Lua numeric literal (decimal or hex, optional fraction
// and exponent) and returns its text for value.Str2Num.
func (e *exprEval) scanNumber() string {
	start := e.pos
	if e.pos+1 < len(e.s) && e.s[e.pos] == '0' &&
		(e.s[e.pos+1] == 'x' || e.s[e.pos+1] == 'X') {
		e.pos += 2
		for e.pos < len(e.s) && isHexDigitByte(e.s[e.pos]) {
			e.pos++
		}
		if e.pos < len(e.s) && e.s[e.pos] == '.' {
			e.pos++
			for e.pos < len(e.s) && isHexDigitByte(e.s[e.pos]) {
				e.pos++
			}
		}
		if e.pos < len(e.s) && (e.s[e.pos] == 'p' || e.s[e.pos] == 'P') {
			e.pos++
			if e.pos < len(e.s) && (e.s[e.pos] == '+' || e.s[e.pos] == '-') {
				e.pos++
			}
			for e.pos < len(e.s) && isDigitByte(e.s[e.pos]) {
				e.pos++
			}
		}
		return e.s[start:e.pos]
	}
	for e.pos < len(e.s) && isDigitByte(e.s[e.pos]) {
		e.pos++
	}
	if e.pos < len(e.s) && e.s[e.pos] == '.' {
		e.pos++
		for e.pos < len(e.s) && isDigitByte(e.s[e.pos]) {
			e.pos++
		}
	}
	if e.pos < len(e.s) && (e.s[e.pos] == 'e' || e.s[e.pos] == 'E') {
		e.pos++
		if e.pos < len(e.s) && (e.s[e.pos] == '+' || e.s[e.pos] == '-') {
			e.pos++
		}
		for e.pos < len(e.s) && isDigitByte(e.s[e.pos]) {
			e.pos++
		}
	}
	return e.s[start:e.pos]
}

func isDigitByte(c byte) bool { return c >= '0' && c <= '9' }

func isHexDigitByte(c byte) bool {
	return isDigitByte(c) || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func hexDigitVal(c byte) int {
	switch {
	case isDigitByte(c):
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	default:
		return int(c-'A') + 10
	}
}
