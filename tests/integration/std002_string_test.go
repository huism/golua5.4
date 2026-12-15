package integration

// STD-002 — the string library end-to-end through the REAL compiler + VM +
// harness: the call-form observable shapes of the official string battery
// (t01/t02/t04/t05/t06/t07, goldens captured FIRST from the official Lua
// 5.4.9 reference build /tmp/std002/e2e/*.out on 2026-12-16, bare file-name
// invocation so the chunk name matches the "@<name>.lua" decoration).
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
//     iterator-call shapes instead;
//   - pack/packsize/unpack — STD-002 commit D (TASKS.md); string.format is
//     covered by s02;
//   - string.dump — BC-001 (ErrUnimplemented until the bytecode serializer).
//
// Golden discipline (CLAUDE.md §6): every expectation below was captured
// from the official reference build BEFORE the implementation ran, and the
// implementation was never bent to fit them.

import (
	"bytes"
	"testing"

	"golua54/tests/harness"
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
