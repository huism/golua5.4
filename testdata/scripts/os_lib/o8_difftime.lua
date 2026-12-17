print(os.difftime(100, 50))
print(os.difftime(1700000000, 1699999999))
print(type(os.difftime(100, 50)))
print(pcall(os.difftime, 100))            -- missing arg 2
print(pcall(os.difftime, "x", 50))
print(pcall(os.difftime, 1.5, 50))
