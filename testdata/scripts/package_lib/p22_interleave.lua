-- does the official drain the reader before reporting a parse error?
local i = 0
local f, e = load(function()
  i = i + 1
  print("call", i)
  if i == 1 then return "x = =" end
  return "return 1"
end)
print("f:", f, "e:", e, "i:", i)
-- valid first chunk, reader errors on second call
local j = 0
local f2, e2 = load(function()
  j = j + 1
  if j == 1 then return "return 42" end
  error("late")
end)
print("f2:", f2, "e2:", e2, "j:", j)
