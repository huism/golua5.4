-- u01: utf8.char — encoding boundaries, coercion, error vocabulary.
-- Derived from the official probe u02 (/tmp/std005p, 2026-12-16); golden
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

-- Single-argument boundaries: the encoder does not validate Unicode ranges
-- (surrogates and above-U+10FFFF values encode as-is through the "%U"
-- machinery, lobject.c:323-338).
show(#utf8.char(65), utf8.char(65))
show(#utf8.char(0), utf8.char(0) == "\0")
show(#utf8.char(0x7F))
show(#utf8.char(0x80), utf8.char(0x80) == "\xC2\x80")
show(#utf8.char(0x800), #utf8.char(0x10000), #utf8.char(0x10FFFF))
show(#utf8.char(0x110000), utf8.char(0x110000) == "\xF4\x90\x80\x80")
show(#utf8.char(0x7FFFFFFF), utf8.char(0xD800) == "\xED\xA0\x80")
show(#utf8.char(2147483647))
-- Zero and multiple arguments; the buffer path accumulates in order.
show(utf8.char() == "")
show(utf8.char(65, 66, 67))
-- Number coercion (the checkinteger arms; strings coerce, integral floats pass).
show(utf8.char("65"), utf8.char(65.0))
-- Error vocabulary (C-boundary pcall shapes; err1 pins the Lua-frame
-- decoration of the same messages).
show(pcall(utf8.char, 65.5))
show(pcall(utf8.char, 0x80000000))
show(pcall(utf8.char, -1))
show(pcall(utf8.char, math.mininteger))
show(pcall(utf8.char, "x"))
show(pcall(utf8.char, true))
show(pcall(utf8.char, nil))
show(pcall(utf8.char, 1.5, 66))
show(pcall(utf8.char, 65, nil, 66))
-- Many-argument buffer path (probe: 1000 args -> 1000 bytes).
local args = {}
for i = 1, 1000 do args[i] = 97 end
show(#utf8.char(table.unpack(args)))