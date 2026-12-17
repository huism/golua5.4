local i = 0
local f, e = load(function()
  i = i + 1
  if i == 1 then return "return " end
  if i == 2 then return 42 end
end)
print(f ~= nil)
print(f and f())
