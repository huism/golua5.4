-- Lua caller (anonymous func) calling package.loadlib with bad arg
print(pcall(function() package.loadlib(42) end))
-- local alias
local ll = package.loadlib
print(pcall(ll, 42))
-- direct at top level (Lua caller = main chunk)
local ok, e = pcall(package.loadlib, 42)
print("top:", e)
-- table.insert for comparison
print(pcall(table.insert, 42, "x", "y"))
local ti = table.insert
print(pcall(ti, 42, "x", "y"))
