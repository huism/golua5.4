print(pcall(os.date, "!%Qxy", 1700000000))   -- invalid mid-format
print(pcall(os.date, "!%E", 1700000000))     -- E with no second char
print(pcall(os.date, "!%O", 1700000000))     -- O with no second char
print(pcall(os.date, "abc%", 1700000000))    -- trailing % (conv empty)
print(pcall(os.date, "!%z", 1700000000))
-- date with no format arg -> "%c"; verify it's local
print(#os.date("!"))                          -- empty format length 0
