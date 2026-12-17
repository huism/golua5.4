local keys = {}
for k, v in pairs(debug) do keys[#keys+1] = k .. ":" .. type(v) end
table.sort(keys)
print(#keys)
print(table.concat(keys, "\n"))
print(debug.nosuchfield)
