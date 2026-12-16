-- m06: RNG deterministic battery
math.randomseed(1, 2)
for i = 1, 20 do print(string.format("%.17g", math.random())) end
math.randomseed(42, 123)
for i = 1, 10 do print(math.random(0)) end
math.randomseed(42, 123)
for i = 1, 10 do print(math.random(100)) end
math.randomseed(42, 123)
for i = 1, 10 do print(math.random(1, 10)) end
math.randomseed(42, 123)
for i = 1, 10 do print(math.random(-5, 3)) end
math.randomseed(7, 8)
local a = math.random()
math.randomseed(7, 8)
local b = math.random()
print(a == b)
print(math.randomseed(math.maxinteger, math.mininteger))
math.randomseed(math.maxinteger, math.mininteger)
print(math.random(0))
print(math.randomseed(0, 0))
math.randomseed(0, 0)
print(math.random(0))
math.randomseed(1, 2)
print(math.random())
math.randomseed(1, 2)
local ok, err = pcall(math.random, 1, 2, 3)
print(ok, err)
print(math.random())
math.randomseed(5, 6)
for i = 1, 5 do print(math.random(1, 6)) end
math.randomseed(11, 12)
print(math.random(0, 0))
print(math.randomseed(5))
print(math.random(100))
print(math.randomseed(5, nil))
print(math.random(100))
