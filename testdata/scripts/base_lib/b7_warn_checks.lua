-- STD-001 b7: warn's argument-check vocabulary + the decoration geometry. A
-- check raised by warn called directly from pcall has a C caller frame ->
-- luaL_where(1) -> "" (bare); a check raised inside a Lua callee decorates
-- with the callee's line. __name is reachable through the RAW getmetafield.
-- Check-first caliber: warn("a", true) raises on arg 2 before composing, so
-- nothing reaches the channel.
print(pcall(warn))                 -- string expected, got no value (bare)
print(pcall(warn, true))           -- string expected, got boolean (bare)
local function g() warn(true) end
print(pcall(g))                    -- decorated with g's line
local t = setmetatable({}, {__name = "W"})
print(pcall(warn, t))              -- string expected, got W (bare)
print(pcall(warn, "a", true))      -- bad argument #2 (bare)