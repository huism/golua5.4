print(pcall(os.date, "!%Q", 1700000000))
print(pcall(os.date, "!%q", 1700000000))
print(pcall(os.date, "!%1", 1700000000))
print(pcall(os.date, "!", 1700000000))       -- empty after ! -> localtime, empty format
print(pcall(os.date, "!%z%z", 1700000000))
print(pcall(os.date, "%c", 2^62))            -- huge t
print(pcall(os.date, "%c", -2^62))
print(pcall(os.date, "%c", "notanumber"))
print(pcall(os.date, "%c", 1.5))             -- float t
