x = 7
print(load("return x")())
print(load("return x", "=(load)", "t", {x = 42})())
