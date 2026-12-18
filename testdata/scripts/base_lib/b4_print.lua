-- STD-001 b4: print — scalars, tab separation, the no-arg newline, the
-- __tostring metamethod rendering, and the streaming write caliber (a part
-- written before a later argument raises stays on the channel untabbed and
-- unterminated; the final newline is only written on success).
print(1, "a", true, nil, 1.5)
print()
local t = setmetatable({}, {__tostring = function() return "T" end})
print(t, 2)
local boom = setmetatable({}, {__tostring = function() error("boom") end})
print(pcall(print, "a", boom))