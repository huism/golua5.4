-- p08_goto.lua — CLI-003 corpus: goto/labels + the continue idiom.
-- Exercises: the continue idiom (label at the end of a block), breaking
-- out of nested loops, a forward jump over statements inside a do-block,
-- a bounded backward retry loop, the idiom inside a generic for. (Goto
-- into the scope of a local is a compile error — that shape lives in
-- parser_diff, not here.)
-- Run: lua testdata/scripts/programs/p08_goto.lua
-- Deterministic differential corpus — exits 0.

-- continue idiom: sum the multiples of 3 in 1..20
local sum3 = 0
for i = 1, 20 do
  if i % 3 ~= 0 then
    goto continue
  end
  sum3 = sum3 + i
  ::continue::
end
print("sum of multiples of 3:", sum3)

-- break out of nested loops via a label
local found = "none"
for i = 1, 100 do
  for j = 1, 100 do
    if i * j == 77 then
      found = string.format("i=%d j=%d", i, j)
      goto found_label
    end
  end
end
::found_label::
print("77 =", found)

-- forward jump over statements inside a do-block (no local in between)
do
  local mode = "fast"
  if mode == "fast" then
    goto fast_path
  end
  print("not taken")
  ::fast_path::
  print("fast path taken")
end

-- bounded backward retry loop
local attempts = 0
local value
::retry::
attempts = attempts + 1
value = attempts * attempts
if value < 50 then
  goto retry
end
print("attempts:", attempts, "value:", value)

-- the continue idiom inside a generic for
local evens = {}
for _, v in ipairs({ 1, 2, 3, 4, 5, 6 }) do
  if v % 2 == 1 then
    goto next_item
  end
  evens[#evens + 1] = v
  ::next_item::
end
print("evens:", table.concat(evens, ","))