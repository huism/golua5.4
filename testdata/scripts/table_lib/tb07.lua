-- tb07: sort stability pins + comparator-call fingerprint + large-array
-- properties. The official quicksort is UNSTABLE; for n <= 100 it is fully
-- deterministic (rnd == 0 -> middle pivot, no l_randomizePivot), so the
-- exact permutations below pin the algorithm's observable output. For
-- n > 100 the official may randomize pivots on imbalance (clock()+time()
-- nondeterminism) -> property assertions only (sortedness + multiset sum).
-- LCG without math.* (harness-safe): seed * 1103515245 + 12345 mod 2^31
local function lcg(seed)
  local s = seed
  return function()
    s = (s * 1103515245 + 12345) % 2147483648
    return s
  end
end
local function join(t, n)
  local s = ""
  for i = 1, n do
    if i > 1 then s = s .. " " end
    s = s .. tostring(t[i])
  end
  return s
end
-- (1) all-equal keys, ascending comparator: pins the unstable permutation
-- (join the .v field — printing the record tables themselves would render
-- address-based references, which are not comparable across runs)
local n1 = 12
local ts = {}
for i = 1, n1 do
  ts[i] = {k = 1, v = string.char(96 + i)} -- "a".."l"
end
table.sort(ts, function(a, b) return a.k < b.k end)
local s1 = ""
for i = 1, n1 do
  if i > 1 then s1 = s1 .. " " end
  s1 = s1 .. ts[i].v
end
print(s1)
-- (2) all-equal keys, descending comparator
local ts2 = {}
for i = 1, n1 do
  ts2[i] = {k = 1, v = string.char(96 + i)}
end
table.sort(ts2, function(a, b) return a.k > b.k end)
local s2 = ""
for i = 1, n1 do
  if i > 1 then s2 = s2 .. " " end
  s2 = s2 .. ts2[i].v
end
print(s2)
-- (3) partially equal keys (k = i % 3), ascending
local ts3 = {}
for i = 1, n1 do
  ts3[i] = {k = i % 3, v = string.char(96 + i)}
end
table.sort(ts3, function(a, b) return a.k < b.k end)
local s3 = ""
for i = 1, n1 do
  if i > 1 then s3 = s3 .. " " end
  s3 = s3 .. ts3[i].k .. ts3[i].v
end
print(s3)
-- (4) already-sorted and reverse-sorted inputs, plain numeric default
local up = {1, 2, 3, 4, 5, 6, 7, 8}
table.sort(up)
print(join(up, 8))
local rev = {8, 7, 6, 5, 4, 3, 2, 1}
table.sort(rev)
print(join(rev, 8))
-- (5) comparator-call fingerprint: exact sequence for n = 8 all-equal
local log = {}
local ts5 = {}
for i = 1, 8 do
  ts5[i] = {k = 1, v = i}
end
table.sort(ts5, function(a, b)
  log[#log + 1] = a.v .. "," .. b.v
  return a.k < b.k
end)
print(#log)
local s5 = ""
for i = 1, #log do
  if i > 1 then s5 = s5 .. ";" end
  s5 = s5 .. log[i]
end
print(s5)
-- (6) equal strings, default compare (byte order; equal elements reorder)
local t6 = {"c", "a", "b", "a", "c"}
table.sort(t6)
print(join(t6, 5))
-- (7) n = 100 LCG: boundary of RANLIMIT (intervals < 100 -> middle pivot
-- always; the whole recursion stays deterministic) -> pin exact order
local t7 = {}
local rnd7 = lcg(42)
for i = 1, 100 do t7[i] = rnd7() % 1000 end
table.sort(t7)
print(join(t7, 100))
-- (8) n = 200 LCG: property assertions only (official may randomize on
-- imbalance; sortedness + multiset sum are run-invariant)
local t8 = {}
local rnd8 = lcg(7)
local sum = 0
for i = 1, 200 do
  t8[i] = rnd8() % 1000
  sum = sum + t8[i]
end
table.sort(t8)
local ok = true
for i = 2, 200 do
  if t8[i - 1] > t8[i] then ok = false end
end
local sum2 = 0
for i = 1, 200 do sum2 = sum2 + t8[i] end
print(ok, sum == sum2)
-- (9) n = 300 LCG, custom comparator on k % 7 buckets: sortedness by bucket
local t9 = {}
local rnd9 = lcg(99)
for i = 1, 300 do t9[i] = {k = rnd9() % 7, v = i} end
table.sort(t9, function(a, b) return a.k < b.k end)
local ok9 = true
for i = 2, 300 do
  if t9[i - 1].k > t9[i].k then ok9 = false end
end
print(ok9)
-- (10) stability of equal-element ID sets under a stable-by-construction
-- comparator is NOT assumed: equal keys may reorder; assert only the key
-- multiset (sum of k) for n = 150 with duplicates
local t10 = {}
local rnd10 = lcg(5)
local ksum = 0
for i = 1, 150 do
  t10[i] = {k = rnd10() % 5, v = i}
  ksum = ksum + t10[i].k
end
table.sort(t10, function(a, b) return a.k < b.k end)
local ksum2 = 0
for i = 1, 150 do ksum2 = ksum2 + t10[i].k end
local ok10 = true
for i = 2, 150 do
  if t10[i - 1].k > t10[i].k then ok10 = false end
end
print(ok10, ksum == ksum2)
-- (11) two runs of the same n = 200 sort produce the same multiset sum
-- (self-consistency of the property probe)
local t11 = {}
local rnd11 = lcg(13)
for i = 1, 200 do t11[i] = rnd11() % 97 end
table.sort(t11)
local s11 = 0
for i = 1, 200 do s11 = s11 + t11[i] end
print(s11)