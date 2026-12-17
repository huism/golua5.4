print(pcall(os.setlocale))                 -- current locale
print(pcall(os.setlocale, "C"))            -- set+return C
print(pcall(os.setlocale, "C", "time"))    -- valid category
print(pcall(os.setlocale, "C", "bogus"))   -- invalid category
print(pcall(os.setlocale, 42))             -- checkstring coerce -> "42" locale
print(pcall(os.setlocale, true))           -- type error
print(pcall(os.setlocale, "C", 42))        -- category not string
