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
-- Deliberately NOT probed here (registered deviations, KI-026 family):
-- the iterator's checkString in a Lua frame (the official prints the
-- call-site local name; golua54 prints "?") and local-alias call sites.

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