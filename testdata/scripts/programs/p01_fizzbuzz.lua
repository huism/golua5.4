-- p01_fizzbuzz.lua — CLI-003 corpus: baseline control flow.
-- Exercises: numeric for, while, if/elseif/else, integer arithmetic (% //),
-- string.format-free concatenation, function definition/call, multiple
-- assignment swap, table constructor + table.concat.
-- Run: lua testdata/scripts/programs/p01_fizzbuzz.lua
-- Deterministic differential corpus — exits 0 (see programs_diff_test.go).

local function fizzbuzz(n)
  if n % 15 == 0 then
    return "FizzBuzz"
  elseif n % 3 == 0 then
    return "Fizz"
  elseif n % 5 == 0 then
    return "Buzz"
  else
    return tostring(n)
  end
end

local out = {}
for i = 1, 30 do
  out[i] = fizzbuzz(i)
end
print(table.concat(out, " "))

-- while-loop halving with integer division
local n, steps = 62, 0
while n > 0 do
  n = n // 2
  steps = steps + 1
end
print("halving steps:", steps)

-- multiple-assignment swap (single statement, no evaluation-order games)
local a, b = 3, 7
a, b = b, a
print("swap:", a, b)

-- numeric for with step and negative bound
local countdown = {}
for i = 3, 1, -1 do
  countdown[#countdown + 1] = i * i
end
print("squares descending:", table.concat(countdown, ","))