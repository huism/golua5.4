-- u06: utf8.charpattern through the pattern engine (the STD-002 gate): the
-- pattern embeds a NUL and high-byte class ranges, and must match exactly
-- one UTF-8 character. Derived from the official probe u07
-- (/tmp/std005p, 2026-12-16); golden captured from the official 5.4.9
-- reference BEFORE the golua54 implementation ran.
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

local s = "až€中b"
show(#s, utf8.len(s))
local t = {}
for w in s:gmatch(utf8.charpattern) do t[#t + 1] = w end
show("#gmatch", #t)
show("third", t[3])
show("gsub", (s:gsub(utf8.charpattern, "#")))
show("find-byte", s:find("€"))
show("offset3", utf8.offset(s, 3))
show("match-anchor", (s:match(utf8.charpattern .. "$")))
show("roundtrip", utf8.char(utf8.codepoint(s, 1, utf8.len(s))))
show("char-vs-byte-len", #("中文"), utf8.len("中文"))
show("gsub-all", (string.gsub("caído", utf8.charpattern, function(c)
  if utf8.len(c) == 1 and utf8.codepoint(c) > 127 then return utf8.char(utf8.codepoint(c) + 1) end
  return c
end)))