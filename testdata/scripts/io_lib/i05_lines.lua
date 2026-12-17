-- lines: generic-for protocol (io.lines file = 4 results w/ tbc; f:lines = 1)
for line in io.lines("data.txt") do io.write(line, "|") end
print()
local f = io.open("data.txt")
for line in f:lines() do io.write(line, ";") end
print()
f:close()
-- explicit 4-result protocol + close-on-exhaustion
local it, st, ctrl, fh = io.lines("two.txt")
print(it ~= nil, st == nil, ctrl == nil, fh ~= nil, io.type(fh))
print(it())
print(it())
print(it())
print(io.type(fh))
-- errors
print(pcall(io.lines, "no_such_file.txt"))
local g = io.open("data.txt") g:close()
print(pcall(function() for l in g:lines() do end end))
print(pcall(io.lines, 42))
