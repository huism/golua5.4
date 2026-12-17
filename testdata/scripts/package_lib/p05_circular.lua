package.preload.a = function()
  local b = require("b")
  return "a" .. b
end
package.preload.b = function()
  local a = require("a")
  return "b"
end
local ok, err = pcall(require, "a")
print(ok)
print(err)
