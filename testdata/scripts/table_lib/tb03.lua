-- tb03: table.remove battery (ltablib.c tremove)
-- append semantics: default pos = #t; returns the removed value (1 result)
local t = {1, 2, 3}
print(select("#", table.remove(t)), t[1], t[2], t[3], #t)
-- pos in the middle: shifts down
local t2 = {1, 2, 3}
print(table.remove(t2, 2), t2[1], t2[2], t2[3], #t2)
-- pos == size: no shift
local t3 = {1, 2, 3}
print(table.remove(t3, 3), t3[1], t3[2], #t3)
-- pos == size+1: allowed, returns nil (exactly one result), writes nil
local t4 = {1, 2}
print(select("#", table.remove(t4, 3)), table.remove(t4, 3) == nil, t4[1], t4[2], #t4)
-- empty table: returns exactly one result (nil); t[0] stays absent
local e0 = {}
print(select("#", table.remove(e0)), table.remove(e0) == nil, e0[0], next(e0) == nil)
-- pos > size+1: out of bounds
print(pcall(table.remove, {1, 2}, 4))
-- pos == 0 / negative: unsigned wrap -> out of bounds
print(pcall(table.remove, {1, 2}, 0))
print(pcall(table.remove, {1, 2}, -1))
-- empty table: size=0, pos=0; geti(0) -> nil; seti(0, nil) no-op
local e = {}
print(select("#", table.remove(e)), e[0], next(e) == nil)
-- non-empty: remove from size-1 table at pos=size -> nil? no: pos==size ok
local t5 = {7}
print(table.remove(t5), #t5)
-- string coercion
local t6 = {1, 2, 3}
print(table.remove(t6, "2"), #t6)
-- float pos
print(pcall(table.remove, {1}, 1.5))
-- exact-integral float pos
local t7 = {1, 2}
print(table.remove(t7, 2.0), #t7)
-- non-table
print(pcall(table.remove, 42))
print(pcall(table.remove))
-- remove with extra args (ignored? gettop not consulted)
local t8 = {1, 2, 3}
print(table.remove(t8, 1, "extra"), t8[1], t8[2], #t8)
-- duck typing: __len=2, __index gives elements, __newindex captures
local side = {}
local d = setmetatable({}, {
  __index = function(_, k)
    if k == 1 then return "a" elseif k == 2 then return "b" end
  end,
  __newindex = function(_, k, v) side[k] = tostring(v) end,
  __len = function() return 2 end,
})
print(table.remove(d))
-- type() disambiguates: side[2] is the STRING "nil" written through
-- __newindex (seti(pos, nil) still calls the metamethod); side[1] untouched
print(type(side[1]), type(side[2]), side[2], select("#", side[3]))
-- a TABLE with a partial metatable passes checktab directly (duck branch is
-- non-tables only): remove proceeds via __len=1, raw seti(pos, nil) no-op
local d2 = setmetatable({}, {__index = function() end, __len = function() return 1 end})
print(pcall(table.remove, d2))
-- nil value write at pos: seti(pos, nil) on a REAL table removes the key
local t9 = {1, 2, 3}
table.remove(t9, 2)
print(rawget(t9, 2), rawlen(t9), #t9)