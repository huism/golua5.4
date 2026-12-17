-- read/write mode mismatches + lines with format args + method-table identity
local f = io.open("wo6.txt", "w")
print(pcall(f.read, f, "l"))
f:close()
local g = io.open("data.txt", "r")
print(pcall(g.write, g, "x"))
g:close()
for a, b in io.lines("nums2.txt", "n", "n") do
  io.write(tostring(a), "/", tostring(b), " ")
end
print()
local h = io.open("nums.txt")
for a in h:lines("n") do io.write(tostring(a), ",") end
print()
h:close()
local k = io.open("data.txt")
local mt = getmetatable(k)
print(mt.__index.read == mt.__index.read, type(mt.__index), type(k.read))
k:close()
