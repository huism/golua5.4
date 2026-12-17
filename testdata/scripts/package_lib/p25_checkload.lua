package.path = "./?.lua;"
local ok, err = pcall(require, "fserr")
print(ok)
print(err)
