local t = 1700000000
local specs = "aAbBcCdDeFgGhHIjmMnprRStTuUVwWxXyYzZ"
for i = 1, #specs do
  local s = specs:sub(i,i)
  io.write("%"..s, " => [", os.date("!%"..s, t), "]\n")
end
io.write("%% => [", os.date("!%%", t), "]\n")
