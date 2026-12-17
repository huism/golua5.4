package.preload.t = function() end
local r = require("t")
print(r, package.loaded.t == true)
package.preload.f = function() n = (n or 0) + 1; return false end
print(require("f"), require("f"), n)
print(package.loaded.f)
