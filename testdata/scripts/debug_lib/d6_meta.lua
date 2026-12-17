local t = setmetatable({}, {__tostring = function() return "mt" end})
print(type(debug.getmetatable(t)), debug.getmetatable(t).__tostring ~= nil)
print(debug.getmetatable(42))
print(type(debug.getmetatable("str")))          -- string metatable is a table
print(debug.getmetatable("str").__index ~= nil) -- string lib installs __index
local r = debug.getregistry()
print(type(r), r == debug.getregistry())
local t2 = {}
debug.setmetatable(t2, {tag = "T"})
print(getmetatable(t2).tag)
