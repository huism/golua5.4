-- open modes + error shapes (3-result fileresult)
local f = io.open("data.txt")
print(f ~= nil, io.type(f))
f:close()
for _, m in ipairs({"r", "w", "a", "r+", "w+", "a+", "rb", "r+b"}) do
  local g = io.open("wo.txt", m)
  print(m, g ~= nil)
  if g then g:close() end
end
print(pcall(io.open, "data.txt", "x"))
print(pcall(io.open, "data.txt", "rw"))
print(pcall(io.open, "data.txt", ""))
print(pcall(io.open, "data.txt", "rt"))
print(pcall(io.open, "data.txt", "bt"))
local ok, e1, e2, e3 = pcall(io.open, "no_such_file.txt")
print(ok, e1 == nil, e2, e3)
-- directory: fopen succeeds on Linux; first read errors
local d = io.open("adir", "r")
print(d ~= nil)
if d then
  print(d:read("l"))
  print(pcall(d.read, d, "a"))
  d:close()
end
