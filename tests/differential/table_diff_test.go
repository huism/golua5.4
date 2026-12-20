package differential

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// TestTableDifferential compares golua54's table implementation
// (internal/table, ADR-0003) against the official Lua 5.4.9 interpreter
// over the operation-sequence corpus testdata/scripts/table_diff/ops.txt:
//
//   - the corpus is a sequence of table operations (NEW/SET/PSET/GET/TYPE/
//     LEN/NEXT/PAIRS). The same sequence is (a) compiled into one Lua
//     script that prints exactly one line per observable operation and run
//     by the official interpreter, and (b) executed against internal/table
//     by the Go harness. The output lines are compared one by one.
//   - error cases (nil/NaN keys, invalid next keys) use the pcall-wrapped
//     PSET/NEXT ops; official error messages carry a "<chunk>:<line>: "
//     position prefix that extractLuaErrMsg strips before comparison.
//
// The corpus is deliberately restricted to order-independent observations:
// the official hash iteration order is seed-randomized per state, so NEXT
// and PAIRS only target array-part keys, single-hash-key tables, dead-key
// resumes, and sorted (PAIRS) views — see the corpus header for the rules.
// Strings must not contain tabs/newlines (output parsing) and must not
// start with "ERR" (NEXT/PAIRS output collision); reference values are
// only observed through TYPE.
//
// Scope: the RAW table contract only. Metamethod dispatch (__index,
// __newindex, __len, __pairs) belongs to the runtime/VM layer (Phase 4/5)
// and is not exercised here; weak tables and ephemerons are Phase 7.
func TestTableDifferential(t *testing.T) {
	lua := refLua(t)
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata",
		"scripts", "table_diff", "ops.txt"))
	if err != nil {
		t.Fatalf("read corpus: %v", err)
	}
	ops := parseTableOps(t, string(data))
	if len(ops) == 0 {
		t.Fatal("no operations in corpus")
	}
	// Lines align with the operations that print (everything but NEW and
	// the bare SET assignments, which print nothing on either side).
	var printed []tableOp
	for _, op := range ops {
		if op.kind != "NEW" && op.kind != "SET" {
			printed = append(printed, op)
		}
	}

	// Official side: compile the sequence into one Lua script.
	dir := t.TempDir()
	script := filepath.Join(dir, "table_diff.lua")
	if err := os.WriteFile(script, []byte(generateTableScript(ops)), 0o644); err != nil {
		t.Fatalf("write script: %v", err)
	}
	cmd := exec.Command(lua, script)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("official run failed (corpus SET errored?): %v\n%s", err, stderr.String())
	}
	officialLines := splitOutputLines(stdout.String())

	// golua54 side: execute the same sequence.
	ourLines := runTableOurs(t, ops)

	if len(officialLines) != len(printed) || len(ourLines) != len(printed) {
		t.Fatalf("line count: official %d, golua54 %d, expected %d\nofficial stdout:\n%s",
			len(officialLines), len(ourLines), len(printed), stdout.String())
	}
	mismatches := 0
	for i := range printed {
		off, ours, op := officialLines[i], ourLines[i], printed[i]
		if strings.HasPrefix(off, "ERR\t") || strings.HasPrefix(ours, "ERR\t") {
			if !strings.HasPrefix(off, "ERR\t") || !strings.HasPrefix(ours, "ERR\t") {
				t.Errorf("line %d (corpus %d: %q): official %q vs golua54 %q",
					i, op.line, op.text, off, ours)
				mismatches++
				continue
			}
			rest := strings.TrimPrefix(off, "ERR\t")
			if rest == "" {
				t.Errorf("line %d (corpus %d: %q): empty official error value %q",
					i, op.line, op.text, off)
				mismatches++
				continue
			}
			want := extractLuaErrMsg(rest)
			if want == "" {
				// The official prepends "<chunk>:<line>: " only when the
				// erroring frame is a Lua function (luaG_runerror: isLua(ci)
				// in ldebug.c). "table index is nil/NaN" from the pcall'd
				// Lua closure carries the position; "invalid key to 'next'"
				// is raised in the C frame of lua_next (ltable.c findindex)
				// and arrives bare. Compare against whichever form it took.
				want = rest
			}
			got := strings.TrimPrefix(ours, "ERR\t")
			if got != want {
				t.Errorf("line %d (corpus %d: %q): message %q, want %q",
					i, op.line, op.text, got, want)
				mismatches++
			}
			continue
		}
		if off != ours {
			t.Errorf("line %d (corpus %d: %q): got %q, want %q", i, op.line, op.text, ours, off)
			mismatches++
		}
	}
	if mismatches > 20 {
		t.Fatalf("%d mismatches (truncated)", mismatches)
	}
}

// splitOutputLines splits official stdout into output lines, preserving a
// trailing empty line (print("") emits just "\n"). The host's text-mode
// line endings fold first (normalizeEOL): on Windows the CRT renders CRLF
// where the LF-side comparisons expect '\n' line ends.
func splitOutputLines(s string) []string {
	s = normalizeEOL(s)
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

// --- corpus parsing -------------------------------------------------------

type opTokenKind uint8

const (
	tokString opTokenKind = iota // quoted string literal
	tokNumber                    // number literal (optional sign)
	tokIdent                     // identifier: keyword, table name, or "nan"
)

// opToken is one corpus token with its decoded payload.
type opToken struct {
	kind  opTokenKind
	text  string // raw identifier text (tokIdent)
	str   string // decoded string content (tokString)
	num   string // number text without sign (tokNumber)
	neg   bool   // sign flag (tokNumber)
	isNan bool   // identifier "nan" (tokIdent)
}

func (tok opToken) display() string {
	switch tok.kind {
	case tokString:
		return strconv.Quote(tok.str)
	case tokNumber:
		sign := ""
		if tok.neg {
			sign = "-"
		}
		return sign + tok.num
	default:
		return tok.text
	}
}

// tableOp is one parsed corpus operation.
type tableOp struct {
	kind    string // NEW/SET/PSET/GET/TYPE/LEN/NEXT/PAIRS
	line    int    // 1-based corpus line number
	text    string // raw corpus line (error reports)
	name    string
	keyTok  opToken // valid when hasKey
	valTok  opToken // valid when hasVal
	hasKey  bool
	hasVal  bool
	keyExpr string // official-side rendering of the key token
	valExpr string // official-side rendering of the value token
}

// parseTableOps parses the corpus into operations. Comments (#) and blank
// lines are skipped; every other line must be a well-formed op.
func parseTableOps(t *testing.T, src string) []tableOp {
	t.Helper()
	var ops []tableOp
	for n, line := range strings.Split(src, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		toks := scanOpTokens(t, line)
		if len(toks) == 0 || toks[0].kind != tokIdent {
			t.Fatalf("corpus line %d: op must start with an identifier: %q", n+1, line)
		}
		op := tableOp{line: n + 1, text: line, kind: strings.ToUpper(toks[0].text)}
		rest := toks[1:]
		needIdent := func(what string, idx int) string {
			if idx >= len(rest) || rest[idx].kind != tokIdent {
				t.Fatalf("corpus line %d: %s must be an identifier: %q", op.line, what, line)
			}
			return rest[idx].text
		}
		needCount := func(want int) {
			if len(rest) != want {
				t.Fatalf("corpus line %d: %s takes %d operand(s), got %d: %q",
					op.line, op.kind, want, len(rest), line)
			}
		}
		switch op.kind {
		case "NEW", "LEN", "PAIRS":
			needCount(1)
			op.name = needIdent("table name", 0)
		case "SET", "PSET":
			needCount(3)
			op.name = needIdent("table name", 0)
			op.keyTok, op.hasKey = rest[1], true
			op.valTok, op.hasVal = rest[2], true
			op.keyExpr = tableExprFor(t, rest[1])
			op.valExpr = tableExprFor(t, rest[2])
		case "GET", "TYPE", "NEXT":
			needCount(2)
			op.name = needIdent("table name", 0)
			op.keyTok, op.hasKey = rest[1], true
			op.keyExpr = tableExprFor(t, rest[1])
		default:
			t.Fatalf("corpus line %d: unknown op %q", op.line, op.kind)
		}
		ops = append(ops, op)
	}
	return ops
}

// scanOpTokens tokenizes one corpus line: whitespace-separated tokens of
// quoted strings (official escape set, via exprEval.scanString), number
// literals (optional sign, via exprEval.scanNumber) and identifiers.
func scanOpTokens(t *testing.T, s string) []opToken {
	t.Helper()
	var toks []opToken
	i := 0
	for i < len(s) {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\r':
			i++
		case c == '"' || c == '\'':
			// Locate the closing quote (escape-aware) to detect unterminated
			// strings before handing the token to scanString.
			j, closed := i+1, false
			for j < len(s) {
				if s[j] == '\\' {
					j += 2
					continue
				}
				if s[j] == c {
					closed = true
					break
				}
				j++
			}
			if !closed {
				t.Fatalf("corpus: unterminated string in %q", s)
			}
			e := &exprEval{s: s, pos: i}
			str := e.scanString()
			if e.pos != j+1 {
				t.Fatalf("corpus: string scanner desync in %q", s)
			}
			checkStringOutput(t, str)
			toks = append(toks, opToken{kind: tokString, str: str})
			i = e.pos
		case (c == '-' || c == '+') && i+1 < len(s) &&
			(isDigitByte(s[i+1]) || s[i+1] == '.'):
			e := &exprEval{s: s, pos: i + 1}
			num := e.scanNumber()
			if num == "" {
				t.Fatalf("corpus: empty number after sign in %q", s)
			}
			toks = append(toks, opToken{kind: tokNumber, num: num, neg: c == '-'})
			i = e.pos
		case isDigitByte(c):
			e := &exprEval{s: s, pos: i}
			num := e.scanNumber()
			if num == "" {
				t.Fatalf("corpus: empty number literal in %q", s)
			}
			toks = append(toks, opToken{kind: tokNumber, num: num})
			i = e.pos
		case isIdentChar(c):
			start := i
			for i < len(s) && isIdentChar(s[i]) {
				i++
			}
			word := s[start:i]
			toks = append(toks, opToken{kind: tokIdent, text: word, isNan: word == "nan"})
		default:
			t.Fatalf("corpus: unexpected character %q in %q", c, s)
		}
	}
	return toks
}

// checkStringOutput enforces the corpus output-parsing rules: strings must
// not contain tab/newline/CR (line and field parsing) — NUL bytes are fine
// (raw byte comparison on both sides).
func checkStringOutput(t *testing.T, s string) {
	t.Helper()
	if strings.ContainsAny(s, "\t\n\r") {
		t.Fatalf("corpus: strings must not contain tab/newline/CR (got %q)", s)
	}
}

// parseOpValue converts a corpus token to the golua54 value it denotes.
// asValue rejects "nan" values: NaN rendering is platform-dependent, so
// the corpus only uses nan as a PSET key (the observable output there is
// the official error message, not a number rendering).
func parseOpValue(t *testing.T, tok opToken, tables map[string]*table.Table, asValue bool) value.Value {
	t.Helper()
	switch tok.kind {
	case tokString:
		return value.Str(tok.str)
	case tokNumber:
		// The official lexer parses the magnitude and applies the sign as
		// UNM (parser level), so a magnitude that overflows int64 becomes a
		// float first (e.g. -9223372036854775808 is float -2^63, which then
		// F2Ieq-normalizes to integer MinInt64 as a key). Parsing the
		// magnitude without the sign and negating afterwards reproduces that
		// exactly; hex integers wrap identically in lexer and Str2Num.
		v, ok := value.Str2Num(tok.num)
		if !ok {
			t.Fatalf("corpus: bad number literal %q", tok.display())
		}
		if tok.neg {
			switch v.Kind() {
			case value.KindInt:
				v = value.Int(-v.Int())
			case value.KindFloat:
				v = value.Float(-v.Float())
			default:
				t.Fatalf("corpus: signed non-number %q", tok.display())
			}
		}
		return v
	default:
		switch {
		case tok.isNan:
			if asValue {
				t.Fatalf("corpus: nan as a value has platform-dependent rendering; " +
					"use nan only as a PSET key")
			}
			return value.Float(math.NaN())
		case tok.text == "nil":
			return value.Nil()
		case tok.text == "true":
			return value.Bool(true)
		case tok.text == "false":
			return value.Bool(false)
		}
		if tb, ok := tables[tok.text]; ok {
			return tb.Wrap()
		}
		t.Fatalf("corpus: unknown identifier %q (expected nil/true/false/nan or a NEW table name)",
			tok.text)
		return value.Nil()
	}
}

// tableExprFor renders a corpus token as the official Lua expression to
// embed in the generated script. Strings are re-encoded with \xHH escapes
// (always two hex digits, so the official \x scanner never over-consumes);
// nan becomes (0/0); numbers keep their literal text (the official lexer
// reproduces the same value); identifiers pass through (nan handled above).
func tableExprFor(t *testing.T, tok opToken) string {
	t.Helper()
	switch tok.kind {
	case tokString:
		var b strings.Builder
		b.WriteByte('"')
		for i := 0; i < len(tok.str); i++ {
			c := tok.str[i]
			if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
				b.WriteByte(c)
			} else {
				fmt.Fprintf(&b, "\\x%02x", c)
			}
		}
		b.WriteByte('"')
		return b.String()
	case tokNumber:
		sign := ""
		if tok.neg {
			sign = "-"
		}
		return sign + tok.num
	default:
		if tok.isNan {
			return "(0/0)"
		}
		return tok.text
	}
}

// generateTableScript compiles the op sequence into one Lua script. All
// NEW tables are declared as locals up front (the corpus always declares a
// table before using it, so the two sides stay in sync); every printing op
// emits exactly one line.
func generateTableScript(ops []tableOp) string {
	var b strings.Builder
	seen := make(map[string]bool)
	for _, op := range ops {
		if op.kind == "NEW" && !seen[op.name] {
			fmt.Fprintf(&b, "local %s = {}\n", op.name)
			seen[op.name] = true
		}
	}
	for _, op := range ops {
		switch op.kind {
		case "NEW":
			// Declared in the preamble.
		case "SET":
			fmt.Fprintf(&b, "%s[%s] = %s\n", op.name, op.keyExpr, op.valExpr)
		case "PSET":
			fmt.Fprintf(&b, "do local ok, e = pcall(function() %s[%s] = %s end) "+
				"if ok then print(\"OK\") else print(\"ERR\", e) end end\n",
				op.name, op.keyExpr, op.valExpr)
		case "GET":
			fmt.Fprintf(&b, "print(%s[%s])\n", op.name, op.keyExpr)
		case "TYPE":
			fmt.Fprintf(&b, "print(type(%s[%s]))\n", op.name, op.keyExpr)
		case "LEN":
			fmt.Fprintf(&b, "print(#%s)\n", op.name)
		case "NEXT":
			fmt.Fprintf(&b, "do local ok, a, b = pcall(next, %s, %s) "+
				"if not ok then print(\"ERR\", a) elseif a == nil then print(\"END\") "+
				"else print(a, b) end end\n", op.name, op.keyExpr)
		case "PAIRS":
			fmt.Fprintf(&b, "do local ks = {} for k in pairs(%s) do ks[#ks + 1] = tostring(k) end "+
				"table.sort(ks) print(table.concat(ks, \",\")) end\n", op.name)
		}
	}
	return b.String()
}

// --- golua54 execution ----------------------------------------------------

// runTableOurs executes the op sequence against internal/table and returns
// one output line per printing op, in corpus order.
func runTableOurs(t *testing.T, ops []tableOp) []string {
	t.Helper()
	tables := make(map[string]*table.Table)
	var lines []string
	for _, op := range ops {
		tb, ok := tables[op.name]
		if op.kind != "NEW" && !ok {
			t.Fatalf("corpus line %d: table %q used before NEW", op.line, op.name)
		}
		switch op.kind {
		case "NEW":
			if _, dup := tables[op.name]; dup {
				t.Fatalf("corpus line %d: duplicate NEW %q", op.line, op.name)
			}
			tables[op.name] = table.New()
		case "SET":
			v := parseOpValue(t, op.valTok, tables, true)
			k := parseOpValue(t, op.keyTok, tables, false)
			if err := tb.Set(k, v); err != nil {
				t.Fatalf("corpus line %d: SET errored (%v); the corpus must use PSET "+
					"for error cases (the official bare assignment aborts the script)",
					op.line, err)
			}
		case "PSET":
			v := parseOpValue(t, op.valTok, tables, true)
			k := parseOpValue(t, op.keyTok, tables, false)
			if err := tb.Set(k, v); err != nil {
				var terr *table.Error
				if !errors.As(err, &terr) {
					t.Fatalf("corpus line %d: PSET error %v is not *table.Error", op.line, err)
				}
				lines = append(lines, "ERR\t"+terr.Msg)
			} else {
				lines = append(lines, "OK")
			}
		case "GET":
			k := parseOpValue(t, op.keyTok, tables, false)
			v := tb.Get(k)
			rejectRefValue(t, op, v, "GET value")
			lines = append(lines, value.ToString(v))
		case "TYPE":
			k := parseOpValue(t, op.keyTok, tables, false)
			lines = append(lines, value.TypeName(tb.Get(k).Kind()))
		case "LEN":
			lines = append(lines, strconv.FormatInt(tb.Len(), 10))
		case "NEXT":
			k := parseOpValue(t, op.keyTok, tables, false)
			nk, nv, more, err := tb.Next(k)
			switch {
			case err != nil:
				var terr *table.Error
				if !errors.As(err, &terr) || terr.Msg != "invalid key to 'next'" {
					t.Fatalf("corpus line %d: NEXT bad error %v", op.line, err)
				}
				lines = append(lines, "ERR\t"+terr.Msg)
			case !more:
				lines = append(lines, "END")
			default:
				rejectRefValue(t, op, nk, "NEXT key")
				rejectRefValue(t, op, nv, "NEXT value")
				lines = append(lines, value.ToString(nk)+"\t"+value.ToString(nv))
			}
		case "PAIRS":
			var keys []string
			var k value.Value
			for {
				nk, _, more, err := tb.Next(k)
				if err != nil {
					t.Fatalf("corpus line %d: PAIRS traversal: %v", op.line, err)
				}
				if !more {
					break
				}
				rejectRefValue(t, op, nk, "PAIRS key")
				keys = append(keys, value.ToString(nk))
				k = nk
			}
			sort.Strings(keys)
			lines = append(lines, strings.Join(keys, ","))
		}
	}
	return lines
}

// rejectRefValue enforces the corpus determinism rule: reference values
// render with implementation-specific addresses ("table: 0x...") and are
// not comparable across the two sides.
func rejectRefValue(t *testing.T, op tableOp, v value.Value, what string) {
	t.Helper()
	switch v.Kind() {
	case value.KindFunction, value.KindUserdata, value.KindThread, value.KindTable:
		t.Fatalf("corpus line %d: %s is a reference value (address rendering is not "+
			"comparable); keep reference keys out of NEXT/PAIRS tables and use TYPE "+
			"instead of GET for table values", op.line, what)
	}
}
