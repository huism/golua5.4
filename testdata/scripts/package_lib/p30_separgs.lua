print(package.searchpath("sub.hello", "./?.lua", ".", "/"))
print(package.searchpath("sub.hello", "./sub/?.lua", ".", "/"))
print(package.searchpath("hello", "./sub/?.lua", 42))
