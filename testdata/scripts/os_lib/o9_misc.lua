print(os.getenv("PATH") ~= nil)
print(os.getenv("DEFINITELY_NOT_SET_XYZ"))
print(pcall(os.getenv, 42))
-- remove/rename on real files
local f = io.open("rmtest.txt", "w"); f:write("x"); f:close()
print(os.remove("rmtest.txt"))
print(os.remove("rmtest.txt"))          -- already gone
print(pcall(os.remove, "nonexistent_zzz"))
-- rename
local g = io.open("rn_a.txt", "w"); g:write("y"); g:close()
print(os.rename("rn_a.txt", "rn_b.txt"))
print(io.open("rn_b.txt") ~= nil)
print(pcall(os.rename, "rn_b.txt", "no_such_dir/z.txt"))
-- tmpname shape
local n = os.tmpname()
print(type(n), n:match("^/tmp/lua") ~= nil or n:match("lua") ~= nil)
print(os.remove(n))
-- clock type
print(type(os.clock()))
-- execute status shape (no output capture — child inherits stdout)
print(os.execute("true"))
print(os.execute("false"))
print(os.execute("exit 3"))
print(os.execute())            -- NULL cmd -> shell available?
