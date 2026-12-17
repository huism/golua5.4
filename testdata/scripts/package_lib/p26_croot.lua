package.cpath = "./emptydir/?.so;"
local ok, err = pcall(require, "a.b")
print(ok)
print(err)
