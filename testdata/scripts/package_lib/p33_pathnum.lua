package.path = 42
print(pcall(require, "x"))
print(package.path)
