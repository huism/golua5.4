-- tb02: table.insert battery (ltablib.c tinsert)
local function show(t, n)
  local s = ""
  for i = 1, n do
    if i > 1 then s = s .. "," end
    s = s .. tostring(t[i])
  end
  return s
end
-- append (2-arg form): return count is 0
local t = {1, 2}
print(select("#", table.insert(t, 3)), show(t, 3), #t)
-- 3-arg form: insert at pos, shift up
local t2 = {1, 2, 3}
table.insert(t2, 2, "x")
print(show(t2, 4), #t2)
local t3 = {1, 2, 3}
table.insert(t3, 1, "y")
print(show(t3, 4), #t3)
-- pos == #t is allowed (pos-1 < e)
local t4 = {1, 2}
table.insert(t4, 2, "z")
print(show(t4, 3))
-- the bound is [1, #t+1]: e = #t + 1 ("first empty element"), so pos = #t+1
-- appends via the 3-arg form; pos = #t+2 is out of bounds
local t4b = {1, 2, 3}
print(pcall(table.insert, t4b, 4, "x"), show(t4b, 4))
print(pcall(table.insert, {1, 2}, 3, "x"))
-- pos == 0 / negative -> unsigned wrap -> out of bounds (bound is #t+1 = 3)
print(pcall(table.insert, {1, 2}, 0, "x"))
print(pcall(table.insert, {1, 2}, -1, "x"))
-- string coercion of pos
local t5 = {1, 2}
table.insert(t5, "2", "x")
print(show(t5, 3))
-- float pos: no integer representation
print(pcall(table.insert, {1}, 2.5, "x"))
-- exact-integral float pos works
local t6 = {1, 2}
table.insert(t6, 2.0, "x")
print(show(t6, 3))
-- wrong arg counts: bare message
print(pcall(table.insert, {1}))
print(pcall(table.insert))
print(pcall(table.insert, {1}, 1, "a", "b"))
-- non-table
print(pcall(table.insert, 42, 1))
print(pcall(table.insert, nil, 1))
-- duck typing: __index/__newindex/__len (all three; TAB_RW|TAB_L)
-- e = __len + 1 = 4; pos = 2; shift i=4..3: seti(4, geti(3)=nil),
-- seti(3, geti(2)="b"); final seti(2, "X") — writes visible through
-- __newindex only (the table itself stays empty)
local side = {}
local d = setmetatable({}, {
  __index = function(_, k)
    if k == 1 then return "a" elseif k == 2 then return "b" end
  end,
  __newindex = function(_, k, v) side[k] = v end,
  __len = function() return 3 end,
})
table.insert(d, 2, "X")
print(side[2], side[3], side[1] == nil, side[4] == nil, next(d) == nil)
-- a TABLE with any metatable passes checktab directly (the duck branch only
-- fires for non-tables): insert proceeds via __len=1, raw seti stores
local d2 = setmetatable({}, {__index = function() end, __len = function() return 1 end})
print(pcall(table.insert, d2, 1, "x"), #d2, d2[1])
-- non-table function WITH metatable (checktab duck): function can't get mt
-- from Lua (setmetatable is table-only) -> checktype error
local f = setmetatable({}, {}) -- plain control
print(pcall(table.insert, print, 1))
-- insert into a table with string keys mixed
local t7 = {1, 2, k = 9}
table.insert(t7, 3, "x")
print(show(t7, 3), t7.k, #t7)
-- float elements around insert
local t8 = {1.5}
table.insert(t8, 1, 2)
print(t8[1], t8[2])
-- empty table insert at pos 1: e = #t + 1 = 1, so pos=1 IS in bounds (append)
print(pcall(table.insert, {}, 1, "x"))
-- append to empty table works (2-arg form: pos = e+1 = 1)
local t9 = {}
table.insert(t9, "x")
print(#t9, t9[1])