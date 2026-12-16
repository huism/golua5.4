-- u02: utf8.len — counting, fail+position, lax/strict split, bounds.
-- Derived from the official probe u03 (/tmp/std005p, 2026-12-16); golden
-- captured from the official 5.4.9 reference BEFORE the implementation ran.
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

-- Counts (the empty string counts 0; negatives go through u_posrelat).
show(utf8.len("abc"), utf8.len(""), utf8.len("a\xC2\xA2"), utf8.len("中文"))
show(utf8.len("abc", 2), utf8.len("abc", -2))
-- Inverted / zero-width intervals count 0.
show(utf8.len("abc", 2, 1), utf8.len("abc", 1, 0))
-- Bounds errors: u_posrelat clips 0 and out-of-range negatives to 0 (NOT 1
-- like lstrlib's posrelat), so i=0 is rejected.
show(pcall(utf8.len, "abc", 0))
show(pcall(utf8.len, "abc", 5))
show(pcall(utf8.len, "abc", -10))
show(pcall(utf8.len, "abc", 1, 99))
-- Fail + position: structural ill-formedness in BOTH modes (the limits
-- table is mode-independent); lax relaxes only the range checks.
show(pcall(utf8.len, "\xC2"))
show(utf8.len("\xC2", nil, nil, true))
show(pcall(utf8.len, "\xED\xA0\x80"))
show(utf8.len("\xED\xA0\x80", nil, nil, true))
show(pcall(utf8.len, "\xF4\x90\x80\x80"))
show(utf8.len("\xF4\x90\x80\x80", nil, nil, true))
show(pcall(utf8.len, "\xC0\x80", nil, nil, true))
show(pcall(utf8.len, "\xC0\xAF", nil, nil, true))
show(pcall(utf8.len, "\xE4\xB8"))
-- START semantics: only characters STARTING in [i,j] count.
show(utf8.len("ab\xC2\x41", 1, 2))
show(utf8.len("ab\xC2\x41", 1, 3))
show(pcall(utf8.len, "中文", 2, 2))
show(pcall(utf8.len, "中文", 1, 2))
-- Coercion + error vocabulary.
show(utf8.len(42), utf8.len("1.5"))
show(pcall(utf8.len, true))
show(pcall(utf8.len, "abc", 1.5))
show(pcall(utf8.len, "abc", nil, "x"))