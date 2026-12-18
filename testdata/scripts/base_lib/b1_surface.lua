-- STD-001 b1: the complete base_funcs surface — every luaopen_base global
-- (lbaselib.c:506-530) registered as a function, plus _VERSION. Pins the
-- closure's registration end-to-end through the harness env (the unit battery
-- in internal/stdlib/base pins the bare-state surface; this pins the full
-- frame geometry the harness provides).
local names = {"assert", "collectgarbage", "dofile", "error", "getmetatable",
  "ipairs", "loadfile", "load", "next", "pairs", "pcall", "print", "warn",
  "rawequal", "rawlen", "rawget", "rawset", "select", "setmetatable",
  "tonumber", "tostring", "type", "xpcall"}
local s = ""
for _, n in ipairs(names) do s = s .. n .. "=" .. type(_G[n]) .. " " end
print(s)
print(_VERSION)