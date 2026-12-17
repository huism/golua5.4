-- default input = stdin (fed by the capture driver's pipe)
print(io.read())
print(io.read("l"))
print(io.read())
print(io.read() == nil)
for l in io.lines() do io.write(l, "!") end
print()
print(io.type(io.input()))
