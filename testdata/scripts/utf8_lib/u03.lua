-- u03: utf8.codepoint — interval semantics, lax/strict split, bounds.
-- Derived from the official probe u04 (/tmp/std005p, 2026-12-16); golden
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

-- j defaults to i (single character); the empty interval returns nothing.
show(utf8.codepoint("a"), utf8.codepoint("abc"))
show(utf8.codepoint("abc", 1, 3))
show(utf8.codepoint("abc", 2), utf8.codepoint("abc", -1))
show(select("#", utf8.codepoint("abc", 3, 1)))
-- Bounds errors (i=0 clips to 0 -> #2; j past the end -> #3).
show(pcall(utf8.codepoint, "abc", 0))
show(pcall(utf8.codepoint, "abc", 4))
show(pcall(utf8.codepoint, "abc", -4))
-- Structural invalidity: the bare luaL_error channel (no argument name,
-- no decoration at the C boundary).
show(pcall(utf8.codepoint, "\xC2"))
show(pcall(utf8.codepoint, "\xC2", 1, 1, true))
-- lax relaxes only the range checks (surrogates, above-U+10FFFF);
-- overlong forms stay rejected in both modes.
show(utf8.codepoint("\xED\xA0\x80", 1, 1, true))
show(pcall(utf8.codepoint, "\xED\xA0\x80"))
show(utf8.codepoint("\xF4\x90\x80\x80", 1, 1, true))
show(pcall(utf8.codepoint, "\xF4\x90\x80\x80"))
show(pcall(utf8.codepoint, "\xC0\x80", 1, 1, true))
-- START semantics: only 中 starts in [1,2] of "中文".
show(utf8.codepoint("中文", 1, 2))
-- Coercion + error vocabulary.
show(utf8.codepoint("abc", "2"), utf8.codepoint("abc", 1, "3"))
show(pcall(utf8.codepoint, "abc", "x"))
show(utf8.codepoint(42))
show(pcall(utf8.codepoint, true))
show(pcall(utf8.codepoint, "abc", 1, 1.5))