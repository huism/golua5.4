print(debug.gethook())
local events = {}
debug.sethook(function(event, line)
  events[#events+1] = event .. (line and (":" .. line) or "")
  if event == "line" and line > 4 then
    debug.sethook()
  end
end, "cr", 10)
local function loopfn()
  local s = 0
  for i = 1, 3 do s = s + i end
  return s
end
loopfn()
debug.sethook()
print(#events > 0)
print(debug.gethook())
