local ok, a, b = pcall(load, function() error("late", 0) end)
print("ok:", ok)
print("a:", a)
print("b:", b)
