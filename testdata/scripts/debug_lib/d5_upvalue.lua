local function counter()
  local n = 0
  return function()
    n = n + 1
    return n
  end
end
local c = counter()
print(debug.getupvalue(c, 1))
debug.setupvalue(c, 1, 50)
print(c())
print(debug.getupvalue(c, 2))
local id = debug.upvalueid(c, 1)
print(type(id))
local function other()
  local m = 0
  return function() m = m + 1 return m end
end
local d = other()
print(debug.upvalueid(c, 1) == debug.upvalueid(c, 1))
print(debug.upvalueid(c, 1) == debug.upvalueid(d, 1))
debug.upvaluejoin(c, 1, d, 1)
print(c(), d())
