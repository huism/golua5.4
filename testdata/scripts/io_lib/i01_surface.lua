-- io table surface + FILE* metatable shape + io.type + tostring normalization
local keys = {}
for k, v in pairs(io) do keys[#keys+1] = k .. ":" .. type(v) end
table.sort(keys)
print(table.concat(keys, " "))
local f = io.open("data.txt")
local mt = getmetatable(f)
print(mt ~= nil)
local mkeys = {}
for k in pairs(mt.__index) do mkeys[#mkeys+1] = k end
table.sort(mkeys)
print(table.concat(mkeys, ","))
print(mt.__gc ~= nil, mt.__close ~= nil, mt.__tostring ~= nil)
print(io.type(f), io.type("x"), io.type(nil), io.type(42))
f:close()
print(io.type(f))
local g = io.open("data.txt")
print((tostring(g):gsub("0x%x+", "PTR"):gsub("[0-9A-F]+", "PTR"))) -- chained: glibc 0x-hex, then the MSVC bare uppercase caliber (Lua patterns have no alternation)
g:close()
print(tostring(g))
