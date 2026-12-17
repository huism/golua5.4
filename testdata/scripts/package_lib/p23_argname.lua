print(pcall(package.loadlib, 42, "x"))
print(pcall(package.searchpath, 42, "x"))
print(pcall(package.loadlib, "./x.so"))
print(pcall(require))
print(pcall(require, 42, "extra"))
-- searchpath with bad path type
print(pcall(package.searchpath, "x", 42))
