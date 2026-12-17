table.remove(package.searchers, 1)
package.searchers[#package.searchers+1] = function(name)
  return function(n, data) return "custom:" .. n .. ":" .. data end, "DATA"
end
print(require("foo"))
