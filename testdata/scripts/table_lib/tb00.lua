-- tb00: registration sanity (harness-safe: no math.*, no reference prints)
print(type(table))
print(table.concat ~= nil, table.insert ~= nil, table.pack ~= nil)
print(table.unpack ~= nil, table.remove ~= nil, table.move ~= nil, table.sort ~= nil)
-- getmetatable(table library) is nil in the official (no metatable installed)
print(getmetatable(table))
-- the library is a plain table: rawget surface
print(rawget(table, "sort") ~= nil)