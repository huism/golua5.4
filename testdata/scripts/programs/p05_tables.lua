-- p05_tables.lua — CLI-003 corpus: table library + sequence operations.
-- Exercises: sort (total orders only — no ties), unpack/pack, move,
-- insert/remove, concat with ranges, nested constructors, mixed array/hash
-- constructors, direct field access. No # on holes (boundary semantics are
-- layout-dependent) and no pairs-order-dependent output (the corpus rule).
-- Run: lua testdata/scripts/programs/p05_tables.lua
-- Deterministic differential corpus — exits 0.

-- sort by unique keys (a total order — the outcome is algorithm-independent)
local names = { "delta", "alpha", "charlie", "bravo", "echo" }
table.sort(names)
print("sorted names:", table.concat(names, ","))

-- sort records by a comparator on unique fields
local recs = { { n = "z", v = 3 }, { n = "a", v = 1 }, { n = "m", v = 2 } }
table.sort(recs, function(x, y) return x.v < y.v end)
for _, r in ipairs(recs) do
  print("rec:", r.n, r.v)
end

-- pack/unpack: the .n field carries the true length
local t = table.pack("a", "b", "c")
print("pack n:", t.n)
print("unpack:", table.unpack(t, 1, t.n))

-- insert/remove sequence ops
local st = { 1, 2, 3 }
table.insert(st, 9)      -- append
table.insert(st, 2, 99)  -- insert at position 2
print("after inserts:", table.concat(st, ","))
table.remove(st)         -- remove last
table.remove(st, 1)      -- remove first
print("after removes:", table.concat(st, ","))

-- move: copy a range into another table (no holes involved)
local src = { 10, 20, 30, 40, 50 }
local dst = {}
table.move(src, 2, 4, 1, dst)
print("moved:", table.concat(dst, "-"))
print("src intact:", table.concat(src, "-"))

-- nested constructors + direct field access
local grid = { { 1, 2 }, { 3, 4 } }
print("grid:", grid[1][1], grid[1][2], grid[2][1], grid[2][2])

-- mixed constructor: positional items keep sequence indices (1, 2, 3),
-- the named field is a hash entry — direct access only
local mixed = { "first", "second", key = "k", 10 }
print("mixed:", mixed[1], mixed[2], mixed[3], mixed.key)

-- manual max/min over a sequence
local vals = { 5, 2, 8, 1, 9 }
local maxv, minv = vals[1], vals[1]
for i = 2, #vals do
  if vals[i] > maxv then maxv = vals[i] end
  if vals[i] < minv then minv = vals[i] end
end
print("max/min:", maxv, minv)

-- concat with an index range
print("range concat:", table.concat(vals, "+", 2, 4))