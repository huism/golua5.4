package.path = "./sub/?.lua;./sub/?/init.lua;"
print(require("hello"))
print(require("dir.mod"))
print(package.loaded["dir.mod"] ~= nil)
