package integration

// STD-002 — the string library end-to-end through the REAL compiler + VM +
// harness: the call-form observable shapes of the official string battery
// (t01-t08, goldens captured FIRST from the official Lua 5.4.9 reference
// build — /tmp/std002/e2e/*.out and /tmp/std002/t03h.out, 2026-12-16, bare
// file-name invocation so the chunk name matches the "@<name>.lua"
// decoration).
//
// s01/s02/s04-s07 adapt the raw probe battery to CALL form (("abc"):sub(2) ->
// string.sub("abc", 2)): they were captured before the string METATABLE
// existed (commit B), when a method call on a string was a VM-level index
// error; the call form keeps those goldens byte-identical (print output does
// not depend on the call form; the argument-error indices in s07 match the
// official because the official's method arg-- adjustment applies to method
// form only — the registered divergence, docs/KNOWN_ISSUES.md KI-026
// family). t08.lua is the EXCEPTION: captured verbatim in METHOD form with
// its official goldens, it pins the commit-B metatable end to end —
// getmetatable("") identity and the __index chain, method sugar, numeric-
// string arithmetic coercion through the arith natives, the trymt messages
// (with the Lua-caller decoration) and the bitwise-operation absence.
//
// s02.lua is the string.format battery (t02 adaptation, commit C): the
// 1200-byte golden (md5 8c215a23671808aef16c360b30eb7529) is byte-identical
// to the official output. Its line-31 adaptation ("local mi =
// -9223372036854775807 - 1") pins the int/float MinInt64 split: the literal
// -9223372036854775808 is a FLOAT in Lua (2^63 overflows int64, so the
// lexer stores a float), rendering "%q" as "-0x1p+63", while the arithmetic
// expression yields the INTEGER MinInt64, rendering "0x8000000000000000".
// All error shapes are pcall-direct (C caller -> bare libError/argerror
// messages, no "file:line: " decoration).
//
// s03 is t03.lua VERBATIM (STD-002 commit D: string.pack/packsize/unpack,
// chunk name "t03.lua" so the golden's baked-in "t03.lua:N: " decorations
// match — the closure-caller decorated shapes vs the pcall-direct bare
// shapes fall out of the frame walk). The nil MARK of str_pack
// (lstrlib.c:1607) pins the "got nil" vs "got no value" rendering split for
// missing arguments (golden 83/89/90/118), and supp M runs the 1000005-item
// stack-limit probe end to end ("stack overflow (too many results)" through
// the real VM). Its golden embeds platform facts, so TestStringPackProgram
// skips with the reason on any host but the x86-64 LE LP64 capture
// environment — never a silent pass, never a false failure (ADR-0009).
//
// What this battery pins beyond the package unit tests (internal/stdlib/
// string/library_test.go): the harness env wiring (string global), error
// decoration geometry through real Lua caller frames (s04 "s04.lua:25: ...",
// s07 "s07.lua:28: ..."), the generic-for iterator protocol (s05/s06 loops),
// MULTRET transparency in argument position (s06 "print(it(), it(), it())"
// -> "x\ty": the exhausted iterator returns 0 values and the outer call's
// "all in" range stops before the empty result region — bytecode-verified),
// the bare error through a pcall-invoked iterator (s06 "pcall(bad)": the
// C frame yields no decoration, exactly as the official lua_pcall path), and
// the 0-value iterator print (s06 "print(it2())" -> empty line).
//
// Excluded from this increment (registered, not faked):
//   - function-value prints (t06:29-32 "function: 0x...") — reference
//     addresses are not comparable between runs; s06 pins type() and the
//     iterator-call shapes instead (s08 applies the same discipline to the
//     lua_load slot-0 binding quirk: type() + identity, never the address).
//
// string.dump is covered since BC-005 (s08) — the BC-001 deferral is closed.
//
// Golden discipline (CLAUDE.md §6): every expectation below was captured
// from the official reference build BEFORE the implementation ran, and the
// implementation was never bent to fit them.

import (
	"bytes"
	stdruntime "runtime"
	"testing"

	"github.com/huism/golua54/internal/platform"
	"github.com/huism/golua54/tests/harness"
)

// stringProgram is one STD-002 end-to-end entry: a Lua program run through
// harness.Run with the official-captured stdout golden. All programs end
// with exit 0 (their error shapes are caught by pcall and printed), so no
// WantErr field is needed.
type stringProgram struct {
	name       string
	src        string
	wantStdout string
}

var stringPrograms = []stringProgram{
	{
		name: "s01.lua",
		src: `-- STD-002 s01: string basics, call form (t01 adaptation: method-call lines
-- rewritten as library calls; goldens recaptured from the official).
print(#"hello", #"", #("a\0b"))
print(string.sub("abcde", 2), string.sub("abcde", 2, 4), string.sub("abcde", -3))
print(string.sub("abcde", 0), string.sub("abcde", 3, 2), string.sub("abcde", 100))
print(string.sub("abcde", -100, -2))
print(string.lower("aBcDeF123_"), string.upper("aBcDeF123_"))
print(string.lower("A\230b"), string.upper("a\230b"))
print(string.rep("ab", 3), string.rep("ab", 3, "-"), string.rep("ab", 0), string.rep("ab", 1, ","))
print(string.rep("x", 2, ""), string.reverse("abcde"), string.reverse(""))
print(string.byte("abc"), string.byte("abc", 2), string.byte("abc", -1))
print(string.byte("abcdef", 2, 4), string.byte("abc", 3, 1))
print(string.byte("hello", -3), string.byte("abc", 2, 2))
print(string.char(72, 101), "|" .. string.char(0) .. "|", string.char(65, 66, 7))
print(string.char())
print(string.char(233))
print(pcall(string.char, 256))
print(pcall(string.char, -1))
print(pcall(string.sub, 42))
print(pcall(string.byte, 42))
print(pcall(string.rep, "a", "x"))
print(pcall(string.lower, 42))
print(pcall(string.reverse, true))
print(pcall(string.sub, "abc", 1.5))
`,
		wantStdout: "5\t0\t3\nbcde\tbcd\tcde\nabcde\t\t\nabcd\nabcdef123_\tABCDEF123_\na\xe6b\tA\xe6B\nababab\tab-ab-ab\t\tab\nxx\tedcba\t\n97\t98\t99\n98\n108\t98\nHe\t|\x00|\tAB\a\n\n\xe9\nfalse\tbad argument #1 to 'string.char' (value out of range)\nfalse\tbad argument #1 to 'string.char' (value out of range)\nfalse\tbad argument #2 to 'string.sub' (number expected, got no value)\ntrue\t52\nfalse\tbad argument #2 to 'string.rep' (number expected, got string)\ntrue\t42\nfalse\tbad argument #1 to 'string.reverse' (string expected, got boolean)\nfalse\tbad argument #2 to 'string.sub' (number has no integer representation)\n",
	},
	{
		name: "s02.lua",
		src: `-- STD-002 t02: string.format — conversion coverage, %q literals, and the
-- error vocabulary (arg errors bare via luaL_argerror; format-spec errors
-- decorated via luaL_error + luaL_where(L, 1)).
print(string.format("%d|%5d|%-5d|%05d|", 42, 42, 42, 42))
print(string.format("%s|%10.3s|%-10.3s|%.2s|", "abc", "abcdefgh", "abcdefgh", "abcdefgh"))
print(string.format("%s|%s|%s", 42, nil, true))
print(string.format("%.3s", 12345))
print(string.format("%x|%X|%o|%#x|%#o", 255, 255, 8, 255, 8))
print(string.format("%f|%e|%g|%.2f|%10.3f|%E", 3.14, 3.14, 3.14, 3.14159, 3.14159, 0.0001))
print(string.format("%a|%A", 3.14, 1.0))
print(string.format("%%|%d%%", 50))
print(string.format("%q", "he\"llo\nw\65rld\0end"))
print(string.format("%q", 3.0))
print(string.format("%q", -9223372036854775808))
print(string.format("%q", 1e400))
print(string.format("%q", 0/0))
print(string.format("%q", -0.0))
print(string.format("%c|%c|%5c|", 65, 97, 66))
print(string.format("%p", nil))
print(pcall(string.format, "%d"))
print(pcall(string.format, "%"))
print(pcall(string.format, "%q%d", 1))
print(pcall(string.format, "%z", 1))
print(pcall(string.format, "%ld", 5))
print(pcall(string.format, "%q", {}))
print(pcall(string.format, "%d", "x"))
print(pcall(string.format, "%d", 1.5))
print(pcall(string.format, "%s"))
print(pcall(string.format, "%5.5d", "ab"))
print(string.format("%q", 42), string.format("%q", -5))
local mi = -9223372036854775807 - 1
print(string.format("%q", mi))
print(string.format("%+d|% d|%#x|%08x|%+10d|", 42, 42, 255, 255, 42))
print(string.format("%.3g|%g|%.2f", 3.14159, 1234.5678, -0.0))
print(string.format("%p", 42))
print(string.format("%s", string.rep("x", 150)))
print(pcall(string.format, "%5.2a", 1.5))
print(pcall(string.format, "%.3s", "a\0b"))
print(pcall(string.format, "%+s", "x"))`,
		wantStdout: "42|   42|42   |00042|\nabc|       abc|abc       |ab|\n42|nil|true\n123\nff|FF|10|0xff|010\n3.140000|3.140000e+00|3.14|3.14|     3.142|1.000000E-04\n0x1.91eb851eb851fp+1|0X1P+0\n%|50%\n\"he\\\"llo\\\nwArld\\0end\"\n0x1.8p+1\n-0x1p+63\n1e9999\n(0/0)\n-0x0p+0\nA|a|    B|\n(null)\nfalse\tbad argument #2 to 'string.format' (no value)\nfalse\tbad argument #2 to 'string.format' (no value)\nfalse\tbad argument #3 to 'string.format' (no value)\nfalse\tinvalid conversion '%z' to 'format'\nfalse\tinvalid conversion '%l' to 'format'\nfalse\tbad argument #2 to 'string.format' (value has no literal form)\nfalse\tbad argument #2 to 'string.format' (number expected, got string)\nfalse\tbad argument #2 to 'string.format' (number has no integer representation)\nfalse\tbad argument #2 to 'string.format' (no value)\nfalse\tbad argument #2 to 'string.format' (number expected, got string)\n42\t-5\n0x8000000000000000\n+42| 42|0xff|000000ff|       +42|\n3.14|1234.57|-0.00\n(null)\nxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx\ntrue\t0x1.80p+0\nfalse\tbad argument #2 to 'string.format' (string contains zeros)\nfalse\tinvalid conversion specification: '%+s'\n",
	},
	{
		name: "s04.lua",
		src: `-- STD-002 s04: string.find — plain vs pattern, init positions, anchors,
-- captures, nil, and the pattern-error vocabulary (t04 adaptation).
print(string.find("hello world", "world"))
print(string.find("hello world", "o"))
print(string.find("hello world", "o", 5))
print(string.find("hello world", "lo", -4))
print(string.find("hello world", "world", 1, true))
print(string.find("hello world", "(world)", 1, true))
print(string.find("hello world", "(world)", 1, false))
print(string.find("hello world", "h%w+o"))
print(string.find("hello world", "^h"))
print(string.find("hello world", "^ello"))
print(string.find("hello world", "world$"))
print(string.find("hello world", "l+l"))
print(string.find("hello world", "[aeiou]+"))
print(string.find("hello world", "%s(%S+)"))
print(string.find("from=1, to=20", "(%w+)=(%d+)"))
print(string.find("  trimmed  ", "^%s*(.-)%s*$"))
print(string.find("x", ""))
print(string.find("abc", "c$"))
print(string.find("abc", "b", 4))
print(string.find("abcabc", "cab"))
print(string.find("a.c", "a.c"))
print(string.find("a.c", "a.c", 1, true))
print(pcall(function() return string.find("abc", "[") end))
print(pcall(function() return string.find("abc", "a)(") end))
print(pcall(function() return string.find("abc", ")") end))
print(pcall(function() return string.find("abc", "%") end))
print(pcall(function() return string.find("abc", "%b") end))
print(pcall(function() return string.find("abc", "%f") end))
print(pcall(function() return string.find("abc", "%f[") end))
print(pcall(function() return string.find("abc", "%f[abc") end))
print(pcall(function() return string.find("abc", "(a") end))
print(pcall(function() return string.find("abc", "(.)x%2") end))
print(pcall(string.find, 42, "x"))
print(pcall(string.find, "abc", 42))
print(string.find("hello world", "lo", -9))
print(string.find("abc", "a", 4))
print(string.find("abc", "", 4))
print(string.find("abc", "(b)", 1, true))
`,
		wantStdout: "7\t11\n5\t5\n5\t5\nnil\n7\t11\nnil\n7\t11\tworld\n1\t5\n1\t1\nnil\n7\t11\n3\t4\n2\t2\n6\t11\tworld\n1\t6\tfrom\t1\n1\t11\ttrimmed\n1\t0\n3\t3\nnil\n3\t5\n1\t3\n1\t3\nfalse\ts04.lua:25: malformed pattern (missing ']')\nfalse\ts04.lua:26: invalid pattern capture\ntrue\tnil\nfalse\ts04.lua:28: malformed pattern (ends with '%')\nfalse\ts04.lua:29: malformed pattern (missing arguments to '%b')\nfalse\ts04.lua:30: missing '[' after '%f' in pattern\nfalse\ts04.lua:31: malformed pattern (missing ']')\nfalse\ts04.lua:32: malformed pattern (missing ']')\nfalse\ts04.lua:33: unfinished capture\ntrue\tnil\ntrue\tnil\ntrue\tnil\n4\t5\nnil\n4\t3\nnil\n",
	},
	{
		name: "s05.lua",
		src: `-- STD-002 s05: string.match — captures, classes, %b/%f, backrefs, error
-- vocabulary (t05 adaptation: method form -> library calls).
print(string.match("hello #42 end", "(%w+) #(%d+)"))
print(string.match("from=1, to=20", "(%w+)=(%d+), (%w+)=(%d+)"))
print(string.match("hello", "(h)(el)(lo)"))
print(string.match("hello", "()l"))
print(string.match("hello", "(.)()"))
print(string.match("aaaa", "(a*)"))
print(string.match("The quick\nbrown", "(.-)\n"))
print(string.match("'quoted'", "'(.-)'"))
print(string.match("(nested (parens))", "%b()"))
print(string.match("The (first span) of text", "%b()"))
print(string.match("{a}b{c}", "%b{}"))
print(string.match("{a}b{c}", "%b<>"))
print(string.match("check123", "%a(%d+)"))
print(string.match("a1b2c3", "(%a)(%d)(%a)(%d)"))
print(string.match("hello world", "hello (#d+)"))
print(string.match("hello world", "world"))
print(string.match("hello world", "^hello"))
print(string.match("hello world", "world$"))
print(string.match("PRINT", "%l+"))
print(string.match("Word 123", "(%u%l+)"))
print(string.match("x", "^.$"))
print(string.match("abcabc", "(a+)b%1"))
print(string.match("xxz", "(.)%1"))
print(string.match("xyz", "(.)%1"))
print(string.match("THE error (THE 3rd one)", "%f[%u]%a+"))
local n = 0
for w in string.gmatch("THE error (THE 3rd one)", "%f[%u]%a+") do n = n + 1 end
print(n)
print(string.match("abc", "[^abc]+"))
print(string.match("abc123", "%D+"))
print(string.match("aZ9_", "%w"))
print(string.match("a b", "%s"))
print(string.match("a\tb", "%c"))
print(string.match("a,b", "%p"))
print(string.match("Aa1 ", "[Aa1 ]"))
print(string.match("hello", "[l-l]+"))
print(string.match("hello", "[a-cx-z]+"))
print(string.match("\233\233", "^.\233"))
print(string.match("\233", "%a"))
print(string.match("\233", "[\200-\250]"))
print(string.match("a\0b", "(.)\0(.)"))
print(string.find("a\0b", "%z"))
print(string.find("abc", "%z"))
print(string.match("abc", "(a)"))
print(string.match("aaab", "(a+)+b"))
print(pcall(function() return string.match("a)b", "(%)") end))
print(pcall(function() return string.match("a)b", "(a%)b") end))
print(string.match("abc", "(%)"))
print(string.match("a\0b", "a\0b"))
print(string.match("hello", "[^l]+"))
print(pcall(function() return string.match("abc", "%") end))
print(pcall(function() return string.match("abc", "[abc") end))
print(pcall(function() return string.match("abc", "%9") end))
print(pcall(function() return string.match("abc", "(a") end))
print(pcall(function() return string.match("abc", string.rep("(.)", 33)) end))
print(pcall(function() return string.match(string.rep("a", 40), string.rep("(.)", 33)) end))
print(pcall(function() return string.match(string.rep("a", 250), string.rep("a?", 250)) end))
print(pcall(function() return string.match("abc", "%b") end))
print(pcall(function() return string.match("abc", "%f") end))
print(pcall(function() return string.match("abc", "%f[") end))
print(pcall(string.match, 42, "x"))
print(pcall(function() return string.match("xyz", string.rep("a*", 250) .. "z") end))
print(pcall(function() return string.match(string.rep("a", 250), string.rep("a*", 250) .. "z") end))
`,
		wantStdout: "hello\t42\nfrom\t1\tto\t20\nh\tel\tlo\n3\nh\t2\naaaa\nThe quick\nquoted\n(nested (parens))\n(first span)\n{a}\nnil\n123\na\t1\tb\t2\nnil\nworld\nhello\nworld\nnil\nWord\nx\nnil\nx\nnil\nTHE\n2\nnil\nabc\na\n \n\t\n,\nA\nll\nnil\n\xe9\xe9\nnil\n\xe9\na\tb\n2\t2\nnil\na\nnil\nfalse\ts05.lua:48: unfinished capture\nfalse\ts05.lua:49: unfinished capture\nnil\na\x00b\nhe\nfalse\ts05.lua:53: malformed pattern (ends with '%')\nfalse\ts05.lua:54: malformed pattern (missing ']')\nfalse\ts05.lua:55: invalid capture index %9\nfalse\ts05.lua:56: unfinished capture\ntrue\tnil\nfalse\ts05.lua:58: too many captures\nfalse\ts05.lua:59: pattern too complex\nfalse\ts05.lua:60: malformed pattern (missing arguments to '%b')\nfalse\ts05.lua:61: missing '[' after '%f' in pattern\nfalse\ts05.lua:62: malformed pattern (missing ']')\ntrue\tnil\ntrue\tz\nfalse\ts05.lua:65: pattern too complex\n",
	},
	{
		name: "s06.lua",
		src: `-- STD-002 s06: string.gmatch — iteration, captures, position captures,
-- empty-match termination, iterator shape (t06 adaptation; function-value
-- prints replaced by stable observables — reference addresses are not
-- comparable between runs).
local out = ""
for w in string.gmatch("The quick brown fox", "%w+") do out = out .. w .. "|" end
print(out)
local caps = ""
for a, b in string.gmatch("k1=v1 k2=v2", "(%w+)=(%w+)") do caps = caps .. a .. ":" .. b .. " " end
print(caps)
local cnt = 0
for pos in string.gmatch("abc", "()") do cnt = cnt + 1 end
print(cnt)
local cnt2 = 0
for _ in string.gmatch("abc", "%d*") do cnt2 = cnt2 + 1 end
print(cnt2)
local cnt3 = 0
for _ in string.gmatch("", "x*") do cnt3 = cnt3 + 1 end
print(cnt3)
local s = ""
for w in string.gmatch("a,b,,c", "[^,]+") do s = s .. w .. ";" end
print(s)
local n = 0
for _ in string.gmatch("aaa", "()a") do n = n + 1 end
print(n)
local all = ""
for ch in string.gmatch("hello", ".") do all = all .. ch end
print(all)
local it = string.gmatch("x y", "%a+")
print(it(), it(), it())
print(type(it))
local ok, bad = pcall(string.gmatch, "x", "[")
print(ok)
print(pcall(bad))
local ok2, it2 = pcall(string.gmatch, 42, "x")
print(ok2)
print(it2())
`,
		wantStdout: "The|quick|brown|fox|\nk1:v1 k2:v2 \n4\n4\n1\na;b;c;\n3\nhello\nx\ty\nfunction\ntrue\nfalse\tmalformed pattern (missing ']')\ntrue\n\n",
	},
	{
		name: "s07.lua",
		src: `-- STD-002 s07: string.gsub — string/function/table replacements, counts,
-- anchor, empty-pattern iteration, %n references, error vocabulary
-- (t07 adaptation: method form -> library calls).
print(string.gsub("hello", "l", "L"))
print(string.gsub("hello world", "%w+", "X"))
print(string.gsub("hello", "l", function(c) return c .. "!" end))
print(string.gsub("a1b2c3", "%d", function(c) return tonumber(c) * 10 end))
print(string.gsub("a1b2", "%d", { ["1"] = "one", ["2"] = "two" }))
print(string.gsub("a1b2", "%d", { ["1"] = false, ["2"] = "two" }))
print(string.gsub("a1b2", "%d", { ["1"] = nil, ["2"] = "two" }))
print(string.gsub("hello", "x", "Y"))
print(string.gsub("hello", "^h", "H"))
print(string.gsub("hello hello", "^h", "H"))
print(string.gsub("hello", "", "-"))
print(string.gsub("abc", "", ""))
print(string.gsub("hello", "l", "%%"))
print(string.gsub("hello", "%w+", "%0!"))
print(string.gsub("hello", "(%w)(%w)", "%2 %1"))
print(string.gsub("hello", "(%w)(%w)", function(a, b) return b .. a end))
print(string.gsub("  a  b  ", "%s+", function(c) return #c > 1 and "SP" or "S" end))
print(string.gsub("hello", "l", "L", 1))
print(string.gsub("a,b,c", ",", ";", 0))
print(string.gsub("hello", "l", "l", 0))
print(string.gsub("x", "x", 42))
print(string.gsub("x", "x", function() return 42 end))
local r, n = string.gsub("x", "x", function() return "a\0b" end)
print("[" .. r .. "]", n)
print(pcall(function() return string.gsub("x", "x", function() return {} end) end))
print(pcall(function() return string.gsub("x", "x", function() return true end) end))
print(pcall(function() return string.gsub("x", "x", nil) end))
print(pcall(function() return string.gsub("x", "x", true) end))
print(pcall(function() return string.gsub("x", 42, "y") end))
print(string.gsub("abc", "b", ""))
`,
		wantStdout: "heLLo\t2\nX X\t2\nhel!l!o\t2\na10b20c30\t3\naonebtwo\t2\na1btwo\t2\na1btwo\t2\nhello\t0\nHello\t1\nHello hello\t1\n-h-e-l-l-o-\t6\nabc\t4\nhe%%o\t2\nhello!\t1\ne hl lo\t2\nehllo\t2\nSPaSPbSP\t3\nheLlo\t1\na,b,c\t0\nhello\t0\n42\t1\n42\t1\n[a\x00b]\t1\nfalse\ts07.lua:28: invalid replacement value (a table)\nfalse\ts07.lua:29: invalid replacement value (a boolean)\nfalse\ts07.lua:30: bad argument #3 to 'gsub' (string/function/table expected, got nil)\nfalse\ts07.lua:31: bad argument #3 to 'gsub' (string/function/table expected, got boolean)\ntrue\tx\t0\nac\t1\n",
	},
	{
		name: "s08.lua",
		src: `-- STD-002 s08: string.dump battery (BC-005 close of the BC-001 deferral).
-- Deterministic shapes only: sizes, equalities, pcall error strings, and
-- round-trip execution -- no function values, no raw binary bytes, no
-- addresses.
local f = load("local x = 1\nreturn x + 1")
-- strip flag truthiness: missing/nil/false full; true/0/"" stripped
-- (lua_toboolean: only nil/false are false)
local a = string.dump(f)
local b = string.dump(f, false)
local c = string.dump(f, true)
print(#a, #b, #c, a == b, a == c)
print(#string.dump(f, nil), #string.dump(f, 0), #string.dump(f, ""))
-- argument-check order: strip is read BEFORE the function check, but the
-- check still fires for a non-function first arg (bare shapes through pcall)
print(pcall(string.dump, 42))
print(pcall(string.dump))
-- native functions: lua_dump isLfunction false -> status 1 -> bare error
print(pcall(string.dump, print))
print(pcall(string.dump, coroutine.yield))
-- thread is not a function: checktype shape
print(pcall(string.dump, coroutine.create(function() end)))
-- extra args are dropped (lua_settop(L, 1)); strip still applies
print(#string.dump(f, true, "x", "y"))
-- round trip: dump -> load -> execute (both strip forms)
print(assert(load(a))())
print(assert(load(c))())
-- capturing closure: dump serializes the upvalue DESCRIPTOR, not the
-- captured value -- and lua_load's nupvalues>=1 guard binds slot 0 to
-- the globals table REGARDLESS of the descriptor's meaning (the
-- main-chunk binding applied to any loaded chunk, lapi.c:1098): the
-- clone's 'return v' reads the globals, not the captured 7. Pinned by
-- identity + type, never by printing the table address.
local mk = load("local v = 7\nreturn function() return v end")
local g = mk()
print(type(g), g())
print(#string.dump(g))
local cl = assert(load(string.dump(g)))()
print(type(cl), cl == _G)
`,
		// Official capture 2026-12-18: script md5
		// bc388b3c05f48d0e5e391071c0f64d23 -> stdout md5
		// 13e4e586b34416d6a18a65583e570c10 (/tmp/bc005/capture/s08.out).
		// The dump format is golua54-fixed (LE, Instruction=4/Integer=8/
		// Number=8 — BC-001), so the sizes below are deterministic on any
		// host; the goldens were captured on the x86-64 LE reference.
		wantStdout: "112\t112\t73\ttrue\tfalse\n112\t73\t73\nfalse\tbad argument #1 to 'string.dump' (function expected, got number)\nfalse\tbad argument #1 to 'string.dump' (function expected, got no value)\nfalse\tunable to dump given function\nfalse\tunable to dump given function\nfalse\tbad argument #1 to 'string.dump' (function expected, got thread)\n73\n2\n2\nfunction\t7\n108\ntable\ttrue\n",
	},
	{
		name: "s09.lua",
		src: `-- STD-002 s09: gsub table replacement is metamethod-aware (KI-027 closure —
-- the official add_value indexes via lua_gettable, lstrlib.c:916-918). The
-- index key is the FIRST CAPTURE (capture 0): "%a(%d)" indexes "1"/"2"/"9".
-- The __index function is called with (table, key).
local t = setmetatable({}, {__index = function(tb, k) return "F:" .. k end})
print(string.gsub("a1 b2 c3", "%a(%d)", t))
-- __index table arm: a miss keeps the original text.
local base = {a = "A"}
local t2 = setmetatable({}, {__index = base})
print(string.gsub("a1 b2 z9", "%a(%d)", t2))
-- __index false: original kept, count still increments.
local t3 = setmetatable({}, {__index = function() return false end})
print(string.gsub("a1", "%a(%d)", t3))
-- __index number: stringified through the official lua_isstring arm.
local t4 = setmetatable({}, {__index = function() return 42 end})
print(string.gsub("a1", "%a(%d)", t4))
-- __index raising: the decorated Lua-frame error rides pcall.
local t5 = setmetatable({}, {__index = function() error("boom") end})
print(pcall(function() return string.gsub("a1", "%a(%d)", t5) end))
-- Plain table: raw hits only (no metatable).
local t6 = {["1"] = "one"}
print(string.gsub("a1 b2", "%a(%d)", t6))
-- Raw hit wins over __index (luaV_gettable: raw first, __index on miss).
local t7 = setmetatable({["1"] = "RAW"}, {__index = function() return "MM" end})
print(string.gsub("a1 b2", "%a(%d)", t7))
-- Missing key, no metatable: nil keeps the original.
local t8 = {}
print(string.gsub("a1 z9", "%a(%d)", t8))
`,
		wantStdout: "F:1 F:2 F:3\t3\na1 b2 z9\t3\na1\t1\n42\t1\nfalse\ts09.lua:18: boom\none b2\t2\nRAW MM\t2\na1 z9\t2\n",
	},
	{
		name: "t08.lua",
		src: `-- STD-002 t08: the string metatable — getmetatable(""), __index = string
-- library, method sugar, arithmetic coercion via the arith metamethods
-- (KI-020 closure evidence), trymt messages, string indexing through the
-- chain, Lua-level setmetatable boundary (C-API only), bitwise absence.
local mt = getmetatable("")
print(type(mt), mt == getmetatable(""), type(mt.__index))
print(mt.__index == string)
print(("abc"):upper(), ("AbC"):lower(), ("ab"):rep(2, "-"))
print(("10") + 5, ("2.5") * 4, ("1e2") // 3, ("9") % 4)
print(-("7"), ("3") ^ 2, ("10") + ("2.5"), ("100") / 4)
print(("abc")["upper"] == string.upper)
print(("abc").len == string.len)
print(("abc")[1])
print(("abc")["nosuchkey"])
print(pcall(function() return ("abc") + 1 end))
print(pcall(function() return ("abc") + 1.5 end))
print(pcall(function() return ("abc") + ("def") end))
print(pcall(function() return 1 + ("abc") end))
print(pcall(function() return ("abc") - 2 end))
print(pcall(function() return ("abc") * ("abc") end))
print(#("abc"))
print(("abc" .. "!"))
print(("abc") == "abc", ("abc") < ("abd"))
print(pcall(setmetatable, "", {}))
print(getmetatable("") == mt)
print(("xyz").whatever)
print(pcall(function() return ("7") & 3 end))
print(pcall(function() return ("7") | 0 end))
print(pcall(function() return ~("7") end))
print(pcall(function() return ("abc") // 2 end))`,
		wantStdout: "table\ttrue\ttable\ntrue\nABC\tabc\tab-ab\n15\t10.0\t33.0\t1\n-7\t9.0\t12.5\t25.0\ntrue\ntrue\nnil\nnil\nfalse\tt08.lua:15: attempt to add a 'string' with a 'number'\nfalse\tt08.lua:16: attempt to add a 'string' with a 'number'\nfalse\tt08.lua:17: attempt to add a 'string' with a 'string'\nfalse\tt08.lua:18: attempt to add a 'number' with a 'string'\nfalse\tt08.lua:19: attempt to sub a 'string' with a 'number'\nfalse\tt08.lua:20: attempt to mul a 'string' with a 'string'\n3\nabc!\ntrue\ttrue\nfalse\tbad argument #1 to 'setmetatable' (table expected, got string)\ntrue\nnil\nfalse\tt08.lua:27: attempt to perform bitwise operation on a string value (constant '7')\nfalse\tt08.lua:28: attempt to perform bitwise operation on a string value (constant '7')\nfalse\tt08.lua:29: attempt to perform bitwise operation on a string value (constant '7')\nfalse\tt08.lua:30: attempt to idiv a 'string' with a 'number'\n",
	},
}

func TestStringLibraryPrograms(t *testing.T) {
	for _, p := range stringPrograms {
		t.Run(p.name, func(t *testing.T) {
			var out bytes.Buffer
			err := harness.Run(p.name, p.src, &out)
			// All programs complete (exit 0); any error is a harness or
			// Lua-level failure the golden does not contain.
			if err != nil {
				t.Fatalf("harness error: %v", err)
			}
			if got := out.String(); got != p.wantStdout {
				t.Errorf("stdout = %q,\nwant %q", got, p.wantStdout)
			}
		})
	}
}

// ---- s03: string.pack/packsize/unpack (t03.lua VERBATIM, STD-002 commit D) ----

// s03 is t03.lua verbatim (231 lines) with its official golden captured
// byte-identical: the chunk name "t03.lua" makes the golden's baked-in
// "t03.lua:N: " decorations match (closure-caller decorated shapes vs
// pcall-direct bare shapes fall out of the frame walk), and the nil MARK of
// str_pack (lstrlib.c:1607) pins the "got nil" vs "got no value" rendering
// split for missing arguments (golden 83/89/90/118). Supp M (script line
// 230) runs the 1000005-item stack-limit probe end to end: "stack overflow
// (too many results)" through the real VM.
//
// Platform binding: the golden embeds platform facts — the packsize 'l'/'L'/
// 'T' widths (8 on the LP64 matrix; 4 under Windows LLP64), the native-LE
// byte orders, and the x86-64 0.0/0.0 NaN payloads (golden 130-131:
// "0000c0ff" / "000000000000f8ff"). TestStringPackProgram runs only where
// those hold (x86-64 LE LP64, the linux/amd64 capture host) and otherwise
// SKIPS with the reason printed — never a silent pass, never a false failure
// (ADR-0009; docs/compatibility/platform.md).
//
// Transcription: /tmp/std002/gen3 emits these consts from md5-verified
// bytes only (script cd0618b98af975521d0d4ceb8272bbf8 — the 231-line
// original with lines 141-142's math.huge replaced by (1/0)/(-1/0), the
// harness env having no math library (STD-004); the substitution is proven
// output-identical by an official re-capture diff, GOLDENS.txt. Golden
// 132de330689e5ccae2b5e4ad00655710 / 6763 bytes, unchanged) — never from
// rendered output (CLAUDE.md golden discipline).
const s03PackSrc = `-- STD-002 t03: string.pack/packsize/unpack — binary roundtrips via a hex
-- helper (no table library yet), sizes, endianness, alignment, and errors. (141-142 use (1/0) for math.huge — harness env has no math lib; see GOLDENS.txt.)
local function hex(s)
  local r = ""
  for i = 1, #s do r = r .. string.format("%02x", s:byte(i)) end
  return r
end
print(hex(string.pack("i1", -1)))
print(hex(string.pack("I1", 255)))
print(hex(string.pack("i2", -2)))
print(hex(string.pack("i4", -1000)))
print(hex(string.pack("<i4", -1000)))
print(hex(string.pack(">i4", -1000)))
print(hex(string.pack("=i4", 1)))
print(hex(string.pack("i8", -1)))
print(hex(string.pack("i16", -1)))
print(hex(string.pack("i12", -1)))
print(hex(string.pack("i8i1", 1, 2)))
print(hex(string.pack("f", 1.5)))
print(hex(string.pack("d", 1.5)))
print(hex(string.pack("n", 1.5)))
print(hex(string.pack("c4", "ab")))
print(hex(string.pack("s2", "hi")))
print(hex(string.pack("s", "hi")))
print(hex(string.pack("z", "hi")))
print(hex(string.pack("x")))
print(hex(string.pack("!2i1", 1, 2)))
print(hex(string.pack("!4i1i4", 1, 2)))
print(hex(string.pack("!8i1Xi4", 1, 2)))
print(hex(string.pack(" j", 5)))
print(hex(string.pack("s2", 42)))
print(hex(string.pack("<d", 1)) .. hex(string.pack(">d", 1)))
print(string.packsize("i4i4"), string.packsize("<d"), string.packsize("!4i1i4"))
print(string.packsize("i8"), string.packsize("c4"), string.packsize("!8i1"))
print(string.unpack("c2i1", string.pack("c2i1", "ab", 7)))
print(string.unpack("i1i1", string.pack("i1i1", 1, 2), 1))
local s = string.pack(">i2", -5)
print(string.unpack("i2", s, 1))
print(string.unpack("i16", string.pack("i16", -12345)))
print(string.unpack("i12", string.pack("i12", -7)))
print(string.unpack("i2", string.pack("<i4", -1000), 2))
print(pcall(function() return string.pack("i0", 1) end))
print(pcall(function() return string.pack("i17", 1) end))
print(pcall(function() return string.pack("b", 300) end))
print(pcall(function() return string.pack("B", -1) end))
print(pcall(function() return string.pack("c2", "abc") end))
print(pcall(function() return string.pack("z", "a\0b") end))
print(pcall(function() return string.pack("c", "x") end))
print(pcall(function() return string.pack("x3", 1) end))
print(pcall(function() return string.pack("i1X", 1) end))
print(pcall(function() return string.pack("i1Xc", 1, "y") end))
print(pcall(function() return string.pack("!3i4", 1) end))
print(pcall(function() return string.pack("i1..", 1) end))
print(pcall(string.packsize, "c3s2"))
print(pcall(string.packsize, "z"))
print(pcall(function() return string.unpack("i1", "ab", 99) end))
print(pcall(function() return string.unpack("i4", "ab") end))
print(pcall(function() return string.unpack("zz", string.pack("z", "a")) end))
local s12 = string.pack("i12", -1)
print(pcall(function() return string.unpack("i12", s12:sub(1, 8) .. "\0" .. s12:sub(10)) end))
-- === STD-002 commit D supplementary battery (appended 2026-12-16;
-- === original lines untouched; no table library — STD-003 pending) ===
print("-- supp A: option sizes ==")
print(string.packsize("b"), string.packsize("B"), string.packsize("h"), string.packsize("H"))
print(string.packsize("l"), string.packsize("L"), string.packsize("j"), string.packsize("J"), string.packsize("T"))
print(string.packsize("i"), string.packsize("i4"), string.packsize("I"), string.packsize("f"), string.packsize("n"), string.packsize("d"))
print(string.packsize("c4"), string.packsize("x"), string.packsize("bBx"), pcall(string.packsize, "s2"), pcall(string.packsize, "z"))
print("-- supp B: endianness ==")
print(hex(string.pack("<i2", -2)), hex(string.pack(">i2", -2)), hex(string.pack("i4", -2)))
print(hex(string.pack("<i8", -2)), hex(string.pack(">i8", -2)))
print(tostring(string.pack("=i4", 7) == string.pack("<i4", 7)))
print(hex(string.pack("><=> i2", 5)))
print("-- supp C: integer edges ==")
print(hex(string.pack("i1", 127)), hex(string.pack("i1", -128)))
print(hex(string.pack("<i8", -9223372036854775807 - 1)), hex(string.pack(">i8", 9223372036854775807)))
print(hex(string.pack("<i16", -1)), hex(string.pack("<i9", -1)))
print(hex(string.pack("<J", -1)), hex(string.pack("<I16", -1)))
print(hex(string.pack("<h", -2)), hex(string.pack("<l", -2)), hex(string.pack("<j", -2)), hex(string.pack("<T", -1)))
print(hex(string.pack("B", 255)))
print(string.unpack("i16", string.pack("<i16", -300)))
print(string.unpack("i9", string.pack("<i9", -1)))
print(string.unpack("<J", string.pack("<J", -1)))
print("-- supp D: overflow/coercion ==")
print(pcall(function() return string.pack("i1", 128) end))
print(pcall(function() return string.pack("i1", -129) end))
print(pcall(function() return string.pack("i4", 2147483648) end))
print(pcall(function() return string.pack("i4", -2147483649) end))
print(pcall(function() return string.pack("B", 256) end))
print(pcall(function() return string.pack("h", 32768) end))
print(pcall(function() return string.pack("i2i2", 1, 40000) end))
print(pcall(function() return string.pack("i1", 1.5) end))
print(hex(string.pack("i1", 1.0)), hex(string.pack("i1", "2")), hex(string.pack("i1", "2.0")))
print(pcall(function() return string.pack("i1", "abc") end))
print(pcall(function() return string.pack("i1") end))
print(pcall(function() return string.pack("n", "abc") end))
print(string.pack("c2", 65))
print(hex(string.pack("n", 3)))
print(hex(string.pack("f", "2.5")))
print(pcall(function() return string.pack(123) end))
print(pcall(function() return string.pack(nil) end))
print(pcall(function() return string.pack() end))
print(pcall(string.packsize, nil))
print("-- supp E: strings ==")
print(hex(string.pack("c4", "ab")), hex(string.pack("c0", "")), hex(string.pack("c3", "a\0b")))
print(pcall(function() return string.pack("c0", "x") end))
print(pcall(function() return string.pack("c3", "abcdef") end))
print(hex(string.pack("s2", "abc")), hex(string.pack("s8", "hi")))
print(#string.pack("s1", string.rep("x", 255)))
print(pcall(function() return string.pack("s1", string.rep("x", 256)) end))
print(#string.pack("s2", string.rep("x", 65535)))
print(pcall(function() return string.pack("s2", string.rep("x", 65536)) end))
print(hex(string.pack("z", "")), hex(string.pack("z", "ab")))
print(pcall(function() return string.pack("z", "a\0b") end))
print(hex(string.pack("s2", 65)))
print("-- supp F: alignment ==")
print(#string.pack("i1i4", 1, 2))
print(hex(string.pack("i1Xi2", 1, 2)))
print(string.packsize("!bXi4"))
print(hex(string.pack("!b!8i8", 1, 2)))
print(hex(string.pack("!4b!4i8", 1, 2)))
print(#string.pack("!1i4", 1), #string.pack("!5i2", 1), #string.pack("!16i8", 1))
print(pcall(function() return string.pack("!3i4", 1) end))
print(pcall(function() return string.pack("!6i8", 1) end))
print(pcall(function() return string.pack("!0i2", 1) end))
print(pcall(function() return string.pack("!17i2", 1) end))
print(hex(string.pack("i1Xi4i2", 1, 2, 3)))
print(hex(string.pack("!bXi4i2", 1, 2, 3)))
print(hex(string.pack("Xx")), hex(string.pack("Xi")))
print(pcall(function() return string.pack("i4X") end))
print(pcall(function() return string.pack("X i4", 1, 1) end))
print(pcall(function() return string.pack("X<i4", 1) end))
print(pcall(function() return string.pack("Xc4", "ab") end))
print(pcall(function() return string.pack("Xz", "ab") end))
print(pcall(string.packsize, "i4X"))
print(pcall(function() return string.unpack("i4X") end))
print(hex(string.pack("bxc2", 1, "y")), hex(string.pack("x")))
print(string.packsize("b!4i8"))
print(pcall(function() return string.pack("!bX!4i4", 1, 2) end))
print("-- supp G: floats ==")
print(hex(string.pack("f", 1.0)), hex(string.pack("f", 0.1)), hex(string.pack("f", -0.0)))
print(hex(string.pack("f", (1/0))), hex(string.pack("f", (-1/0))), hex(string.pack("f", 0/0)))
print(hex(string.pack("n", (1/0))), hex(string.pack("n", (-1/0))), hex(string.pack("n", 0/0)), hex(string.pack("n", -0.0)))
print(hex(string.pack("n", 0.1)), hex(string.pack("d", 2.5)))
print(string.format("%.17g", string.unpack("f", string.pack("f", 0.1))))
do local v = string.unpack("f", string.pack("f", 0/0)) print(tostring(v ~= v)) end
do local v = string.unpack("n", string.pack("n", 0/0)) print(tostring(v ~= v)) end
print(hex(string.pack("n", 9007199254740993)))
print(string.format("%.0f", string.unpack("n", string.pack("n", 9007199254740993))))
print(hex(string.pack(">f", 2.5)), string.format("%.17g", string.unpack("f", string.pack(">f", 2.5))))
print("-- supp H: packsize errors ==")
print(pcall(string.packsize, "s"))
print(pcall(string.packsize, "c99999999"))
print(pcall(string.packsize, "c999999999"))
print(pcall(string.packsize, "c999999999c999999999c999999999"))
print(pcall(string.packsize, "i17"))
print(pcall(string.packsize, "i0"))
print(pcall(string.packsize, "s0"))
print(pcall(string.packsize, "c"))
print(pcall(string.packsize, "c99999999999"))
print(pcall(string.packsize, "i2147483638"))
print(pcall(string.packsize, "i9999999999"))
print("-- supp I: unpack positions ==")
print(string.unpack("i1i1", "\1\2"))
print(select("#", string.unpack("i1i1", "\1\2")))
print(string.unpack("i2", "\1\0\2\0", -3))
print(string.unpack("i2", "\1\0", 0))
print(string.unpack("i1", "ab", 2))
print(pcall(function() return string.unpack("i1", "ab", 4) end))
print(pcall(function() return string.unpack("i1", "ab", -4) end))
print(string.unpack("i1", "\9", 1.0))
print(pcall(function() return string.unpack("i1", "\9", 1.5) end))
print(string.unpack("", "ab", 3))
print(string.unpack("i1", "ab", "1"))
print("-- supp J: unpack data ==")
print(pcall(function() return string.unpack("i4", "\1\2") end))
print(pcall(function() return string.unpack("!b!4i8", "\1") end))
print(pcall(function() return string.unpack("s2", "\5\0ab") end))
print(string.unpack("z", "ab\0cd\0"))
print(string.unpack("z", "ab\0"))
print(pcall(function() return string.unpack("z", "ab") end))
print(string.unpack("z", "\0xy"))
print(hex(string.unpack("c3", "abcdef")))
print(hex(string.unpack("c3", "a\0bXX")))
print(string.unpack(">s2", "\0\3abc"))
print(string.unpack("<s2", "\3\0abc"))
print(string.unpack("s2", "\3\0abcXYZ"))
print(pcall(function() return string.unpack("i16", string.pack("i8", 1) .. "\0\0\0\0\0\0\0\1") end))
print(string.unpack("i16", string.pack("<i16", -1)))
print(pcall(function() return string.unpack("i9", "\1" .. string.rep("\0", 7) .. "\255") end))
print(pcall(function() return string.unpack("I9", "\1" .. string.rep("\0", 7) .. "\255") end))
print(pcall(function() return string.unpack("i16", string.pack("<i16", -1):sub(1, 8) .. "\1\0\0\0\0\0\0\0") end))
print(string.unpack("i1Xi1", "\1\0\2"))
print(string.unpack("i1Xi1i1", "\1\0\2\3"))
print(string.unpack("i1 i1", "\1\2"))
print(string.unpack("i1\0i1", "\1\2"))
print("-- supp K: alignment roundtrips ==")
print(hex(string.pack("!b!4i8", 1, 2)))
print(string.unpack("!b!4i8", string.pack("!b!4i8", 1, 2)))
print(pcall(function() return string.unpack("!b!4i8", string.pack("!b!4i8", 1, 2), 2) end))
print(hex(string.pack("!b!8i8", 5, 6)))
print(string.unpack("!b!8i8", string.pack("!b!8i8", 5, 6)))
print("-- supp L: misc roundtrips ==")
print(string.unpack("b", string.pack("b", -100)))
print(string.unpack("B", string.pack("B", 200)))
print(string.unpack("<h", string.pack("<h", -30000)))
print(string.unpack(">H", string.pack(">H", 60000)))
print(string.unpack("i", string.pack("i", -123456)))
print(string.unpack(">i4", string.pack(">i4", -2147483648)))
print(string.unpack("<i8", string.pack("<i8", -9223372036854775807 - 1)))
print(string.unpack("<T", string.pack("<T", 12345)))
print(string.unpack("<l", string.pack("<l", -99)))
print(string.format("%.9g", string.unpack("f", string.pack("f", 0.5))))
print(string.format("%.17g", string.unpack("n", string.pack("n", 0.1))))
print(string.format("%.17g", string.unpack("d", string.pack("d", 1/3))))
print(string.unpack("c3", string.pack("c3", "lua")))
print(string.unpack("s2", string.pack("s2", "hello")))
print(string.unpack("z", string.pack("z", "term")))
do
  local d = string.pack("<i1i2i4", 1, 2, 3)
  local a, b, c, p = string.unpack("<i1i2i4", d)
  print(a, b, c, p)
end
do
  local d = string.pack(">s2z", 3, "abc")
  local n, s, p = string.unpack(">s2z", d)
  print(n, s, p)
end
print(string.unpack("z", string.pack("z", "a") .. "tail\0"))
print("-- supp M: stack limit ==")
print(pcall(function() return string.unpack(string.rep("i1", 1000005), string.rep("\1", 1000005)) end))
print("-- supp done ==")
`
const s03PackWant = "ff\nff\nfeff\n18fcffff\n18fcffff\nfffffc18\n01000000\nffffffffffffffff\nffffffffffffffffffffffffffffffff\nffffffffffffffffffffffff\n010000000000000002\n0000c03f\n000000000000f83f\n000000000000f83f\n61620000\n02006869\n02000000000000006869\n686900\n00\n01\n0100000002000000\n01000000\n0500000000000000\n02003432\n000000000000f03f3ff0000000000000\n8\t8\t8\n8\t4\t1\nab\t7\t4\n1\t2\t3\n-1025\t3\n-12345\t17\n-7\t13\n-4\t4\nfalse\tt03.lua:42: integral size (0) out of limits [1,16]\nfalse\tt03.lua:43: integral size (17) out of limits [1,16]\nfalse\tt03.lua:44: bad argument #2 to 'pack' (integer overflow)\nfalse\tt03.lua:45: bad argument #2 to 'pack' (unsigned overflow)\nfalse\tt03.lua:46: bad argument #2 to 'pack' (string longer than given size)\nfalse\tt03.lua:47: bad argument #2 to 'pack' (string contains zeros)\nfalse\tt03.lua:48: missing size for format option 'c'\nfalse\tt03.lua:49: invalid format option '3'\nfalse\tt03.lua:50: bad argument #1 to 'pack' (invalid next option for option 'X')\nfalse\tt03.lua:51: missing size for format option 'c'\nfalse\tt03.lua:52: bad argument #1 to 'pack' (format asks for alignment not power of 2)\nfalse\tt03.lua:53: invalid format option '.'\nfalse\tbad argument #1 to 'string.packsize' (variable-length format)\nfalse\tbad argument #1 to 'string.packsize' (variable-length format)\nfalse\tt03.lua:56: bad argument #3 to 'unpack' (initial position out of string)\nfalse\tt03.lua:57: bad argument #2 to 'unpack' (data string too short)\nfalse\tt03.lua:58: bad argument #2 to 'unpack' (unfinished string for format 'z')\nfalse\tt03.lua:60: 12-byte integer does not fit into Lua Integer\n-- supp A: option sizes ==\n1\t1\t2\t2\n8\t8\t8\t8\t8\n4\t4\t4\t4\t8\t8\n4\t1\t3\tfalse\tfalse\tbad argument #1 to 'string.packsize' (variable-length format)\n-- supp B: endianness ==\nfeff\tfffe\tfeffffff\nfeffffffffffffff\tfffffffffffffffe\ntrue\n0005\n-- supp C: integer edges ==\n7f\t80\n0000000000000080\t7fffffffffffffff\nffffffffffffffffffffffffffffffff\tffffffffffffffffff\nffffffffffffffff\tffffffffffffffff0000000000000000\nfeff\tfeffffffffffffff\tfeffffffffffffff\tffffffffffffffff\nff\n-300\t17\n-1\t10\n-1\t9\n-- supp D: overflow/coercion ==\nfalse\tt03.lua:84: bad argument #2 to 'pack' (integer overflow)\nfalse\tt03.lua:85: bad argument #2 to 'pack' (integer overflow)\nfalse\tt03.lua:86: bad argument #2 to 'pack' (integer overflow)\nfalse\tt03.lua:87: bad argument #2 to 'pack' (integer overflow)\nfalse\tt03.lua:88: bad argument #2 to 'pack' (unsigned overflow)\nfalse\tt03.lua:89: bad argument #2 to 'pack' (integer overflow)\nfalse\tt03.lua:90: bad argument #3 to 'pack' (integer overflow)\nfalse\tt03.lua:91: bad argument #2 to 'pack' (number has no integer representation)\n01\t02\t02\nfalse\tt03.lua:93: bad argument #2 to 'pack' (number expected, got string)\nfalse\tt03.lua:94: bad argument #2 to 'pack' (number expected, got nil)\nfalse\tt03.lua:95: bad argument #2 to 'pack' (number expected, got string)\n65\n0000000000000840\n00002040\nfalse\tt03.lua:99: invalid format option '1'\nfalse\tt03.lua:100: bad argument #1 to 'pack' (string expected, got nil)\nfalse\tt03.lua:101: bad argument #1 to 'pack' (string expected, got no value)\nfalse\tbad argument #1 to 'string.packsize' (string expected, got nil)\n-- supp E: strings ==\n61620000\t\t610062\nfalse\tt03.lua:105: bad argument #2 to 'pack' (string longer than given size)\nfalse\tt03.lua:106: bad argument #2 to 'pack' (string longer than given size)\n0300616263\t02000000000000006869\n256\nfalse\tt03.lua:109: bad argument #2 to 'pack' (string length does not fit in given size)\n65537\nfalse\tt03.lua:111: bad argument #2 to 'pack' (string length does not fit in given size)\n00\t616200\nfalse\tt03.lua:113: bad argument #2 to 'pack' (string contains zeros)\n02003635\n-- supp F: alignment ==\n5\n01\n4\n01000000000000000200000000000000\n010000000200000000000000\n4\t2\t8\nfalse\tt03.lua:122: bad argument #1 to 'pack' (format asks for alignment not power of 2)\nfalse\tt03.lua:123: bad argument #1 to 'pack' (format asks for alignment not power of 2)\nfalse\tt03.lua:124: integral size (0) out of limits [1,16]\nfalse\tt03.lua:125: integral size (17) out of limits [1,16]\n010200\n010000000200\n\t\nfalse\tt03.lua:129: bad argument #2 to 'pack' (number expected, got nil)\nfalse\tt03.lua:130: bad argument #1 to 'pack' (invalid next option for option 'X')\nfalse\tt03.lua:131: bad argument #1 to 'pack' (invalid next option for option 'X')\nfalse\tt03.lua:132: bad argument #1 to 'pack' (invalid next option for option 'X')\nfalse\tt03.lua:133: bad argument #1 to 'pack' (invalid next option for option 'X')\nfalse\tbad argument #1 to 'string.packsize' (invalid next option for option 'X')\nfalse\tt03.lua:135: bad argument #2 to 'unpack' (string expected, got no value)\n01007900\t00\n12\nfalse\tt03.lua:138: bad argument #1 to 'pack' (invalid next option for option 'X')\n-- supp G: floats ==\n0000803f\tcdcccc3d\t00000080\n0000807f\t000080ff\t0000c0ff\n000000000000f07f\t000000000000f0ff\t000000000000f8ff\t0000000000000080\n9a9999999999b93f\t0000000000000440\n0.10000000149011612\ntrue\ntrue\n0000000000004043\n9007199254740992\n40200000\t1.156912012146569e-41\n-- supp H: packsize errors ==\nfalse\tbad argument #1 to 'string.packsize' (variable-length format)\ntrue\t99999999\ntrue\t999999999\nfalse\tbad argument #1 to 'string.packsize' (format result too large)\nfalse\tintegral size (17) out of limits [1,16]\nfalse\tintegral size (0) out of limits [1,16]\nfalse\tintegral size (0) out of limits [1,16]\nfalse\tmissing size for format option 'c'\nfalse\tinvalid format option '9'\nfalse\tintegral size (2147483638) out of limits [1,16]\nfalse\tintegral size (999999999) out of limits [1,16]\n-- supp I: unpack positions ==\n1\t2\t3\n3\n512\t4\n1\t3\n98\t3\nfalse\tt03.lua:168: bad argument #3 to 'unpack' (initial position out of string)\ntrue\t97\t2\n9\t2\nfalse\tt03.lua:171: bad argument #3 to 'unpack' (number has no integer representation)\n3\n97\t2\n-- supp J: unpack data ==\nfalse\tt03.lua:175: bad argument #2 to 'unpack' (data string too short)\nfalse\tt03.lua:176: bad argument #2 to 'unpack' (data string too short)\nfalse\tt03.lua:177: bad argument #2 to 'unpack' (data string too short)\nab\t4\nab\t4\nfalse\tt03.lua:180: bad argument #2 to 'unpack' (unfinished string for format 'z')\n\t2\n616263\n610062\nabc\t6\nabc\t6\nabc\t6\nfalse\tt03.lua:187: 16-byte integer does not fit into Lua Integer\n-1\t17\nfalse\tt03.lua:189: 9-byte integer does not fit into Lua Integer\nfalse\tt03.lua:190: 9-byte integer does not fit into Lua Integer\nfalse\tt03.lua:191: 16-byte integer does not fit into Lua Integer\n1\t2\n1\t0\t3\n1\t2\t3\n1\t2\n-- supp K: alignment roundtrips ==\n010000000200000000000000\n1\t2\t13\ntrue\t0\t2\t13\n05000000000000000600000000000000\n5\t6\t17\n-- supp L: misc roundtrips ==\n-100\t2\n200\t2\n-30000\t3\n60000\t3\n-123456\t5\n-2147483648\t5\n-9223372036854775808\t9\n12345\t9\n-99\t9\n0.5\n0.10000000000000001\n0.33333333333333331\nlua\t4\nhello\t8\nterm\t6\n1\t2\t3\t8\n3\tabc\t8\na\t3\n-- supp M: stack limit ==\nfalse\tt03.lua:230: stack overflow (too many results)\n-- supp done ==\n"

func TestStringPackProgram(t *testing.T) {
	if !platform.NativeLittleEndian || platform.SizeLong != 8 || platform.SizeSizeT != 8 || stdruntime.GOARCH != "amd64" {
		t.Skipf("t03 golden bound to the x86-64 LE LP64 capture host; got %s/%s (LE=%v, SizeLong=%d, SizeSizeT=%d)",
			stdruntime.GOOS, stdruntime.GOARCH, platform.NativeLittleEndian, platform.SizeLong, platform.SizeSizeT)
	}
	var out bytes.Buffer
	if err := harness.Run("t03.lua", s03PackSrc, &out); err != nil {
		t.Fatalf("harness error: %v", err)
	}
	if got := out.String(); got != s03PackWant {
		t.Errorf("stdout = %q,\nwant %q", got, s03PackWant)
	}
}
