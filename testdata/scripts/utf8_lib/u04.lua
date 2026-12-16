-- u04: utf8.offset — the walk, one-past-end results, continuation errors.
-- Derived from the official probe u05 (/tmp/std005p, 2026-12-16); golden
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

-- Forward walk (n=0: the character at i, walked back to its start).
show(utf8.offset("abc", 1), utf8.offset("abc", 3), utf8.offset("abc", 0),
     utf8.offset("abc", 0, 2))
-- Backward walk (the default i is len+1 for negative n).
show(utf8.offset("abc", -1), utf8.offset("abc", -2), utf8.offset("abc", -3))
show(pcall(utf8.offset, "abc", -4))
-- One-past-end results are yielded as-is by the official walk (not clamped);
-- one further fails.
show(utf8.offset("abc", 4))
show(pcall(utf8.offset, "abc", 5))
-- Multi-byte walks.
show(utf8.offset("a\xC2\xA2", 2), utf8.offset("a\xC2\xA2", 3))
show(pcall(utf8.offset, "a\xC2\xA2", 4))
show(utf8.offset("\xC2\xA2a", 0))
-- CJK: 文 starts at byte 4, 中 at byte 1.
show(utf8.offset("中文", 2), utf8.offset("中文", -1), utf8.offset("中文", -2))
-- Bounds (i=0 clips to 0 -> #3).
show(pcall(utf8.offset, "abc", 0, 0))
-- i = len+1 is legal (the bounds check is --posi <= len: the NUL slot passes).
show(pcall(utf8.offset, "abc", 1, 4))
show(utf8.offset("abc", 0, 4), utf8.offset("abc", 1, 4))
show(pcall(utf8.offset, "abc", 2, 4))
-- Multi-byte with explicit i, including the continuation-byte error (the
-- bare luaL_error channel: no argument decoration).
show(pcall(utf8.offset, "a\xC2\xA2", 1, 2))
show(pcall(utf8.offset, "a\xC2\xA2", 1, 3))
show(pcall(utf8.offset, "a\xC2\xA2", 2, 2))
show(pcall(utf8.offset, "a\xC2\xA2", 3, 2))
-- Coercion + error vocabulary.
show(utf8.offset("abc", "2"), utf8.offset(42, 1))
show(pcall(utf8.offset, "abc", "x"))
show(pcall(utf8.offset, "abc", 1.5))
-- Negative-i interplay.
show(utf8.offset("abc", 0, -1))
show(pcall(utf8.offset, "abc", -1, 1))
show(pcall(utf8.offset, "abc", 0, 5))
-- Empty string: the NUL slot is a legal i = 1.
show(utf8.offset("", 1))
show(pcall(utf8.offset, "", 0))
-- Missing n: "number expected, got no value".
show(pcall(utf8.offset, "abc"))