-- tb05: table.pack / table.unpack battery (ltablib.c tpack/tunpack)
-- pack: n field + elements; nil args counted but keys vanish (seti nil)
local t = table.pack(1, 2, 3)
print(t.n, t[1], t[2], t[3])
local t2 = table.pack(1, nil, 3)
print(t2.n, t2[1], t2[2], t2[3])
local keys = {}
for k in pairs(t2) do keys[#keys + 1] = tostring(k) end
table.sort(keys)
local s = ""
for i = 1, #keys do
  if i > 1 then s = s .. "," end
  s = s .. tostring(keys[i])
end
print(s)
local t3 = table.pack()
print(t3.n)
local t4 = table.pack("x", true)
print(t4.n, t4[1], t4[2])
print(select("#", table.pack(1)))
-- pack float/int elements
local t5 = table.pack(1.5, 2)
print(t5.n, t5[1], t5[2])
-- unpack: defaults and ranges
local u = {10, 20, 30}
print(table.unpack(u))
print(table.unpack(u, 2))
print(table.unpack(u, 1, 2))
print(select("#", table.unpack(u, 3, 2)))
print(table.unpack(u, 1, 5))
print(select("#", table.unpack(u, 0)))
print(table.unpack(u, 0))
print(select("#", table.unpack(u, -1)))
-- i == e: single value
print(table.unpack(u, 2, 2))
-- empty table
print(select("#", table.unpack({}, 1, 1)))
print(select("#", table.unpack({})))
-- too many results (n >= INT_MAX)
print(pcall(table.unpack, {}, 1, 2147483646))
print(pcall(table.unpack, {1}, 1, 9223372036854775807))
-- checkinteger failures on e
print(pcall(table.unpack, {1, 2}, 1, 2.5))
print(pcall(table.unpack, {1, 2}, 1, "x"))
-- string coercion of i/e
print(table.unpack(u, "2", "3"))
-- string duck (no checktab): #s = 5; geti -> __index chain -> nil elements
print(pcall(table.unpack, "hello"))
-- number first arg: luaL_len raises typeerror "get length of"
print(pcall(table.unpack, 42))
-- duck: __index function + __len
local d = setmetatable({}, {
  __index = function(_, k) return k * 100 end,
  __len = function() return 3 end,
})
print(table.unpack(d))
-- duck: __index chain TABLE hit
local d2 = setmetatable({}, {__index = {[1] = "a"}, __len = function() return 1 end})
print(table.unpack(d2))
-- __len returning float: LUA_FLOORN2I defaults to F2Ieq -> non-integral
-- floats are rejected ("object length is not an integer")
local d3 = setmetatable({}, {__index = function(_, k) return k end, __len = function() return 2.7 end})
print(pcall(table.unpack, d3))
-- integral float __len passes (F2Ieq accepts exact values)
local d3b = setmetatable({}, {__index = function(_, k) return k end, __len = function() return 2.0 end})
print(table.unpack(d3b))
-- numeric-string __len coerces (luaV_tointeger l_strton); partial strings fail
local d6 = setmetatable({}, {__index = function(_, k) return k end, __len = function() return "3" end})
print(table.unpack(d6))
local d7 = setmetatable({}, {__index = function() end, __len = function() return "3x" end})
print(pcall(table.unpack, d7))
-- __len returning non-integer-representable: "object length is not an integer"
local d4 = setmetatable({}, {__index = function() end, __len = function() return "x" end})
print(pcall(table.unpack, d4))
-- __len returning out-of-range float
local d5 = setmetatable({}, {__index = function() end, __len = function() return 1e300 end})
print(pcall(table.unpack, d5))
-- e beyond i with float-integral e
print(table.unpack(u, 1, 3.0))
-- negative i with positive e
print(select("#", table.unpack(u, -2)))
-- unpack result feeding print: multi-value expansion in a call
local function f3(a, b, c) return a, b, c end
print(f3(table.unpack(u)))