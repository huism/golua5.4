-- parse error from load() inside xpcall (errfunc = custom handler)
local ok, r = xpcall(function()
  local f, e = load("x =")
  print("e:", e)
  return "after"
end, function(e) return "HANDLED:" .. tostring(e) end)
print("ok:", ok, "r:", r)
-- runtime error raised inside load's reader, inside xpcall
local ok2, r2 = xpcall(function()
  local f, e = load(function() error("boom") end)
  print("e2:", e)
  return "after2"
end, function(e) return "HANDLED2:" .. tostring(e) end)
print("ok2:", ok2, "r2:", r2)
