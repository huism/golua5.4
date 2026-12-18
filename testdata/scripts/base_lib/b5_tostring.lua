-- STD-001 b5: tostring's arms — scalars (nil/bool/number/string), the
-- __tostring metamethod (string and number results; a bool result is refused;
-- a non-function __tostring is a call error), __metatable protection does NOT
-- shield __tostring (the RAW getmetafield), and the reference-kind shape (the
-- kind prefix via sub — the pointer tail is machine-specific, cg06 caliber,
-- so only the prefix is pinned).
print(tostring(nil), tostring(true), tostring(false))
print(tostring(42), tostring(1.5), tostring(2.0), tostring(1 / 3))
print(tostring(2 ^ 63), tostring(1e400), tostring(-0.0), tostring("2.0"))
local ts = setmetatable({}, {__tostring = function() return "X" end})
print(tostring(ts))
local tn = setmetatable({}, {__tostring = function() return 42 end})
print(tostring(tn))
local tb = setmetatable({}, {__tostring = function() return true end})
print(pcall(tostring, tb))
local tnum = setmetatable({}, {__tostring = 42})
print(pcall(tostring, tnum))
local tp = setmetatable({}, {__metatable = "locked", __tostring = function() return "P" end})
print(tostring(tp))
print(tostring({}):sub(1, 6), tostring(print):sub(1, 9))
print(tostring(coroutine.create(function() end)):sub(1, 7))
local tname = setmetatable({}, {__name = "W"})
print(tostring(tname):sub(1, 2))