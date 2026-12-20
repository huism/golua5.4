-- p03_metatable_oo.lua — CLI-003 corpus: object orientation via metatables.
-- Exercises: __index method chains, explicit subclass metamethod wiring
-- (metamethod lookup does NOT follow the metatable's __index chain —
-- verified against official 5.4.9, probe 2026-12-20), __tostring, __eq,
-- __lt used by table.sort, __add/__sub, rawget/rawset, method-call syntax.
-- Run: lua testdata/scripts/programs/p03_metatable_oo.lua
-- Deterministic differential corpus — exits 0.

local Vector = {}
Vector.__index = Vector

function Vector.new(x, y)
  return setmetatable({ x = x, y = y }, Vector)
end

function Vector.__add(a, b) return Vector.new(a.x + b.x, a.y + b.y) end
function Vector.__sub(a, b) return Vector.new(a.x - b.x, a.y - b.y) end
function Vector.__eq(a, b) return a.x == b.x and a.y == b.y end
function Vector.__lt(a, b) return a:mag2() < b:mag2() end
function Vector.__tostring(v) return string.format("(%d,%d)", v.x, v.y) end

function Vector:mag2()
  return self.x * self.x + self.y * self.y
end

function Vector:scaled(k)
  return Vector.new(self.x * k, self.y * k)
end

local a = Vector.new(3, 4)
local b = Vector.new(-1, 2)
print("a+b:", tostring(a + b))
print("a-b:", tostring(a - b))
print("mag2:", a:mag2())
print("scaled:", tostring(a:scaled(2)))
print("eq same:", a == Vector.new(3, 4))
print("eq a==b:", a == b)

-- __lt drives table.sort (magnitudes unique: 2 < 9 — a total order)
local vlist = { Vector.new(3, 0), Vector.new(1, 1) }
table.sort(vlist)
print("sorted by mag2:", tostring(vlist[1]), tostring(vlist[2]))

-- subclass: methods inherit through the __index chain; metamethods must
-- be wired explicitly (the chain does not carry them).
local Vec3 = setmetatable({}, { __index = Vector })
Vec3.__index = Vec3
Vec3.__add = Vector.__add
Vec3.__eq = Vector.__eq
Vec3.__tostring = Vector.__tostring

function Vec3.new(x, y, z)
  return setmetatable({ x = x, y = y, z = z }, Vec3)
end

function Vec3:max()
  local m = self.x
  if self.y > m then m = self.y end
  if self.z > m then m = self.z end
  return m
end

local v3 = Vec3.new(5, 2, 9)
print("v3 tostring:", tostring(v3))
print("v3 max:", v3:max())
print("v3+Vector:", tostring(v3 + Vector.new(1, 1)))

-- rawget/rawset bypass metamethods (plain field exchange)
local raw = Vector.new(1, 2)
rawset(raw, "x", 10)
print("rawset x:", raw.x)
print("rawget missing:", rawget(raw, "missing"))