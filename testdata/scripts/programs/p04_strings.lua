-- p04_strings.lua — CLI-003 corpus: the string library surface.
-- Exercises: gmatch scans, gsub with function replacement + count limit,
-- find with captures and positions, format conversions, case/reverse/rep,
-- byte/char round trip, sub slicing with negative indices, byte-wise
-- string comparison. Patterns only (no empty patterns — pathological
-- corners live in the conformance corpus).
-- Run: lua testdata/scripts/programs/p04_strings.lua
-- Deterministic differential corpus — exits 0.

local text = "The quick brown fox jumps over 13 lazy dogs"

-- gmatch: alphabetic-run scan (digits are skipped by the pattern)
local words = {}
for w in text:gmatch("%a+") do
  words[#words + 1] = w
end
print("words:", table.concat(words, "|"))

-- gsub with a function replacement
local replaced = text:gsub("%a+", function(w)
  return "#" .. w .. "#"
end)
print("replaced:", replaced)

-- gsub with a count limit (both return values print: string + count)
print(text:gsub("o", "0", 2))

-- find: plain positions + pattern captures
local s, e = text:find("brown")
print("brown at:", s, e)
local _, _, firstOfLastPair = text:find("(%w+) (%w+)$")
print("last pair first:", firstOfLastPair)

-- format conversions
print(string.format("[%5.2f]", 3.14159))
print(string.format("[%03d]", 42))
print(string.format("[%s]", string.format("%q", "tab\there")))

-- case / reverse / rep
print(text:upper():sub(1, 10))
print(text:reverse():sub(1, 10))
print(string.rep("ab", 3))

-- byte/char round trip
print(string.byte("A"), string.byte("a"), string.char(65, 66))

-- sub slicing, negative indices
print(text:sub(-5), text:sub(1, 3), text:sub(-11, -6))

-- byte-wise comparison (ASCII only)
print("abc" < "abd", "B" < "a", "abc" == "abc")

-- len + concat with separators
print(#text, table.concat({ "x", "y", "z" }, "-"))