-- zz9: error branches the battery does not reach: lines-on-directory read
-- error (msgString), iterator on a closed file, flush after closing the
-- default output, read size coercion arms, MAXARGLINE arms. Pointer-free
-- (differential-comparable: no function/userdata values printed).
-- a) io.lines on a directory: open succeeds, first read EISDIRs
local ok, err = pcall(function() for l in io.lines("adir") do end end)
print(ok, err)
-- b) iterator captured before close, called after
local f = io.open("data.txt")
local it = f:lines()
f:close()
print(pcall(it))
-- c) close the default output, then io.flush
io.output("wo7.txt")
io.close()
print(pcall(io.flush))
io.output(io.stdout)
-- d) read size coercion: float without integer representation
local g = io.open("nums.txt")
print(pcall(g.read, g, 2.5))
-- e) a numeric string is a format, not a size (g_read's LUA_TNUMBER gate)
print(pcall(g.read, g, "3"))
-- f) 'a' format reads the rest
print(pcall(g.read, g, "abc"))
g:close()
-- g) 4-result protocol shape (no pointer values)
local it2, st2, ctrl2, fh2 = io.lines("data.txt", "l", "l", "l", "l", "l",
  "l", "l", "l", "l", "l", "l", "l", "l", "l", "l", "l", "l", "l", "l",
  "l", "l", "l", "l", "l", "l")
print(type(it2), st2, ctrl2, io.type(fh2))
fh2:close()
-- h) MAXARGLINE exceeded: 251 formats -> argerror at 252
local forms = {}
for i = 1, 251 do forms[i] = "l" end
print(pcall(function() io.lines("data.txt", table.unpack(forms)) end))
