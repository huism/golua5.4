-- tb04: table.move battery (ltablib.c tmove)
local function show(t, lo, hi)
  local s = ""
  for i = lo, hi do
    if i > lo then s = s .. "," end
    s = s .. tostring(t[i])
  end
  return s
end
-- returns the destination table (identity check; never print the table)
local dst = {}
local src = {1, 2, 3, 4, 5}
local r = table.move(src, 2, 4, 1, dst)
print(r == dst, show(dst, 1, 3), #dst)
-- default destination (5th arg nil/absent -> same table)
local t1 = {1, 2, 3}
local r1 = table.move(t1, 1, 2, 1)
print(r1 == t1, show(t1, 1, 3))
-- reverse overlap (same table, f < t <= e): t[1..3] -> position 3
local t2 = {1, 2, 3, 4, 5}
table.move(t2, 1, 3, 3)
print(show(t2, 1, 5))
-- forward overlap (same table, t > e): t[1..3] -> position 6
local t3 = {1, 2, 3, 4, 5}
table.move(t3, 1, 3, 6)
print(show(t3, 1, 8))
-- forward (same table, t <= f): t[2..3] -> position 1
local t4 = {1, 2, 3}
table.move(t4, 2, 3, 1)
print(show(t4, 1, 3))
-- distinct tables: forward even when indices overlap
local a = {1, 2, 3}
local b = {}
local rb = table.move(a, 1, 3, 1, b)
print(rb == b, show(b, 1, 3), show(a, 1, 3))
-- __eq duck: distinct dst but __eq says equal -> REVERSE copy
local c = {1, 2, 3}
local d = {}
setmetatable(d, {__eq = function() return true end})
table.move(c, 1, 3, 2, d)
print(d[1], d[2], d[3], d[4])
-- empty interval (e < f): n = 0, no checks, no copy
local t5 = {1, 2, 3}
local r5 = table.move(t5, 3, 1, 1)
print(r5 == t5, show(t5, 1, 3))
-- error: f <= 0 and e >= MAX+f -> too many elements to move
print(pcall(table.move, {1}, 0, 9223372036854775807, 1))
print(pcall(table.move, {1}, -1, 9223372036854775806, 1))
-- f <= 0 but e < MAX+f -> no error (negative indices; elements are nil)
local t6 = {1, 2}
local r6 = table.move(t6, -5, -3, 10, {})
print(r6[10], r6[11], r6[12])
-- error: destination wrap around (n = 3; t = MAX > MAX-2)
print(pcall(table.move, {1, 2, 3}, 1, 3, 9223372036854775807))
-- boundary: t = MAX-n+1 = MAX-2 is allowed; keys land at the top integers
local big = 9223372036854775805
local src7 = {1, 2, 3}
local t7 = {}
table.move(src7, 1, 3, big, t7)
print(t7[big], t7[big + 1], t7[big + 2])
-- non-table src / dst
print(pcall(table.move, 42, 1, 2, 1))
print(pcall(table.move, {1}, 1, 2, 1, 42))
-- explicit nil destination -> same table (tt=1); identity via == (no table
-- printing: reference rendering is address-based and not comparable)
local t12 = {1}
local r12 = table.move(t12, 1, 2, 1, nil)
print(r12 == t12, t12[1], t12[2])
-- string coercion of f/e/t
local t8 = {1, 2, 3}
local r8 = table.move(t8, "1", "2", "10")
print(r8[10], r8[11])
-- move with duck __len source (checktab TAB_R passes for tables; geti raw)
-- move across tables where dst has __newindex function
local side = {}
local dst2 = setmetatable({}, {__newindex = function(_, k, v) side[k] = v end})
table.move({7, 8}, 1, 2, 5, dst2)
print(side[5], side[6])
-- n overflow guard: f = MIN, e = MAX? f > 0 fails; e < MAX+f? MAX < MAX+MIN
print(pcall(table.move, {1}, -9223372036854775807 - 1, 9223372036854775807, 1))