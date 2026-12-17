local t = 1700000000
local e = "EcECExEXEyEY"
for i = 1, #e, 2 do
  local s = e:sub(i,i+1)
  io.write("%"..s, " => [", os.date("!%"..s, t), "]\n")
end
local o = "OdOeOHOIOmOMOSOuOUOVOwOWOy"
for i = 1, #o, 2 do
  local s = o:sub(i,i+1)
  io.write("%"..s, " => [", os.date("!%"..s, t), "]\n")
end
