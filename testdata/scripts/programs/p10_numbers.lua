-- p10_numbers.lua — CLI-003 corpus: integer/float semantics + formatting.
-- Exercises: integer range + wrap-around, floor division and modulo sign
-- rules, int/float mixing and cross-type equality, literal bases (hex
-- 0x/0X + leading-zero decimal; binary 0b / octal 0o / underscore
-- separators do NOT exist in official 5.4 — read_numeral (llex.c:227)
-- accepts only the xX prefix — and are rejected identically by both
-- implementations, probes 2026-12-20), tonumber bases, format conversions,
-- inf/nan rendering (verified identical against official 5.4.9, probe
-- 2026-12-20), error channels for //0, %0 and %d on a non-integral float
-- (ok-only prints — messages are chunkname-decorated).
-- Run: lua testdata/scripts/programs/p10_numbers.lua
-- Deterministic differential corpus — exits 0.

print("int range:", math.maxinteger, math.mininteger)
local big = math.maxinteger
print("wrap:", big + 1 == math.mininteger)

-- floor division / modulo sign semantics
print(7 // 2, -7 // 2, 7 % 2, -7 % 2, 7 // -2, -7 // -2)

-- int/float mixing and cross-type equality
print(7 // 2.0, type(7 // 2.0), type(7 / 2), 3 == 3.0)

-- literal bases (0x/0X hex; leading zeros are plain decimal)
print(0xFF, 007, 0x10 + 0xF, 0X10)

-- tonumber with bases
print(tonumber("0x1F"), tonumber("777", 8), tonumber("101", 2), tonumber("zhy", 36))

-- format conversions
print(string.format("%d|%x|%o|%5.2f|%%", 255, 255, 8, 3.5))

-- inf/nan rendering
print(tostring(1 / 0), tostring(-1 / 0), tostring(0 / 0))

-- error channels: ok-only prints (decorated messages are chunkname-
-- dependent — printing them would break artifact round-trips)
local ok1 = pcall(function() return 5 // 0 end)
local ok2 = pcall(function() return 5 % 0 end)
local ok3 = pcall(function() return string.format("%d", 1.5) end)
print("div-by-zero:", ok1, ok2, ok3)