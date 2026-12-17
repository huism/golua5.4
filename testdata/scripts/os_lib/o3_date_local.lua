local t = 1700000000
local d = os.date("*t", t)
print(d.year, d.month, d.day, d.hour, d.min, d.sec, d.yday, d.wday, d.isdst)
print(os.date("%Y-%m-%d %H:%M:%S", t))
print(os.date("%c", t))
