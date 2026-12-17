package.preload.m = function() return {v = 1} end
local a = require("m")
print(a.v, type(a))
local b = require("m")
print(a == b)
print(package.loaded.m == a)
