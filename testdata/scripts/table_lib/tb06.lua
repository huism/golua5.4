-- tb06: table.sort basics + error paths + duck typing (ltablib.c sort/auxsort)
-- n <= 100 keeps the official quicksort deterministic (rnd == 0 -> middle
-- pivot), so every permutation below is reproducible; large-array behavior
-- is property-asserted in tb07 instead.
-- default numeric sort (int)
local t = {3, 1, 2}
table.sort(t)
print(t[1], t[2], t[3])
-- default string sort (byte order)
local t2 = {"b", "a", "c"}
table.sort(t2)
print(t2[1], t2[2], t2[3])
-- mixed int/float (LTnum cross-variant)
local t3 = {2.5, 1, 1.5}
table.sort(t3)
print(t3[1], t3[2], t3[3])
-- equal-value variants keep their own order class
local t3b = {1.0, 1, 2.0, 2}
table.sort(t3b)
print(t3b[1], t3b[2], t3b[3], t3b[4])
-- negatives
local t4 = {-5, 0, 3, -2}
table.sort(t4)
print(t4[1], t4[2], t4[3], t4[4])
-- custom comparator (reverse)
local t5 = {1, 2, 3}
table.sort(t5, function(a, b) return a > b end)
print(t5[1], t5[2], t5[3])
-- default compare type errors
print(pcall(table.sort, {1, "a"}))
print(pcall(table.sort, {"a", 1}))
print(pcall(table.sort, {nil, 1}))
-- single element: no comparisons at all (even incomparable kinds)
print(pcall(table.sort, {{}}))
print(select("#", table.sort({{}})))
-- comparator type check
print(pcall(table.sort, {1, 2, 3}, "x"))
print(pcall(table.sort, {1, 2, 3}, 42))
print(pcall(table.sort, {1, 2, 3}, {}))
-- nil comparator -> default
local t6 = {2, 1}
table.sort(t6, nil)
print(t6[1], t6[2])
-- empty and single tables
local t7 = {}
print(select("#", table.sort(t7)), #t7)
local t8 = {5}
table.sort(t8)
print(t8[1])
-- non-table / nil
print(pcall(table.sort, 42))
print(pcall(table.sort, nil))
print(pcall(table.sort, "str"))
-- extra args beyond 2 are dropped (lua_settop(L, 2))
local t9 = {2, 1}
table.sort(t9, function(a, b) return a < b end, "extra", 123)
print(t9[1], t9[2])
-- element __lt metamethod (default compare via lua_compare OPLT)
local function mk(v)
  return setmetatable({v = v}, {__lt = function(a, b) return a.v < b.v end})
end
local t10 = {mk(3), mk(1), mk(2)}
table.sort(t10)
print(t10[1].v, t10[2].v, t10[3].v)
-- mixed __lt object + plain number: __lt receives the RAW elements
-- (official findBinTM: p1's metatable first, then p2's) — the metamethod
-- must cope with non-mk operands
local function val(x)
  if type(x) == "table" then return x.v end
  return x
end
local function mk2(v)
  return setmetatable({v = v}, {__lt = function(a, b) return val(a) < val(b) end})
end
local t11 = {mk2(2), 1}
table.sort(t11)
print(t11[1] == 1, t11[2].v)
local t11b = {1, mk2(2)}
table.sort(t11b)
print(t11b[1] == 1, t11b[2].v)
-- __len duck sort: geti/seti through metamethods, length through __len
local src = {3, 1, 2}
local writes = 0
local d = setmetatable({}, {
  __index = function(_, k) return src[k] end,
  __newindex = function(_, k, v) writes = writes + 1; src[k] = v end,
  __len = function() return 3 end,
})
table.sort(d)
print(src[1], src[2], src[3], writes > 0)
-- always-true comparator: n <= 3 never reaches partition (auxsort returns
-- after the median placement at up-lo == 2), so the "invalid order function"
-- guard only fires for n >= 4; n == 2 is a single swap. The n=3 result pins
-- the median-placement permutation itself.
local t11a = {1, 2, 3}
print(pcall(table.sort, t11a, function(a, b) return true end), t11a[1], t11a[2], t11a[3])
print(pcall(table.sort, {1, 2, 3, 4}, function(a, b) return true end))
print(pcall(table.sort, {5, 4, 3, 2, 1}, function(a, b) return true end))
local t12 = {2, 1}
print(pcall(table.sort, t12, function(a, b) return true end), t12[1], t12[2])
-- truthy non-boolean (0 is truthy in Lua): same partition guard path
print(pcall(table.sort, {1, 2, 3, 4}, function(a, b) return 0 end))
-- always-false comparator (nil): no swaps, order preserved
local t13 = {3, 1, 2}
table.sort(t13, function(a, b) return nil end)
print(t13[1], t13[2], t13[3])
-- comparator that errors: propagates with its own decoration
print(pcall(table.sort, {3, 1, 2}, function(a, b) error("boom") end))
-- yield inside comparator: sort_comp uses lua_call (callnoyield) -> boundary
local co = coroutine.create(function()
  table.sort({3, 1, 2}, function(a, b)
    coroutine.yield()
    return a < b
  end)
end)
print(coroutine.resume(co))
-- holes / border length (#t on {[1]=3,[3]=1}): sort may hit the nil hole
-- (compare number with nil) depending on the border value -> pcall guard
local t14 = {[1] = 3, [3] = 1}
print(#t14)
print(pcall(table.sort, t14))
print(t14[1], t14[2], t14[3], #t14)
-- negative and zero keys stay out of #t
local t15 = {[0] = 9, [-1] = 8, [1] = 2, [2] = 1}
print(#t15)
table.sort(t15)
print(t15[1], t15[2], t15[-1], t15[0])
-- sort returns zero values
print(select("#", table.sort({2, 1})))