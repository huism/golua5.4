-- u07: lax mode beyond U+10FFFF, five/six-byte forms, the MAXUTF roundtrip,
-- float coercions, and the checkstack guard. Derived from the official
-- probes u09/u10 (/tmp/std005p, 2026-12-16); golden captured from the
-- official 5.4.9 reference BEFORE the golua54 implementation ran.
local function show(...)
  local n = select("#", ...)
  local parts = {}
  for i = 1, n do
    local v = select(i, ...)
    if type(v) == "string" then
      local b = {}
      for j = 1, #v do b[j] = string.byte(v, j) end
      parts[i] = "str[" .. table.concat(b, ",") .. "]"
    else
      parts[i] = tostring(v)
    end
  end
  print(table.concat(parts, "\t"))
end

-- The lax decoder accepts forms above U+10FFFF (the limits table is
-- mode-independent; only the >MAXUNICODE gate is relaxed). Six-byte leads
-- 0xFC/0xFD, the 0xF8 lead, and the 0xF5 lead all decode in lax mode.
show(utf8.codepoint("\xFC\x88\x80\x80\x80\x80", 1, 1, true))
show(utf8.codepoint("\xFD\xBF\xBF\xBF\xBF\xBF", 1, 1, true))
show(utf8.codepoint("\xF8\x88\x80\x80\x80", 1, 1, true))
show(utf8.codepoint("\xF5\x80\x80\x80", 1, 1, true))
-- The same forms fail in strict mode (the structural limits still apply;
-- the range gate is what lax relaxes).
show(pcall(utf8.codepoint, "\xFC\x88\x80\x80\x80\x80", 1, 1))
show(pcall(utf8.codepoint, "\xFD\xBF\xBF\xBF\xBF\xBF", 1, 1))
show(pcall(utf8.codepoint, "\xF5\x80\x80\x80", 1, 1))
-- MAXUTF roundtrip: char encodes 0x7FFFFFFF as six bytes; lax codes walks
-- it back to the same value.
show(utf8.char(2147483647))
local wide = utf8.char(2147483647)
show(#wide)
for p, c in utf8.codes(wide, true) do show(p, c) end
-- lax truthiness of the second argument (0 is truthy, false is not): the
-- surrogate len-fails strict (nil, 1) but counts 1 in lax mode.
show(utf8.len("\xED\xA0\x80", nil, nil, 0))
show(utf8.len("\xED\xA0\x80", nil, nil, false))
-- Float coercions: math.huge/NaN have no integer representation; 2^62 is
-- out of the unsigned code range.
show(pcall(utf8.len, "abc", math.huge))
show(pcall(utf8.len, "abc", 0/0))
show(pcall(utf8.codepoint, "abc", 1, math.huge))
show(pcall(utf8.offset, "abc", math.huge))
show(pcall(utf8.char, 2^62))
show(pcall(utf8.char, math.huge))
show(pcall(utf8.char, -math.huge))
-- The checkstack guard: a 1.1M-codepoint slice exceeds the stack limit;
-- the 1000-codepoint slice succeeds.
show(pcall(utf8.codepoint, string.rep("a", 1100000), 1, 1100000))
show(pcall(utf8.codepoint, string.rep("a", 1000), 1, 1000))