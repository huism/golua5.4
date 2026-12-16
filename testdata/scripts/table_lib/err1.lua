-- err1: STD-003 error-propagation battery — argument-check arms + seam
-- failures through metamethods. Captured from the official 5.4.9 FIRST.
local function boom(s) return function() error(s) end end
local side = {[1]=7,[2]=8,[3]=9}

-- (A) argument-check arms (C-frame errors -> bare messages)
print(pcall(table.insert, {}, "x", 1))
print(pcall(table.insert, {}, {}, 1))
print(pcall(table.insert, {}, 2.5, 1))
print(pcall(table.move))
print(pcall(table.move, {}))
print(pcall(table.move, {}, 1))
print(pcall(table.move, {}, "x", 1, 1))
print(pcall(table.move, {}, 1, true, 1))
print(pcall(table.move, {}, 1, 1, {}))
print(pcall(table.concat, {1,2}, "-", "x", 2))
print(pcall(table.concat, {1,2}, "-", 1, true))
print(pcall(table.unpack, {1}, "x"))
print(pcall(table.unpack, {1}, 1, {}))

-- (B) seam failures through metamethods (Lua frames -> decorated)
print(pcall(table.concat, setmetatable({}, {__index = boom("idxC"), __len = function() return 2 end}), ","))
print(pcall(table.insert, setmetatable({}, {__index = boom("idxI"), __newindex = function() end, __len = function() return 2 end}), 1, 9))
print(pcall(table.insert, setmetatable({}, {__index = function(_,k) return side[k] end, __newindex = boom("nwI"), __len = function() return 2 end}), 1, 9))
print(pcall(table.insert, setmetatable({}, {__index = function() end, __newindex = boom("nwI2"), __len = function() return 0 end}), 9))
print(pcall(table.remove, setmetatable({}, {__index = boom("idxR"), __newindex = function() end, __len = function() return 1 end})))
print(pcall(table.remove, setmetatable({[1]=1}, {__index = function(_,k) if k==1 then return 1 end error("idxR2") end, __newindex = function() end, __len = function() return 2 end}), 1))
print(pcall(table.remove, setmetatable({}, {__index = function(_,k) return side[k] end, __newindex = boom("nwR"), __len = function() return 2 end}), 1))
print(pcall(table.remove, setmetatable({}, {__index = function(_,k) return side[k] end, __newindex = boom("nwR2"), __len = function() return 1 end})))
print(pcall(table.move, {1,2,3}, 1, 3, 2, setmetatable({}, {__eq = boom("eqM"), __index = function(_,k) return side[k] end, __newindex = function() end, __len = function() return 3 end})))
print(pcall(table.move, setmetatable({}, {__index = boom("idxM"), __len = function() return 3 end}), 1, 2, 1, {4,5,6}))
print(pcall(table.move, {1,2,3}, 1, 2, 1, setmetatable({}, {__newindex = boom("nwM"), __index = function() end})))
local dup = setmetatable({}, {__index = function(_,k) return side[k] end, __newindex = boom("nwM2"), __len = function() return 3 end})
print(pcall(table.move, dup, 1, 3, 2))
print(pcall(table.sort, setmetatable({}, {__index = boom("idxS"), __len = function() return 3 end})))
print(pcall(table.sort, setmetatable({}, {__index = function(_,k) return ({[1]=2,[2]=3,[3]=1})[k] end, __newindex = boom("nwS"), __len = function() return 3 end})))
print(pcall(table.sort, {3,1,2}, function(a,b) error("cmpS") end))
print(pcall(table.sort, setmetatable({}, {__index = function(_,k) if k == 3 then error("idxS3") end; return ({[1]=1,[2]=2,[3]=3,[4]=4})[k] end, __newindex = function() end, __len = function() return 4 end})))
print(pcall(table.sort, setmetatable({}, {__index = function(_,k) return ({[1]=1,[2]=4,[3]=3,[4]=2})[k] end, __newindex = boom("nwS2"), __len = function() return 4 end})))
print(pcall(table.unpack, setmetatable({}, {__len = boom("lenU")})))
print(pcall(table.unpack, setmetatable({}, {__index = function(_,k) if k == 2 then error("idxU") end; return ({[1]=5})[k] end, __len = function() return 2 end})))

-- (C) funcName's registered-name arm: a Lua caller frame sits directly
-- above the native (the pcall wrapper keeps the chunk alive; the official
-- ar.name shape for C natives called from Lua).
print(pcall(function() table.sort(42) end))
print(pcall(function() table.insert({}, "x", 1) end))
print(pcall(function() table.move({}, 1) end))
print(pcall(function() table.unpack({1}, "x") end))
print(pcall(function() table.concat({1,2}, "-", "x") end))

-- (D) move on strings: checktab's flags differ from the length readers'.
print(pcall(table.move, "hello", 1, 1, 1))
print(pcall(function() local r = table.move("hello", 1, 1, 1, {}) return type(r) end))
print(pcall(table.move, {}, 1, 1, 1, "hello"))

-- (E) unpack loop-site read failure (e=3: the loop reads key 2 before the
-- final-element read).
print(pcall(table.unpack, setmetatable({}, {__index = function(_,k) if k == 2 then error("idxU2") end; return ({[1]=5,[3]=7})[k] end, __len = function() return 3 end})))
