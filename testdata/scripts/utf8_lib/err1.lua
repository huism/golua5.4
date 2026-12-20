-- err1: error vocabulary across both decoration channels.
-- (A) Lua-frame closures: "err1.lua:<line>: " prefix + the call-site name
--     (which equals the registered name for direct utf8.X calls).
-- (B) C-boundary pcall: no line prefix; argument errors carry 'utf8.X'.
-- (C) Bare luaL_error shapes (invalid UTF-8 code, continuation byte): no
--     name in either channel; the Lua frame adds the line only.
-- Derived from the official probes u05/u06/u08/u09 (/tmp/std005p,
-- 2026-12-16); golden captured from the official 5.4.9 reference BEFORE
-- the golua54 implementation ran. All messages are ASCII (locale-
-- independent), so they print directly.
-- Corpus note (VM-010, 2026-12-20): the (D) segment pins the Lua-frame
-- call-site-name arms that an earlier policy locked out — the iterator's
-- checkString local name and the alias call sites now reproduce on both
-- sides (KI-028(4) closed; the argname battery —
-- tests/differential/argname_cli_diff_test.go — pins the shape matrix).

-- (A) Lua-frame channel.
print(pcall(function() return utf8.char(0x80000000) end))
print(pcall(function() return utf8.len(true) end))
print(pcall(function() return utf8.len("abc", 1.5) end))
print(pcall(function() return utf8.codepoint("abc", 0) end))
print(pcall(function() return utf8.offset("abc", 0, 0) end))
print(pcall(function() return utf8.codes(true) end))
print(pcall(function() return utf8.codes("\x80") end))
print(pcall(function() return utf8.codepoint("\xC2") end))
print(pcall(function() return utf8.offset("a\xC2\xA2", 1, 3) end))

-- (B) C-boundary channel.
print(pcall(utf8.char, 0x80000000))
print(pcall(utf8.len, true))
print(pcall(utf8.len, "abc", 1.5))
print(pcall(utf8.codepoint, "abc", 0))
print(pcall(utf8.offset, "abc", 0, 0))
print(pcall(utf8.codes, true))
print(pcall(utf8.codes, "\x80"))
print(pcall(utf8.codepoint, "\xC2"))
print(pcall(utf8.offset, "a\xC2\xA2", 1, 3))

-- (C) The iterator's own checkstring at the C boundary: unnamed "?".
local it = select(1, utf8.codes("abc"))
print(pcall(it, true, 0))

-- (D) Lua-frame call-site names (KI-028(4) corpus unlocked, VM-010,
-- 2026-12-20): the funcnamefromcode local/upvalue arms resolve the
-- binding name; the iterator's checkstring prints its local name in a
-- Lua frame (the C-boundary shape stays pinned by (C)).
print(pcall(function() local it2 = select(1, utf8.codes("abc")); return it2(true, 0) end))
print(pcall(function() local len2 = utf8.len; return len2(true) end))
