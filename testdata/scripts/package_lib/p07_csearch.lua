package.cpath = "./?.so;"
local ok, err = pcall(require, "cmod")
print(ok)
print(err)
