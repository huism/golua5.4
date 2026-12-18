-- STD-001 b2: error()'s level semantics + the luaL_where decoration, caught
-- and printed. Under pcall(fN) the frame stack is: error's C frame (level 0),
-- fN's Lua frame (level 1), pcall's C frame (level 2), the main chunk (level
-- 3). So level 1 decorates with fN's line, level 2 hits pcall's C frame -> ""
-- (bare), level 3 decorates with the main chunk's line. Level 0 never
-- decorates. A non-string message object passes through undecorated; error
-- called directly from pcall (a C frame at level 1) decorates with "" too.
local function f1() error("x", 1) end
print(pcall(f1))
local function f2() error("x", 2) end
print(pcall(f2))
local function f3() error("x", 3) end
print(pcall(f3))
print(pcall(function() error("x", 0) end))
print(pcall(error, "num", 1))
print(pcall(error, 42))