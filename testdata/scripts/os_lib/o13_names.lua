-- correct pcall form: function + args separate
print(pcall(os.setlocale, "C", "bogus"))
print(pcall(os.setlocale, 42))
print(pcall(os.date, "!%Q", 1700000000))
print(pcall(os.time, 42))
print(pcall(os.time, {year="x", month=1, day=1}))
print(pcall(os.difftime, "x", 50))
print(pcall(os.getenv, true))
print(pcall(os.remove, true))
print(pcall(os.rename, "a"))          -- missing arg 2
print(pcall(os.execute, true))
-- tmpname shape (deterministic): the official's mkstemp suffix is random, so
-- pin type + "lua" containment instead of the exact name (registered shape
-- deviation; the Windows tmpnam arm carries no "lua" either way); o9 pins
-- the prefix shape + the removal result.
local ok, n = pcall(os.tmpname)
print(ok, type(n), n:match("lua") ~= nil)
os.remove(n)