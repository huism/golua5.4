-- err1: math error message shapes
-- (A) Lua-frame callers: bare call-site names
print(pcall(function() return math.abs("x") end))
print(pcall(function() return math.sqrt() end))
print(pcall(function() return math.tointeger() end))
print(pcall(function() return math.type() end))
print(pcall(function() return math.min() end))
print(pcall(function() return math.ult(1) end))
print(pcall(function() return math.fmod(5, 0) end))
print(pcall(function() return math.random(1, 2, 3) end))
print(pcall(function() return math.random(-5) end))
print(pcall(function() return math.min("a", 1) end))
-- (B) direct C-boundary calls: package.loaded-scan names
print(pcall(math.abs, "x"))
print(pcall(math.sqrt))
print(pcall(math.tointeger))
print(pcall(math.min))
print(pcall(math.fmod, 5, 0))
print(pcall(math.random, 1, 2, 3))
print(pcall(math.min, "a", 1))
-- (C) checkinteger / interror arms
print(pcall(function() return math.ult(1.5, 2) end))
print(pcall(function() return math.random(1.5) end))
print(pcall(function() return math.randomseed(1, 2.5) end))
print(pcall(function() return math.random(1, "x") end))
print(pcall(function() return math.ult("1.5", 1) end))
print(pcall(function() return math.random("1.5") end))
-- (D) Lua-frame call-site names (KI-028(4) corpus unlocked, VM-010,
-- 2026-12-20): the funcnamefromcode local/upvalue arms resolve the
-- binding name — the (A)/(B) field-call shapes are indistinguishable
-- between the two name policies because the call-site key equals the
-- registered name; the alias shapes pin the call-site arm itself.
print(pcall(function() local g = math.sqrt; return g("x") end))
local h = math.abs
print(pcall(function() return h("x") end))
