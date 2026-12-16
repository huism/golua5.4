-- u00: utf8 library surface — the luaopen_utf8 registration shape.
-- Derived from the official probe u01 (/tmp/std005p, 2026-12-16);
-- self-contained (inline show helper); golden captured from the official
-- 5.4.9 reference BEFORE the golua54 implementation ran.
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

show(type(utf8.offset), type(utf8.codepoint), type(utf8.char),
     type(utf8.len), type(utf8.codes))
-- charpattern: a 14-byte pattern string with an embedded NUL at offset 1.
show(#utf8.charpattern)
-- It matches exactly one UTF-8 character (NUL + high-byte class ranges).
show(("a\xC2\xA2b"):gsub(utf8.charpattern, "<%0>"))
show(("až€中"):match(utf8.charpattern .. "$"))
show(utf8.char(65) == "A", utf8.len("až€中") == 4)