-- os.time mutates the input table with normalized fields (setallfields)?
local t = {year=2023, month=13, day=1, hour=0, min=0, sec=0}
local r = os.time(t)
print("after:", t.year, t.month, t.day, t.hour, t.min, t.sec, t.yday, t.wday, t.isdst)
print("returned:", r)
-- isdst in the mutated table (mktime resolved -1 -> ?)
-- local-time %Z %z and %c single-digit day
local t2 = 1699142400  -- 2023-11-05 00:00:00 UTC? check
print(os.date("!%Y-%m-%d %H:%M:%S", t2))
print(os.date("!%e|%d", t2))
-- local %Z %z
print("local Z:", os.date("%Z", t2), os.date("%z", t2))
-- %c single-digit day (local + UTC)
print("UTC c:", os.date("!%c", t2))
print("UTC e/d:", os.date("!%e", t2), "|", os.date("!%d", t2))
