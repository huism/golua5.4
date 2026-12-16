-- m00: math constants and registration shape
print(math.pi)
print(math.huge, -math.huge, math.huge == math.huge)
print(math.maxinteger, math.mininteger)
print(math.type(math.maxinteger), math.type(math.pi), math.type(math.huge))
local names = {"abs","acos","asin","atan","ceil","cos","deg","exp","tointeger",
  "floor","fmod","ult","log","max","min","modf","rad","sin","sqrt","tan","type",
  "random","randomseed","atan2","cosh","sinh","tanh","pow","frexp","ldexp","log10"}
local missing = 0
for _, n in ipairs(names) do
  if type(math[n]) ~= "function" then missing = missing + 1; print("MISSING", n) end
end
print("missing", missing)
print(math.pi == 3.141592653589793)
