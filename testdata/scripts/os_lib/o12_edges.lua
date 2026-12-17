-- single-digit day: %e space-padded, %d zero-padded
local t = 1699000000  -- some day; compute
print(os.date("!%e|%d|%Y-%m-%d", t))
-- find a day <= 9 to see %e padding
-- 1698000000 = 2023-10-23? let's just print a known single-digit-day timestamp
-- 2023-11-05 00:00:00 UTC = ?
print(os.date("!%Y-%m-%d", 1699142400))   -- guess
-- date with no format arg -> "%c" (local); no time arg -> current. Use UTC via !
print(type(os.date("!")))                 -- empty format
print(type(os.date("!%c", 0)))            -- epoch UTC
print(os.date("!%c", 0))
print(os.date("!%C", 0))                  -- century of 1970 = 19
print(os.date("!%C", 2000))               -- 1970-01-01T00:33:20 -> year 1970 -> C=19
-- %G/%g/%V ISO week boundaries
print(os.date("!%G-%V-%g", 1700000000))
